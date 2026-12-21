package api

import (
	"context"
	"time"

	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/tx"
)

// Objects is the object-storage port. One implementation per backend (local
// volume, S3, COS, Qiniu, Volcengine); the capability never knows which one is
// wired. Join is the multipart completion: it turns the stored chunk objects
// into the final object without the capability holding the bytes in memory.
// Read and ReadHead read final-object bytes from whichever backend owns them:
// the probe backfill's bounded header read and the avatar/head reads go through
// this port. Local stays the local staging-disk port (offload fallback), it is
// not the object store. A failed object read is reported as an unavailable
// store, never as a silent local fallback.
type Objects interface {
	Put(ctx context.Context, key string, data []byte) error
	// Read returns the whole object bytes.
	Read(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string) error
	Join(ctx context.Context, destKey string, partKeys []string) error
	// ReadHead returns at most limit leading bytes of the object (limit must be
	// positive). It is the bounded read of the probe backfill: a large video is
	// never loaded whole into memory just to inspect its header.
	ReadHead(ctx context.Context, key string, limit int64) ([]byte, error)
	// Verify exercises one write → read-back → delete cycle over a small probe
	// sample and reports the round-trip verdict: ok means the read-back bytes
	// matched, digest is the SHA-256 hex of the sample, bytes its length. The
	// probe object is removed on every path; the verdict is not persisted. A
	// backing-store failure surfaces as a classified error, not a false OK.
	Verify(ctx context.Context, key string, sample []byte) (ok bool, digest string, bytes int64, err error)
}

// KV is the shared cache port (Redis in production): atomic counters, leases
// and the sliding-window failure counter. It replaces every in-process map the
// old implementation kept (chunk sessions, reservations, capacity cache,
// storage breaker).
type KV interface {
	Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	Get(ctx context.Context, key string) (int64, bool, error)
	Del(ctx context.Context, keys ...string) error
}

// Reservations is the quota row port: upload_reservations plus the two
// user_storage tables. A reservation is keyed to an upload identity: Insert
// records it, Reservation reads it, Release deletes it (returning the deleted
// row so the caller can restore the day counter), and Grant is the only write
// path to user_storage_grants.
type Reservations interface {
	Insert(ctx context.Context, r Reservation) error
	Usage(ctx context.Context, userID, day string, now time.Time) (capacity, daily int64, err error)
	State(ctx context.Context, userID string) (used, granted int64, overSince time.Time, err error)
	// Reservation reads the row of one upload identity (ErrNotFound if none).
	Reservation(ctx context.Context, userID, uploadKey string) (Reservation, error)
	// Release deletes the reservation row of one upload identity and returns the
	// deleted row (ErrNotFound when there was nothing to release, which makes a
	// second release a no-op for the caller).
	Release(ctx context.Context, userID, uploadKey string, now time.Time) (Reservation, error)
	// Grant upserts user_storage_grants and reconciles over_limit_since: a
	// grant that now covers usage clears the grace clock, a grant below usage
	// starts it when no clock is running yet.
	Grant(ctx context.Context, userID string, grantedBytes int64, now time.Time) error
}

