// Package store is the SQL persistence adapter of modules/drama. It owns the
// drama_* tables only and follows the repository store template: the local
// sqlDB/sqlTx adapter, tx.DB.Atomic for multi-statement writes, and portable
// `?` placeholders rebound through foundation/sqltext.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
	"bashart/backend/modules/drama/api"
)

// Dialect aliases the pure foundation vocabulary.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
	Now     func() time.Time
	NewID   func() (string, error)
}

// S is the drama SQL store.
type S struct {
	db      tx.DB
	dialect Dialect
	now     func() time.Time
	newID   func() (string, error)
}

// New validates store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("drama/store: DB is required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("drama/store: Now and NewID are required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, errors.New("drama/store: dialect must be postgres or sqlite")
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now, newID: deps.NewID}, nil
}

func (s *S) sql(statement string) string { return sqltext.Rebind(statement, string(s.dialect)) }

type queryer interface {
	Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)
}

func oneRow(ctx context.Context, q queryer, statement string, scan func(tx.Rows) error, args ...any) error {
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

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseStamp(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

func notFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %v", api.ErrNotFound, err)
	}
	return err
}

func (s *S) Work(ctx context.Context, workID string) (api.Work, error) {
	var w api.Work
	err := oneRow(ctx, s.db, s.sql(`SELECT id, owner_user_id, project_id, title, aspect_ratio, language, mode,
 concurrency, prompt_max_chars, status, phase, revision, created_at, updated_at
FROM drama_works WHERE id = ?`), func(rows tx.Rows) error {
		var concurrency, revision int
		var created, updated string
		if err := rows.Scan(&w.ID, &w.OwnerUserID, &w.ProjectID, &w.Settings.Title, &w.Settings.AspectRatio,
			&w.Settings.Language, &w.Settings.Mode, &concurrency, &w.Settings.PromptMaxChars, &w.Status, &w.Phase,
			&revision, &created, &updated); err != nil {
			return err
		}
		w.Settings.Concurrency = concurrency
		w.Revision = revision
		var perr error
		if w.CreatedAt, perr = parseStamp(created); perr != nil {
			return perr
		}
		w.UpdatedAt, perr = parseStamp(updated)
		return perr
	}, workID)
	if err != nil {
		return api.Work{}, notFound(err)
	}
	return w, nil
}

func (s *S) CreateWork(ctx context.Context, w api.Work) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_works
 (id, owner_user_id, project_id, title, aspect_ratio, language, mode, concurrency, prompt_max_chars,
  status, phase, revision, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), w.ID, w.OwnerUserID, w.ProjectID, w.Settings.Title,
		w.Settings.AspectRatio, w.Settings.Language, w.Settings.Mode, w.Settings.Concurrency,
		w.Settings.PromptMaxChars, w.Status, w.Phase, w.Revision, stamp(w.CreatedAt), stamp(w.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%w: create work: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) ListWorks(ctx context.Context, ownerUserID string) ([]api.Work, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id FROM drama_works WHERE owner_user_id = ? ORDER BY created_at ASC, id ASC`), ownerUserID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := make([]api.Work, 0, len(ids))
	for _, id := range ids {
		w, err := s.Work(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, nil
}

func (s *S) SaveWork(ctx context.Context, w api.Work, expectedRevision int) error {
	res, err := s.db.Exec(ctx, s.sql(`UPDATE drama_works SET
 project_id=?, title=?, aspect_ratio=?, language=?, mode=?, concurrency=?, prompt_max_chars=?,
 status=?, phase=?, revision=?, updated_at=? WHERE id = ? AND revision = ?`),
		w.ProjectID, w.Settings.Title, w.Settings.AspectRatio, w.Settings.Language, w.Settings.Mode,
		w.Settings.Concurrency, w.Settings.PromptMaxChars, w.Status, w.Phase, w.Revision,
		stamp(w.UpdatedAt), w.ID, expectedRevision)
	if err != nil {
		return err
	}
	if res == 0 {
		return fmt.Errorf("%w: work revision changed", api.ErrConflict)
	}
	return nil
}

func (s *S) ReplaceChapters(ctx context.Context, workID string, chapters []api.Chapter) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM drama_episode_chapters WHERE work_id = ?`), workID); err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM drama_chapters WHERE work_id = ?`), workID); err != nil {
			return err
		}
		for _, ch := range chapters {
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_chapters (id, work_id, idx, title, content, char_count, created_at)
 VALUES (?, ?, ?, ?, ?, ?, ?)`), ch.ID, workID, ch.Index, ch.Title, ch.Content, ch.CharCount, stamp(ch.CreatedAt)); err != nil {
				return err
			}
		}
		return nil
	})
}

