package store

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/foundation/tx"
	"bashart/backend/modules/drama/api"
)

// ---- characters ----

func (s *S) InsertCharacter(ctx context.Context, c api.Character) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_characters (id, work_id, name, created_at, updated_at)
VALUES (?, ?, ?, ?, ?)`), c.ID, c.WorkID, c.Name, stamp(c.CreatedAt), stamp(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%w: insert character: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) CharacterByName(ctx context.Context, workID, name string) (api.Character, bool, error) {
	var c api.Character
	var created, updated string
	err := oneRow(ctx, s.db, s.sql(`SELECT id, work_id, name, created_at, updated_at
FROM drama_characters WHERE work_id = ? AND name = ?`), func(rows tx.Rows) error {
		return rows.Scan(&c.ID, &c.WorkID, &c.Name, &created, &updated)
	}, workID, name)
	if err != nil {
		if notFound(err) != err {
			return api.Character{}, false, nil
		}
		return api.Character{}, false, err
	}
	var perr error
	if c.CreatedAt, perr = parseStamp(created); perr != nil {
		return c, false, perr
	}
	c.UpdatedAt, perr = parseStamp(updated)
	return c, true, perr
}

func (s *S) Characters(ctx context.Context, workID string) ([]api.Character, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, name, created_at, updated_at
FROM drama_characters WHERE work_id = ? ORDER BY created_at ASC, id ASC`), workID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Character{}
	for rows.Next() {
		var c api.Character
		var created, updated string
		if err := rows.Scan(&c.ID, &c.WorkID, &c.Name, &created, &updated); err != nil {
			return nil, err
		}
		var perr error
		if c.CreatedAt, perr = parseStamp(created); perr != nil {
			return nil, perr
		}
		if c.UpdatedAt, perr = parseStamp(updated); perr != nil {
			return nil, perr
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ---- append-only version ledger ----

const versionColumns = `id, work_id, episode_id, subject_kind, subject_id, version, payload_json, content_hash, created_at`

func scanVersion(rows tx.Rows) (api.Version, error) {
	var v api.Version
	var created string
	if err := rows.Scan(&v.ID, &v.WorkID, &v.EpisodeID, &v.SubjectKind, &v.SubjectID, &v.Version,
		&v.PayloadJSON, &v.ContentHash, &created); err != nil {
		return v, err
	}
	t, err := parseStamp(created)
	v.CreatedAt = t
	return v, err
}

func appendVersionTx(ctx context.Context, s *S, txn tx.Tx, v api.Version) (api.Version, error) {
	var max int
	if err := oneRow(ctx, txn, s.sql(`SELECT COALESCE(MAX(version), 0) FROM drama_versions WHERE subject_kind = ? AND subject_id = ?`),
		func(rows tx.Rows) error { return rows.Scan(&max) }, v.SubjectKind, v.SubjectID); err != nil {
		return api.Version{}, err
	}
	v.Version = max + 1
	if v.ID == "" {
		id, err := s.newID()
		if err != nil {
			return api.Version{}, err
		}
		v.ID = id
	}
	if v.CreatedAt.IsZero() {
		v.CreatedAt = s.now()
	}
	_, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_versions
 (id, work_id, episode_id, subject_kind, subject_id, version, payload_json, content_hash, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`), v.ID, v.WorkID, v.EpisodeID, v.SubjectKind, v.SubjectID, v.Version,
		v.PayloadJSON, v.ContentHash, stamp(v.CreatedAt))
	if err != nil {
		return api.Version{}, fmt.Errorf("%w: append version: %v", api.ErrConflict, err)
	}
	return v, nil
}

func (s *S) AppendVersion(ctx context.Context, v api.Version) (api.Version, error) {
	var out api.Version
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		var err error
		out, err = appendVersionTx(ctx, s, txn, v)
		return err
	})
	return out, err
}

func (s *S) LatestVersion(ctx context.Context, kind, subjectID string) (api.Version, error) {
	var v api.Version
	err := oneRow(ctx, s.db, s.sql(`SELECT `+versionColumns+` FROM drama_versions
WHERE subject_kind = ? AND subject_id = ? ORDER BY version DESC LIMIT 1`), func(rows tx.Rows) error {
		var err error
		v, err = scanVersion(rows)
		return err
	}, kind, subjectID)
	if err != nil {
		return api.Version{}, notFound(err)
	}
	return v, nil
}

func (s *S) Versions(ctx context.Context, kind, subjectID string) ([]api.Version, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+versionColumns+` FROM drama_versions
WHERE subject_kind = ? AND subject_id = ? ORDER BY version ASC`), kind, subjectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Version{}
	for rows.Next() {
		v, err := scanVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// ---- paragraphs ----

func (s *S) ReplaceParagraphs(ctx context.Context, workID, episodeID string, paragraphs []api.Paragraph) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM drama_paragraphs WHERE episode_id = ?`), episodeID); err != nil {
			return err
		}
		for _, p := range paragraphs {
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_paragraphs (id, work_id, episode_id, idx, title, created_at)
VALUES (?, ?, ?, ?, ?, ?)`), p.ID, workID, episodeID, p.Index, p.Title, stamp(p.CreatedAt)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *S) Paragraphs(ctx context.Context, episodeID string) ([]api.Paragraph, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, episode_id, idx, title, created_at
FROM drama_paragraphs WHERE episode_id = ? ORDER BY idx ASC`), episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Paragraph{}
	for rows.Next() {
		var p api.Paragraph
		var created string
		if err := rows.Scan(&p.ID, &p.WorkID, &p.EpisodeID, &p.Index, &p.Title, &created); err != nil {
			return nil, err
		}
		t, err := parseStamp(created)
		if err != nil {
			return nil, err
		}
		p.CreatedAt = t
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- storyboard (version + current shot projection) ----

func (s *S) SaveStoryboard(ctx context.Context, version api.Version, shots []api.Shot) (api.Version, error) {
	var out api.Version
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		var err error
		out, err = appendVersionTx(ctx, s, txn, version)
		if err != nil {
			return err
		}
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM drama_shots WHERE episode_id = ?`), version.EpisodeID); err != nil {
			return err
		}
		for _, sh := range shots {
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_shots
 (id, work_id, episode_id, paragraph_id, idx, duration_seconds, status, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`), sh.ID, sh.WorkID, sh.EpisodeID, sh.ParagraphID, sh.Index,
				sh.DurationSeconds, sh.Status, stamp(sh.CreatedAt), stamp(sh.UpdatedAt)); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

func (s *S) Shots(ctx context.Context, episodeID string) ([]api.Shot, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, episode_id, paragraph_id, idx, duration_seconds, status, created_at, updated_at
FROM drama_shots WHERE episode_id = ? ORDER BY idx ASC`), episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Shot{}
	for rows.Next() {
		var sh api.Shot
		var created, updated string
		if err := rows.Scan(&sh.ID, &sh.WorkID, &sh.EpisodeID, &sh.ParagraphID, &sh.Index, &sh.DurationSeconds,
			&sh.Status, &created, &updated); err != nil {
			return nil, err
		}
		var perr error
		if sh.CreatedAt, perr = parseStamp(created); perr != nil {
			return nil, perr
		}
		if sh.UpdatedAt, perr = parseStamp(updated); perr != nil {
			return nil, perr
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *S) Shot(ctx context.Context, shotID string) (api.Shot, error) {
	var sh api.Shot
	err := oneRow(ctx, s.db, s.sql(`SELECT id, work_id, episode_id, paragraph_id, idx, duration_seconds, status, created_at, updated_at
FROM drama_shots WHERE id = ?`), func(rows tx.Rows) error {
		var created, updated string
		if err := rows.Scan(&sh.ID, &sh.WorkID, &sh.EpisodeID, &sh.ParagraphID, &sh.Index, &sh.DurationSeconds,
			&sh.Status, &created, &updated); err != nil {
			return err
		}
		var perr error
		if sh.CreatedAt, perr = parseStamp(created); perr != nil {
			return perr
		}
		sh.UpdatedAt, perr = parseStamp(updated)
		return perr
	}, shotID)
	if err != nil {
		return api.Shot{}, notFound(err)
	}
	return sh, nil
}

// ---- reference bindings ----

func (s *S) ReplaceReferenceBindings(ctx context.Context, workID, episodeID, shotID string, bindings []api.ReferenceBinding) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, s.sql(`DELETE FROM drama_reference_bindings WHERE shot_id = ?`), shotID); err != nil {
			return err
		}
		for _, b := range bindings {
			if _, err := txn.Exec(ctx, s.sql(`INSERT INTO drama_reference_bindings
 (id, work_id, episode_id, shot_id, kind, role, ordinal, asset_id, asset_version, asset_version_id, resource_id, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), b.ID, workID, episodeID, shotID, b.Kind, b.Role, b.Ordinal,
				b.AssetID, b.AssetVersion, b.AssetVersionID, b.ResourceID, stamp(b.CreatedAt)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *S) ReferenceBindings(ctx context.Context, shotID string) ([]api.ReferenceBinding, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, episode_id, shot_id, kind, role, ordinal, asset_id,
 asset_version, asset_version_id, resource_id, created_at FROM drama_reference_bindings
WHERE shot_id = ? ORDER BY ordinal ASC, id ASC`), shotID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ReferenceBinding{}
	for rows.Next() {
		var b api.ReferenceBinding
		var created string
		if err := rows.Scan(&b.ID, &b.WorkID, &b.EpisodeID, &b.ShotID, &b.Kind, &b.Role, &b.Ordinal,
			&b.AssetID, &b.AssetVersion, &b.AssetVersionID, &b.ResourceID, &created); err != nil {
			return nil, err
		}
		t, err := parseStamp(created)
		if err != nil {
			return nil, err
		}
		b.CreatedAt = t
		out = append(out, b)
	}
	return out, rows.Err()
}

// ---- cuts ----

const cutColumns = `id, work_id, episode_id, shot_id, kind, asset_id, asset_version, resource_id, duration_millis,
 state, prompt_version_id, source_hash, created_at, updated_at`

func scanCut(rows tx.Rows) (api.Cut, error) {
	var c api.Cut
	var created, updated string
	if err := rows.Scan(&c.ID, &c.WorkID, &c.EpisodeID, &c.ShotID, &c.Kind, &c.AssetID, &c.AssetVersion,
		&c.ResourceID, &c.DurationMillis, &c.State, &c.PromptVersionID, &c.SourceHash, &created, &updated); err != nil {
		return c, err
	}
	var perr error
	if c.CreatedAt, perr = parseStamp(created); perr != nil {
		return c, perr
	}
	c.UpdatedAt, perr = parseStamp(updated)
	return c, perr
}

func (s *S) UpsertCut(ctx context.Context, cut api.Cut) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_cuts
 (id, work_id, episode_id, shot_id, kind, asset_id, asset_version, resource_id, duration_millis, state,
  prompt_version_id, source_hash, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET asset_id=excluded.asset_id, asset_version=excluded.asset_version,
 resource_id=excluded.resource_id, duration_millis=excluded.duration_millis, state=excluded.state,
 prompt_version_id=excluded.prompt_version_id, source_hash=excluded.source_hash, updated_at=excluded.updated_at`),
		cut.ID, cut.WorkID, cut.EpisodeID, cut.ShotID, cut.Kind, cut.AssetID, cut.AssetVersion,
		cut.ResourceID, cut.DurationMillis, cut.State, cut.PromptVersionID, cut.SourceHash,
		stamp(cut.CreatedAt), stamp(cut.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%w: upsert cut: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) Cuts(ctx context.Context, episodeID string) ([]api.Cut, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+cutColumns+` FROM drama_cuts WHERE episode_id = ? ORDER BY created_at ASC, id ASC`), episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Cut{}
	for rows.Next() {
		c, err := scanCut(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *S) MarkCutsStale(ctx context.Context, episodeID, shotID string, now time.Time) error {
	if shotID == "" {
		_, err := s.db.Exec(ctx, s.sql(`UPDATE drama_cuts SET state = ?, updated_at = ? WHERE episode_id = ? AND state = ?`),
			api.CutStale, stamp(now), episodeID, api.CutCurrent)
		return err
	}
	_, err := s.db.Exec(ctx, s.sql(`UPDATE drama_cuts SET state = ?, updated_at = ?
WHERE episode_id = ? AND state = ? AND (shot_id = ? OR kind = ?)`), api.CutStale, stamp(now),
		episodeID, api.CutCurrent, shotID, api.CutFinal)
	return err
}

// ---- confirmations ----

func (s *S) AddConfirmation(ctx context.Context, c api.Confirmation) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_confirmations
 (id, work_id, episode_id, mode, scope, fingerprint, confirmed_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`), c.ID, c.WorkID, c.EpisodeID, c.Mode, c.Scope, c.Fingerprint,
		c.ConfirmedBy, stamp(c.CreatedAt))
	if err != nil {
		return fmt.Errorf("%w: add confirmation: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) Confirmations(ctx context.Context, episodeID string) ([]api.Confirmation, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, episode_id, mode, scope, fingerprint, confirmed_by, created_at
FROM drama_confirmations WHERE episode_id = ? ORDER BY created_at DESC, id DESC`), episodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Confirmation{}
	for rows.Next() {
		var c api.Confirmation
		var created string
		if err := rows.Scan(&c.ID, &c.WorkID, &c.EpisodeID, &c.Mode, &c.Scope, &c.Fingerprint, &c.ConfirmedBy, &created); err != nil {
			return nil, err
		}
		t, err := parseStamp(created)
		if err != nil {
			return nil, err
		}
		c.CreatedAt = t
		out = append(out, c)
	}
	return out, rows.Err()
}
