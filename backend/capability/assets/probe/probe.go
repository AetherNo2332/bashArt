// axis: assets.probe | root: Limits

// Package probe enforces one invariant: a media file is judged by its own bytes
// (moov/stsd), never by a filename or a shell call, and a startup backfill only
// runs while it holds the distributed lease.
package probe

import (
	"context"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/probe/internal"
)

// leases is the narrow distributed-lease port (Redis SET NX in production).
type leases interface {
	TryAcquire(ctx context.Context, key, owner string, ttl time.Duration) (bool, error)
}

// Limits is the injected probe budget. MaxVideoReadBytes is the bounded local
// video read (128 MiB default) and RemoteHeadBytes the bounded read of an
// object-storage row (8 MiB default); images read at most MaxImageBytes+1.
type Limits struct {
	Timeout           time.Duration
	MaxDimension      int
	MaxMoovSize       int64
	MaxImageBytes     int64
	RemoteHeadBytes   int64
	MaxVideoReadBytes int64
}

// rows is the narrow resource-row port the backfill reads and updates.
type rows interface {
	ListProbeCandidates(ctx context.Context, afterID string, limit int) ([]api.Resource, error)
	UpdateResourceProbe(ctx context.Context, r api.Resource) error
}

// objects is the narrow bounded blob-read port of the backfill (satisfied by
// api.Objects). The backfill only ever reads a bounded head, never a whole
// object; the read goes to the final-object backend, not the local staging disk.
type objects interface {
	ReadHead(ctx context.Context, key string, limit int64) ([]byte, error)
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Lease   leases
	Rows    rows
	Objects objects
	Now     func() time.Time
	Limits  Limits
}

// T is the probe facade. Its fields are frozen at construction.
type T struct {
	lease           leases
	rows            rows
	objects         objects
	now             func() time.Time
	limits          internal.Limits
	remoteHeadBytes int64
	videoReadBytes  int64
}

// backfillKey is the lease every probe backfill must hold before it scans rows.
const backfillKey = "assets:backfill:probe"

// backfillLease is how long one backfill run may hold the lease.
const backfillLease = 10 * time.Minute

// Backfill batch geometry: at most backfillBatch rows per query and
// backfillMax rows per sweep, mirroring the legacy bounded repair.
const (
	backfillBatch = 20
	backfillMax   = 500
)

// storageLocationObjectStorage mirrors the assets root constant: only an
// object-storage row is probed from the head of its bytes (the 8 MiB remote
// budget). probe cannot import the root package (that would be a cycle).
const storageLocationObjectStorage = "object_storage"

// New validates the ports and applies the default limits.
func New(deps Deps) (*T, error) {
	if deps.Lease == nil {
		return nil, fmt.Errorf("%w: probe needs a Lease port", api.ErrInvalidInput)
	}
	if deps.Rows == nil {
		return nil, fmt.Errorf("%w: probe needs a Rows port", api.ErrInvalidInput)
	}
	if deps.Objects == nil {
		return nil, fmt.Errorf("%w: probe needs an Objects port", api.ErrInvalidInput)
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("%w: probe needs Now", api.ErrInvalidInput)
	}
	limits := internal.Limits{
		Timeout:       deps.Limits.Timeout,
		MaxDimension:  deps.Limits.MaxDimension,
		MaxMoovSize:   deps.Limits.MaxMoovSize,
		MaxImageBytes: deps.Limits.MaxImageBytes,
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
	if limits.MaxImageBytes <= 0 {
		limits.MaxImageBytes = 32 << 20
	}
	remoteHead := deps.Limits.RemoteHeadBytes
	if remoteHead <= 0 {
		remoteHead = 8 << 20
	}
	videoRead := deps.Limits.MaxVideoReadBytes
	if videoRead <= 0 {
		videoRead = 128 << 20
	}
	return &T{lease: deps.Lease, rows: deps.Rows, objects: deps.Objects, now: deps.Now, limits: limits,
		remoteHeadBytes: remoteHead, videoReadBytes: videoRead}, nil
}

// Probe parses the media bytes and reports the container, codecs, dimensions
// and whether the video needs a transcode (only hvc1/hev1/mp4v sample entries).
func (t *T) Probe(data []byte) (api.ProbeInfo, error) {
	start := t.now()
	return internal.Probe(data, t.limits, func() time.Duration { return t.now().Sub(start) })
}

// Backfill is the startup backfill sweep: while it holds the distributed lease
// it reads the unprobed video/image rows from the database, probes a bounded
// head of their stored bytes (a remote/object-storage video only from its 8 MiB
// head, a local video up to 128 MiB, an image up to MaxImageBytes+1) and writes
// the verdict back to the row. Rows whose bytes cannot be read stay unprobed so
// a later sweep retries them; a decoded-media failure is recorded in probe_error
// so it is not re-probed forever.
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
	updated, scanned, afterID := 0, 0, ""
	for scanned < backfillMax && ctx.Err() == nil {
		candidates, err := t.rows.ListProbeCandidates(ctx, afterID, backfillBatch)
		if err != nil {
			return updated, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
		}
		if len(candidates) == 0 {
			break
		}
		for _, resource := range candidates {
			if ctx.Err() != nil {
				break
			}
			afterID = resource.ID
			scanned++
			ok, err := t.probeRow(ctx, resource)
			if err != nil {
				return updated, err
			}
			if ok {
				updated++
			}
		}
		if len(candidates) < backfillBatch {
			break
		}
	}
	return updated, nil
}

// probeRow probes one candidate row and persists the verdict. It returns
// (true, nil) when the row was updated. The bytes are fetched with a bounded
// head read: a 20 GiB video is never loaded into memory, because the limit is
// chosen from the row kind/location and handed to the read head itself.
// A storage read failure leaves the row unprobed (retry later); a media failure
// stamps probe_error + probed_at.
func (t *T) probeRow(ctx context.Context, resource api.Resource) (bool, error) {
	limit := t.videoReadBytes
	switch {
	case resource.Kind == "image":
		// One byte past the ceiling so an oversized image is still detected
		// without reading the rest of it.
		limit = t.limits.MaxImageBytes + 1
	case resource.StorageLocation == storageLocationObjectStorage:
		limit = t.remoteHeadBytes
	}
	data, err := t.objects.ReadHead(ctx, resource.ObjectKey, limit)
	if err != nil {
		return false, nil
	}
	if resource.Kind != "image" {
		// Drop a box cut in half by the read limit. For a complete object this
		// is a no-op; for a faststart video it keeps ftyp+moov and drops the
		// trailing mdat, so a bounded read still probes.
		data = internal.HeadForProbe(data, limit)
	}
	now := t.now()
	start := now
	info, probeErr := internal.Probe(data, t.limits, func() time.Duration { return t.now().Sub(start) })
	next := resource
	next.ProbedAt = now
	if probeErr != nil {
		next.ProbeError = probeErr.Error()
		if err := t.rows.UpdateResourceProbe(ctx, next); err != nil {
			if isNotFound(err) {
				return false, nil
			}
			return false, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
		}
		return false, nil
	}
	next.Container = info.Container
	next.VideoCodec = info.VideoCodec
	next.AudioCodec = info.AudioCodec
	next.Width = info.Width
	next.Height = info.Height
	next.DurationMillis = info.DurationMillis
	next.FastStart = info.FastStart
	next.NeedsTranscode = info.NeedsTranscode
	next.ProbeError = ""
	if err := t.rows.UpdateResourceProbe(ctx, next); err != nil {
		if isNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
	return true, nil
}

func isNotFound(err error) bool {
	return errors.Is(err, api.ErrNotFound)
}
