// Package assets is the storage and media capability. The domain root is a thin
// aggregate: it wires the invariant subpackages and exposes the contract
// aliases, nothing else.
package assets

import (
	"time"

	"bashart/backend/capability/assets/api"
)

// Public aliases only: no logic, no state, no branches (facade.go discipline).
type (
	ResourceManager     = api.ResourceManager
	ResourceReader      = api.ResourceReader
	AssetCatalog        = api.AssetCatalog
	MediaProber         = api.MediaProber
	AdminResources      = api.AdminResources
	Resource            = api.Resource
	UploadRequest       = api.UploadRequest
	ChunkRequest        = api.ChunkRequest
	ChunkState          = api.ChunkState
	DeleteResult        = api.DeleteResult
	ResolvedURL         = api.ResolvedURL
	Asset               = api.Asset
	AssetVersion        = api.AssetVersion
	AssetFolder         = api.AssetFolder
	AssetRepresentation = api.AssetRepresentation
	ProbeInfo           = api.ProbeInfo
	DeletionJob         = api.DeletionJob
	OffloadJob          = api.OffloadJob
	AdminResourceFilter = api.AdminResourceFilter
	AdminResourcePage   = api.AdminResourcePage
	AdminStorageStats   = api.AdminStorageStats
	AdminResourceStat   = api.AdminResourceStat
	MigrationAdmin      = api.MigrationAdmin
	MigrationJob        = api.MigrationJob
	MigrationFilter     = api.MigrationFilter
	MigrationPage       = api.MigrationPage
	AssetsPolicyAdmin   = api.AssetsPolicyAdmin
	AssetsPolicy        = api.AssetsPolicy
)

// Ingest modes. One value per registration path so a resource row always states
// how its bytes arrived.
const (
	IngestDirect = "direct"
	IngestStore  = "store"
	IngestChunk  = "chunk"
)

// Resource storage locations. A resource starts local; a successful offload
// switches it to object storage (the object key stays the same, the row no
// longer depends on the local fallback copy).
const (
	StorageLocationLocal         = "local"
	StorageLocationObjectStorage = "object_storage"
)

// Chunked upload geometry: 8 MB chunks with a 64 KiB tolerance, 90 minute
// sessions and at most 32 live sessions per user (all shared across instances).
const (
	ChunkSize              int64 = 8 << 20
	ChunkSizeTolerance     int64 = 64 << 10
	ChunkSessionTTL              = 90 * time.Minute
	MaxActiveChunkSessions       = 32
)

// Deletion outbox: 32 jobs per 15 s sweep, a two minute lease and the
// 2^(min(attempts-1, 8)) * 15 s retry backoff.
const (
	DeletionClaimBatch      = 32
	DeletionLease           = 2 * time.Minute
	DeletionBackoffUnit     = 15 * time.Second
	DeletionBackoffMaxShift = 8
)

// Recycle-bin retention sweep: at most 100 candidates per run, oldest trash seal
// first. The retention window itself is not a constant — it comes from the
// assets runtime policy (recycle_bin_retention_days: absent or negative means the
// 30-day default, an explicit 0 disables the sweep).
const ReclaimBatch = 100

// Unreferenced-upload retention sweep: active, reference-free rows older than the
// orphan grace are purged through the existing deletion arbitration. At most 100
// candidates per run, oldest created first. The grace window is a fixed caliber
// here; it is not an assets policy key.
const (
	UnreferencedGrace = 7 * 24 * time.Hour
	UnreferencedBatch = 100
)

// OSS-offload fallback: a 10 GiB local budget, at least 5 GiB free on disk, a
// shared 5 minute / 3 failure breaker that opens for 5 minutes, and a 15 minute
// retention of the local copy after a successful transfer.
const (
	OffloadBudgetBytes int64 = 10 << 30
	MinDiskFreeBytes   int64 = 5 << 30
	OffloadRetention         = 15 * time.Minute
	BreakerWindow            = 5 * time.Minute
	BreakerFailures    int64 = 3
	BreakerOpenFor           = 5 * time.Minute
	OffloadClaimBatch        = 32
	OffloadLease             = 2 * time.Minute
)

// Signed read URLs: the lifetime is not a constant. It comes from the assets
// runtime policy — access_url_ttl_seconds for a browser read, and
// provider_access_url_ttl_seconds for a URL handed to an external provider — and
// is resolved on every sign call. One signing window per quarter of the URL
// lifetime, so every call inside the same window yields byte-identical URLs
// (cacheable) and the descriptor is a deterministic AES-256-GCM seal. A longer
// URL lifetime scales the window with it; the ratio never changes.
const SigningWindowDivisor = 4

// Media probe limits: 20 s budget, 16384 px maximum dimension, a 128 MiB moov
// ceiling, a 32 MiB image ceiling and an 8 MiB head for object-storage rows.
// The object-storage head is the legacy remote probe budget: a faststart moov
// sits in the first 8 MiB; a moov at the tail of a remote video stays unprobed.
// MaxVideoReadBytes bounds the local video read of the backfill (128 MiB, the
// moov ceiling): the probe never loads a whole near-quota object into memory.
const (
	ProbeTimeout            = 20 * time.Second
	MaxDimension            = 16384
	MaxMoovSize       int64 = 128 << 20
	MaxImageBytes     int64 = 32 << 20
	RemoteHeadBytes   int64 = 8 << 20
	MaxVideoReadBytes int64 = 128 << 20
)

// BackfillLeaseTTL is the distributed lease every startup backfill must hold
// before it touches a single row.
const BackfillLeaseTTL = 10 * time.Minute

// Storage migration outbox: 32 jobs per sweep, a two minute lease, five
// automatic retries and the 2^(min(attempts-1, 4)) * 15 s retry backoff.
const (
	MigrationClaimBatch      = 32
	MigrationLease          = 2 * time.Minute
	MigrationMaxRetries     = 5
	MigrationBackoffUnit    = 15 * time.Second
	MigrationBackoffMaxShift = 4
)
