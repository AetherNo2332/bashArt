package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"bashart/backend/foundation/tx"
	"bashart/backend/modules/drama/api"
)

const jobColumns = `id, work_id, episode_id, shot_id, kind, priority, state, depends_on_json, pinned_refs_json,
 task_id, idempotency_key, input_hash, input_json, attempt, condense_attempts, fail_reason,
 created_at, updated_at, dispatched_at, finished_at`

func scanJob(rows tx.Rows) (api.Job, error) {
	var j api.Job
	var dependsJSON, pinnedJSON, created, updated, dispatched, finished string
	if err := rows.Scan(&j.ID, &j.WorkID, &j.EpisodeID, &j.ShotID, &j.Kind, &j.Priority, &j.State,
		&dependsJSON, &pinnedJSON, &j.TaskID, &j.IdempotencyKey, &j.InputHash, &j.InputJSON, &j.Attempt,
		&j.CondenseAttempts, &j.FailReason, &created, &updated, &dispatched, &finished); err != nil {
		return j, err
	}
	if dependsJSON != "" && dependsJSON != "null" {
		if err := json.Unmarshal([]byte(dependsJSON), &j.DependsOn); err != nil {
			return j, err
		}
	}
	if pinnedJSON != "" && pinnedJSON != "null" {
		if err := json.Unmarshal([]byte(pinnedJSON), &j.PinnedRefs); err != nil {
			return j, err
		}
	}
	var perr error
	if j.CreatedAt, perr = parseStamp(created); perr != nil {
		return j, perr
	}
	if j.UpdatedAt, perr = parseStamp(updated); perr != nil {
		return j, perr
	}
	if j.DispatchedAt, perr = parseStamp(dispatched); perr != nil {
		return j, perr
	}
	j.FinishedAt, perr = parseStamp(finished)
	return j, perr
}

