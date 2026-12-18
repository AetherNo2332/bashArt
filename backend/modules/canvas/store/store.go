// Package store is the SQL persistence adapter of modules/canvas. It owns the
// only write path to the four canvas_* tables and speaks the neutral tx.DB
// port; drivers are registered by cmd/, never here.
//
// S implements the four api.Store methods: a consistent Snapshot, an atomic
// Commit (revision CAS + op_id uniqueness + node/field writes + command log in
// one transaction), an idempotency Command lookup and an ascending History
// replay. Every statement is located by the composite key (owner_scope,
// canvas_id), so the same canvas id under two owners is two independent
// canvases and an empty owner scope is always refused (fail closed).
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/canvas/api"
)

// Dialect is the shared pure SQL vocabulary, aliased to keep this store's
// dependency surface local.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the store's complete dependency statement: one DB port plus the
// dialect that selects placeholder rebinding.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the canvas store. Its only state is the injected port and the frozen
// dialect, so a single value serves every request concurrently.
type S struct {
	db      tx.DB
	dialect Dialect
}

var (
	ErrMissingDB                 = errors.New("canvas/store: Deps.DB is required")
	ErrEmptyOwnerScope           = errors.New("canvas/store: ownerScope 不得为空（fail-closed）")
	_                  api.Store = (*S)(nil)
	_                  tx.DB     = (*sqlDB)(nil)
	_                  tx.Tx     = (*sqlTx)(nil)
)

// New validates the port and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, fmt.Errorf("%w: unsupported dialect %q", ErrMissingDB, dialect)
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

// bind rewrites portable `?` markers for the configured dialect. It is the
// only place that touches sqltext: no local Rebind/Dialect copy lives here.
func (s *S) bind(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

// Snapshot reads the canvas row, all node rows (including soft-deleted ones)
// and all field rows inside one transaction, so the three sets come from the
// same consistent view. Rows are fully consumed and closed before the next
// query, which keeps a single-connection SQLite pool from stalling on an open
// cursor.
func (s *S) Snapshot(ctx context.Context, ownerScope, canvasID string) (api.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return api.Snapshot{}, err
	}
	if ownerScope == "" {
		return api.Snapshot{}, ErrEmptyOwnerScope
	}
	var snap api.Snapshot
	err := s.db.Atomic(ctx, func(q tx.Tx) error {
		rows, err := q.Query(ctx, s.bind(canvasRowSQL), ownerScope, canvasID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			readErr := rows.Err()
			_ = rows.Close()
			if readErr != nil {
				return readErr
			}
			return api.ErrNotFound
		}
		var canvas api.CanvasRecord
		if err := rows.Scan(&canvas.OwnerScope, &canvas.ID, &canvas.Revision); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		snap.Canvas = canvas

		rows, err = q.Query(ctx, s.bind(nodesByCanvasSQL), ownerScope, canvasID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var (
				node    api.NodeRecord
				deleted int
			)
			if err := rows.Scan(&node.ID, &node.Type, &node.Version, &deleted); err != nil {
				_ = rows.Close()
				return err
			}
			node.Deleted = deleted != 0
			snap.Nodes = append(snap.Nodes, node)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}

		rows, err = q.Query(ctx, s.bind(fieldsByCanvasSQL), ownerScope, canvasID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var (
				field api.FieldRecord
				value string
			)
			if err := rows.Scan(&field.NodeID, &field.Path, &value, &field.Version); err != nil {
				_ = rows.Close()
				return err
			}
			field.Value = json.RawMessage(value)
			snap.Fields = append(snap.Fields, field)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		return rows.Close()
	})
	if err != nil {
		return api.Snapshot{}, err
	}
	return snap, nil
}

// Commit applies one write transaction. Inside a single s.db.Atomic it:
//  1. reads the canvas revision and compares it with tx.BaseRevision (CAS);
//  2. checks that the op_id is not already recorded;
//  3. upserts node rows and applies field mutations (unset deletes the row);
//  4. advances the canvas revision by one under the same CAS;
//  5. inserts the command log with the serialised receipt.
//
// Any error returns from the closure and rolls the whole unit back.
func (s *S) Commit(ctx context.Context, ownerScope string, write api.Tx) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if ownerScope == "" {
		return ErrEmptyOwnerScope
	}
	next := write.BaseRevision + 1
	receipt, err := json.Marshal(write.Receipt)
	if err != nil {
		return fmt.Errorf("canvas/store: 序列化回执失败: %w", err)
	}
	return s.db.Atomic(ctx, func(q tx.Tx) error {
		rows, err := q.Query(ctx, s.bind(revisionByKeySQL), ownerScope, write.CanvasID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			readErr := rows.Err()
			_ = rows.Close()
			if readErr != nil {
				return readErr
			}
			return api.ErrNotFound
		}
		var current int64
		if err := rows.Scan(&current); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if current != write.BaseRevision {
			return api.ErrStaleRevision
		}

		rows, err = q.Query(ctx, s.bind(commandExistsSQL), ownerScope, write.CanvasID, write.OpID)
		if err != nil {
			return err
		}
		taken := rows.Next()
		readErr := rows.Err()
		closeErr := rows.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		if taken {
			return api.ErrOpIDTaken
		}

		for _, n := range write.Nodes {
			deleted := 0
			if n.Deleted {
				deleted = 1
			}
			if _, err := q.Exec(ctx, s.bind(nodeUpsertSQL),
				ownerScope, write.CanvasID, n.ID, n.Type, n.Version, deleted); err != nil {
				return err
			}
		}
		for _, f := range write.Fields {
			if f.Unset {
				if _, err := q.Exec(ctx, s.bind(fieldDeleteSQL),
					ownerScope, write.CanvasID, f.NodeID, f.Path); err != nil {
					return err
				}
				continue
			}
			if _, err := q.Exec(ctx, s.bind(fieldUpsertSQL),
				ownerScope, write.CanvasID, f.NodeID, f.Path, string(f.Value), f.Version); err != nil {
				return err
			}
		}

		affected, err := q.Exec(ctx, s.bind(revisionAdvanceSQL),
			next, ownerScope, write.CanvasID, write.BaseRevision)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrStaleRevision
		}

		// DO NOTHING closes the concurrent op_id race: a contender that slipped
		// past the read above affects zero rows and reports ErrOpIDTaken, which
		// the write core retries as an idempotent re-read.
		inserted, err := q.Exec(ctx, s.bind(commandInsertSQL),
			ownerScope, write.CanvasID, write.OpID, next, write.BodyHash, string(receipt), string(write.Surface))
		if err != nil {
			return err
		}
		if inserted == 0 {
			return api.ErrOpIDTaken
		}
		return nil
	})
}

