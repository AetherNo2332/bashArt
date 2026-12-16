// Package store is the SQL persistence adapter of modules/project. It owns
// only the project tables (project_projects, project_folders,
// project_asset_links, project_events, project_write_claims,
// project_delete_claims and project_reference_releases); it never reads or
// writes another domain's tables.
package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/project/api"
)

// Dialect is the shared pure foundation/sqltext vocabulary, aliased here so the
// store's Deps keeps a package-local name.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the project store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the project SQL store.
type S struct {
	db      tx.DB
	dialect Dialect
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("project/store: DB is required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, errors.New("project/store: dialect must be postgres or sqlite")
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

func (s *S) sql(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

// fixedStamp is a fixed-width UTC timestamp so lexical comparison in SQL and
// keyset cursors agree with chronological order on both SQLite and PostgreSQL.
const fixedStamp = "2006-01-02T15:04:05.000000000Z"

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(fixedStamp)
}

func parseStamp(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

type querier interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)
}

func queryOne(ctx context.Context, q querier, statement string, args []any, scan func(tx.Rows) error) error {
	rows, err := q.Query(ctx, statement, args...)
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

const projectColumns = `id, owner_user_id, name, status, revision, created_at, updated_at, archived_at`

func scanProject(row interface{ Scan(...any) error }) (api.Project, error) {
	var (
		p                  api.Project
		createdRaw, updRaw string
		archivedRaw        string
	)
	if err := row.Scan(&p.ID, &p.OwnerUserID, &p.Name, &p.Status, &p.Revision,
		&createdRaw, &updRaw, &archivedRaw); err != nil {
		return api.Project{}, err
	}
	var err error
	if p.CreatedAt, err = parseStamp(createdRaw); err != nil {
		return api.Project{}, err
	}
	if p.UpdatedAt, err = parseStamp(updRaw); err != nil {
		return api.Project{}, err
	}
	if p.ArchivedAt, err = parseStamp(archivedRaw); err != nil {
		return api.Project{}, err
	}
	return p, nil
}

// CreateProject inserts one project head. A repeated (owner, create_key) with
// the same fingerprint returns the stored project with replayed=true; a
// different fingerprint is a conflict. Empty create_key never deduplicates.
func (s *S) CreateProject(ctx context.Context, project api.Project, createKey, fingerprint string, event api.EventRecord) (api.Project, bool, error) {
	if strings.TrimSpace(project.ID) == "" || strings.TrimSpace(project.OwnerUserID) == "" ||
		strings.TrimSpace(project.Name) == "" || strings.TrimSpace(createKey) == "" {
		return api.Project{}, false, fmt.Errorf("%w: project id, owner, name and create key are required", api.ErrInvalid)
	}
	var out api.Project
	replayed := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(`INSERT INTO project_projects
(id, owner_user_id, name, status, revision, write_claims, create_key, create_fingerprint, created_at, updated_at, archived_at)
VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING`),
			project.ID, project.OwnerUserID, project.Name, project.Status, project.Revision,
			createKey, fingerprint, stamp(project.CreatedAt), stamp(project.UpdatedAt), stamp(project.ArchivedAt))
		if err != nil {
			return fmt.Errorf("project/store: insert project: %w", err)
		}
		if affected > 0 {
			if err := s.insertEvent(ctx, txn, project.ID, project.OwnerUserID, project.Revision, event); err != nil {
				return err
			}
			out = project
			return nil
		}
		// A conflicting row exists: only the same owner+create_key is a replay.
		existing, err := scanProjectRow(ctx, txn, s.sql(`SELECT `+projectColumns+`, create_fingerprint FROM project_projects WHERE owner_user_id = ? AND create_key = ?`), project.OwnerUserID, createKey)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: project could not be created", api.ErrConflict)
		}
		if err != nil {
			return fmt.Errorf("project/store: load replayed project: %w", err)
		}
		if existing.createFingerprint != fingerprint {
			return fmt.Errorf("%w: idempotency key was used with a different request", api.ErrConflict)
		}
		out = existing.Project
		replayed = true
		return nil
	})
	if err != nil {
		return api.Project{}, false, err
	}
	return out, replayed, nil
}

