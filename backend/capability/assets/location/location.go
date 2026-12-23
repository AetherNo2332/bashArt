// axis: assets.location | root: T

// Package location enforces one invariant: a read, signed-URL, delete or offload
// operation is resolved to the object-storage backend bound to the resource's
// immutable placement snapshot. The capability decides which snapshot applies;
// the backend resolver (assembly side) opens the sealed credential and builds
// the driver. No placement rule is recomputed here.
package location

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/assets/api"
)

// snapshots is the narrow placement-snapshot read port (satisfied by the
// store / api.LocationAdmin implementation).
type snapshots interface {
	ResolveSnapshotByID(ctx context.Context, locationID string) (api.LocationSnapshot, error)
	FindLegacySnapshotByPlacement(ctx context.Context, provider, endpoint, bucket string) (api.LocationSnapshot, error)
	ActivePlatformSnapshot(ctx context.Context) (api.LocationSnapshot, bool, error)
}

// backends is the narrow per-location driver resolver port (assembly side).
type backends interface {
	Backend(ctx context.Context, snapshot api.LocationSnapshot) (api.LocationBackend, error)
}

// Deps is the subpackage's complete dependency statement.
type Deps struct {
	Snapshots snapshots
	Backends  backends
}

// T is the location facade. Its fields are frozen at construction.
type T struct {
	snapshots snapshots
	backends  backends
}

// New validates the ports.
func New(deps Deps) (*T, error) {
	if deps.Snapshots == nil {
		return nil, fmt.Errorf("%w: location needs Snapshots", api.ErrInvalidInput)
	}
	if deps.Backends == nil {
		return nil, fmt.Errorf("%w: location needs Backends", api.ErrInvalidInput)
	}
	return &T{snapshots: deps.Snapshots, backends: deps.Backends}, nil
}

// storageLocationLocal mirrors the assets root constant; this package cannot
// import the root package (that would be a cycle).
const storageLocationLocal = "local"

// Resolve maps one resource to the object-storage backend that owns its bytes.
//
// Rule (design §8.2):
//   - local resources: no object backend applies (Objects nil, Legacy marked).
//   - bound by StorageLocID: the immutable snapshot resolves the backend; a
//     missing snapshot is ErrLocationUnavailable, never a fallback to the current
//     provider.
//   - unbound but still carrying provider/bucket facts: match by recorded facts
//     (legacy placement lookup); a miss is ErrLocationUnavailable.
//   - unbound with no recorded facts: keep the existing current-default path,
//     marked Legacy (never presented as a bound snapshot).
//
// The CDN base URL is reused only when the bound snapshot still matches the
// active platform placement; otherwise the read falls back to the origin.
func (t *T) Resolve(ctx context.Context, resource api.Resource) (api.LocationBackend, error) {
	if resource.StorageLocation == "" || resource.StorageLocation == storageLocationLocal {
		return api.LocationBackend{Legacy: true}, nil
	}

	snapshot, legacy, err := t.boundSnapshot(ctx, resource)
	if err != nil {
		return api.LocationBackend{}, err
	}
	if legacy {
		return api.LocationBackend{Legacy: true}, nil
	}

	backend, err := t.backends.Backend(ctx, snapshot)
	if err != nil {
		return api.LocationBackend{}, err
	}
	// Carry the snapshot's read-exit facts onto the resolved backend so the
	// access layer evaluates the delivery policy without reading the snapshot
	// row a second time.
	backend.Provider = snapshot.Provider
	backend.CDNAuthMode = snapshot.CDNAuthMode
	backend.RequireCDN = snapshot.RequireCDN
	backend.AllowPrivateProxy = snapshot.AllowPrivateProxy
	backend.CDNBaseURL = t.reuseCDN(ctx, snapshot, backend.CDNBaseURL)
	return backend, nil
}

// boundSnapshot resolves the immutable snapshot for an object-storage resource:
// the bound id first, then the legacy placement facts. The returned legacy flag
// marks an unbound resource that recorded no facts and keeps the caller's
// current-default path.
func (t *T) boundSnapshot(ctx context.Context, resource api.Resource) (api.LocationSnapshot, bool, error) {
	if strings.TrimSpace(resource.StorageLocID) != "" {
		snapshot, err := t.snapshots.ResolveSnapshotByID(ctx, resource.StorageLocID)
		if errors.Is(err, api.ErrNotFound) {
			return api.LocationSnapshot{}, false, fmt.Errorf("%w: location %s is unavailable",
				api.ErrLocationUnavailable, resource.StorageLocID)
		}
		if err != nil {
			return api.LocationSnapshot{}, false, err
		}
		return snapshot, false, nil
	}

	if strings.TrimSpace(resource.Provider) == "" && strings.TrimSpace(resource.Bucket) == "" {
		// No bound location and no recorded facts: the resource keeps its
		// current-default path; report the legacy fact rather than inventing a snapshot.
		return api.LocationSnapshot{}, true, nil
	}

	snapshot, err := t.snapshots.FindLegacySnapshotByPlacement(ctx, resource.Provider, "", resource.Bucket)
	if errors.Is(err, api.ErrNotFound) {
		return api.LocationSnapshot{}, false, fmt.Errorf("%w: legacy placement provider=%s bucket=%s has no location snapshot",
			api.ErrLocationUnavailable, resource.Provider, resource.Bucket)
	}
	if err != nil {
		return api.LocationSnapshot{}, false, err
	}
	return snapshot, false, nil
}

// reuseCDN keeps the snapshot's public base URL only when that placement still
// matches the active platform location; otherwise the read goes back to the
// origin (CDN base cleared). A snapshot that never carried a CDN stays empty.
func (t *T) reuseCDN(ctx context.Context, snapshot api.LocationSnapshot, candidateCDN string) string {
	active, ok, err := t.snapshots.ActivePlatformSnapshot(ctx)
	if err != nil || !ok {
		return ""
	}
	if placementMatches(snapshot, active) {
		return candidateCDN
	}
	return ""
}

func placementMatches(a, b api.LocationSnapshot) bool {
	return strings.TrimSpace(a.Provider) == strings.TrimSpace(b.Provider) &&
		strings.TrimSpace(a.Endpoint) == strings.TrimSpace(b.Endpoint) &&
		strings.TrimSpace(a.Bucket) == strings.TrimSpace(b.Bucket)
}
