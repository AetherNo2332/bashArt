// axis: assets.deletion | root: T

// Package deletion enforces one invariant: a resource is removed only when nothing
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
	// RestoreResource clears the trash seal of one owned resource; a missing or
	// foreign row is ErrNotFound, a row owned by a failed deletion job is
	// ErrDeletionPending and an already active row is an idempotent no-op.
	RestoreResource(ctx context.Context, ownerUserID, resourceID string) error
	// ListReclaimCandidates returns the recycle-bin rows whose trash seal is at
	// or before cutoff, oldest seal first, capped at limit. A row a pending/failed
	// deletion job still owns is not returned: the retry sweep owns it.
	ListReclaimCandidates(ctx context.Context, cutoff time.Time, limit int) ([]api.Resource, error)
	// ListUnreferencedCandidates returns active, reference-free rows committed at
	// or before cutoff, oldest created first, capped at limit. The deletion
	// arbitration re-checks references inside its own transaction before sealing.
	ListUnreferencedCandidates(ctx context.Context, cutoff time.Time, limit int) ([]api.Resource, error)
}

// objects is the narrow physical-delete port.
type objects interface {
	Delete(ctx context.Context, key string) error
}

// resolver resolves the object-storage backend bound to a resource (location
// invariant). It returns a legacy backend with no object handle when the
// resource keeps the existing current-default path.
type resolver interface {
	Resolve(ctx context.Context, resource api.Resource) (api.LocationBackend, error)
}

// jobs is the narrow deletion-outbox port.
type jobs interface {
	FailDeletionJob(ctx context.Context, job api.DeletionJob) error
	DoneDeletionJob(ctx context.Context, resourceID string) error
	ClaimDeletionJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.DeletionJob, error)
}

// quota is the injected storagequota reclaim port: once the resource row is
// gone, its committed bytes are subtracted from the used counter. assets keeps
// no second ledger or over-limit clock.
type quota interface {
	ReclaimUsed(ctx context.Context, userID string, sizeBytes int64) error
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Refs        refs
	Rows        rows
	Objects     objects
	Resolver    resolver
	Jobs        jobs
	Audit       auditmodel.Sink
	Quota       quota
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
	resolver    resolver
	jobs        jobs
	audit       auditmodel.Sink
	quota       quota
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
	if deps.Resolver == nil {
		return nil, fmt.Errorf("%w: deletion needs the location Resolver", api.ErrInvalidInput)
	}
	if deps.Audit == nil {
		return nil, fmt.Errorf("%w: deletion needs Audit (a resource delete must never be unattributed)", api.ErrInvalidInput)
	}
	if deps.Quota == nil {
		return nil, fmt.Errorf("%w: deletion needs Quota", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: deletion needs Now and NewID", api.ErrInvalidInput)
	}
	t := &T{
		refs:        deps.Refs,
		rows:        deps.Rows,
		objects:     deps.Objects,
		resolver:    deps.Resolver,
		jobs:        deps.Jobs,
		audit:       deps.Audit,
		quota:       deps.Quota,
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
// Every requested id is classified in Result.Outcomes with a stable outcome
// and reason; a physical or row-delete failure is recorded in the outbox and
// reported Failed (never silently dropped).
func (t *T) Delete(ctx context.Context, userID string, resourceIDs []string) (api.DeleteResult, error) {
	if userID == "" || len(resourceIDs) == 0 {
		return api.DeleteResult{}, fmt.Errorf("%w: user_id and at least one resource_id are required", api.ErrInvalidInput)
	}
	items, err := t.arbitrate(ctx, userID, resourceIDs)
	if err != nil {
		return api.DeleteResult{}, err
	}
	now := t.now()
	result := api.DeleteResult{}
	for _, item := range items {
		id := item.id
		if item.missing {
			result.NotFound = append(result.NotFound, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound})
			continue
		}
		if item.referenced {
			result.Referenced = append(result.Referenced, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced})
			continue
		}
		resource := item.resource
		// The reference decision and the delete claim are one atomic store
		// step: a binding acquired after arbitrate makes the seal return
		// referenced, so the object is never touched.
		sealed, referencedNow, sealErr := t.rows.SealResourceForDelete(ctx, userID, resource.ID, now)
		if sealErr != nil {
			return result, internal.StoreError(sealErr)
		}
		if referencedNow {
			result.Referenced = append(result.Referenced, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced})
			continue
		}
		if !sealed {
			// The row vanished or another deleter owns it; nothing to delete.
			result.NotFound = append(result.NotFound, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound})
			continue
		}
		deleter, err := t.deleteBackend(ctx, resource)
		if err != nil {
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeleteFailed})
			continue
		}
		if err := deleter.Delete(ctx, resource.ObjectKey); err != nil {
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeleteFailed})
			continue
		}
		then, entryErr := t.deleteThen(ctx, userID, resource.ID, &resource.StoredBytes)
		if entryErr != nil {
			// The object is gone but no row is removed without its audit row:
			// record the failure and retry the row delete (and its audit) later.
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, entryErr)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeleteCommitFailed})
			continue
		}
		if err := t.rows.DeleteResourceRowThen(ctx, resource.ID, then); err != nil {
			// The object is gone but the row is not: retry the row delete.
			if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
				return result, internal.StoreError(jobErr)
			}
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeleteCommitFailed})
			continue
		}
		if resource.StoredBytes > 0 {
			if err := t.quota.ReclaimUsed(ctx, resource.UserID, resource.StoredBytes); err != nil {
				// The row is gone; record the failure and let the retry sweep seal
				// the absent row and close the job. The reclaim is idempotent and
				// clamps at zero on the quota side.
				if jobErr := t.jobs.FailDeletionJob(ctx, t.failedJob(resource, 1, now, err)); jobErr != nil {
					return result, internal.StoreError(jobErr)
				}
				result.Failed = append(result.Failed, id)
				result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeleteCommitFailed})
				continue
			}
		}
		if err := t.jobs.DoneDeletionJob(ctx, resource.ID); err != nil {
			return result, internal.StoreError(err)
		}
		result.Deleted = append(result.Deleted, id)
		result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeDeleted})
	}
	return result, nil
}

