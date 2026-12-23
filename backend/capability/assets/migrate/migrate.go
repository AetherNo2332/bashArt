// axis: assets.migrate | root: Job

// Package migrate enforces one invariant: an explicit, admin-triggered batch move
// of one object from its bound storage location snapshot to another. The move
// never rewrites the read path: while the job is in flight the resource still
// resolves against its source location. A success switches the resource row to
// the target location in one atomic step; a failure keeps the source binding
// and records the classified cause for a later retry. The source object is kept
// until a separate retention/deletion pass removes it; this package never
// deletes it.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/migrate/internal"
)

// jobs is the migration-job persistence port.
type jobs interface {
	// InsertMigrationJob records one pending job. The unique
	// (resource_id, target_location_id) key makes a repeated enqueue a
	// no-op: the same move cannot be queued twice. It reports whether the row
	// was actually inserted (false on a unique-key conflict).
	InsertMigrationJob(ctx context.Context, job Job) (bool, error)
	// ClaimMigrationJobs leases the due pending/failed jobs to one owner.
	ClaimMigrationJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]Job, error)
	// FinishMigrationJob closes one claimed job as retryable pending or terminal
	// failed. A zero completedAt leaves the column empty for retryable rows.
	FinishMigrationJob(ctx context.Context, id, status, lastError, lastErrorCode string, attempts int, next, completedAt time.Time) error
	// SucceedMigrationJob atomically switches the resource binding to the target
	// snapshot and closes the job as succeeded in the same transaction. It
	// returns false when the row no longer matches the source binding.
	SucceedMigrationJob(ctx context.Context, job Job, snapshot api.LocationSnapshot, now time.Time) (bool, error)
	// ListMigrationJobs applies the filter and returns one ordered page.
	ListMigrationJobs(ctx context.Context, filter Filter) (Page, error)
	// ListResourcesForMigration returns the next batch of candidates that still
	// live outside the target location: ready resources with an object key, not
	// sealed for deletion, and either unbound or bound to another location.
	ListResourcesForMigration(ctx context.Context, targetLocationID string, limit int) ([]api.Resource, error)
	// GetMigrationJob reads one job by identity. A missing row is ErrNotFound.
	GetMigrationJob(ctx context.Context, id string) (Job, error)
	// ResetMigrationJob returns one terminal failed job to pending: it clears
	// the lease and error, resets the attempt count and stamps the next attempt.
	// The row must still be failed; a different status leaves the row untouched.
	ResetMigrationJob(ctx context.Context, id string, next time.Time) error
}

// resources is the narrow resource read port: the worker reads the resource
// before copying so a deleted or moved row is not claimed by the move.
type resources interface {
	ResourceByID(ctx context.Context, resourceID string) (api.Resource, error)
}

// snapshots resolves a placement snapshot by identity, or an unbound legacy
// resource by its recorded provider/bucket facts.
type snapshots interface {
	ResolveSnapshotByID(ctx context.Context, locationID string) (api.LocationSnapshot, error)
	FindLegacySnapshotByPlacement(ctx context.Context, provider, endpoint, bucket string) (api.LocationSnapshot, error)
}

// backends maps a snapshot to its live object-storage driver (the assembly-side
// LocationBackendResolver).
type backends interface {
	Backend(ctx context.Context, snapshot api.LocationSnapshot) (api.LocationBackend, error)
}

// Job is one row of storage_migration_jobs.
type Job struct {
	ID               string
	ResourceID       string
	UserID           string
	SourceLocationID string
	TargetLocationID string
	SourceObjectKey  string
	TargetObjectKey  string
	Status           string
	Attempts         int
	LastError        string
	LastErrorCode    string
	LeaseOwner       string
	LeaseExpiresAt   time.Time
	NextAttemptAt    time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	CompletedAt      time.Time
}

// Filter narrows the migration job listing. Empty fields match every job. Page
// defaults to 1 and PageSize to 20, clamped by the store adapter.
type Filter struct {
	Status           string
	ResourceID       string
	SourceLocationID string
	TargetLocationID string
	Page             int
	PageSize         int
}

// Page is one page of migration jobs plus its total.
type Page struct {
	Items    []Job
	Total    int64
	Page     int
	PageSize int
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Jobs        jobs
	Resources   resources
	Snapshots   snapshots
	Backends    backends
	Now         func() time.Time
	NewID       func() (string, error)
	Batch       int
	Lease       time.Duration
	MaxRetries  int
	BackoffUnit time.Duration
}

// T is the migration facade. Its fields are frozen at construction.
type T struct {
	jobs        jobs
	resources   resources
	snapshots   snapshots
	backends    backends
	now         func() time.Time
	newID       func() (string, error)
	batch       int
	lease       time.Duration
	maxRetries  int
	backoffUnit time.Duration
}

