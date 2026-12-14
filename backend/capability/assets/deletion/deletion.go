// Package deletion owns one invariant: a resource is removed only when nothing
// references it, and its physical object is deleted before its database row. A
// failed physical delete keeps the row and records a failed outbox job, so a
// retry (with 2^(attempts-1) * 15 s backoff and a two minute lease) can finish
// the job on any instance.
package deletion

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/deletion/internal"
)

// refs is the narrow cross-reference port injected by assembly/.
type refs interface {
	Referenced(ctx context.Context, resourceID string) (bool, error)
}

// rows is the narrow resource row port.
type rows interface {
	Resource(ctx context.Context, userID, resourceID string) (api.Resource, error)
	DeleteResourceRow(ctx context.Context, resourceID string) error
}

// objects is the narrow physical-delete port.
type objects interface {
	Delete(ctx context.Context, key string) error
}

// jobs is the narrow deletion-outbox port.
type jobs interface {
	FailDeletionJob(ctx context.Context, job api.DeletionJob) error
	DoneDeletionJob(ctx context.Context, resourceID string) error
	ClaimDeletionJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.DeletionJob, error)
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Refs        refs
	Rows        rows
	Objects     objects
	Jobs        jobs
	Now         func() time.Time
	NewID       func() (string, error)
	Batch       int
	Lease       time.Duration
	BackoffUnit time.Duration
	MaxShift    int
}

// T is the deletion facade. Its fields are frozen at construction.
type T struct {
	refs        refs
	rows        rows
	objects     objects
	jobs        jobs
	now         func() time.Time
	newID       func() (string, error)
	batch       int
	lease       time.Duration
	backoffUnit time.Duration
	maxShift    int
}

// Job status values stored in resource_deletion_jobs.status.
const (
	statusFailed = "failed"
	statusDone   = "done"
)

// New validates the ports and freezes the retry policy.
func New(deps Deps) (*T, error) {
	if deps.Refs == nil || deps.Rows == nil || deps.Objects == nil || deps.Jobs == nil {
		return nil, fmt.Errorf("%w: deletion needs Refs, Rows, Objects and Jobs", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: deletion needs Now and NewID", api.ErrInvalidInput)
	}
	t := &T{
		refs:        deps.Refs,
		rows:        deps.Rows,
		objects:     deps.Objects,
		jobs:        deps.Jobs,
		now:         deps.Now,
		newID:       deps.NewID,
		batch:       deps.Batch,
		lease:       deps.Lease,
		backoffUnit: deps.BackoffUnit,
		maxShift:    deps.MaxShift,
	}
	if t.batch <= 0 {
		t.batch = 32
	}
	if t.lease <= 0 {
		t.lease = 2 * time.Minute
	}
	if t.backoffUnit <= 0 {
		t.backoffUnit = 15 * time.Second
	}
	if t.maxShift <= 0 {
		t.maxShift = 8
	}
	return t, nil
}

// Delete arbitrates references first, then deletes physical objects before the
// database rows. A referenced resource aborts the whole call before any object
// is touched.
func (t *T) Delete(ctx context.Context, userID string, resourceIDs []string) (api.DeleteResult, error) {
	if userID == "" || len(resourceIDs) == 0 {
		return api.DeleteResult{}, fmt.Errorf("%w: user_id and at least one resource_id are required", api.ErrInvalidInput)
	}
	targets, err := t.arbitrate(ctx, userID, resourceIDs)
	if err != nil {
		return api.DeleteResult{}, err
	}
	now := t.now()
	result := api.DeleteResult{}
	for _, resource := range targets {
		if err := t.objects.Delete(ctx, resource.ObjectKey); err != nil {
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, resource.ID)
			continue
		}
		if err := t.rows.DeleteResourceRow(ctx, resource.ID); err != nil {
			// The object is gone but the row is not: retry the row delete.
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, resource.ID)
			continue
		}
		if err := t.jobs.DoneDeletionJob(ctx, resource.ID); err != nil {
			return result, internal.StoreError(err)
		}
		result.Deleted = append(result.Deleted, resource.ID)
	}
	return result, nil
}

// RetryDue claims due jobs with a lease and retries the physical delete. It is
// the multi-instance sweep: the lease owner is the only instance allowed to work
// on a job, and the claim is capped at the batch size.
func (t *T) RetryDue(ctx context.Context, owner string, limit int) (int, error) {
	if owner == "" {
		return 0, fmt.Errorf("%w: lease owner is required", api.ErrInvalidInput)
	}
	now := t.now()
	claimed, err := t.jobs.ClaimDeletionJobs(ctx, owner, now, internal.ClaimLimit(limit, t.batch), t.lease)
	if err != nil {
		return 0, internal.StoreError(err)
	}
	retried := 0
	for _, job := range claimed {
		attempts := job.Attempts + 1
		if err := t.objects.Delete(ctx, job.ObjectKey); err != nil {
			job.Status = statusFailed
			job.Attempts = attempts
			job.LastError = err.Error()
			job.NextAttemptAt = internal.NextAttempt(now, attempts, t.backoffUnit, t.maxShift)
			job.LeaseOwner = ""
			job.LeaseExpiresAt = time.Time{}
			if jobErr := t.jobs.FailDeletionJob(ctx, job); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if err := t.rows.DeleteResourceRow(ctx, job.ResourceID); err != nil {
			job.Status = statusFailed
			job.Attempts = attempts
			job.LastError = err.Error()
			job.NextAttemptAt = internal.NextAttempt(now, attempts, t.backoffUnit, t.maxShift)
			job.LeaseOwner = ""
			job.LeaseExpiresAt = time.Time{}
			if jobErr := t.jobs.FailDeletionJob(ctx, job); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if err := t.jobs.DoneDeletionJob(ctx, job.ResourceID); err != nil {
			return retried, internal.StoreError(err)
		}
		retried++
	}
	return retried, nil
}

// arbitrate loads every target and refuses the whole call when one of them is
// still referenced.
func (t *T) arbitrate(ctx context.Context, userID string, resourceIDs []string) ([]api.Resource, error) {
	seen := make(map[string]bool, len(resourceIDs))
	targets := make([]api.Resource, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		resource, err := t.rows.Resource(ctx, userID, id)
		if errors.Is(err, api.ErrNotFound) {
			// Already gone: deleting is idempotent.
			continue
		}
		if err != nil {
			return nil, internal.StoreError(err)
		}
		referenced, err := t.refs.Referenced(ctx, id)
		if err != nil {
			return nil, internal.StoreError(err)
		}
		if referenced {
			return nil, fmt.Errorf("%w: resource %s is referenced", api.ErrReferenced, id)
		}
		targets = append(targets, resource)
	}
	return targets, nil
}

// failedJob builds the failed outbox record of one attempt.
func (t *T) failedJob(resource api.Resource, attempts int, now time.Time, cause error) api.DeletionJob {
	id, err := t.newID()
	if err != nil {
		id = "job-" + resource.ID
	}
	return api.DeletionJob{
		ID:            id,
		ResourceID:    resource.ID,
		UserID:        resource.UserID,
		ObjectKey:     resource.ObjectKey,
		Status:        statusFailed,
		Attempts:      attempts,
		NextAttemptAt: internal.NextAttempt(now, attempts, t.backoffUnit, t.maxShift),
		LastError:     cause.Error(),
	}
}
