// axis: assets.offload | root: Result

// Package offload enforces one invariant: when object storage is unhealthy, bytes
// are kept on local disk inside a fixed budget and a minimum free-space reserve,
// a shared sliding-window breaker stops hammering the store, and a successful
// transfer keeps the local copy for fifteen more minutes. The breaker is a
// shared counter, never a process field.
package offload

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/offload/internal"
)

// objects is the narrow object-storage write port.
type objects interface {
	Put(ctx context.Context, key string, data []byte) error
}

// resolver resolves the object-storage backend bound to a resource (location
// invariant). It returns a legacy backend with no object handle when the
// resource keeps the existing current-default path.
type resolver interface {
	Resolve(ctx context.Context, resource api.Resource) (api.LocationBackend, error)
}

// local is the narrow local-disk port.
type local interface {
	FreeBytes(ctx context.Context, dir string) (int64, error)
	Read(ctx context.Context, path string) ([]byte, error)
	Remove(ctx context.Context, path string) error
}

// counters is the narrow shared-cache port (breaker + local budget).
type counters interface {
	Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	Get(ctx context.Context, key string) (int64, bool, error)
	Del(ctx context.Context, keys ...string) error
}

// resources is the narrow resource read port: the retry needs the object key of
// the resource it is transferring, and a successful transfer switches the row to
// object storage (a compare-and-swap on that same object key).
type resources interface {
	Resource(ctx context.Context, userID, resourceID string) (api.Resource, error)
	SwitchResourceToObjectStorage(ctx context.Context, userID, resourceID, expectedObjectKey string, now time.Time) (bool, error)
}

// jobs is the narrow offload-outbox port.
type jobs interface {
	EnqueueOffloadJob(ctx context.Context, job api.OffloadJob) error
	ClaimOffloadJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]api.OffloadJob, error)
	FinishOffloadJob(ctx context.Context, id, status, lastError string, attempts int, next time.Time) error
	// LocalOffloadBytes is the size of the local copies that actually occupy
	// disk: pending/failed copies waiting for transfer plus done copies kept
	// until the retention sweep removes them.
	LocalOffloadBytes(ctx context.Context) (int64, error)
}

// Request is one local copy that should reach object storage.
type Request struct {
	UserID     string
	ResourceID string
	// ObjectKey is both the key the local copy is written to in object storage
	// and the key the resource row must still carry for the switch CAS to pass.
	ObjectKey string
	LocalPath string
	Dir       string
	Size      int64
}

// Result states whether the bytes reached object storage, and until when the
// local copy is retained either way.
type Result struct {
	Offloaded bool
	LocalPath string
	KeepUntil time.Time
	Reason    string
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Objects      objects
	Resolver     resolver
	Local        local
	Counters     counters
	Jobs         jobs
	Resources    resources
	Now          func() time.Time
	NewID        func() (string, error)
	BudgetBytes  int64
	MinFreeBytes int64
	Retention    time.Duration
	Batch        int
	Lease        time.Duration
}

// T is the offload facade. Its fields are frozen at construction.
type T struct {
	objects      objects
	resolver     resolver
	local        local
	counters     counters
	jobs         jobs
	resources    resources
	now          func() time.Time
	newID        func() (string, error)
	budgetBytes  int64
	minFreeBytes int64
	retention    time.Duration
	batch        int
	lease        time.Duration
}

// Outbox status values stored in resource_offload_jobs.status.
const (
	statusPending = "pending"
	statusFailed  = "failed"
	statusDone    = "done"
	statusRemoved = "removed"
)

// storageLocationObjectStorage mirrors the assets root constant: a resource with
// this location is already served from object storage and only retains its local
// copy until the outbox cleanup removes it. offload cannot import the root
// package (that would be a cycle).
const storageLocationObjectStorage = "object_storage"

