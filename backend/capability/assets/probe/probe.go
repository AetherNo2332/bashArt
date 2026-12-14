// Package probe owns one invariant: a media file is judged by its own bytes
// (moov/stsd), never by a filename or a shell call, and a startup backfill only
// runs while it holds the distributed lease.
package probe

import (
	"context"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/probe/internal"
)

// leases is the narrow distributed-lease port (Redis SET NX in production).
type leases interface {
	TryAcquire(ctx context.Context, key, owner string, ttl time.Duration) (bool, error)
}

// Limits is the injected probe budget.
type Limits struct {
	Timeout      time.Duration
	MaxDimension int
	MaxMoovSize  int64
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Lease  leases
	Now    func() time.Time
	Limits Limits
}

// T is the probe facade. Its fields are frozen at construction.
type T struct {
	lease  leases
	now    func() time.Time
	limits internal.Limits
}

// backfillKey is the lease every probe backfill must hold before it scans rows.
const backfillKey = "assets:backfill:probe"

// backfillLease is how long one backfill run may hold the lease.
const backfillLease = 10 * time.Minute

// New validates the ports and applies the default limits.
func New(deps Deps) (*T, error) {
	if deps.Lease == nil {
		return nil, fmt.Errorf("%w: probe needs a Lease port", api.ErrInvalidInput)
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("%w: probe needs Now", api.ErrInvalidInput)
	}
	limits := internal.Limits{
		Timeout:      deps.Limits.Timeout,
		MaxDimension: deps.Limits.MaxDimension,
		MaxMoovSize:  deps.Limits.MaxMoovSize,
	}
	if limits.Timeout <= 0 {
		limits.Timeout = 20 * time.Second
	}
	if limits.MaxDimension <= 0 {
		limits.MaxDimension = 16384
	}
	if limits.MaxMoovSize <= 0 {
		limits.MaxMoovSize = 128 << 20
	}
	return &T{lease: deps.Lease, now: deps.Now, limits: limits}, nil
}

// Probe parses the media bytes and reports the container, codecs, dimensions
// and whether a H.264/AAC faststart transcode is required.
func (t *T) Probe(data []byte) (api.ProbeInfo, error) {
	start := t.now()
	return internal.Probe(data, t.limits, func() time.Duration { return t.now().Sub(start) })
}

// Backfill is the startup backfill contract. It must hold the distributed lease
// before touching a single row: when another instance owns it, this instance
// skips the whole run instead of rescanning in parallel. Slice 1 ships the
// contract and the lease test, not the background loop.
func (t *T) Backfill(ctx context.Context, owner string) (int, error) {
	if owner == "" {
		return 0, fmt.Errorf("%w: lease owner is required", api.ErrInvalidInput)
	}
	acquired, err := t.lease.TryAcquire(ctx, backfillKey, owner, backfillLease)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	if !acquired {
		return 0, nil
	}
	return 0, nil
}