// scanProjectRow reads the project head plus its create fingerprint. The
// fingerprint never leaves the store.
func scanProjectRow(ctx context.Context, q querier, statement string, args ...any) (projectWithFingerprint, error) {
	var out projectWithFingerprint
	err := queryOne(ctx, q, statement, args, func(rows tx.Rows) error {
		var (
			createdRaw, updRaw, archivedRaw string
			fingerprint                     string
		)
		p := &out.Project
		if err := rows.Scan(&p.ID, &p.OwnerUserID, &p.Name, &p.Status, &p.Revision,
			&createdRaw, &updRaw, &archivedRaw, &fingerprint); err != nil {
			return err
		}
		var err error
		if p.CreatedAt, err = parseStamp(createdRaw); err != nil {
			return err
		}
		if p.UpdatedAt, err = parseStamp(updRaw); err != nil {
			return err
		}
		if p.ArchivedAt, err = parseStamp(archivedRaw); err != nil {
			return err
		}
		out.createFingerprint = fingerprint
		return nil
	})
	return out, err
}

type projectWithFingerprint struct {
	Project           api.Project
	createFingerprint string
}

// Project loads one owner-scoped project. A foreign project is ErrNotFound.
func (s *S) Project(ctx context.Context, ownerUserID, projectID string) (api.Project, error) {
	row, err := scanProjectRow(ctx, s.db, s.sql(`SELECT `+projectColumns+`, create_fingerprint FROM project_projects WHERE id = ? AND owner_user_id = ?`), projectID, ownerUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Project{}, api.ErrNotFound
	}
	if err != nil {
		return api.Project{}, fmt.Errorf("project/store: project: %w", err)
	}
	return row.Project, nil
}

// lockProject is the single write serialisation point for one project row.
// PostgreSQL takes a row lock; SQLite serialises writers globally, so a no-op
// UPDATE takes its write lock before the following reads (avoiding a deferred
// read-to-write upgrade conflict).
func (s *S) lockProject(ctx context.Context, txn tx.Tx, ownerUserID, projectID string) (api.Project, error) {
	if s.dialect == Postgres {
		row, err := scanProjectRow(ctx, txn, s.sql(`SELECT `+projectColumns+`, create_fingerprint FROM project_projects WHERE id = ? AND owner_user_id = ? FOR UPDATE`), projectID, ownerUserID)
		if errors.Is(err, sql.ErrNoRows) {
			return api.Project{}, api.ErrNotFound
		}
		if err != nil {
			return api.Project{}, fmt.Errorf("project/store: lock project: %w", err)
		}
		return row.Project, nil
	}
	if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET updated_at = updated_at WHERE id = ? AND owner_user_id = ?`), projectID, ownerUserID); err != nil {
		return api.Project{}, fmt.Errorf("project/store: lock project: %w", err)
	}
	// Stay inside the caller's transaction. s.Project borrows another pool
	// connection, which deadlocks a SQLite pool with one connection while this
	// write transaction still holds it (and cannot observe this txn's state in
	// any pool size).
	row, err := scanProjectRow(ctx, txn, s.sql(`SELECT `+projectColumns+`, create_fingerprint FROM project_projects WHERE id = ? AND owner_user_id = ?`), projectID, ownerUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return api.Project{}, api.ErrNotFound
	}
	if err != nil {
		return api.Project{}, fmt.Errorf("project/store: lock project: %w", err)
	}
	return row.Project, nil
}

func (s *S) insertEvent(ctx context.Context, txn tx.Tx, projectID, ownerUserID string, revision int64, ev api.EventRecord) error {
	metadata := "{}"
	if len(ev.Metadata) > 0 {
		encoded, err := json.Marshal(ev.Metadata)
		if err != nil {
			return fmt.Errorf("%w: event metadata cannot be encoded", api.ErrInvalid)
		}
		metadata = string(encoded)
	}
	_, err := txn.Exec(ctx, s.sql(`INSERT INTO project_events
(id, project_id, owner_user_id, revision, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		ev.ID, projectID, ownerUserID, revision, ev.ActorUserID, ev.Action, ev.TargetType, ev.TargetID, ev.Summary, metadata, stamp(ev.At))
	if err != nil {
		return fmt.Errorf("project/store: append event: %w", err)
	}
	return nil
}

