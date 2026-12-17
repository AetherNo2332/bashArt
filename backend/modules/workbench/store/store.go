// Package store is the SQL persistence adapter of modules/workbench. It owns
// the catalog tables and the unique (user_id,batch_id,batch_index) slot rule.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/workbench/api"
)

// Dialect is the shared pure foundation/sqltext vocabulary, aliased here so
// this store's Deps surface keeps its package-local name.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the workbench store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
	Now     func() time.Time
	NewID   func() (string, error)
}

// S is the workbench SQL store.
type S struct {
	db      tx.DB
	dialect Dialect
	now     func() time.Time
	newID   func() (string, error)
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("workbench/store: DB is required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("workbench/store: Now and NewID are required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, errors.New("workbench/store: dialect must be postgres or sqlite")
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now, newID: deps.NewID}, nil
}

func (s *S) sql(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

// one runs a single-row query through the neutral store port and scans the
// first row. It returns sql.ErrNoRows when the query yields no row; callers
// translate that sentinel through errors.Is.
func (s *S) one(ctx context.Context, statement string, scan func(tx.Rows) error, args ...any) error {
	rows, err := s.db.Query(ctx, s.sql(statement), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}
	return scan(rows)
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseStamp(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

// ListTools returns enabled tools, or all tools, in recommendation order.
func (s *S) ListTools(ctx context.Context, includeDisabled bool) ([]api.Tool, error) {
	query := `SELECT id, kind, category_id, name, subtitle, description, icon_resource_id, cover_resource_id,
 sort_order, capability_json, guide_json, enabled, version, created_by, updated_by, created_at, updated_at
FROM workbench_tools`
	if !includeDisabled {
		query += ` WHERE enabled = ` + s.boolTrue()
	}
	query += ` ORDER BY sort_order ASC, created_at ASC`
	rows, err := s.db.Query(ctx, s.sql(query))
	if err != nil {
		return nil, fmt.Errorf("workbench/store: list tools: %w", err)
	}
	defer rows.Close()
	out := []api.Tool{}
	for rows.Next() {
		tool, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tool)
	}
	return out, rows.Err()
}

// Tool loads one tool by id. Missing rows are ErrNotFound.
func (s *S) Tool(ctx context.Context, id string) (api.Tool, error) {
	var tool api.Tool
	err := s.one(ctx, `SELECT id, kind, category_id, name, subtitle, description,
 icon_resource_id, cover_resource_id, sort_order, capability_json, guide_json, enabled, version,
 created_by, updated_by, created_at, updated_at FROM workbench_tools WHERE id = ?`,
		func(rows tx.Rows) error {
			var scanErr error
			tool, scanErr = scanTool(rows)
			return scanErr
		}, id)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Tool{}, api.ErrNotFound
	}
	if err != nil {
		return api.Tool{}, fmt.Errorf("workbench/store: tool: %w", err)
	}
	return tool, nil
}

func scanTool(scanner interface{ Scan(...any) error }) (api.Tool, error) {
	var (
		tool                   api.Tool
		createdRaw, updatedRaw string
	)
	if err := scanner.Scan(&tool.ID, &tool.Kind, &tool.CategoryID, &tool.Name, &tool.Subtitle,
		&tool.Description, &tool.IconResourceID, &tool.CoverResourceID, &tool.SortOrder,
		&tool.CapabilityJSON, &tool.GuideJSON, &tool.Enabled, &tool.Version, &tool.CreatedBy,
		&tool.UpdatedBy, &createdRaw, &updatedRaw); err != nil {
		return api.Tool{}, err
	}
	var err error
	if tool.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.Tool{}, err
	}
	if tool.UpdatedAt, err = parseStamp(updatedRaw); err != nil {
		return api.Tool{}, err
	}
	return tool, nil
}

// SaveTool upserts one catalog tool.
func (s *S) SaveTool(ctx context.Context, tool api.Tool, now time.Time) (api.Tool, error) {
	if tool.ID == "" {
		return api.Tool{}, fmt.Errorf("%w: tool id is required", api.ErrInvalid)
	}
	if tool.CreatedAt.IsZero() {
		tool.CreatedAt = now
	}
	if tool.UpdatedAt.IsZero() {
		tool.UpdatedAt = now
	}
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO workbench_tools
(id, kind, category_id, name, subtitle, description, icon_resource_id, cover_resource_id, sort_order,
 capability_json, guide_json, enabled, version, created_by, updated_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
 kind = excluded.kind, category_id = excluded.category_id, name = excluded.name,
 subtitle = excluded.subtitle, description = excluded.description,
 icon_resource_id = excluded.icon_resource_id, cover_resource_id = excluded.cover_resource_id,
 sort_order = excluded.sort_order, capability_json = excluded.capability_json, guide_json = excluded.guide_json,
 enabled = excluded.enabled, version = excluded.version, created_by = excluded.created_by,
 updated_by = excluded.updated_by, updated_at = excluded.updated_at`),
		tool.ID, tool.Kind, tool.CategoryID, tool.Name, tool.Subtitle, tool.Description,
		tool.IconResourceID, tool.CoverResourceID, tool.SortOrder, tool.CapabilityJSON, tool.GuideJSON,
		tool.Enabled, tool.Version, tool.CreatedBy, tool.UpdatedBy, stamp(tool.CreatedAt), stamp(tool.UpdatedAt))
	if err != nil {
		return api.Tool{}, fmt.Errorf("workbench/store: save tool: %w", err)
	}
	return tool, nil
}

// DeleteTool removes a tool and its presets in one transaction. Missing rows are
// reported as ErrNotFound so the HTTP layer can stay honest.
func (s *S) DeleteTool(ctx context.Context, id string) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM workbench_presets WHERE tool_id = ?`), id); err != nil {
			return err
		}
		affected, err := txn.Exec(ctx, s.sql(`DELETE FROM workbench_tools WHERE id = ?`), id)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		return nil
	})
}

