// Package api is the only public surface of capability/assets: the storage and
// media capability of bashArt. It owns object ingest (direct, server-side and
// chunked), storage quota accounting, signed read URLs, deletion arbitration,
// the OSS-offload outbox, media probing and the asset catalog.
//
// The contract is deliberately made of narrow ports (one capability each) plus
// plain value types. Multi-instance state is never a field of an implementation:
// every mutable fact lives behind a port that the composition root injects.
package api

import (
	"context"
	"time"
)

// StorageOverLimitGracePeriod is the fixed write grace after a user first goes
// over their storage grant. Writes stay allowed during the window so the user
// can free space; after it they are refused.
const StorageOverLimitGracePeriod = 7 * 24 * time.Hour

// ResourceManager owns the lifecycle of stored objects: reserve, ingest, delete
// and resolve. Every method is idempotent on (user_id, upload_key) so a retried
// request never creates a second resource or a second session.
type ResourceManager interface {
	// ReserveUpload checks quota and records one reservation before bytes move.
	ReserveUpload(ctx context.Context, req UploadRequest) (Reservation, error)
	// UploadChunk stores one chunk of a chunked upload, opening the session on
	// first use and reusing the existing one for the same (user_id, upload_key).
	UploadChunk(ctx context.Context, req ChunkRequest) (ChunkState, error)
	// CompleteChunk joins the stored chunks, registers the resource and closes
	// the session.
	CompleteChunk(ctx context.Context, req UploadRequest) (Resource, error)
	// RegisterDirect records a resource that the client uploaded straight to
	// object storage.
	RegisterDirect(ctx context.Context, req UploadRequest) (Resource, error)
	// RegisterStore records a resource the server fetched and stored itself.
	RegisterStore(ctx context.Context, req UploadRequest) (Resource, error)
	// DeleteResources arbitrates cross-domain references and deletes physical
	// objects before the database rows.
	DeleteResources(ctx context.Context, userID string, resourceIDs []string) (DeleteResult, error)
	// ResolveURL signs one stable read URL for a resource and mode.
	ResolveURL(ctx context.Context, userID, resourceID, mode string) (ResolvedURL, error)
}

// QuotaChecker answers the two questions every write path asks: how much room is
// left, and may these bytes be written right now.
type QuotaChecker interface {
	// Status reports capacity, reserved and daily usage plus the grace state.
	Status(ctx context.Context, userID string) (QuotaStatus, error)
	// CanWrite returns ErrDailyBudgetExceeded, ErrQuotaExceeded or ErrOverLimit
	// when the write must be refused, and nil when it may proceed.
	CanWrite(ctx context.Context, userID string, size int64) error
}

// AssetCatalog owns the catalog: assets, folders, versions and representations.
// Pin is the read-side check a consumer runs before it commits a reference, so a
// reference can never point at a version that does not exist.
type AssetCatalog interface {
	Create(ctx context.Context, ownerUserID, folderID, name, kind string) (Asset, error)
	Get(ctx context.Context, assetID string) (Asset, error)
	Pin(ctx context.Context, assetID string, version int32) (AssetVersion, error)
}

// MediaProber inspects media bytes with a pure-Go parser (no ffmpeg, no shell).
type MediaProber interface {
	Probe(data []byte) (ProbeInfo, error)
}

// Resource is one row of the resources table.
type Resource struct {
	ID                string
	UserID            string
	Kind              string
	ObjectKey         string
	StoredBytes       int64
	IngestMode        string
	PlaybackStatus    string
	PlaybackObjectKey string
	UploadKey         string
	CreatedAt         time.Time
}

// UploadRequest is the identity of one upload. Mode selects direct, store or
// chunk ingest; the same UploadKey always maps to one resource.
type UploadRequest struct {
	UserID    string
	UploadKey string
	TotalSize int64
	Mode      string
	ObjectKey string
	Kind      string
}

// ChunkRequest carries one chunk. Data is nil on the completing call.
type ChunkRequest struct {
	UserID    string
	UploadKey string
	Index     int32
	TotalSize int64
	Data      []byte
}

// ChunkState is the durable session row plus the parts received so far.
type ChunkState struct {
	SessionID     string
	UserID        string
	UploadKey     string
	TotalSize     int64
	ChunkSize     int64
	Status        string
	Parts         []int32
	ReceivedBytes int64
	ExpiresAt     time.Time
}

// Reservation is one row of upload_reservations: bytes promised but not yet
// materialised as a resource.
type Reservation struct {
	ID        string
	UserID    string
	Size      int64
	Day       string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// DeleteResult reports which resources were removed and which were kept because
// the physical delete failed (their outbox job is now failed and retrying).
type DeleteResult struct {
	Deleted []string
	Failed  []string
}

// ResolvedURL is one signed read URL and the instant it stops working.
type ResolvedURL struct {
	URL       string
	ExpiresAt time.Time
}

// QuotaStatus is the read model of the quota invariant.
type QuotaStatus struct {
	UserID           string
	UsedBytes        int64
	ReservedBytes    int64
	GrantedBytes     int64
	DailyUsedBytes   int64
	DailyBudgetBytes int64
	OverLimitSince   time.Time
	OverLimit        bool
	GraceExpired     bool
}

// Asset is one catalog entry.
type Asset struct {
	ID          string
	OwnerUserID string
	FolderID    string
	Name        string
	Kind        string
	Status      string
	CreatedAt   time.Time
}

// AssetVersion binds one asset version to the resource that stores its bytes.
type AssetVersion struct {
	ID              string
	AssetID         string
	Version         int32
	ResourceID      string
	CreatedAt       time.Time
	Representations []AssetRepresentation
}

// AssetRepresentation is one derivative (thumbnail, playback, preview) of a
// version, each pointing at its own resource.
type AssetRepresentation struct {
	ID             string
	AssetVersionID string
	Kind           string
	ResourceID     string
	CreatedAt      time.Time
}

// AssetFolder is one node of the catalog tree.
type AssetFolder struct {
	ID          string
	OwnerUserID string
	ParentID    string
	Name        string
	CreatedAt   time.Time
}

// ProbeInfo is the media verdict the probe subpackage returns.
type ProbeInfo struct {
	Container      string
	VideoCodec     string
	AudioCodec     string
	Width          int
	Height         int
	DurationMillis int64
	FastStart      bool
	NeedsTranscode bool
}

// DeletionJob is one row of the deletion outbox.
type DeletionJob struct {
	ID             string
	ResourceID     string
	UserID         string
	ObjectKey      string
	Status         string
	Attempts       int
	NextAttemptAt  time.Time
	LastError      string
	LeaseOwner     string
	LeaseExpiresAt time.Time
}

// OffloadJob is one row of the OSS-offload outbox: a local copy waiting for a
// healthy object store, and its cleanup pass after the retention window.
type OffloadJob struct {
	ID             string
	ResourceID     string
	UserID         string
	LocalPath      string
	Status         string
	Attempts       int
	NextAttemptAt  time.Time
	LastError      string
	LeaseOwner     string
	LeaseExpiresAt time.Time
}