func (s *S) expireClaims(ctx context.Context, txn tx.Tx, projectID string, now time.Time) error {
	if _, err := txn.Exec(ctx, s.sql(`UPDATE project_write_claims SET state = ?, closed_at = ?
WHERE project_id = ? AND state = ? AND expires_at <= ?`),
		api.ClaimStateExpired, stamp(now), projectID, api.ClaimStateOpen, stamp(now)); err != nil {
		return fmt.Errorf("project/store: expire write claims: %w", err)
	}
	// Keep the denormalised counter equal to the real count of open claims.
	if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET write_claims =
(SELECT COUNT(*) FROM project_write_claims c WHERE c.project_id = project_projects.id AND c.state = ?) WHERE id = ?`),
		api.ClaimStateOpen, projectID); err != nil {
		return fmt.Errorf("project/store: sync write claims: %w", err)
	}
	return nil
}

func (s *S) openClaimCount(ctx context.Context, txn tx.Tx, projectID string) (int, error) {
	var count int
	err := queryOne(ctx, txn, s.sql(`SELECT COUNT(*) FROM project_write_claims WHERE project_id = ? AND state = ?`), []any{projectID, api.ClaimStateOpen}, func(rows tx.Rows) error {
		return rows.Scan(&count)
	})
	return count, err
}

// listProjectWhere loads an owner page of projects in (created_at DESC, id DESC)
// order. cursor is the opaque value returned by the previous ListProjects call.
func (s *S) ListProjects(ctx context.Context, ownerUserID string, limit int, cursor string) (api.ProjectPage, error) {
	page := api.ProjectPage{Items: []api.Project{}}
	if limit <= 0 {
		limit = api.DefaultPageSize
	}
	if limit > api.MaxPageSize {
		limit = api.MaxPageSize
	}
	query := `SELECT ` + projectColumns + ` FROM project_projects WHERE owner_user_id = ?`
	args := []any{ownerUserID}
	if strings.TrimSpace(cursor) != "" {
		t, id, err := decodeCursor(cursor)
		if err != nil {
			return api.ProjectPage{}, err
		}
		query += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, t, t, id)
	}
	query += ` ORDER BY created_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.db.Query(ctx, s.sql(query), args...)
	if err != nil {
		return api.ProjectPage{}, fmt.Errorf("project/store: list projects: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return api.ProjectPage{}, err
		}
		page.Items = append(page.Items, p)
	}
	if err := rows.Err(); err != nil {
		return api.ProjectPage{}, err
	}
	if len(page.Items) > limit {
		page.Items = page.Items[:limit]
		last := page.Items[len(page.Items)-1]
		page.NextCursor = encodeCursor(stamp(last.CreatedAt), last.ID)
	}
	return page, nil
}

type cursorPayload struct {
	CreatedAt string `json:"t"`
	ID        string `json:"id"`
}

func encodeCursor(createdStamp, id string) string {
	encoded, _ := json.Marshal(cursorPayload{CreatedAt: createdStamp, ID: id})
	return base64.RawURLEncoding.EncodeToString(encoded)
}

func decodeCursor(raw string) (string, string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", "", fmt.Errorf("%w: invalid cursor", api.ErrInvalid)
	}
	var payload cursorPayload
	if err := json.Unmarshal(decoded, &payload); err != nil || payload.CreatedAt == "" || payload.ID == "" {
		return "", "", fmt.Errorf("%w: invalid cursor", api.ErrInvalid)
	}
	if _, err := parseStamp(payload.CreatedAt); err != nil {
		return "", "", fmt.Errorf("%w: invalid cursor", api.ErrInvalid)
	}
	return payload.CreatedAt, payload.ID, nil
}