// New validates the ports and freezes the retry policy.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Jobs == nil:
		return nil, fmt.Errorf("%w: migrate needs Jobs", api.ErrInvalidInput)
	case deps.Resources == nil:
		return nil, fmt.Errorf("%w: migrate needs Resources", api.ErrInvalidInput)
	case deps.Snapshots == nil:
		return nil, fmt.Errorf("%w: migrate needs Snapshots", api.ErrInvalidInput)
	case deps.Backends == nil:
		return nil, fmt.Errorf("%w: migrate needs Backends", api.ErrInvalidInput)
	case deps.Now == nil:
		return nil, fmt.Errorf("%w: migrate needs Now", api.ErrInvalidInput)
	case deps.NewID == nil:
		return nil, fmt.Errorf("%w: migrate needs NewID", api.ErrInvalidInput)
	}
	t := &T{
		jobs:        deps.Jobs,
		resources:   deps.Resources,
		snapshots:   deps.Snapshots,
		backends:    deps.Backends,
		now:         deps.Now,
		newID:       deps.NewID,
		batch:       deps.Batch,
		lease:       deps.Lease,
		maxRetries:  deps.MaxRetries,
		backoffUnit: deps.BackoffUnit,
	}
	if t.batch <= 0 {
		t.batch = 32
	}
	if t.lease <= 0 {
		t.lease = 2 * time.Minute
	}
	if t.maxRetries <= 0 {
		t.maxRetries = 5
	}
	if t.backoffUnit <= 0 {
		t.backoffUnit = 15 * time.Second
	}
	return t, nil
}

// defaultWorkerOwner is the lease owner RunOnce stamps when no explicit owner
// is supplied.
const defaultWorkerOwner = "migrate-worker"

// RunOnce claims one batch of due jobs and executes each through the move
// pipeline. It returns the number of jobs processed.
func (t *T) RunOnce(ctx context.Context, limit int) (int, error) {
	return t.Drain(ctx, defaultWorkerOwner, limit)
}

// Drain claims due jobs for one owner and processes them. Every claim is leased
// so only one instance works on a job; an expired lease is re-claimable.
func (t *T) Drain(ctx context.Context, owner string, limit int) (int, error) {
	if strings.TrimSpace(owner) == "" {
		return 0, fmt.Errorf("%w: lease owner is required", api.ErrInvalidInput)
	}
	now := t.now()
	claimed, err := t.jobs.ClaimMigrationJobs(ctx, owner, now, internal.ClaimLimit(limit, t.batch), t.lease)
	if err != nil {
		return 0, internal.StoreError(err)
	}
	processed := 0
	for _, job := range claimed {
		if err := t.runOne(ctx, job, now); err != nil {
			return processed, internal.StoreError(err)
		}
		processed++
	}
	return processed, nil
}

// List returns one ordered page of migration jobs matching the filter.
func (t *T) List(ctx context.Context, filter Filter) (Page, error) {
	return t.jobs.ListMigrationJobs(ctx, filter)
}

// Retry resets one terminal failed job back to pending so the worker can retry
// it. A missing job is ErrNotFound; a job in any other state is ErrInvalidInput.
// The source binding is never touched on this path.
func (t *T) Retry(ctx context.Context, jobID string) error {
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return fmt.Errorf("%w: job id is required", api.ErrInvalidInput)
	}
	job, err := t.jobs.GetMigrationJob(ctx, jobID)
	if err != nil {
		return internal.StoreError(err)
	}
	if job.Status != internal.StatusFailed {
		return fmt.Errorf("%w: job %s is %q, only a failed job can be retried",
			api.ErrInvalidInput, jobID, job.Status)
	}
	return internal.StoreError(t.jobs.ResetMigrationJob(ctx, jobID, t.now()))
}