// ListPresets returns presets for one tool, or all presets when toolID is empty.
func (s *S) ListPresets(ctx context.Context, toolID string, includeDisabled bool) ([]api.Preset, error) {
	query := `SELECT id, tool_id, name, summary, prompt_template, default_params_json, sort_order,
 enabled, version, created_by, updated_by, created_at, updated_at FROM workbench_presets WHERE 1 = 1`
	args := []any{}
	if toolID != "" {
		query += ` AND tool_id = ?`
		args = append(args, toolID)
	}
	if !includeDisabled {
		query += ` AND enabled = ` + s.boolTrue()
	}
	query += ` ORDER BY sort_order ASC, created_at ASC`
	rows, err := s.db.Query(ctx, s.sql(query), args...)
	if err != nil {
		return nil, fmt.Errorf("workbench/store: list presets: %w", err)
	}
	defer rows.Close()
	out := []api.Preset{}
	for rows.Next() {
		preset, err := scanPreset(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, preset)
	}
	return out, rows.Err()
}

// Preset loads one preset by id.
func (s *S) Preset(ctx context.Context, id string) (api.Preset, error) {
	var preset api.Preset
	err := s.one(ctx, `SELECT id, tool_id, name, summary, prompt_template,
 default_params_json, sort_order, enabled, version, created_by, updated_by, created_at, updated_at
 FROM workbench_presets WHERE id = ?`,
		func(rows tx.Rows) error {
			var scanErr error
			preset, scanErr = scanPreset(rows)
			return scanErr
		}, id)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Preset{}, api.ErrNotFound
	}
	if err != nil {
		return api.Preset{}, fmt.Errorf("workbench/store: preset: %w", err)
	}
	return preset, nil
}

func scanPreset(scanner interface{ Scan(...any) error }) (api.Preset, error) {
	var (
		preset                 api.Preset
		createdRaw, updatedRaw string
	)
	if err := scanner.Scan(&preset.ID, &preset.ToolID, &preset.Name, &preset.Summary,
		&preset.PromptTemplate, &preset.DefaultParamsJSON, &preset.SortOrder, &preset.Enabled,
		&preset.Version, &preset.CreatedBy, &preset.UpdatedBy, &createdRaw, &updatedRaw); err != nil {
		return api.Preset{}, err
	}
	var err error
	if preset.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.Preset{}, err
	}
	if preset.UpdatedAt, err = parseStamp(updatedRaw); err != nil {
		return api.Preset{}, err
	}
	return preset, nil
}