// RenameProject changes the project name on an active project. A stale expected
// revision is refused, and the mutation advances the business revision.
func (s *S) RenameProject(ctx context.Context, ownerUserID, projectID, name string, expectedRevision int64, event api.EventRecord) (api.Project, error) {
	var out api.Project
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		if p.Status != api.StatusActive {
			return api.ErrArchived
		}
		if expectedRevision > 0 && expectedRevision != p.Revision {
			return api.ErrRevisionConflict
		}
		if p.Name == name {
			out = p
			return nil
		}
		if err := s.denyWhileDeleting(ctx, txn, projectID); err != nil {
			return err
		}
		p.Name = name
		p.Revision++
		p.UpdatedAt = event.At
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET name = ?, revision = ?, updated_at = ? WHERE id = ?`),
			p.Name, p.Revision, stamp(p.UpdatedAt), p.ID); err != nil {
			return fmt.Errorf("project/store: rename project: %w", err)
		}
		if err := s.insertEvent(ctx, txn, p.ID, ownerUserID, p.Revision, event); err != nil {
			return err
		}
		out = p
		return nil
	})
	if err != nil {
		return api.Project{}, err
	}
	return out, nil
}

// denyWhileDeleting refuses a content write while a delete claim is held.
func (s *S) denyWhileDeleting(ctx context.Context, txn tx.Tx, projectID string) error {
	var count int
	err := queryOne(ctx, txn, s.sql(`SELECT COUNT(*) FROM project_delete_claims WHERE project_id = ?`), []any{projectID}, func(rows tx.Rows) error {
		return rows.Scan(&count)
	})
	if err != nil {
		return fmt.Errorf("project/store: deletion claim probe: %w", err)
	}
	if count > 0 {
		return api.ErrWriteBusy
	}
	return nil
}

// ArchiveProject archives an active project only when no live write claim is
// open. This is what makes archive and CommitWrite exclusive: an admitted write
// always gets to commit (or abort) before the archive can win, and after the
// archive no claim remains to commit.
func (s *S) ArchiveProject(ctx context.Context, ownerUserID, projectID string, expectedRevision int64, event api.EventRecord) (api.Project, error) {
	var out api.Project
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		if p.Status == api.StatusArchived {
			if expectedRevision > 0 && expectedRevision != p.Revision {
				return api.ErrRevisionConflict
			}
			out = p
			return nil
		}
		if expectedRevision > 0 && expectedRevision != p.Revision {
			return api.ErrRevisionConflict
		}
		if err := s.expireClaims(ctx, txn, projectID, event.At); err != nil {
			return err
		}
		open, err := s.openClaimCount(ctx, txn, projectID)
		if err != nil {
			return err
		}
		if open > 0 {
			return api.ErrWriteBusy
		}
		if err := s.denyWhileDeleting(ctx, txn, projectID); err != nil {
			return err
		}
		p.Status = api.StatusArchived
		p.Revision++
		p.UpdatedAt = event.At
		p.ArchivedAt = event.At
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET status = ?, revision = ?, updated_at = ?, archived_at = ? WHERE id = ?`),
			p.Status, p.Revision, stamp(p.UpdatedAt), stamp(p.ArchivedAt), p.ID); err != nil {
			return fmt.Errorf("project/store: archive project: %w", err)
		}
		if err := s.insertEvent(ctx, txn, p.ID, ownerUserID, p.Revision, event); err != nil {
			return err
		}
		out = p
		return nil
	})
	if err != nil {
		return api.Project{}, err
	}
	return out, nil
}

