// axis: assets.api.migration | root: MigrationJob

package api

import (
	"context"
	"time"
)

// MigrationJob is one row of the storage migration outbox: an explicit,
// admin-triggered move of one object from its bound location snapshot to
// another. The resource binding switches only on a successful job; a failed
// job keeps the source binding and records the classified cause.
type MigrationJob struct {
	ID               string
	ResourceID       string
	UserID           string
	SourceLocationID string
	TargetLocationID string
	SourceObjectKey  string
	TargetObjectKey  string
	// Status is one of "pending", "running", "succeeded", "failed".
	Status         string
	Attempts       int
	LastError      string
	LastErrorCode  string
	LeaseOwner     string
	LeaseExpiresAt time.Time
	NextAttemptAt  time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	CompletedAt    time.Time
}

// MigrationFilter narrows the migration job listing. Empty fields match every
// job. Page defaults to 1 and PageSize to 20, clamped by the store adapter.
type MigrationFilter struct {
	Status           string
	ResourceID       string
	SourceLocationID string
	TargetLocationID string
	Page             int
	PageSize         int
}

// MigrationPage is one page of migration jobs plus its total.
type MigrationPage struct {
	Items    []MigrationJob
	Total    int64
	Page     int
	PageSize int
}

// MigrationAdmin is the storage-migration operational surface: one ability axis
// (batch move between location snapshots). List/Backfill/Retry are admin
// triggers; DrainMigrations is the worker sweep seam consumed by the assembly
// scheduler. The surface never re-implements the copy, verify or binding switch
// rules owned by the migration invariant.
type MigrationAdmin interface {
	// ListMigrationJobs applies the filter and returns one ordered page.
	ListMigrationJobs(ctx context.Context, filter MigrationFilter) (MigrationPage, error)
	// BackfillMigration enqueues pending jobs for the still-unmigrated
	// candidates of the target location. It only creates jobs; a candidate whose
	// source location cannot be resolved is skipped fail-closed. Returns the
	// number of jobs enqueued and skipped.
	BackfillMigration(ctx context.Context, targetLocationID string, limit int) (enqueued, skipped int, err error)
	// RetryMigration resets one terminal failed job back to pending so the
	// worker can retry it. A job that is absent, pending, running or succeeded
	// is refused with ErrInvalidInput; the source binding is untouched.
	RetryMigration(ctx context.Context, jobID string) error
	// DrainMigrations claims one batch of due jobs for one owner and executes
	// them. It is the worker sweep seam; it returns the number processed.
	DrainMigrations(ctx context.Context, owner string, limit int) (int, error)
}