// SavePreset upserts one preset.
func (s *S) SavePreset(ctx context.Context, preset api.Preset, now time.Time) (api.Preset, error) {
	if preset.ID == "" || preset.ToolID == "" {
		return api.Preset{}, fmt.Errorf("%w: preset id and tool id are required", api.ErrInvalid)
	}
	if preset.CreatedAt.IsZero() {
		preset.CreatedAt = now
	}
	if preset.UpdatedAt.IsZero() {
		preset.UpdatedAt = now
	}
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO workbench_presets
(id, tool_id, name, summary, prompt_template, default_params_json, sort_order, enabled, version,
 created_by, updated_by, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (id) DO UPDATE SET
 tool_id = excluded.tool_id, name = excluded.name, summary = excluded.summary,
 prompt_template = excluded.prompt_template, default_params_json = excluded.default_params_json,
 sort_order = excluded.sort_order, enabled = excluded.enabled, version = excluded.version,
 created_by = excluded.created_by, updated_by = excluded.updated_by, updated_at = excluded.updated_at`),
		preset.ID, preset.ToolID, preset.Name, preset.Summary, preset.PromptTemplate,
		preset.DefaultParamsJSON, preset.SortOrder, preset.Enabled, preset.Version, preset.CreatedBy,
		preset.UpdatedBy, stamp(preset.CreatedAt), stamp(preset.UpdatedAt))
	if err != nil {
		return api.Preset{}, fmt.Errorf("workbench/store: save preset: %w", err)
	}
	return preset, nil
}

// DeletePreset removes one preset.
func (s *S) DeletePreset(ctx context.Context, id string) error {
	affected, err := s.db.Exec(ctx, s.sql(`DELETE FROM workbench_presets WHERE id = ?`), id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

// SubmissionByBatch loads the unique slot row.
func (s *S) SubmissionByBatch(ctx context.Context, userID, batchID string, index int) (api.Submission, bool, error) {
	if strings.TrimSpace(batchID) == "" {
		return api.Submission{}, false, nil
	}
	var submission api.Submission
	err := s.one(ctx, `SELECT id, user_id, batch_id, batch_index, batch_count,
 task_id, tool_id, preset_id, request_hash, created_at FROM workbench_submissions
 WHERE user_id = ? AND batch_id = ? AND batch_index = ?`,
		func(rows tx.Rows) error {
			var scanErr error
			submission, scanErr = scanSubmission(rows)
			return scanErr
		}, userID, batchID, index)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Submission{}, false, nil
	}
	if err != nil {
		return api.Submission{}, false, fmt.Errorf("workbench/store: submission by batch: %w", err)
	}
	return submission, true, nil
}

func scanSubmission(scanner interface{ Scan(...any) error }) (api.Submission, error) {
	var (
		submission api.Submission
		createdRaw string
	)
	if err := scanner.Scan(&submission.ID, &submission.UserID, &submission.BatchID,
		&submission.BatchIndex, &submission.BatchCount, &submission.TaskID, &submission.ToolID,
		&submission.PresetID, &submission.RequestHash, &createdRaw); err != nil {
		return api.Submission{}, err
	}
	t, err := parseStamp(createdRaw)
	if err != nil {
		return api.Submission{}, err
	}
	submission.CreatedAt = t
	return submission, nil
}

// SaveSubmission inserts the unique batch slot. On a slot/task conflict it
// returns the existing winner with created=false; the caller compares hashes.
func (s *S) SaveSubmission(ctx context.Context, submission api.Submission) (api.Submission, bool, error) {
	if strings.TrimSpace(submission.ID) == "" || strings.TrimSpace(submission.UserID) == "" ||
		strings.TrimSpace(submission.TaskID) == "" {
		return api.Submission{}, false, fmt.Errorf("%w: submission id, user id and task id are required", api.ErrInvalid)
	}
	affected, err := s.db.Exec(ctx, s.sql(`INSERT INTO workbench_submissions
(id, user_id, batch_id, batch_index, batch_count, task_id, tool_id, preset_id, request_hash, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`),
		submission.ID, submission.UserID, submission.BatchID, submission.BatchIndex, submission.BatchCount,
		submission.TaskID, submission.ToolID, submission.PresetID, submission.RequestHash, stamp(submission.CreatedAt))
	if err != nil {
		return api.Submission{}, false, fmt.Errorf("workbench/store: save submission: %w", err)
	}
	if affected > 0 {
		return submission, true, nil
	}
	if strings.TrimSpace(submission.BatchID) != "" {
		existing, ok, err := s.SubmissionByBatch(ctx, submission.UserID, submission.BatchID, submission.BatchIndex)
		if err == nil && ok {
			return existing, false, nil
		}
	}
	var existing api.Submission
	err = s.one(ctx, `SELECT id, user_id, batch_id, batch_index, batch_count,
 task_id, tool_id, preset_id, request_hash, created_at FROM workbench_submissions WHERE task_id = ?`,
		func(rows tx.Rows) error {
			var scanErr error
			existing, scanErr = scanSubmission(rows)
			return scanErr
		}, submission.TaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Submission{}, false, api.ErrConflict
	}
	if err != nil {
		return api.Submission{}, false, err
	}
	return existing, false, nil
}

// ListSubmissions returns newest-first history rows and total count.
func (s *S) ListSubmissions(ctx context.Context, userID string, limit, offset int) ([]api.Submission, int, error) {
	var total int
	err := s.one(ctx, `SELECT COUNT(*) FROM workbench_submissions WHERE user_id = ?`,
		func(rows tx.Rows) error { return rows.Scan(&total) }, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("workbench/store: count submissions: %w", err)
	}
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, user_id, batch_id, batch_index, batch_count,
 task_id, tool_id, preset_id, request_hash, created_at FROM workbench_submissions
 WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`), userID, limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("workbench/store: list submissions: %w", err)
	}
	defer rows.Close()
	out := []api.Submission{}
	for rows.Next() {
		submission, err := scanSubmission(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, submission)
	}
	return out, total, rows.Err()
}

func (s *S) boolTrue() string {
	if s.dialect == Postgres {
		return "TRUE"
	}
	return "1"
}

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md).
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. The closure receives the neutral transaction view.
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

// sqlTx is the transactional handle satisfied by *sql.Tx.
type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)