// BeginWrite atomically admits one cross-domain write against an active project
// at the expected revision, advances the business revision and records an open
// claim. Archive and BeginDelete both refuse while an open claim exists.
func (s *S) BeginWrite(ctx context.Context, ownerUserID, projectID string, expectedRevision int64, kind, targetID, claimID string, now time.Time, ttl time.Duration) (api.WriteLease, error) {
	if ttl <= 0 {
		ttl = api.WriteLeaseTTL
	}
	var lease api.WriteLease
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		if p.Status != api.StatusActive {
			return api.ErrArchived
		}
		if expectedRevision > 0 && expectedRevision != p.Revision {
			return api.ErrRevisionConflict
		}
		if err := s.denyWhileDeleting(ctx, txn, projectID); err != nil {
			return err
		}
		if err := s.expireClaims(ctx, txn, projectID, now); err != nil {
			return err
		}
		newRevision := p.Revision + 1
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET revision = ?, write_claims = write_claims + 1, updated_at = ? WHERE id = ?`),
			newRevision, stamp(now), p.ID); err != nil {
			return fmt.Errorf("project/store: begin write: %w", err)
		}
		expires := now.Add(ttl).UTC()
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO project_write_claims
(id, project_id, owner_user_id, revision, kind, target_id, state, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			claimID, projectID, ownerUserID, newRevision, kind, targetID, api.ClaimStateOpen, stamp(expires), stamp(now)); err != nil {
			return fmt.Errorf("project/store: insert write claim: %w", err)
		}
		lease = api.WriteLease{ID: claimID, ProjectID: projectID, OwnerUserID: ownerUserID,
			Kind: kind, TargetID: targetID, Revision: newRevision, ExpiresAt: expires}
		return nil
	})
	if err != nil {
		return api.WriteLease{}, err
	}
	return lease, nil
}

// CommitWrite closes an open, unexpired claim. An archived project, an expired
// claim or an aborted claim is refused. Replaying a committed claim returns the
// original receipt.
func (s *S) CommitWrite(ctx context.Context, ownerUserID, claimID string, event api.EventRecord) (api.WriteReceipt, error) {
	var receipt api.WriteReceipt
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		var projectID, projectOwner string
		err := queryOne(ctx, txn, s.sql(`SELECT project_id, owner_user_id FROM project_write_claims WHERE id = ?`), []any{claimID}, func(rows tx.Rows) error {
			return rows.Scan(&projectID, &projectOwner)
		})
		if errors.Is(err, sql.ErrNoRows) || projectOwner != ownerUserID {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("project/store: load write claim: %w", err)
		}
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		if err := s.expireClaims(ctx, txn, projectID, event.At); err != nil {
			return err
		}
		var state string
		var revision int64
		err = queryOne(ctx, txn, s.sql(`SELECT state, revision FROM project_write_claims WHERE id = ?`), []any{claimID}, func(rows tx.Rows) error {
			return rows.Scan(&state, &revision)
		})
		if err != nil {
			return fmt.Errorf("project/store: reread write claim: %w", err)
		}
		// After archive every commit is refused, including a replay of an
		// already committed claim: no caller may believe a write took effect on
		// an archived project.
		if p.Status != api.StatusActive {
			return api.ErrArchived
		}
		switch state {
		case api.ClaimStateCommitted:
			receipt = api.WriteReceipt{ClaimID: claimID, ProjectID: projectID, OwnerUserID: ownerUserID,
				Revision: revision, CommittedAt: event.At}
			return nil
		case api.ClaimStateExpired:
			return api.ErrWriteExpired
		case api.ClaimStateAborted:
			return fmt.Errorf("%w: write claim is no longer open", api.ErrConflict)
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_write_claims SET state = ?, closed_at = ? WHERE id = ? AND state = ?`),
			api.ClaimStateCommitted, stamp(event.At), claimID, api.ClaimStateOpen); err != nil {
			return fmt.Errorf("project/store: commit write claim: %w", err)
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET write_claims = (SELECT COUNT(*) FROM project_write_claims c WHERE c.project_id = project_projects.id AND c.state = ?), updated_at = ? WHERE id = ?`),
			api.ClaimStateOpen, stamp(event.At), projectID); err != nil {
			return fmt.Errorf("project/store: sync write claims: %w", err)
		}
		if err := s.insertEvent(ctx, txn, projectID, ownerUserID, revision, event); err != nil {
			return err
		}
		receipt = api.WriteReceipt{ClaimID: claimID, ProjectID: projectID, OwnerUserID: ownerUserID,
			Revision: revision, CommittedAt: event.At}
		return nil
	})
	if err != nil {
		return api.WriteReceipt{}, err
	}
	return receipt, nil
}

// AbortWrite releases an open claim without advancing the revision and without
// writing any project event. Aborting an already closed claim is a no-op.
func (s *S) AbortWrite(ctx context.Context, ownerUserID, claimID string, event api.EventRecord) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		var projectID, projectOwner string
		err := queryOne(ctx, txn, s.sql(`SELECT project_id, owner_user_id FROM project_write_claims WHERE id = ?`), []any{claimID}, func(rows tx.Rows) error {
			return rows.Scan(&projectID, &projectOwner)
		})
		if errors.Is(err, sql.ErrNoRows) || projectOwner != ownerUserID {
			return api.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("project/store: load write claim: %w", err)
		}
		if _, err := s.lockProject(ctx, txn, ownerUserID, projectID); err != nil {
			if errors.Is(err, api.ErrNotFound) {
				return nil
			}
			return err
		}
		if err := s.expireClaims(ctx, txn, projectID, event.At); err != nil {
			return err
		}
		var state string
		if err := queryOne(ctx, txn, s.sql(`SELECT state FROM project_write_claims WHERE id = ?`), []any{claimID}, func(rows tx.Rows) error {
			return rows.Scan(&state)
		}); err != nil {
			return fmt.Errorf("project/store: reread write claim: %w", err)
		}
		switch state {
		case api.ClaimStateOpen:
			if _, err := txn.Exec(ctx, s.sql(`UPDATE project_write_claims SET state = ?, closed_at = ? WHERE id = ?`),
				api.ClaimStateAborted, stamp(event.At), claimID); err != nil {
				return fmt.Errorf("project/store: abort write claim: %w", err)
			}
			if _, err := txn.Exec(ctx, s.sql(`UPDATE project_projects SET write_claims = (SELECT COUNT(*) FROM project_write_claims c WHERE c.project_id = project_projects.id AND c.state = ?) WHERE id = ?`),
				api.ClaimStateOpen, projectID); err != nil {
				return fmt.Errorf("project/store: sync write claims: %w", err)
			}
			return nil
		case api.ClaimStateCommitted:
			return fmt.Errorf("%w: a committed write cannot be aborted", api.ErrConflict)
		default:
			return nil
		}
	})
}

// BeginDelete claims the project for deletion: it blocks new writes and
// archives while the claim is held, and refuses while a live write claim is
// open. The caller must ReleaseDeleteClaim when occupancy is not provably clear.
func (s *S) BeginDelete(ctx context.Context, ownerUserID, projectID, claimID string, now time.Time) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		if p.Status != api.StatusActive && p.Status != api.StatusArchived {
			return fmt.Errorf("%w: unknown project status", api.ErrConflict)
		}
		if err := s.expireClaims(ctx, txn, projectID, now); err != nil {
			return err
		}
		open, err := s.openClaimCount(ctx, txn, projectID)
		if err != nil {
			return err
		}
		if open > 0 {
			return api.ErrWriteBusy
		}
		var existing string
		err = queryOne(ctx, txn, s.sql(`SELECT claim_id FROM project_delete_claims WHERE project_id = ?`), []any{projectID}, func(rows tx.Rows) error {
			return rows.Scan(&existing)
		})
		if err == nil {
			return fmt.Errorf("%w: a deletion claim is already active", api.ErrWriteBusy)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO project_delete_claims (project_id, owner_user_id, claim_id, created_at) VALUES (?, ?, ?, ?)`),
			projectID, ownerUserID, claimID, stamp(now)); err != nil {
			return fmt.Errorf("project/store: insert delete claim: %w", err)
		}
		return nil
	})
}