// Store is the aggregate row port for resources, chunk sessions, the two
// outboxes and the asset catalog. It is the one persistence port the
// composition root injects; every invariant subpackage declares only the two or
// three methods it actually uses and receives this implementation unchanged.
type Store interface {
	// resources
	InsertResource(ctx context.Context, r Resource) error
	Resource(ctx context.Context, userID, resourceID string) (Resource, error)
	ResourceByUploadKey(ctx context.Context, userID, uploadKey string) (Resource, error)
	// ResourceByID reads one resource by its own identity, with no owner filter
	// (the admin management surface resolves across users). A missing row is
	// ErrNotFound.
	ResourceByID(ctx context.Context, resourceID string) (Resource, error)
	// ListResourcesAdmin applies the resource filter (owner, state, scopes,
	// keyword, kind, location, sort) and returns one ordered page. The default
	// order is created_at DESC, id DESC. An empty result is a non-nil empty
	// slice; an unknown state, sort or malformed scope is ErrInvalidInput.
	ListResourcesAdmin(ctx context.Context, filter AdminResourceFilter) (AdminResourcePage, error)
	// ListAssetFolders applies the owner-scoped folder filter and returns one
	// ordered page. The default order is created_at DESC, id DESC. An empty
	// result is a non-nil empty slice; a missing owner or unknown sort is
	// ErrInvalidInput.
	ListAssetFolders(ctx context.Context, filter AssetFolderFilter) (AssetFolderPage, error)
	// AdminStorageStats aggregates the resources totals, per-kind and
	// per-location breakdowns, plus the pending/failed offload count and the
	// failed deletion count.
	AdminStorageStats(ctx context.Context) (AdminStorageStats, error)
	// DeleteResourceRow removes one resource row and reclaims its stored bytes
	// from used_bytes in the same transaction; when the account is back within
	// its grant the over-limit clock is cleared. A missing row is a no-op.
	DeleteResourceRow(ctx context.Context, resourceID string) error
	// DeleteResourceRowThen is DeleteResourceRow with a governance callback run
	// last inside the same transaction. A missing row is a no-op and runs no
	// callback; a callback error rolls the row deletion and usage reclaim back.
	DeleteResourceRowThen(ctx context.Context, resourceID string, then func(tx.Tx) error) error
	// RestoreResource clears the trash seal of one owned resource in a
	// transaction after verifying the row still exists and no failed/pending
	// deletion outbox job owns it. A missing/foreign row is ErrNotFound; a row
	// owned by the deletion outbox is ErrDeletionPending.
	RestoreResource(ctx context.Context, ownerUserID, resourceID string) error
	// CommitResource is the single atomic registration commit: insert the
	// resource row, add its bytes to used_bytes, maintain over_limit_since and
	// consume the reservation of (r.UserID, r.UploadKey) in one transaction.
	// A unique (user_id, upload_key) conflict leaves every table untouched.
	CommitResource(ctx context.Context, r Resource, now time.Time) error
	// CommitUsage is the primitive used-counter move without a resource row
	// (kept for tests and callers that already own a transaction boundary).
	CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error)
	// UpdateResourceProbe writes one probe verdict back to the resource row and
	// stamps probed_at; it reports ErrNotFound when the row disappeared.
	UpdateResourceProbe(ctx context.Context, r Resource) error
	// ListProbeCandidates returns the next batch of resources (ordered by id,
	// strictly after afterID) that are video/image with an object key and no
	// probe verdict yet.
	ListProbeCandidates(ctx context.Context, afterID string, limit int) ([]Resource, error)
	// SwitchResourceToObjectStorage moves the resource location from local to
	// object storage only when the row still points at expectedObjectKey: a
	// resource that was deleted, replaced or already switched is left alone and
	// the call returns false. The local-only playback copy is dropped, exactly
	// like any other remote video.
	SwitchResourceToObjectStorage(ctx context.Context, userID, resourceID, expectedObjectKey string, now time.Time) (bool, error)
	// LocalOffloadBytes sums the sizes of the offload outbox rows whose local
	// copy still occupies disk (pending, failed and done-before-cleanup). It is
	// the real-disk basis of the fallback budget.
	LocalOffloadBytes(ctx context.Context) (int64, error)
	// CatalogReferenced reports whether an asset version, representation or
	// non-scope consumer binding still points at the resource. Scope ownership
	// bindings (reserved "scope:" namespace) are deliberately excluded: they are
	// an index, not a content reference, and never block trash/purge. It is the
	// capability's own reference source, composed with the externally injected
	// RefChecker.
	CatalogReferenced(ctx context.Context, resourceID string) (bool, error)
	// AcquireAssetReference atomically records one durable consumer binding
	// (owner_user_id + ref_id) to a resource after verifying the resource
	// exists for the owner and is not sealed for deletion. Replaying the same
	// binding is idempotent; a different target under the same ref_id fails.
	AcquireAssetReference(ctx context.Context, ownerUserID, refID, resourceID, kind, assetID, versionID string) error
	// ReleaseAssetReference removes only the one ref_id row; it never removes
	// the resource and never another binding. A missing row is a no-op.
	ReleaseAssetReference(ctx context.Context, ownerUserID, refID string) error
	// SealResourceForDelete atomically claims a resource for physical deletion
	// after re-checking the owned resource row, the durable reference ledger
	// and the asset catalog references inside one transaction. It returns
	// (sealed, referenced, err): referenced=true means a live binding exists
	// and the caller must keep the resource. A missing/foreign row returns
	// false,false,nil. Once sealed, AcquireAssetReference refuses that resource.
	SealResourceForDelete(ctx context.Context, userID, resourceID string, now time.Time) (sealed, referenced bool, err error)
	// BindResourceScope records one opaque ownership scope binding of an owned,
	// unsealed resource. It is idempotent on (owner_user_id, scope, resource);
	// a missing/foreign resource is ErrNotFound and a sealed (trashed or
	// deleting) resource is ErrReferenced.
	BindResourceScope(ctx context.Context, ownerUserID, resourceID, scopeType, scopeID string, now time.Time) error
	// UnbindResourceScope removes one scope binding of an owned resource. A
	// missing binding is a no-op; a missing/foreign resource is ErrNotFound.
	UnbindResourceScope(ctx context.Context, ownerUserID, resourceID, scopeType, scopeID string) error

	// chunk sessions
	Session(ctx context.Context, userID, uploadKey string) (ChunkState, error)
	InsertSession(ctx context.Context, s ChunkState) error
	// UpdateSessionParts rewrites the parts document, per-part sizes and status.
	// partSizes is the byte length of each part of parts.
	UpdateSessionParts(ctx context.Context, sessionID string, parts []int32, partSizes map[int32]int64, receivedBytes int64, status string, now time.Time) error
	ActiveSessionCount(ctx context.Context, userID string, now time.Time) (int, error)
	// DeleteSession removes one chunk session row so an expired upload_key can
	// open a fresh session.
	DeleteSession(ctx context.Context, sessionID string) error

	// deletion outbox
	FailDeletionJob(ctx context.Context, job DeletionJob) error
	DoneDeletionJob(ctx context.Context, resourceID string) error
	ClaimDeletionJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]DeletionJob, error)

	// offload outbox
	EnqueueOffloadJob(ctx context.Context, job OffloadJob) error
	ClaimOffloadJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]OffloadJob, error)
	FinishOffloadJob(ctx context.Context, id, status, lastError string, attempts int, next time.Time) error

	// asset catalog
	InsertAsset(ctx context.Context, a Asset) error
	InsertAssetFolder(ctx context.Context, f AssetFolder) error
	Asset(ctx context.Context, assetID string) (Asset, error)
	AssetVersion(ctx context.Context, assetID string, version int32) (AssetVersion, error)
	AssetVersionByID(ctx context.Context, versionID string) (AssetVersion, error)
	// AssetVersionByResource returns the earliest asset version of the owner
	// that links this resource. Foreign owners and unlinked resources are not
	// found. It exists for consumers that hold a task result resource id and
	// need the catalog identity without reading asset tables themselves.
	AssetVersionByResource(ctx context.Context, ownerUserID, resourceID string) (AssetVersion, error)
	// NextAssetVersion returns the current maximum version number of an asset
	// (0 when it has none); AddVersion inserts current + 1.
	NextAssetVersion(ctx context.Context, assetID string) (int32, error)
	InsertAssetVersion(ctx context.Context, v AssetVersion) error
	Representations(ctx context.Context, versionID string) ([]AssetRepresentation, error)
	InsertAssetRepresentation(ctx context.Context, r AssetRepresentation) error
	AssetFolder(ctx context.Context, folderID string) (AssetFolder, error)
}

