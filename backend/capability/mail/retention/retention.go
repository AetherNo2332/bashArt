// axis: mail.retention | root: Swept

// Package retention runs the delivery-log retention job: rows older than 90
// days are deleted, and only the instance that holds the shared lease may run
// the delete.
package retention

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/capability/mail/retention/internal"
)

// Ports is the ONE port surface of retention, and the only exported interface
// of this subpackage. It joins the two ports the job needs:
//
//   - the distributed lease (TryAcquire returns ok=false when another instance
//     holds the key; release is never nil when ok is true), so exactly one
//     instance deletes;
//   - the delivery-log store this job prunes (PurgeLogs).
//
// Assembly joins the api.Lease and api.Store implementations into one value,
// so the lease and the delete always come from the same infrastructure wiring.
type Ports interface {
	TryAcquire(ctx context.Context, key string, ttl time.Duration) (release func() error, ok bool, err error)
	PurgeLogs(ctx context.Context, before time.Time) (int64, error)
}

// Deps is the retention job's dependency statement: the one port surface.
type Deps struct {
	Ports Ports
}

// Swept reports the outcome of one run.
type Swept struct {
	// Deleted is the number of rows removed.
	Deleted int64 `json:"deleted"`
	// Skipped is true when another instance held the lease and nothing ran.
	Skipped bool `json:"skipped"`
	// Before is the exclusive cutoff that was applied.
	Before time.Time `json:"before"`
}

// T is the retention facade. It holds no state beyond the immutable Deps.
type T struct {
	ports Ports
}

// New validates the port.
func New(deps Deps) (*T, error) {
	if deps.Ports == nil {
		return nil, fmt.Errorf("%w: retention.Deps.Ports is required", api.ErrInvalid)
	}
	return &T{ports: deps.Ports}, nil
}

// Sweep deletes the rows older than the retention window if, and only if, this
// instance holds the shared lease. Without the lease it reports Skipped and
// touches nothing: several instances may run, exactly one deletes.
func (t *T) Sweep(ctx context.Context, now time.Time) (Swept, error) {
	before := internal.Cutoff(now)
	release, ok, err := t.ports.TryAcquire(ctx, internal.LeaseKey, internal.LeaseTTL)
	if err != nil {
		return Swept{}, fmt.Errorf("%w: lease acquisition failed", api.ErrUnavailable)
	}
	if !ok {
		return Swept{Skipped: true, Before: before}, nil
	}
	deleted, purgeErr := t.ports.PurgeLogs(ctx, before)
	releaseErr := release()
	if purgeErr != nil {
		return Swept{}, fmt.Errorf("%w: purge failed: %v", api.ErrUnavailable, purgeErr)
	}
	if releaseErr != nil {
		return Swept{Deleted: deleted, Before: before}, fmt.Errorf("%w: lease release failed", api.ErrUnavailable)
	}
	return Swept{Deleted: deleted, Before: before}, nil
}