// Backfill enqueues pending jobs for the still-unmigrated candidates. It only
// creates jobs; it never executes them. A candidate whose source location cannot
// be resolved is skipped fail-closed instead of being queued against a fabricated
// snapshot. The unique (resource_id, target_location_id) key makes a repeated
// backfill idempotent. It returns the number of jobs enqueued and skipped.
func (t *T) Backfill(ctx context.Context, targetLocationID string, limit int) (enqueued, skipped int, err error) {
	if strings.TrimSpace(targetLocationID) == "" {
		return 0, 0, fmt.Errorf("%w: target location id is required", api.ErrInvalidInput)
	}
	candidates, err := t.jobs.ListResourcesForMigration(ctx, targetLocationID, internal.ClaimLimit(limit, t.batch))
	if err != nil {
		return 0, 0, internal.StoreError(err)
	}
	now := t.now()
	for _, res := range candidates {
		snapshot, resolveErr := t.resolveSource(ctx, res, "")
		if resolveErr != nil {
			skipped++
			continue
		}
		id, idErr := t.newID()
		if idErr != nil {
			return enqueued, skipped, internal.StoreError(idErr)
		}
		job := Job{
			ID:               id,
			ResourceID:       res.ID,
			UserID:           res.UserID,
			SourceLocationID: snapshot.LocationID,
			TargetLocationID: targetLocationID,
			SourceObjectKey:  res.ObjectKey,
			Status:           internal.StatusPending,
			Attempts:         0,
			NextAttemptAt:    now,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		inserted, insertErr := t.jobs.InsertMigrationJob(ctx, job)
		if insertErr != nil {
			return enqueued, skipped, internal.StoreError(insertErr)
		}
		if inserted {
			enqueued++
		}
	}
	return enqueued, skipped, nil
}

// runOne executes one claimed job: read the source object, write it to the
// target, verify the target reads back, and switch the binding atomically. On
// any failure the resource keeps its source binding and the job is recorded
// with the classified cause.
func (t *T) runOne(ctx context.Context, job Job, now time.Time) error {
	resource, err := t.resources.ResourceByID(ctx, job.ResourceID)
	if err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}

	sourceSnapshot, err := t.resolveSource(ctx, resource, job.SourceLocationID)
	if err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}
	sourceBackend, err := t.backendFor(ctx, sourceSnapshot)
	if err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}

	sourceKey := job.SourceObjectKey
	if strings.TrimSpace(sourceKey) == "" {
		sourceKey = resource.ObjectKey
	}
	sourceBytes, err := sourceBackend.Objects.Read(ctx, sourceKey)
	if err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}

	targetSnapshot, err := t.snapshots.ResolveSnapshotByID(ctx, job.TargetLocationID)
	if err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}
	targetBackend, err := t.backendFor(ctx, targetSnapshot)
	if err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}

	targetKey := job.TargetObjectKey
	if strings.TrimSpace(targetKey) == "" {
		targetKey = sourceKey
	}
	if err := t.copyToTarget(ctx, targetBackend, targetKey, sourceBytes); err != nil {
		return t.fail(ctx, job, err, internal.Classify(err), now)
	}

	// Read-back verification: the target object must be readable and match the
	// source size (and bytes). A mismatch fails the move without touching the
	// source binding.
	targetBytes, err := targetBackend.Objects.Read(ctx, targetKey)
	if err != nil || len(targetBytes) != len(sourceBytes) || !bytesEqual(targetBytes, sourceBytes) {
		return t.fail(ctx, job, internal.ErrReadBackMismatch, internal.CodeReadBackMismatch, now)
	}

	switched, err := t.jobs.SucceedMigrationJob(ctx, job, targetSnapshot, now)
	if err != nil {
		return err
	}
	if !switched {
		// The row was deleted or moved between the read and the atomic switch:
		// do not claim the binding changed, keep the source side untouched.
		return t.fail(ctx, job, errResourceChanged, internal.CodeResourceChanged, now)
	}
	return nil
}

// resolveSource resolves the source snapshot: an explicit source location id
// first, then the legacy placement facts recorded on the resource.
func (t *T) resolveSource(ctx context.Context, resource api.Resource, locationID string) (api.LocationSnapshot, error) {
	if strings.TrimSpace(locationID) != "" {
		return t.snapshots.ResolveSnapshotByID(ctx, locationID)
	}
	return t.snapshots.FindLegacySnapshotByPlacement(ctx, resource.Provider, "", resource.Bucket)
}

// backendFor resolves a snapshot to its driver. A legacy snapshot with no
// object handle cannot own a copied object: report it as unavailable rather
// than silently falling back to another provider.
func (t *T) backendFor(ctx context.Context, snapshot api.LocationSnapshot) (api.LocationBackend, error) {
	backend, err := t.backends.Backend(ctx, snapshot)
	if err != nil {
		return api.LocationBackend{}, err
	}
	if backend.Objects == nil {
		return api.LocationBackend{}, fmt.Errorf("%w: location %s has no object backend",
			api.ErrLocationUnavailable, snapshot.LocationID)
	}
	return backend, nil
}

// copyToTarget writes the source bytes to the target key. If the target already
// holds an object of the same size the copy is considered present: a repeated
// worker run does not second-copy the bytes (idempotent续跑).
func (t *T) copyToTarget(ctx context.Context, backend api.LocationBackend, targetKey string, sourceBytes []byte) error {
	existing, err := backend.Objects.Read(ctx, targetKey)
	if err == nil && len(existing) == len(sourceBytes) && bytesEqual(existing, sourceBytes) {
		return nil
	}
	return backend.Objects.Put(ctx, targetKey, sourceBytes)
}

// fail records a failed job. Within the retry budget the row returns to pending
// with a backoff; once spent it closes terminal failed. The resource binding is
// never rewritten on this path.
func (t *T) fail(ctx context.Context, job Job, cause error, code string, now time.Time) error {
	attempts := job.Attempts + 1
	if internal.Terminal(attempts, t.maxRetries) {
		return t.jobs.FinishMigrationJob(ctx, job.ID, internal.StatusFailed, cause.Error(), code, attempts, now, now)
	}
	next := internal.NextAttempt(now, attempts, t.backoffUnit, 8)
	return t.jobs.FinishMigrationJob(ctx, job.ID, internal.StatusPending, cause.Error(), code, attempts, next, time.Time{})
}

// errResourceChanged marks a row that no longer matches the source binding
// between the read and the atomic switch.
var errResourceChanged = errors.New("resource changed during migration")

// bytesEqual compares two byte slices without allocating.
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