// RefChecker is injected by assembly/ (never imported from a business domain):
// it answers whether any canvas/drama/other document still references a
// resource. assets must not import those domains, so the direction of the
// dependency is inverted here. The capability composes this external checker
// with its own catalog reference source (asset versions and representations)
// before it arbitrates a delete.
type RefChecker interface {
	Referenced(ctx context.Context, resourceID string) (bool, error)
}

// Clock is the injected time source.
type Clock interface {
	Now() time.Time
}

// IDGen mints identities (UUIDv7 in production).
type IDGen interface {
	NewID() (string, error)
}

// Local is the local-disk port used by the OSS-offload fallback and the probe
// backfill: how much room is left, how to read the staged bytes (whole for a
// transfer, or only the leading bytes for a header probe), and how to drop the
// copy once the retention window is over.
type Local interface {
	FreeBytes(ctx context.Context, dir string) (int64, error)
	Read(ctx context.Context, path string) ([]byte, error)
	// ReadHead returns at most limit leading bytes of the object (limit must be
	// positive). It is the bounded read of the probe backfill: a large video is
	// never loaded whole into memory just to inspect its header.
	ReadHead(ctx context.Context, path string, limit int64) ([]byte, error)
	Remove(ctx context.Context, path string) error
}

// Deps is the complete dependency statement of the assets capability: eight
// ports plus the object-storage setting lookups, no option bag, no
// post-construction injection. Every mutable fact the capability needs (quota
// counters, sessions, outbox leases, breaker windows) lives behind one of these
// ports, so two Module instances over the same ports behave as one.
//
// The setting lookups are function values, not a port, because the levels live
// in another capability (policysettings) and assembly wires them in: assets
// never imports a business domain to read a bucket name. D12: Slice 1 has no
// user storage-history source, so access consults StorageSetting then
// SystemStorageSetting; there is no user-level lookup field.
type Deps struct {
	Objects      Objects
	KV           KV
	Reservations Reservations
	Store        Store
	Refs         RefChecker
	Clock        Clock
	IDGen        IDGen
	Local        Local

	StorageSetting       func(ctx context.Context, id string) (bucket, endpoint, cdnBaseURL string, ok bool, err error)
	SystemStorageSetting func(ctx context.Context) (bucket, endpoint, cdnBaseURL string, ok bool, err error)

	// SealKey is the AES-256 key of the signed-URL descriptor (32 bytes). It is
	// a value, not a port: it is injected once and never rotated in place.
	SealKey []byte
	// Audit receives one governance entry for each resource row actually
	// deleted (including retry sweeps), in the same transaction as the row
	// deletion and usage reclaim. It is required: New fails when it is nil.
	Audit auditmodel.Sink
}
