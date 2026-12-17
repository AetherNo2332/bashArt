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
	"strconv"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/deletion/internal"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// refs is the narrow cross-reference port injected by assembly/.
type refs interface {
	Referenced(ctx context.Context, resourceID string) (bool, error)
}

// rows is the narrow resource row port.
type rows interface {
	Resource(ctx context.Context, userID, resourceID string) (api.Resource, error)
	DeleteResourceRowThen(ctx context.Context, resourceID string, then func(tx.Tx) error) error
	// SealResourceForDelete atomically claims the resource for physical
	// deletion after re-checking the durable reference ledger and catalog.
	// referenced=true means a live binding exists and the resource must stay.
	SealResourceForDelete(ctx context.Context, userID, resourceID string, now time.Time) (sealed, referenced bool, err error)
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
	Audit       auditmodel.Sink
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
	audit       auditmodel.Sink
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
	if deps.Audit == nil {
		return nil, fmt.Errorf("%w: deletion needs Audit (a resource delete must never be unattributed)", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: deletion needs Now and NewID", api.ErrInvalidInput)
	}
	t := &T{
		refs:        deps.Refs,
		rows:        deps.Rows,
		objects:     deps.Objects,
		jobs:        deps.Jobs,
		audit:       deps.Audit,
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
// database rows. A referenced resource is excluded from the batch (reported in
// Result.Referenced) and every other target still proceeds: the legacy purge
// semantics keep only the shared resources and never touch their objects. A
// reference-check error still fails the whole call closed before any delete.
func (t *T) Delete(ctx context.Context, userID string, resourceIDs []string) (api.DeleteResult, error) {
	if userID == "" || len(resourceIDs) == 0 {
		return api.DeleteResult{}, fmt.Errorf("%w: user_id and at least one resource_id are required", api.ErrInvalidInput)
	}
	targets, referenced, err := t.arbitrate(ctx, userID, resourceIDs)
	if err != nil {
		return api.DeleteResult{}, err
	}
	now := t.now()
	result := api.DeleteResult{Referenced: referenced}
	for _, resource := range targets {
		// The reference decision and the delete claim are one atomic store
		// step: a binding acquired after arbitrate makes the seal return
		// referenced, so the object is never touched.
		sealed, referencedNow, sealErr := t.rows.SealResourceForDelete(ctx, userID, resource.ID, now)
		if sealErr != nil {
			return result, internal.StoreError(sealErr)
		}
		if referencedNow {
			result.Referenced = append(result.Referenced, resource.ID)
			continue
		}
		if !sealed {
			// The row vanished or another deleter owns it; nothing to delete.
			continue
		}
		if err := t.objects.Delete(ctx, resource.ObjectKey); err != nil {
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, resource.ID)
			continue
		}
		then, entryErr := t.deleteThen(ctx, userID, resource.ID, &resource.StoredBytes)
		if entryErr != nil {
			// The object is gone but no row is removed without its audit row:
			// record the failure and retry the row delete (and its audit) later.
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, entryErr)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, resource.ID)
			continue
		}
		if err := t.rows.DeleteResourceRowThen(ctx, resource.ID, then); err != nil {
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
// on a job, and the claim is capped at the batch size. References are arbitrated
// again before a retry: a resource that became referenced after the first
// attempt must survive, so the job stays failed with backoff instead of
// deleting shared bytes.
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
		referenced, refErr := t.refs.Referenced(ctx, job.ResourceID)
		if refErr != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, refErr); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if referenced {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now,
				fmt.Errorf("%w: resource %s is referenced", api.ErrReferenced, job.ResourceID)); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		sealed, referencedNow, sealErr := t.rows.SealResourceForDelete(ctx, job.UserID, job.ResourceID, now)
		if sealErr != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, sealErr); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if referencedNow {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now,
				fmt.Errorf("%w: resource %s is referenced", api.ErrReferenced, job.ResourceID)); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if !sealed {
			// The row is gone; the retry has nothing left to delete.
			if err := t.jobs.DoneDeletionJob(ctx, job.ResourceID); err != nil {
				return retried, internal.StoreError(err)
			}
			retried++
			continue
		}
		if err := t.objects.Delete(ctx, job.ObjectKey); err != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, err); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		then, entryErr := t.deleteThen(ctx, job.UserID, job.ResourceID, nil)
		if entryErr != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, entryErr); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if err := t.rows.DeleteResourceRowThen(ctx, job.ResourceID, then); err != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, err); jobErr != nil {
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

// recordFailedAttempt closes one retry attempt as failed: it records the cause,
// bumps attempts, releases the lease and schedules the next attempt with the
// 2^(min(attempts-1,8)) * 15s backoff.
func (t *T) recordFailedAttempt(ctx context.Context, job api.DeletionJob, attempts int, now time.Time, cause error) error {
	job.Status = statusFailed
	job.Attempts = attempts
	job.LastError = cause.Error()
	job.NextAttemptAt = internal.NextAttempt(now, attempts, t.backoffUnit, t.maxShift)
	job.LeaseOwner = ""
	job.LeaseExpiresAt = time.Time{}
	return t.jobs.FailDeletionJob(ctx, job)
}

// deleteThen builds the governance callback for one resource row deletion: a
// fresh request id per actually-deleted row, the actor who asked for the
// delete, and metadata that names the resource without carrying its object key
// or URL. The callback appends the audit entry through the store's own
// transaction, so a failed audit keeps the row (and its usage) in place.
func (t *T) deleteThen(ctx context.Context, actorUserID, resourceID string, storedBytes *int64) (func(tx.Tx) error, error) {
	requestID, err := t.newID()
	if err != nil {
		return nil, err
	}
	metadata := map[string]string{"resource_id": resourceID}
	if storedBytes != nil {
		metadata["size_bytes"] = strconv.FormatInt(*storedBytes, 10)
	}
	entry := auditmodel.Entry{
		ActorUserID: actorUserID,
		Action:      "assets.resource_delete",
		TargetType:  "asset_resource",
		TargetID:    resourceID,
		Summary:     "delete resource " + resourceID,
		Reason:      "",
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata:    metadata,
	}
	return func(txn tx.Tx) error {
		return t.audit.AppendTx(ctx, txn, entry)
	}, nil
}

// arbitrate loads every target and removes the ones still referenced from the
// delete set. Referenced resources are returned separately so the caller can
// report them; they are never touched. A reference-check error aborts the whole
// call: without knowing whether a resource is shared, nothing may be deleted.
func (t *T) arbitrate(ctx context.Context, userID string, resourceIDs []string) ([]api.Resource, []string, error) {
	seen := make(map[string]bool, len(resourceIDs))
	targets := make([]api.Resource, 0, len(resourceIDs))
	var referenced []string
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
			return nil, nil, internal.StoreError(err)
		}
		isReferenced, err := t.refs.Referenced(ctx, id)
		if err != nil {
			return nil, nil, internal.StoreError(err)
		}
		if isReferenced {
			referenced = append(referenced, id)
			continue
		}
		targets = append(targets, resource)
	}
	return targets, referenced, nil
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