// New validates the ports and freezes the fallback policy.
func New(deps Deps) (*T, error) {
	if deps.Objects == nil || deps.Local == nil || deps.Counters == nil || deps.Jobs == nil || deps.Resources == nil {
		return nil, fmt.Errorf("%w: offload needs Objects, Local, Counters, Jobs and Resources", api.ErrInvalidInput)
	}
	if deps.Resolver == nil {
		return nil, fmt.Errorf("%w: offload needs the location Resolver", api.ErrInvalidInput)
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("%w: offload needs Now and NewID", api.ErrInvalidInput)
	}
	t := &T{
		objects:      deps.Objects,
		resolver:     deps.Resolver,
		local:        deps.Local,
		counters:     deps.Counters,
		jobs:         deps.Jobs,
		resources:    deps.Resources,
		now:          deps.Now,
		newID:        deps.NewID,
		budgetBytes:  deps.BudgetBytes,
		minFreeBytes: deps.MinFreeBytes,
		retention:    deps.Retention,
		batch:        deps.Batch,
		lease:        deps.Lease,
	}
	if t.budgetBytes <= 0 {
		t.budgetBytes = 10 << 30
	}
	if t.minFreeBytes <= 0 {
		t.minFreeBytes = 5 << 30
	}
	if t.retention <= 0 {
		t.retention = 15 * time.Minute
	}
	if t.batch <= 0 {
		t.batch = 32
	}
	if t.lease <= 0 {
		t.lease = 2 * time.Minute
	}
	return t, nil
}

// Fallback tries object storage and, when it is unhealthy or the breaker is
// open, keeps the bytes local and enqueues an outbox job instead.
func (t *T) Fallback(ctx context.Context, req Request) (Result, error) {
	if req.UserID == "" || req.ResourceID == "" || req.ObjectKey == "" || req.LocalPath == "" {
		return Result{}, fmt.Errorf("%w: user_id, resource_id, object_key and local_path are required", api.ErrInvalidInput)
	}
	if req.Size <= 0 {
		return Result{}, fmt.Errorf("%w: size must be positive", api.ErrInvalidInput)
	}
	now := t.now()
	keepUntil := now.Add(t.retention)

	// A repeated OffloadLocal for a resource that already reached object storage
	// (e.g. a client retry after a timeout) must not start a second transfer and
	// must not overwrite the existing `done` outbox row with `failed`. The bytes
	// are already remote; the retained local copy stays owned by that row and is
	// cleaned after its retention window.
	current, readErr := t.resources.Resource(ctx, req.UserID, req.ResourceID)
	if readErr == nil && current.StorageLocation == storageLocationObjectStorage {
		return Result{Offloaded: true, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "already_transferred"}, nil
	}

	// The budget is based on the local copies that really occupy disk (the
	// retained outbox rows), not on a success counter. It is checked BEFORE the
	// breaker: an open breaker must never let a new local copy bypass the budget
	// or the free-space reserve.
	used, err := t.jobs.LocalOffloadBytes(ctx)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	if internal.BudgetExceeded(used, req.Size, t.budgetBytes) {
		return Result{}, fmt.Errorf("%w: offload budget %d bytes, used %d, requested %d",
			api.ErrOffloadBudgetExceeded, t.budgetBytes, used, req.Size)
	}
	free, err := t.local.FreeBytes(ctx, req.Dir)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	if internal.DiskTooSmall(free, req.Size, t.minFreeBytes) {
		return Result{}, fmt.Errorf("%w: local disk free %d bytes, reserve %d, requested %d",
			api.ErrOffloadBudgetExceeded, free, t.minFreeBytes, req.Size)
	}

	if internal.BreakerOpen(ctx, t.counters) {
		if err := t.enqueue(ctx, req, statusPending, 0, now.Add(t.retention), "breaker open"); err != nil {
			return Result{}, err
		}
		return Result{Offloaded: false, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "breaker_open"}, nil
	}

	backend, err := t.resolver.Resolve(ctx, current)
	if err != nil {
		// The bound location cannot be resolved: keep the bytes local and record a
		// failed retry. The row is never reassigned to the current provider.
		internal.RecordFailure(ctx, t.counters)
		if jobErr := t.enqueue(ctx, req, statusFailed, 1, now.Add(t.retention), err.Error()); jobErr != nil {
			return Result{}, jobErr
		}
		return Result{Offloaded: false, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "object_store_failed"}, nil
	}
	putter := t.objects
	if backend.Objects != nil {
		putter = backend.Objects
	}

	data, err := t.local.Read(ctx, req.LocalPath)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	if err := putter.Put(ctx, req.ObjectKey, data); err != nil {
		internal.RecordFailure(ctx, t.counters)
		if jobErr := t.enqueue(ctx, req, statusFailed, 1, now.Add(t.retention), err.Error()); jobErr != nil {
			return Result{}, jobErr
		}
		return Result{Offloaded: false, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "object_store_failed"}, nil
	}
	internal.RecordSuccess(ctx, t.counters)
	switched, err := t.resources.SwitchResourceToObjectStorage(ctx, req.UserID, req.ResourceID, req.ObjectKey, now)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	if !switched {
		// Re-read the row once: a concurrent attempt may have switched it to object
		// storage while this one was uploading. In that case the bytes are remote
		// and the existing outbox row (done/pending) owns the local copy: return
		// success without overwriting it. Otherwise the row was deleted or points
		// at another key, so keep the local file via a failed outbox row; Drain
		// removes it once the resource is gone or already remote.
		current, readErr := t.resources.Resource(ctx, req.UserID, req.ResourceID)
		if readErr == nil && current.StorageLocation == storageLocationObjectStorage {
			return Result{Offloaded: true, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "already_transferred"}, nil
		}
		if jobErr := t.enqueue(ctx, req, statusFailed, 1, now.Add(t.retention), "resource no longer points at the local copy"); jobErr != nil {
			return Result{}, jobErr
		}
		return Result{Offloaded: false, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "resource_changed"}, nil
	}
	if err := t.enqueue(ctx, req, statusDone, 1, keepUntil, ""); err != nil {
		return Result{}, err
	}
	return Result{Offloaded: true, LocalPath: req.LocalPath, KeepUntil: keepUntil, Reason: "transferred"}, nil
}