// Trash moves owned, unreferenced resources into the recycle bin (soft
// delete). It arbitrates references with the same fail-closed rule as Delete:
// a reference-check error aborts the whole call before any row is sealed, a
// referenced resource is reported Referenced and stays active. Sealing the row
// keeps its bytes and quota usage in place and refuses new references; only a
// later hard delete (Delete/purge) reclaims usage. A resource already owned by
// a failed deletion retry is reported Failed with reason deletion_pending.
func (t *T) Trash(ctx context.Context, userID string, resourceIDs []string) (api.TrashResult, error) {
	if userID == "" || len(resourceIDs) == 0 {
		return api.TrashResult{}, fmt.Errorf("%w: user_id and at least one resource_id are required", api.ErrInvalidInput)
	}
	items, err := t.arbitrate(ctx, userID, resourceIDs)
	if err != nil {
		return api.TrashResult{}, err
	}
	now := t.now()
	result := api.TrashResult{}
	for _, item := range items {
		id := item.id
		if item.missing {
			result.NotFound = append(result.NotFound, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound})
			continue
		}
		if item.referenced {
			result.Referenced = append(result.Referenced, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced})
			continue
		}
		resource := item.resource
		if resource.DeletionPending {
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeletionPending})
			continue
		}
		if !resource.TrashedAt.IsZero() {
			result.Trashed = append(result.Trashed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeTrashed, Reason: api.ReasonAlreadyTrashed})
			continue
		}
		sealed, referencedNow, sealErr := t.rows.SealResourceForDelete(ctx, userID, resource.ID, now)
		if sealErr != nil {
			return result, internal.StoreError(sealErr)
		}
		if referencedNow {
			result.Referenced = append(result.Referenced, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced})
			continue
		}
		if !sealed {
			result.NotFound = append(result.NotFound, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound})
			continue
		}
		result.Trashed = append(result.Trashed, id)
		result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeTrashed})
	}
	return result, nil
}

// Restore clears the trash seal of owned resources. Restoring an already active
// resource is an idempotent success (reason already_active); a resource whose
// hard delete failed is still owned by the deletion outbox and is reported
// Failed with reason deletion_pending - it must not be silently reactivated
// while a retry could later delete its bytes.
func (t *T) Restore(ctx context.Context, userID string, resourceIDs []string) (api.RestoreResult, error) {
	if userID == "" || len(resourceIDs) == 0 {
		return api.RestoreResult{}, fmt.Errorf("%w: user_id and at least one resource_id are required", api.ErrInvalidInput)
	}
	result := api.RestoreResult{}
	for _, id := range uniqueResourceIDs(resourceIDs) {
		resource, err := t.rows.Resource(ctx, userID, id)
		if errors.Is(err, api.ErrNotFound) {
			result.NotFound = append(result.NotFound, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound})
			continue
		}
		if err != nil {
			return result, internal.StoreError(err)
		}
		if resource.DeletionPending {
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeletionPending})
			continue
		}
		if resource.TrashedAt.IsZero() {
			result.Restored = append(result.Restored, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeRestored, Reason: api.ReasonAlreadyActive})
			continue
		}
		err = t.rows.RestoreResource(ctx, userID, id)
		switch {
		case err == nil:
			result.Restored = append(result.Restored, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeRestored})
		case errors.Is(err, api.ErrNotFound):
			result.NotFound = append(result.NotFound, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound})
		case errors.Is(err, api.ErrDeletionPending):
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonDeletionPending})
		default:
			return result, internal.StoreError(err)
		}
	}
	return result, nil
}