// Command looks up one recorded command by the full composite key. A missing
// row is a normal "not recorded" answer (zero value, false, nil), not an error.
func (s *S) Command(ctx context.Context, ownerScope, canvasID, opID string) (api.CommandRecord, bool, error) {
	if err := ctx.Err(); err != nil {
		return api.CommandRecord{}, false, err
	}
	if ownerScope == "" {
		return api.CommandRecord{}, false, ErrEmptyOwnerScope
	}
	rows, err := s.db.Query(ctx, s.bind(commandReadSQL), ownerScope, canvasID, opID)
	if err != nil {
		return api.CommandRecord{}, false, err
	}
	if !rows.Next() {
		readErr := rows.Err()
		_ = rows.Close()
		if readErr != nil {
			return api.CommandRecord{}, false, readErr
		}
		return api.CommandRecord{}, false, nil
	}
	var (
		rec         api.CommandRecord
		receiptJSON string
	)
	if err := rows.Scan(&rec.Revision, &rec.BodyHash, &receiptJSON); err != nil {
		_ = rows.Close()
		return api.CommandRecord{}, false, err
	}
	if err := rows.Close(); err != nil {
		return api.CommandRecord{}, false, err
	}
	if err := json.Unmarshal([]byte(receiptJSON), &rec.Receipt); err != nil {
		return api.CommandRecord{}, false, fmt.Errorf("canvas/store: 回执 JSON 损坏: %w", err)
	}
	return rec, true, nil
}