// Drain claims due outbox jobs and either retries the transfer or, once the
// retention window has passed, removes the local copy. Every claim is leased so
// only one instance works on a job.
func (t *T) Drain(ctx context.Context, owner string, limit int) (int, error) {
	if owner == "" {
		return 0, fmt.Errorf("%w: lease owner is required", api.ErrInvalidInput)
	}
	now := t.now()
	claimed, err := t.jobs.ClaimOffloadJobs(ctx, owner, now, internal.ClaimLimit(limit, t.batch), t.lease)
	if err != nil {
		return 0, internal.StoreError(err)
	}
	processed := 0
	for _, job := range claimed {
		attempts := job.Attempts + 1
		nextBackoff := now.Add(internal.Backoff(attempts, 15*time.Second, 8))
		if job.Status == statusDone {
			// Transfer already succeeded: the retention window is over, drop the
			// local copy and close the job. A Remove failure keeps the job in
			// `done` (with backoff): the next claim retries this cleanup branch
			// instead of falling back into the transfer branch, which would PUT
			// again and leave the local copy behind forever.
			if err := t.local.Remove(ctx, job.LocalPath); err != nil {
				if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusDone, err.Error(), attempts, nextBackoff); finishErr != nil {
					return processed, internal.StoreError(finishErr)
				}
				continue
			}
			if err := t.jobs.FinishOffloadJob(ctx, job.ID, statusRemoved, "", attempts, time.Time{}); err != nil {
				return processed, internal.StoreError(err)
			}
			processed++
			continue
		}

		// A pending/failed transfer is only useful while the resource still points
		// at a local copy. Read it before any transfer: if the resource was deleted
		// or already reached object storage, this local copy is an orphan and must
		// be removed now (marking the job failed would keep the file and its budget
		// share forever).
		resource, readErr := t.resources.Resource(ctx, job.UserID, job.ResourceID)
		if errors.Is(readErr, api.ErrNotFound) || (readErr == nil && resource.StorageLocation == storageLocationObjectStorage) {
			if err := t.local.Remove(ctx, job.LocalPath); err != nil {
				if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, err.Error(), attempts, nextBackoff); finishErr != nil {
					return processed, internal.StoreError(finishErr)
				}
				continue
			}
			if err := t.jobs.FinishOffloadJob(ctx, job.ID, statusRemoved, "", attempts, time.Time{}); err != nil {
				return processed, internal.StoreError(err)
			}
			processed++
			continue
		}
		if readErr != nil {
			if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, readErr.Error(), attempts, nextBackoff); finishErr != nil {
				return processed, internal.StoreError(finishErr)
			}
			continue
		}
		if internal.BreakerOpen(ctx, t.counters) {
			if err := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, "breaker open", attempts, nextBackoff); err != nil {
				return processed, internal.StoreError(err)
			}
			continue
		}
		backend, err := t.resolver.Resolve(ctx, resource)
		if err != nil {
			// The bound location cannot be resolved: keep the local copy and fail
			// the retry with the classified cause; do not switch the row.
			if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, err.Error(), attempts, nextBackoff); finishErr != nil {
				return processed, internal.StoreError(finishErr)
			}
			continue
		}
		putter := t.objects
		if backend.Objects != nil {
			putter = backend.Objects
		}
		data, err := t.local.Read(ctx, job.LocalPath)
		if err != nil {
			if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, err.Error(), attempts, nextBackoff); finishErr != nil {
				return processed, internal.StoreError(finishErr)
			}
			continue
		}
		if err := putter.Put(ctx, resource.ObjectKey, data); err != nil {
			internal.RecordFailure(ctx, t.counters)
			if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, err.Error(), attempts, nextBackoff); finishErr != nil {
				return processed, internal.StoreError(finishErr)
			}
			continue
		}
		internal.RecordSuccess(ctx, t.counters)
		switched, err := t.resources.SwitchResourceToObjectStorage(ctx, job.UserID, job.ResourceID, resource.ObjectKey, now)
		if err != nil {
			return processed, internal.StoreError(err)
		}
		if !switched {
			// A concurrent delete / switch can invalidate the row between the check
			// above and the CAS. Re-read: if the resource is gone or already remote,
			// the local copy is no longer needed and is removed now. Only a row that
			// still claims a different local object keeps its copy (failed with
			// backoff), because we can no longer prove this file is the one it uses.
			current, currentErr := t.resources.Resource(ctx, job.UserID, job.ResourceID)
			if errors.Is(currentErr, api.ErrNotFound) || (currentErr == nil && current.StorageLocation == storageLocationObjectStorage) {
				if err := t.local.Remove(ctx, job.LocalPath); err != nil {
					if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, err.Error(), attempts, nextBackoff); finishErr != nil {
						return processed, internal.StoreError(finishErr)
					}
					continue
				}
				if err := t.jobs.FinishOffloadJob(ctx, job.ID, statusRemoved, "", attempts, time.Time{}); err != nil {
					return processed, internal.StoreError(err)
				}
				processed++
				continue
			}
			if finishErr := t.jobs.FinishOffloadJob(ctx, job.ID, statusFailed, "resource no longer points at the local copy", attempts, nextBackoff); finishErr != nil {
				return processed, internal.StoreError(finishErr)
			}
			continue
		}
		if err := t.jobs.FinishOffloadJob(ctx, job.ID, statusDone, "", attempts, now.Add(t.retention)); err != nil {
			return processed, internal.StoreError(err)
		}
		processed++
	}
	return processed, nil
}

// enqueue records one outbox row.
func (t *T) enqueue(ctx context.Context, req Request, status string, attempts int, next time.Time, lastError string) error {
	id, err := t.newID()
	if err != nil {
		return err
	}
	job := api.OffloadJob{
		ID:            id,
		ResourceID:    req.ResourceID,
		UserID:        req.UserID,
		LocalPath:     req.LocalPath,
		Size:          req.Size,
		Status:        status,
		Attempts:      attempts,
		NextAttemptAt: next,
		LastError:     lastError,
	}
	if err := t.jobs.EnqueueOffloadJob(ctx, job); err != nil {
		return internal.StoreError(err)
	}
	return nil
}
