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
	QuotaChecker        = api.QuotaChecker
	AssetCatalog        = api.AssetCatalog
	MediaProber         = api.MediaProber
	AdminResources      = api.AdminResources
	Resource            = api.Resource
	UploadRequest       = api.UploadRequest
	ChunkRequest        = api.ChunkRequest
	ChunkState          = api.ChunkState
	Reservation         = api.Reservation
	DeleteResult        = api.DeleteResult
	ResolvedURL         = api.ResolvedURL
	QuotaStatus         = api.QuotaStatus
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
)

// StorageOverLimitGracePeriod is the fixed seven day write grace.
const StorageOverLimitGracePeriod = api.StorageOverLimitGracePeriod

// DefaultStorageGrantBytes is the finite base grant used when a user has no
// positive user_storage_grants row. A zero/missing grant is never unlimited.
const DefaultStorageGrantBytes = api.DefaultStorageGrantBytes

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

// Quota defaults: the daily upload budget and the reservation lifetime.
const (
	DailyUploadBudgetBytes int64 = 20 << 30
	ReservationTTL               = 90 * time.Minute
)

// Deletion outbox: 32 jobs per 15 s sweep, a two minute lease and the
// 2^(min(attempts-1, 8)) * 15 s retry backoff.
const (
	DeletionClaimBatch      = 32
	DeletionLease           = 2 * time.Minute
	DeletionBackoffUnit     = 15 * time.Second
	DeletionBackoffMaxShift = 8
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

// Signed read URLs: one signing window per quarter of the URL lifetime, so every
// call inside the same window yields byte-identical URLs (cacheable) and the
// descriptor is a deterministic AES-256-GCM seal.
const (
	SignedURLTTL         = time.Hour
	SigningWindowDivisor = 4
)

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