// ReleaseDeleteClaim removes a held deletion claim (idempotent).
func (s *S) ReleaseDeleteClaim(ctx context.Context, projectID, claimID string) error {
	_, err := s.db.Exec(ctx, s.sql(`DELETE FROM project_delete_claims WHERE project_id = ? AND claim_id = ?`), projectID, claimID)
	if err != nil {
		return fmt.Errorf("project/store: release delete claim: %w", err)
	}
	return nil
}

// ContentCounts reads the project's own association counts for the delete
// decision. It is owner-scoped like every other read.
func (s *S) ContentCounts(ctx context.Context, ownerUserID, projectID string) (api.ContentCounts, error) {
	if _, err := s.Project(ctx, ownerUserID, projectID); err != nil {
		return api.ContentCounts{}, err
	}
	var counts api.ContentCounts
	err := queryOne(ctx, s.db, s.sql(`SELECT
 (SELECT COUNT(*) FROM project_folders WHERE project_id = ?),
 (SELECT COUNT(*) FROM project_asset_links WHERE project_id = ?),
 (SELECT COUNT(*) FROM project_reference_releases WHERE project_id = ? AND state = 'pending'),
 (SELECT COUNT(*) FROM project_events WHERE project_id = ?)`),
		[]any{projectID, projectID, projectID, projectID}, func(rows tx.Rows) error {
			return rows.Scan(&counts.Folders, &counts.AssetLinks, &counts.PendingReleases, &counts.HistoryEntries)
		})
	if err != nil {
		return api.ContentCounts{}, fmt.Errorf("project/store: content counts: %w", err)
	}
	return counts, nil
}