// ReclaimTrash permanently deletes the recycle-bin resources whose trash seal is
// at or before cutoff. It is the retention sweep: it lists one limited batch of
// candidates (oldest seal first) and purges each one through Delete, so the
// object-first-then-row order, the reference arbitration, the usage reclaim, the
// audit entry and the failed-outbox classification stay exactly the purge rules.
// A resource another sweep already removed is not found and is not a failure.
// One candidate failing never stops the batch: its row keeps the trash seal (and
// a failed outbox job when the physical delete failed), and the first non-fatal
// failure is returned so the caller can log it while the rest of the batch has
// already been reclaimed.
func (t *T) ReclaimTrash(ctx context.Context, cutoff time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = t.batch
	}
	candidates, err := t.rows.ListReclaimCandidates(ctx, cutoff, limit)
	if err != nil {
		return 0, internal.StoreError(err)
	}
	reclaimed := 0
	var firstErr error
	for _, candidate := range candidates {
		result, deleteErr := t.Delete(ctx, candidate.UserID, []string{candidate.ID})
		if deleteErr != nil {
			if firstErr == nil {
				firstErr = deleteErr
			}
			continue
		}
		if len(result.Deleted) == 1 {
			reclaimed++
		}
	}
	return reclaimed, firstErr
}

// ReclaimUnreferenced runs one unreferenced-upload retention sweep: active rows
// committed at or before cutoff that still carry no durable reference are purged
// through the existing Delete arbitration. The arbitration re-checks the ledger,
// version and representation references inside its own transaction, so a row
// that became referenced after the candidate snapshot survives. A single failing
// resource never aborts the batch; the first error is reported after the run.
func (t *T) ReclaimUnreferenced(ctx context.Context, cutoff time.Time, limit int) (int, error) {
	if limit <= 0 {
		limit = t.batch
	}
	candidates, err := t.rows.ListUnreferencedCandidates(ctx, cutoff, limit)
	if err != nil {
		return 0, internal.StoreError(err)
	}
	reclaimed := 0
	var firstErr error
	for _, candidate := range candidates {
		result, deleteErr := t.Delete(ctx, candidate.UserID, []string{candidate.ID})
		if deleteErr != nil {
			if firstErr == nil {
				firstErr = deleteErr
			}
			continue
		}
		if len(result.Deleted) == 1 {
			reclaimed++
		}
	}
	return reclaimed, firstErr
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
		resource, err := t.rows.Resource(ctx, job.UserID, job.ResourceID)
		if errors.Is(err, api.ErrNotFound) {
			if err := t.jobs.DoneDeletionJob(ctx, job.ResourceID); err != nil {
				return retried, internal.StoreError(err)
			}
			retried++
			continue
		}
		if err != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, err); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		deleter, err := t.deleteBackend(ctx, resource)
		if err != nil {
			if jobErr := t.recordFailedAttempt(ctx, job, attempts, now, err); jobErr != nil {
				return retried, internal.StoreError(jobErr)
			}
			continue
		}
		if err := deleter.Delete(ctx, job.ObjectKey); err != nil {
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
		if err := t.quota.ReclaimUsed(ctx, resource.UserID, resource.StoredBytes); err != nil {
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

// deleteBackend resolves the bound object-storage backend for one resource. A
// legacy resource with no recorded facts keeps the injected current-default
// driver; a location/credential failure is returned classified so the row is
// kept and recorded as a failed retry instead of being silently reassigned.
func (t *T) deleteBackend(ctx context.Context, resource api.Resource) (objects, error) {
	backend, err := t.resolver.Resolve(ctx, resource)
	if err != nil {
		return nil, err
	}
	if backend.Objects != nil {
		return backend.Objects, nil
	}
	return t.objects, nil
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

// arbitration is one requested resource's pre-delete verdict: it may be
// missing (already gone or foreign), referenced (must stay untouched) or a
// target whose physical object and row may be claimed. The id is always kept
// so every requested id can be classified in request order.
type arbitration struct {
	id         string
	resource   api.Resource
	referenced bool
	missing    bool
}

// arbitrate loads every unique target and decides whether a reference still
// points at it, before any mutation. Missing/foreign ids are kept as missing
// verdicts; referenced resources are marked and never touched. A
// reference-check error aborts the whole call: without knowing whether a
// resource is shared, nothing may be deleted or trashed.
func (t *T) arbitrate(ctx context.Context, userID string, resourceIDs []string) ([]arbitration, error) {
	items := make([]arbitration, 0, len(resourceIDs))
	for _, id := range uniqueResourceIDs(resourceIDs) {
		item := arbitration{id: id}
		resource, err := t.rows.Resource(ctx, userID, id)
		if errors.Is(err, api.ErrNotFound) {
			item.missing = true
			items = append(items, item)
			continue
		}
		if err != nil {
			return nil, internal.StoreError(err)
		}
		item.resource = resource
		isReferenced, err := t.refs.Referenced(ctx, id)
		if err != nil {
			return nil, internal.StoreError(err)
		}
		item.referenced = isReferenced
		items = append(items, item)
	}
	return items, nil
}

// uniqueResourceIDs drops blank and duplicate ids while preserving request
// order; the first occurrence owns the outcome of a repeated id.
func uniqueResourceIDs(resourceIDs []string) []string {
	seen := make(map[string]bool, len(resourceIDs))
	out := make([]string, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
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