func (s *S) InsertJob(ctx context.Context, j api.Job) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_jobs
 (`+jobColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), j.ID, j.WorkID, j.EpisodeID, j.ShotID,
		j.Kind, j.Priority, j.State, mustJSON(j.DependsOn), mustJSON(j.PinnedRefs), j.TaskID, j.IdempotencyKey,
		j.InputHash, j.InputJSON, j.Attempt, j.CondenseAttempts, j.FailReason, stamp(j.CreatedAt),
		stamp(j.UpdatedAt), stamp(j.DispatchedAt), stamp(j.FinishedAt))
	if err != nil {
		return fmt.Errorf("%w: insert job: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) Job(ctx context.Context, jobID string) (api.Job, error) {
	var j api.Job
	err := oneRow(ctx, s.db, s.sql(`SELECT `+jobColumns+` FROM drama_jobs WHERE id = ?`), func(rows tx.Rows) error {
		var err error
		j, err = scanJob(rows)
		return err
	}, jobID)
	if err != nil {
		return api.Job{}, notFound(err)
	}
	return j, nil
}

func (s *S) queryJobs(ctx context.Context, statement string, args ...any) ([]api.Job, error) {
	rows, err := s.db.Query(ctx, s.sql(statement), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *S) JobsByWork(ctx context.Context, workID string) ([]api.Job, error) {
	return s.queryJobs(ctx, `SELECT `+jobColumns+` FROM drama_jobs WHERE work_id = ? ORDER BY created_at ASC, id ASC`, workID)
}

func (s *S) JobsByEpisode(ctx context.Context, episodeID string) ([]api.Job, error) {
	return s.queryJobs(ctx, `SELECT `+jobColumns+` FROM drama_jobs WHERE episode_id = ? ORDER BY created_at ASC, id ASC`, episodeID)
}

func (s *S) JobsByShot(ctx context.Context, shotID string) ([]api.Job, error) {
	return s.queryJobs(ctx, `SELECT `+jobColumns+` FROM drama_jobs WHERE shot_id = ? ORDER BY created_at ASC, id ASC`, shotID)
}

func (s *S) JobByIdempotencyKey(ctx context.Context, key string) (api.Job, error) {
	if key == "" {
		return api.Job{}, fmt.Errorf("%w: empty idempotency key", api.ErrNotFound)
	}
	var j api.Job
	err := oneRow(ctx, s.db, s.sql(`SELECT `+jobColumns+` FROM drama_jobs WHERE idempotency_key = ?`), func(rows tx.Rows) error {
		var err error
		j, err = scanJob(rows)
		return err
	}, key)
	if err != nil {
		return api.Job{}, notFound(err)
	}
	return j, nil
}

// ClaimJob atomically moves one queued job to dispatching. The conditional
// UPDATE is the single dispatch authority: a concurrent caller gets 0 rows and
// must not submit the job again.
func (s *S) ClaimJob(ctx context.Context, jobID string, now time.Time) (bool, error) {
	res, err := s.db.Exec(ctx, s.sql(`UPDATE drama_jobs SET state = ?, updated_at = ?, dispatched_at = ?
WHERE id = ? AND state = ?`), api.JobDispatching, stamp(now), stamp(now), jobID, api.JobQueued)
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

func (s *S) SaveJob(ctx context.Context, j api.Job) error {
	res, err := s.db.Exec(ctx, s.sql(`UPDATE drama_jobs SET
 priority=?, state=?, depends_on_json=?, pinned_refs_json=?, task_id=?, idempotency_key=?, input_hash=?,
 input_json=?, attempt=?, condense_attempts=?, fail_reason=?, updated_at=?, dispatched_at=?, finished_at=?
WHERE id = ?`), j.Priority, j.State, mustJSON(j.DependsOn), mustJSON(j.PinnedRefs), j.TaskID,
		j.IdempotencyKey, j.InputHash, j.InputJSON, j.Attempt, j.CondenseAttempts, j.FailReason,
		stamp(j.UpdatedAt), stamp(j.DispatchedAt), stamp(j.FinishedAt), j.ID)
	if err != nil {
		return err
	}
	if res == 0 {
		return fmt.Errorf("%w: job not found", api.ErrNotFound)
	}
	return nil
}

// ---- billing items ----

const billingItemColumns = `id, work_id, episode_id, shot_id, job_id, kind, task_id, order_id, state,
 amount_microcredits, input_hash, attempt, created_at, updated_at`

func scanBillingItem(rows tx.Rows) (api.BillingItem, error) {
	var b api.BillingItem
	var created, updated string
	if err := rows.Scan(&b.ID, &b.WorkID, &b.EpisodeID, &b.ShotID, &b.JobID, &b.Kind, &b.TaskID, &b.OrderID,
		&b.State, &b.AmountMicrocredits, &b.InputHash, &b.Attempt, &created, &updated); err != nil {
		return b, err
	}
	var perr error
	if b.CreatedAt, perr = parseStamp(created); perr != nil {
		return b, perr
	}
	b.UpdatedAt, perr = parseStamp(updated)
	return b, perr
}

func (s *S) InsertBillingItem(ctx context.Context, item api.BillingItem) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_billing_items
 (`+billingItemColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), item.ID, item.WorkID, item.EpisodeID, item.ShotID,
		item.JobID, item.Kind, item.TaskID, item.OrderID, item.State, item.AmountMicrocredits, item.InputHash,
		item.Attempt, stamp(item.CreatedAt), stamp(item.UpdatedAt))
	if err != nil {
		return fmt.Errorf("%w: insert billing item: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) BillingItemByJob(ctx context.Context, jobID string) (api.BillingItem, error) {
	var item api.BillingItem
	err := oneRow(ctx, s.db, s.sql(`SELECT `+billingItemColumns+` FROM drama_billing_items WHERE job_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`),
		func(rows tx.Rows) error {
			var err error
			item, err = scanBillingItem(rows)
			return err
		}, jobID)
	if err != nil {
		return api.BillingItem{}, notFound(err)
	}
	return item, nil
}

func (s *S) SaveBillingItem(ctx context.Context, item api.BillingItem) error {
	res, err := s.db.Exec(ctx, s.sql(`UPDATE drama_billing_items SET
 task_id=?, order_id=?, state=?, amount_microcredits=?, input_hash=?, updated_at=? WHERE id = ?`),
		item.TaskID, item.OrderID, item.State, item.AmountMicrocredits, item.InputHash, stamp(item.UpdatedAt), item.ID)
	if err != nil {
		return err
	}
	if res == 0 {
		return fmt.Errorf("%w: billing item not found", api.ErrNotFound)
	}
	return nil
}

// ---- receipts ----

const receiptColumns = `id, work_id, job_id, billing_item_id, order_id, input_hash, observed_status,
 amount_microcredits, applied, created_at`

func scanReceipt(rows tx.Rows) (api.Receipt, error) {
	var r api.Receipt
	var applied int
	var created string
	if err := rows.Scan(&r.ID, &r.WorkID, &r.JobID, &r.BillingItemID, &r.OrderID, &r.InputHash,
		&r.ObservedStatus, &r.AmountMicrocredits, &applied, &created); err != nil {
		return r, err
	}
	r.Applied = applied != 0
	t, err := parseStamp(created)
	r.CreatedAt = t
	return r, err
}

// InsertReceipt inserts one receipt unless (job_id, input_hash, order_id) was
// already recorded. It returns inserted=false for a duplicate.
func (s *S) InsertReceipt(ctx context.Context, r api.Receipt) (bool, error) {
	applied := 0
	if r.Applied {
		applied = 1
	}
	res, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_cost_receipts
 (id, work_id, job_id, billing_item_id, order_id, input_hash, observed_status, amount_microcredits, applied, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(job_id, input_hash, order_id) DO NOTHING`), r.ID, r.WorkID, r.JobID, r.BillingItemID, r.OrderID,
		r.InputHash, r.ObservedStatus, r.AmountMicrocredits, applied, stamp(r.CreatedAt))
	if err != nil {
		return false, err
	}
	return res == 1, nil
}

func (s *S) Receipts(ctx context.Context, jobID string) ([]api.Receipt, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+receiptColumns+` FROM drama_cost_receipts
WHERE job_id = ? ORDER BY created_at ASC, id ASC`), jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Receipt{}
	for rows.Next() {
		r, err := scanReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---- packages ----

const packageColumns = `id, work_id, owner_user_id, direction, state, manifest_json, zip_bytes, cover_bytes,
 error_text, created_at, updated_at, finished_at`

func scanPackage(rows tx.Rows) (api.Package, error) {
	var p api.Package
	var created, updated, finished string
	if err := rows.Scan(&p.ID, &p.WorkID, &p.OwnerUserID, &p.Direction, &p.State, &p.ManifestJSON,
		&p.ZipBytes, &p.CoverBytes, &p.ErrorText, &created, &updated, &finished); err != nil {
		return p, err
	}
	var perr error
	if p.CreatedAt, perr = parseStamp(created); perr != nil {
		return p, perr
	}
	if p.UpdatedAt, perr = parseStamp(updated); perr != nil {
		return p, perr
	}
	p.FinishedAt, perr = parseStamp(finished)
	return p, perr
}

func (s *S) InsertPackage(ctx context.Context, p api.Package) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_packages
 (`+packageColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), p.ID, p.WorkID, p.OwnerUserID, p.Direction, p.State,
		p.ManifestJSON, p.ZipBytes, p.CoverBytes, p.ErrorText, stamp(p.CreatedAt), stamp(p.UpdatedAt),
		stamp(p.FinishedAt))
	if err != nil {
		return fmt.Errorf("%w: insert package: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) Package(ctx context.Context, packageID string) (api.Package, error) {
	var p api.Package
	err := oneRow(ctx, s.db, s.sql(`SELECT `+packageColumns+` FROM drama_packages WHERE id = ?`), func(rows tx.Rows) error {
		var err error
		p, err = scanPackage(rows)
		return err
	}, packageID)
	if err != nil {
		return api.Package{}, notFound(err)
	}
	return p, nil
}

func (s *S) SavePackage(ctx context.Context, p api.Package) error {
	res, err := s.db.Exec(ctx, s.sql(`UPDATE drama_packages SET state=?, manifest_json=?, zip_bytes=?,
 cover_bytes=?, error_text=?, updated_at=?, finished_at=? WHERE id = ?`), p.State, p.ManifestJSON,
		p.ZipBytes, p.CoverBytes, p.ErrorText, stamp(p.UpdatedAt), stamp(p.FinishedAt), p.ID)
	if err != nil {
		return err
	}
	if res == 0 {
		return fmt.Errorf("%w: package not found", api.ErrNotFound)
	}
	return nil
}

func (s *S) Packages(ctx context.Context, workID string) ([]api.Package, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+packageColumns+` FROM drama_packages
WHERE work_id = ? ORDER BY created_at ASC, id ASC`), workID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.Package{}
	for rows.Next() {
		p, err := scanPackage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *S) InsertExportArtifact(ctx context.Context, a api.ExportArtifact) error {
	_, err := s.db.Exec(ctx, s.sql(`INSERT INTO drama_export_artifacts
 (id, work_id, package_id, episode_id, cut_id, asset_id, asset_version, resource_id, size_bytes, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), a.ID, a.WorkID, a.PackageID, a.EpisodeID, a.CutID,
		a.AssetID, a.AssetVersion, a.ResourceID, a.SizeBytes, stamp(a.CreatedAt))
	if err != nil {
		return fmt.Errorf("%w: insert export artifact: %v", api.ErrConflict, err)
	}
	return nil
}

func (s *S) ExportArtifacts(ctx context.Context, packageID string) ([]api.ExportArtifact, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT id, work_id, package_id, episode_id, cut_id, asset_id,
 asset_version, resource_id, size_bytes, created_at FROM drama_export_artifacts
WHERE package_id = ? ORDER BY created_at ASC, id ASC`), packageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ExportArtifact{}
	for rows.Next() {
		var a api.ExportArtifact
		var created string
		if err := rows.Scan(&a.ID, &a.WorkID, &a.PackageID, &a.EpisodeID, &a.CutID, &a.AssetID,
			&a.AssetVersion, &a.ResourceID, &a.SizeBytes, &created); err != nil {
			return nil, err
		}
		t, err := parseStamp(created)
		if err != nil {
			return nil, err
		}
		a.CreatedAt = t
		out = append(out, a)
	}
	return out, rows.Err()
}