// FinalizeDelete physically removes the project and its own rows under the
// matching deletion claim. Asset links and pending reference releases keep the
// project alive: reference release belongs to the assets ledger, not to a
// cascade delete.
func (s *S) FinalizeDelete(ctx context.Context, ownerUserID, projectID, claimID string, now time.Time) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		p, err := s.lockProject(ctx, txn, ownerUserID, projectID)
		if err != nil {
			return err
		}
		var held string
		err = queryOne(ctx, txn, s.sql(`SELECT claim_id FROM project_delete_claims WHERE project_id = ?`), []any{projectID}, func(rows tx.Rows) error {
			return rows.Scan(&held)
		})
		if errors.Is(err, sql.ErrNoRows) || (err == nil && held != claimID) {
			return fmt.Errorf("%w: deletion claim does not match", api.ErrConflict)
		}
		if err != nil {
			return fmt.Errorf("project/store: load delete claim: %w", err)
		}
		if err := s.expireClaims(ctx, txn, projectID, now); err != nil {
			return err
		}
		open, err := s.openClaimCount(ctx, txn, projectID)
		if err != nil {
			return err
		}
		if open > 0 {
			return api.ErrWriteBusy
		}
		var links, pending, folders, events int
		err = queryOne(ctx, txn, s.sql(`SELECT
 (SELECT COUNT(*) FROM project_asset_links WHERE project_id = ?),
 (SELECT COUNT(*) FROM project_reference_releases WHERE project_id = ? AND state = 'pending'),
 (SELECT COUNT(*) FROM project_folders WHERE project_id = ?),
 (SELECT COUNT(*) FROM project_events WHERE project_id = ?)`),
			[]any{projectID, projectID, projectID, projectID}, func(rows tx.Rows) error {
				return rows.Scan(&links, &pending, &folders, &events)
			})
		if err != nil {
			return fmt.Errorf("project/store: delete content counts: %w", err)
		}
		_ = folders
		_ = events
		if links > 0 {
			return fmt.Errorf("%w: project has asset associations; unlink them first", api.ErrInUse)
		}
		if pending > 0 {
			return fmt.Errorf("%w: project has pending asset reference releases", api.ErrInUse)
		}
		for _, statement := range []string{
			`DELETE FROM project_folders WHERE project_id = ?`,
			`DELETE FROM project_asset_links WHERE project_id = ?`,
			`DELETE FROM project_write_claims WHERE project_id = ?`,
			`DELETE FROM project_reference_releases WHERE project_id = ?`,
			`DELETE FROM project_events WHERE project_id = ?`,
			`DELETE FROM project_delete_claims WHERE project_id = ?`,
			`DELETE FROM project_projects WHERE id = ? AND owner_user_id = ?`,
		} {
			args := []any{projectID}
			if strings.Contains(statement, "project_projects") {
				args = []any{projectID, ownerUserID}
			}
			affected, err := txn.Exec(ctx, s.sql(statement), args...)
			if err != nil {
				return fmt.Errorf("project/store: finalize delete: %w", err)
			}
			if statement == `DELETE FROM project_projects WHERE id = ? AND owner_user_id = ?` && affected == 0 {
				return api.ErrNotFound
			}
		}
		_ = p
		return nil
	})
}

// ---------------------------------------------------------------- transactions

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
	_       = api.ErrNotFound
)
