package api

import (
	"context"
	"time"
)

// Objects is the object-storage port. One implementation per backend (local
// volume, S3, COS, Qiniu, Volcengine); the capability never knows which one is
// wired. Join is the multipart completion: it turns the stored chunk objects
// into the final object without the capability holding the bytes in memory.
type Objects interface {
	Put(ctx context.Context, key string, data []byte) error
	Delete(ctx context.Context, key string) error
	Join(ctx context.Context, destKey string, partKeys []string) error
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
// user_storage tables. Insert and the two reads are the whole quota state.
type Reservations interface {
	Insert(ctx context.Context, r Reservation) error
	Usage(ctx context.Context, userID, day string, now time.Time) (capacity, daily int64, err error)
	State(ctx context.Context, userID string) (used, granted int64, overSince time.Time, err error)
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
	DeleteResourceRow(ctx context.Context, resourceID string) error
	CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error)

	// chunk sessions
	Session(ctx context.Context, userID, uploadKey string) (ChunkState, error)
	InsertSession(ctx context.Context, s ChunkState) error
	UpdateSessionParts(ctx context.Context, sessionID string, parts []int32, receivedBytes int64, status string, now time.Time) error
	ActiveSessionCount(ctx context.Context, userID string, now time.Time) (int, error)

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
	Asset(ctx context.Context, assetID string) (Asset, error)
	AssetVersion(ctx context.Context, assetID string, version int32) (AssetVersion, error)
	Representations(ctx context.Context, versionID string) ([]AssetRepresentation, error)
	AssetFolder(ctx context.Context, folderID string) (AssetFolder, error)
}

// RefChecker is injected by assembly/ (never imported from a business domain):
// it answers whether any canvas/drama/other document still references a
// resource. assets must not import those domains, so the direction of the
// dependency is inverted here.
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

// Local is the local-disk port used by the OSS-offload fallback: how much room
// is left, how to read the staged bytes, and how to drop the copy once the
// retention window is over.
type Local interface {
	FreeBytes(ctx context.Context, dir string) (int64, error)
	Read(ctx context.Context, path string) ([]byte, error)
	Remove(ctx context.Context, path string) error
}

// Deps is the complete dependency statement of the assets capability: eight
// ports plus the three object-storage setting lookups, no option bag, no
// post-construction injection. Every mutable fact the capability needs (quota
// counters, sessions, outbox leases, breaker windows) lives behind one of these
// ports, so two Module instances over the same ports behave as one.
//
// The three setting lookups are function values, not a port, because the three
// levels live in other capabilities (policysettings/identity) and assembly wires
// them in: assets never imports a business domain to read a bucket name.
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
	UserStorageSetting   func(ctx context.Context, userID string) (bucket, endpoint, cdnBaseURL string, ok bool, err error)
	SystemStorageSetting func(ctx context.Context) (bucket, endpoint, cdnBaseURL string, ok bool, err error)

	// SealKey is the AES-256 key of the signed-URL descriptor (32 bytes). It is
	// a value, not a port: it is injected once and never rotated in place.
	SealKey []byte
}