// History replays at most limit commands after the cursor revision in ascending
// revision order, together with the authoritative head. Ops are recovered from
// the stored receipt's Changes. One extra row is fetched to decide NextCursor.
func (s *S) History(ctx context.Context, ownerScope, canvasID string, cur api.Cursor, limit int) (api.Page, error) {
	if err := ctx.Err(); err != nil {
		return api.Page{}, err
	}
	if ownerScope == "" {
		return api.Page{}, ErrEmptyOwnerScope
	}
	after, err := api.ParseCursor(cur)
	if err != nil {
		return api.Page{}, err
	}
	if limit <= 0 {
		return api.Page{}, fmt.Errorf("canvas/store: limit 必须为正，收到 %d", limit)
	}
	page := api.Page{Items: []api.HistoryItem{}}
	err = s.db.Atomic(ctx, func(q tx.Tx) error {
		rows, err := q.Query(ctx, s.bind(revisionByKeySQL), ownerScope, canvasID)
		if err != nil {
			return err
		}
		if !rows.Next() {
			readErr := rows.Err()
			_ = rows.Close()
			if readErr != nil {
				return readErr
			}
			return api.ErrNotFound
		}
		if err := rows.Scan(&page.Head); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}

		rows, err = q.Query(ctx, s.bind(historySQL), ownerScope, canvasID, after, limit+1)
		if err != nil {
			return err
		}
		var items []api.HistoryItem
		for rows.Next() {
			var (
				item        api.HistoryItem
				surface     string
				receiptJSON string
			)
			if err := rows.Scan(&item.Revision, &surface, &receiptJSON); err != nil {
				_ = rows.Close()
				return err
			}
			item.Surface = api.Surface(surface)
			var receipt api.Receipt
			if err := json.Unmarshal([]byte(receiptJSON), &receipt); err != nil {
				_ = rows.Close()
				return fmt.Errorf("canvas/store: 回执 JSON 损坏: %w", err)
			}
			item.Ops = receipt.Changes
			if item.Ops == nil {
				item.Ops = []api.ChangeOp{}
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if len(items) > limit {
			items = items[:limit]
			page.NextCursor = api.NewCursor(items[len(items)-1].Revision)
		}
		page.Items = items
		return nil
	})
	if err != nil {
		return api.Page{}, err
	}
	return page, nil
}

const (
	canvasRowSQL = `SELECT owner_scope, canvas_id, revision
	FROM canvas_canvases WHERE owner_scope = ? AND canvas_id = ? AND deleted_at = ''`

	revisionByKeySQL = `SELECT revision
	FROM canvas_canvases WHERE owner_scope = ? AND canvas_id = ? AND deleted_at = ''`

	nodesByCanvasSQL = `SELECT node_id, node_type, version, deleted
	FROM canvas_nodes WHERE owner_scope = ? AND canvas_id = ?
	ORDER BY node_id`

	fieldsByCanvasSQL = `SELECT node_id, path, value_json, version
	FROM canvas_fields WHERE owner_scope = ? AND canvas_id = ?
	ORDER BY node_id, path`

	commandExistsSQL = `SELECT op_id FROM canvas_commands
	WHERE owner_scope = ? AND canvas_id = ? AND op_id = ?`

	commandReadSQL = `SELECT revision, body_hash, receipt_json FROM canvas_commands
	WHERE owner_scope = ? AND canvas_id = ? AND op_id = ?`

	nodeUpsertSQL = `INSERT INTO canvas_nodes
	(owner_scope, canvas_id, node_id, node_type, version, deleted)
	VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT (owner_scope, canvas_id, node_id) DO UPDATE SET
	  node_type = excluded.node_type,
	  version   = excluded.version,
	  deleted   = excluded.deleted`

	fieldUpsertSQL = `INSERT INTO canvas_fields
	(owner_scope, canvas_id, node_id, path, value_json, version)
	VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT (owner_scope, canvas_id, node_id, path) DO UPDATE SET
	  value_json = excluded.value_json,
	  version    = excluded.version`

	fieldDeleteSQL = `DELETE FROM canvas_fields
	WHERE owner_scope = ? AND canvas_id = ? AND node_id = ? AND path = ?`

	revisionAdvanceSQL = `UPDATE canvas_canvases SET revision = ?
	WHERE owner_scope = ? AND canvas_id = ? AND revision = ?`

	commandInsertSQL = `INSERT INTO canvas_commands
	(owner_scope, canvas_id, op_id, revision, body_hash, receipt_json, surface)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (owner_scope, canvas_id, op_id) DO NOTHING`

	historySQL = `SELECT revision, surface, receipt_json FROM canvas_commands
	WHERE owner_scope = ? AND canvas_id = ? AND revision > ?
	ORDER BY revision ASC
	LIMIT ?`
)

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md).
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}