func scanChapter(rows tx.Rows) (api.Chapter, error) {
	var ch api.Chapter
	var created string
	if err := rows.Scan(&ch.ID, &ch.WorkID, &ch.Index, &ch.Title, &ch.Content, &ch.CharCount, &created); err != nil {
		return ch, err
	}
	t, err := parseStamp(created)
	ch.CreatedAt = t
	return ch, err
}

func (s *S) Chapters(ctx context.Context, workID string) ([]api.Chapter, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, idx, title, content, char_count, created_at
FROM drama_chapters WHERE work_id = ? ORDER BY idx ASC`), workID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Chapter{}
	for rows.Next() {
		ch, err := scanChapter(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func scanEpisode(rows tx.Rows) (api.Episode, error) {
	var e api.Episode
	var indexesJSON, created, updated, confirmedAt string
	if err := rows.Scan(&e.ID, &e.WorkID, &e.Index, &e.Title, &indexesJSON, &e.CharCount, &e.Stage, &e.Status,
		&e.ConfirmedFingerprint, &confirmedAt, &e.PromptFingerprint, &e.Revision, &created, &updated); err != nil {
		return e, err
	}
	if indexesJSON != "" {
		if err := json.Unmarshal([]byte(indexesJSON), &e.ChapterIndexes); err != nil {
			return e, err
		}
	}
	var perr error
	if e.CreatedAt, perr = parseStamp(created); perr != nil {
		return e, perr
	}
	if e.UpdatedAt, perr = parseStamp(updated); perr != nil {
		return e, perr
	}
	e.ConfirmedAt, perr = parseStamp(confirmedAt)
	return e, perr
}

const episodeColumns = `id, work_id, idx, title, chapter_indexes_json, char_count, stage, status,
 confirmed_fingerprint, confirmed_at, prompt_fingerprint, revision, created_at, updated_at`

func (s *S) Episodes(ctx context.Context, workID string) ([]api.Episode, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+episodeColumns+` FROM drama_episodes WHERE work_id = ? ORDER BY idx ASC`), workID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Episode{}
	for rows.Next() {
		e, err := scanEpisode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *S) Episode(ctx context.Context, episodeID string) (api.Episode, error) {
	var e api.Episode
	err := oneRow(ctx, s.db, s.sql(`SELECT `+episodeColumns+` FROM drama_episodes WHERE id = ?`), func(rows tx.Rows) error {
		var err error
		e, err = scanEpisode(rows)
		return err
	}, episodeID)
	if err != nil {
		return api.Episode{}, notFound(err)
	}
	return e, nil
}

func (s *S) CreateEpisodes(ctx context.Context, workID string, episodes []api.Episode) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		for _, e := range episodes {
			indexesJSON, err := json.Marshal(e.ChapterIndexes)
			if err != nil {
				return err
			}
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_episodes
 (id, work_id, idx, title, chapter_indexes_json, char_count, stage, status, confirmed_fingerprint,
  confirmed_at, prompt_fingerprint, revision, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), e.ID, workID, e.Index, e.Title, string(indexesJSON), e.CharCount,
				e.Stage, e.Status, e.ConfirmedFingerprint, stamp(e.ConfirmedAt), e.PromptFingerprint, e.Revision,
				stamp(e.CreatedAt), stamp(e.UpdatedAt)); err != nil {
				return err
			}
			for _, idx := range e.ChapterIndexes {
				res, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_episode_chapters (episode_id, work_id, chapter_id, chapter_idx)
 SELECT ?, ?, id, idx FROM drama_chapters WHERE work_id = ? AND idx = ?`), e.ID, workID, workID, idx)
				if err != nil {
					return err
				}
				if res != 1 {
					return fmt.Errorf("%w: chapter %d is not part of work %s", api.ErrInvalid, idx, workID)
				}
			}
		}
		return nil
	})
}

func (s *S) SaveEpisode(ctx context.Context, e api.Episode, expectedRevision int) error {
	res, err := s.db.Exec(ctx, s.sql(`UPDATE drama_episodes SET
 title=?, chapter_indexes_json=?, char_count=?, stage=?, status=?, confirmed_fingerprint=?, confirmed_at=?,
 prompt_fingerprint=?, revision=?, updated_at=? WHERE id = ? AND revision = ?`),
		e.Title, mustJSON(e.ChapterIndexes), e.CharCount, e.Stage, e.Status, e.ConfirmedFingerprint, stamp(e.ConfirmedAt),
		e.PromptFingerprint, e.Revision, stamp(e.UpdatedAt), e.ID, expectedRevision)
	if err != nil {
		return err
	}
	if res == 0 {
		return fmt.Errorf("%w: episode revision changed", api.ErrConflict)
	}
	return nil
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// ---- sql adapter (local template) ----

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

var _ api.Store = (*S)(nil)
