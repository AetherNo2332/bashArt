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

// DefaultStorageGrantBytes is the finite base grant of a user with no positive
// user_storage_grants row. A zero/missing grant is NOT unlimited: the quota
// rule always applies a concrete capacity. A positive grant row replaces this
// default and GrantStorage(0) resets the user to it. The value mirrors the
// legacy default StoredFileGB=20 so a fresh account can still upload while
// policies are not yet injected; lead wiring can later replace it with a
// policy-provided base.
const DefaultStorageGrantBytes int64 = 20 << 30

// ResourceManager owns the lifecycle of stored objects: reserve, ingest, delete
// and resolve. Every method is idempotent on (user_id, upload_key) so a retried
// request never creates a second resource or a second session.
type ResourceManager interface {
	// ReserveUpload checks quota and records one reservation before bytes move.
	// It is idempotent on (user_id, upload_key): a live reservation of the same
	// size is returned unchanged, a live reservation of another size is
	// ErrInvalidInput, and an expired one is released and replaced. An upload
	// that already materialised a resource is never reserved again: the zero
	// Reservation (empty ID and Size, UserID/UploadKey set) is returned with nil
	// error. Registration consumes the reservation in the same transaction that
	// inserts the resource.
	ReserveUpload(ctx context.Context, req UploadRequest) (Reservation, error)
	// ReleaseUpload releases the reservation of an upload that will not be
	// completed (cancel, failure, expiry sweep), restoring its share of the
	// daily budget. Releasing an absent reservation is a no-op.
	ReleaseUpload(ctx context.Context, userID, uploadKey string) error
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
	// Resource reads one resource owned by userID. A foreign resource and a
	// missing one are both ErrNotFound: the capability never confirms that
	// another user's resource exists. The row is written only after its bytes
	// were committed, so a returned row is ready; the caller compares Kind.
	Resource(ctx context.Context, userID, resourceID string) (Resource, error)
	// PutBytes stores server-supplied bytes and registers their resource (task
	// result persistence, media recovery). It is the server-side bytes entry:
	// nothing is written until admission passes, then the object is stored and
	// the resource row, used bytes and reservation consumption commit together.
	// It is idempotent on (user_id, upload_key): an existing resource is
	// returned without rewriting the object or charging again. UserID,
	// UploadKey and data must be non-empty; TotalSize is 0 (inferred from data)
	// or exactly len(data); Kind defaults to "file".
	PutBytes(ctx context.Context, req UploadRequest, data []byte) (Resource, error)
	// DeleteResources arbitrates cross-domain references and deletes physical
	// objects before the database rows.
	DeleteResources(ctx context.Context, userID string, resourceIDs []string) (DeleteResult, error)
	// ResolveURL signs one stable read URL for a resource and mode.
	ResolveURL(ctx context.Context, userID, resourceID, mode string) (ResolvedURL, error)
	// ListResources applies the resource filter and returns one ordered page.
	// The caller-facing HTTP surface always binds UserID to the resolved caller
	// (foreign scope is refused); the admin surface may leave it empty to span
	// owners. State selects active, trashed or all rows; every Scopes entry must
	// match one opaque ownership binding of the resource.
	ListResources(ctx context.Context, filter AdminResourceFilter) (AdminResourcePage, error)
	// TrashResources moves owned, unreferenced resources into the recycle bin
	// (soft delete). The row and its bytes stay, quota usage stays charged and
	// the resource is sealed so no new reference can be acquired. A referenced
	// resource is reported in TrashResult.Referenced and left untouched. Only a
	// real hard delete reclaims usage and the stored bytes.
	TrashResources(ctx context.Context, userID string, resourceIDs []string) (TrashResult, error)
	// RestoreResources clears the trash seal of owned resources. A resource
	// whose hard delete failed is still owned by the deletion outbox and is
	// reported Failed with reason deletion_pending instead of being restored.
	RestoreResources(ctx context.Context, userID string, resourceIDs []string) (RestoreResult, error)
	// BindResourceScope records one opaque ownership scope (for example the
	// "project" or "canvas" key chosen by the calling domain) on an owned,
	// active resource. It is idempotent. A scope binding is an ownership index,
	// not a content reference: it never blocks trash/purge and is removed with
	// the resource row when the resource is actually deleted. It is stored in
	// the capability's durable reference ledger under the reserved "scope:"
	// kind/ref_id namespace, which consumer ref ids must not reuse.
	BindResourceScope(ctx context.Context, userID, resourceID string, scope ResourceScope) error
	// UnbindResourceScope removes one ownership scope binding of an owned
	// resource. A missing binding is a no-op; a foreign resource is ErrNotFound.
	UnbindResourceScope(ctx context.Context, userID, resourceID string, scope ResourceScope) error
}

// ResourceReader returns the stored bytes of one owner-scoped resource no
// matter where the storage layer keeps them. The resource row's
// StorageLocation is authoritative: "local" (or the empty zero value) reads
// through the local port and "object_storage" reads through the object-storage
// port. A missing or foreign resource is ErrNotFound. An unknown storage
// location or a failed backing read is ErrStoreUnavailable: the reader never
// falls back to another location or to another owner's bytes.
type ResourceReader interface {
	ReadResource(ctx context.Context, userID, resourceID string) ([]byte, error)
}

// QuotaChecker answers the question every write path asks (may these bytes be
// written right now), reports the quota read model, and owns the one write path
// to user_storage_grants: GrantStorage.
type QuotaChecker interface {
	// Status reports capacity, reserved and daily usage plus the grace state.
	Status(ctx context.Context, userID string) (QuotaStatus, error)
	// CanWrite returns ErrDailyBudgetExceeded, ErrQuotaExceeded or ErrOverLimit
	// when the write must be refused, and nil when it may proceed. size is the
	// number of bytes about to be added; size 0 asks whether the account is
	// currently writable without adding anything (ingest uses it when the
	// upload's own live reservation already covers the bytes, which are already
	// counted in reserved and the daily usage).
	CanWrite(ctx context.Context, userID string, size int64) error
	// GrantStorage sets the user's storage grant in bytes (>= 0). It is the
	// only write path to user_storage_grants: a positive value replaces the
	// default base grant, zero resets the user to the default. Raising the
	// grant above current usage clears over_limit_since; lowering it below
	// usage starts the grace clock when none was running yet.
	GrantStorage(ctx context.Context, userID string, grantedBytes int64) error
}

// AssetCatalog owns the catalog: assets, folders, versions and representations.
// Pin is the read-side check a consumer runs before it commits a reference, so a
// reference can never point at a version that does not exist. Every read and
// write is owner scoped: a foreign asset, folder or version is reported as
// ErrNotFound and never confirmed to exist. AddVersion assigns the next version
// number of the asset (1, 2, ...) and AddRepresentation attaches a derivative
// resource to an existing version of an asset the caller owns.
type AssetCatalog interface {
	Create(ctx context.Context, ownerUserID, folderID, name, kind string) (Asset, error)
	CreateFolder(ctx context.Context, ownerUserID, parentID, name string) (AssetFolder, error)
	Get(ctx context.Context, ownerUserID, assetID string) (Asset, error)
	// AddVersion appends the next version of an asset the caller owns, binding it
	// to one resource of the same owner. The assigned Version is the current
	// maximum + 1.
	AddVersion(ctx context.Context, ownerUserID, assetID, resourceID string) (AssetVersion, error)
	// AddRepresentation appends one derivative (thumbnail, playback, preview)
	// resource to a version whose asset belongs to the caller.
	AddRepresentation(ctx context.Context, ownerUserID, versionID, kind, resourceID string) (AssetRepresentation, error)
	Pin(ctx context.Context, ownerUserID, assetID string, version int32) (AssetVersion, error)
	// ListFolders returns one ordered page of the owner's catalog folders. The
	// listing is always owner scoped: a foreign folder is never returned, and an
	// empty owner or unknown sort is ErrInvalidInput.
	ListFolders(ctx context.Context, ownerUserID string, filter AssetFolderFilter) (AssetFolderPage, error)
}

// MediaProber inspects media bytes with a pure-Go parser (no ffmpeg, no shell).
type MediaProber interface {
	Probe(data []byte) (ProbeInfo, error)
}

// AdminResources is the administrative storage-management surface: cross-user
// resource listing, aggregate storage statistics and an administrator delete
// that resolves resources by ID and runs the existing deletion arbitration.
// The surface carries no per-user ownership rule of its own; the capability's
// arbitration still decides which referenced or sealed resources stay.
type AdminResources interface {
	// ListResources applies the filter and returns one ordered page.
	ListResources(ctx context.Context, filter AdminResourceFilter) (AdminResourcePage, error)
	// StorageStats returns the aggregate resource and outbox counters.
	StorageStats(ctx context.Context) (AdminStorageStats, error)
	// DeleteResourcesAsAdmin resolves each ID across users and arbitrates the
	// delete. A referenced resource stays in Result.Referenced; a missing or
	// physically undeletable resource lands in Result.Failed. An empty input is
	// ErrInvalidInput.
	DeleteResourcesAsAdmin(ctx context.Context, resourceIDs []string) (DeleteResult, error)
	// TestPlatformStorage exercises one write → read-back → delete cycle over
	// the active backing store and reports the probe verdict. The probe object
	// and its verdict are not persisted; the verdict only reports round-trip
	// health. A backing-store failure surfaces as a classified error.
	TestPlatformStorage(ctx context.Context) (StorageProbeResult, error)
	// ReadResourceAsAdmin returns one resource across users and its stored bytes.
	// The location rule mirrors ResourceReader: "local" reads through the local
	// port, "object_storage" through the object-storage port; an unknown location
	// or a failed backing read is ErrStoreUnavailable. A missing resource is
	// ErrNotFound.
	ReadResourceAsAdmin(ctx context.Context, resourceID string) (Resource, []byte, error)
}

// StorageProbeResult is the admin-facing connection self-check verdict.
// TestedAt stamps the check; Message carries a human-readable verdict when OK
// is false. The probe object is removed on every path, so no test residue
// persists in the backing store.
type StorageProbeResult struct {
	OK       bool
	Message  string
	TestedAt time.Time
	Digest   string
	Bytes    int64
	// Reason is the machine-readable verdict: StorageProbeOK on a successful
	// round-trip or StorageProbeReadBackMismatch when the read-back bytes
	// differed from the sample. A failed backing store returns a classified
	// error (ErrStorageConnectionFailed), not an OK=false result.
	Reason string
}

// Resource listing state values accepted by AdminResourceFilter.State.
const (
	ResourceStateActive  = "active"
	ResourceStateTrashed = "trashed"
)

// Resource listing sort values. Empty selects SortCreatedAtDesc.
const (
	SortCreatedAtDesc   = "created_at_desc"
	SortCreatedAtAsc    = "created_at_asc"
	SortStoredBytesDesc = "stored_bytes_desc"
	SortStoredBytesAsc  = "stored_bytes_asc"
	SortNameAsc         = "name_asc"
	SortNameDesc        = "name_desc"
)

// ResourceOutcome classifies one requested resource in a delete, trash or
// restore call. Outcome is one of the Outcome* constants; Reason is a stable
// machine-readable cause code ("" for a plain success).
type ResourceOutcome struct {
	ResourceID string
	Outcome    string
	Reason     string
}

// Outcome values of ResourceOutcome.Outcome.
const (
	OutcomeDeleted    = "deleted"
	OutcomeTrashed    = "trashed"
	OutcomeRestored   = "restored"
	OutcomeFailed     = "failed"
	OutcomeReferenced = "referenced"
	OutcomeNotFound   = "not_found"
)

// Reason values of ResourceOutcome.Reason and of ErrDeletionPending. They are
// stable wire tokens; callers branch on them, never on an error string.
const (
	ReasonReferenced         = "referenced"
	ReasonNotFound           = "not_found"
	ReasonDeleteFailed       = "delete_failed"
	ReasonDeleteCommitFailed = "delete_commit_failed"
	ReasonDeletionPending    = "deletion_pending"
	ReasonAlreadyTrashed     = "already_trashed"
	ReasonAlreadyActive      = "already_active"
)

// Storage probe verdict reasons carried by StorageProbeResult.Reason.
const (
	StorageProbeOK               = "ok"
	StorageProbeReadBackMismatch = "read_back_mismatch"
)

// AdminResourceFilter narrows the caller-facing or admin resource listing.
// Empty fields match everything. Keyword matches the resource id or object key
// as a substring. State is "" (any row), ResourceStateActive or
// ResourceStateTrashed. Scopes requires every entry to match one ownership
// scope binding of the resource; each ResourceScope is an opaque (Type, ID)
// pair chosen by the calling domain, so assets never interprets a project or
// canvas. Sort is one of the Sort* constants (empty means SortCreatedAtDesc).
// Page defaults to 1 and PageSize to 20, clamped to 1..100.
type AdminResourceFilter struct {
	UserID   string
	Keyword  string
	Kind     string
	Location string // "local" | "object_storage" | ""
	State    string // "" | ResourceStateActive | ResourceStateTrashed
	Scopes   []ResourceScope
	Sort     string
	Page     int // default 1
	PageSize int // default 20, clamp 1..100
}

// ResourceScope is one opaque ownership scope of a resource. Type names the
// scope dimension (for example "project" or "canvas") and ID the owning
// domain's identifier. assets validates only the token shape (Type
// [a-z0-9_-]{1,32}, ID [A-Za-z0-9._-]{1,128}); the meaning belongs to the
// calling domain.
type ResourceScope struct {
	Type string
	ID   string
}

// AdminResourcePage is one page of the admin resource listing plus its totals.
type AdminResourcePage struct {
	Items    []Resource
	Total    int64
	Page     int
	PageSize int
}

// AssetFolderFilter narrows the owner-scoped catalog folder listing.
// OwnerUserID is required and always supplied by the capability (the HTTP
// surface passes the resolved caller). ParentID restricts to the direct
// children of one folder when non-empty; RootOnly restricts to top-level
// folders (ParentID must be empty). Keyword matches Name as a substring. Sort
// is one of SortCreatedAtDesc (default), SortCreatedAtAsc, SortNameAsc or
// SortNameDesc. Page defaults to 1 and PageSize to 20, clamped to 1..100.
type AssetFolderFilter struct {
	OwnerUserID string
	ParentID    string
	RootOnly    bool
	Keyword     string
	Sort        string
	Page        int
	PageSize    int
}

// AssetFolderPage is one page of the owner's catalog folders plus its total.
type AssetFolderPage struct {
	Items    []AssetFolder
	Total    int64
	Page     int
	PageSize int
}

// AdminStorageStats is the aggregate storage read model for the admin surface.
type AdminStorageStats struct {
	TotalResources   int64
	TotalStoredBytes int64
	ByKind           []AdminResourceStat // Key = kind
	ByLocation       []AdminResourceStat // Key = storage_location
	PendingOffload   int64               // offload outbox pending+failed rows
	FailedDeletion   int64               // deletion outbox failed rows
}

// AdminResourceStat is one group of the breakdown: a kind or a storage location.
type AdminResourceStat struct {
	Key         string
	Resources   int64
	StoredBytes int64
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

	// StorageLocation is "local" for a resource whose bytes live in the local
	// fallback store and "object_storage" once a successful offload switched it.
	// The storage location values are exposed as constants by the assets root
	// package (the api symbol budget is reserved for the contract types).
	StorageLocation string

	// Probe verdict persisted by the probe subpackage / the BackfillProbe sweep.
	// ProbedAt is zero while the row has not been probed yet; ProbeError records
	// the reason a probe failed so the backfill does not retry forever.
	Container      string
	VideoCodec     string
	AudioCodec     string
	Width          int
	Height         int
	DurationMillis int64
	FastStart      bool
	NeedsTranscode bool
	ProbedAt       time.Time
	ProbeError     string

	// TrashedAt is the instant the resource entered the recycle bin (soft
	// delete). Zero while the resource is active. Trashing does not reclaim
	// usage; only a hard delete does.
	TrashedAt time.Time
	// DeletionPending reports that a failed deletion outbox job still owns this
	// row: it is sealed for cleanup and cannot be restored until the retry
	// completes. DeletionError carries the last recorded failure cause.
	DeletionPending bool
	DeletionError   string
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
// PartSizes is the byte length of each received part (keyed by index), so a
// re-upload of one index replaces its previous length: ReceivedBytes always
// equals the sum of the lengths currently stored.
type ChunkState struct {
	SessionID     string
	UserID        string
	UploadKey     string
	TotalSize     int64
	ChunkSize     int64
	Status        string
	Parts         []int32
	PartSizes     map[int32]int64
	ReceivedBytes int64
	ExpiresAt     time.Time
}

// Reservation is one row of upload_reservations: bytes promised but not yet
// materialised as a resource. UploadKey binds it to the upload it was made
// for; the registration transaction deletes that row when the resource lands.
type Reservation struct {
	ID        string
	UserID    string
	UploadKey string
	Size      int64
	Day       string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// DeleteResult reports which resources were removed and which were kept because
// the physical delete failed (their outbox job is now failed and retrying).
// Referenced lists the resources that were skipped because a reference still
// points at them: only the shared resources are left out, every other target
// of the same call is still deleted (the old purge semantics). NotFound lists
// targets that do not exist or do not belong to the caller (never confirmed as
// existing). Outcomes classifies every requested id (deleted / failed /
// referenced / not_found) with a stable reason, in request order.
type DeleteResult struct {
	Deleted    []string
	Failed     []string
	Referenced []string
	NotFound   []string
	Outcomes   []ResourceOutcome
}

// TrashResult is the classified outcome of moving resources into the recycle
// bin. Trashed lists resources whose row now carries the trash seal; Failed
// lists resources already owned by a failed deletion retry; Referenced lists
// resources left active because a reference still points at them; NotFound
// lists missing or foreign ids. Outcomes classifies every requested id in
// request order.
type TrashResult struct {
	Trashed    []string
	Failed     []string
	Referenced []string
	NotFound   []string
	Outcomes   []ResourceOutcome
}

// RestoreResult is the classified outcome of restoring resources from the
// recycle bin. Restored lists resources that are active again (restoring an
// already active resource is an idempotent restore); Failed lists resources
// whose hard delete failed and is owned by the deletion outbox; NotFound lists
// missing or foreign ids. Outcomes classifies every requested id in request
// order.
type RestoreResult struct {
	Restored []string
	Failed   []string
	NotFound []string
	Outcomes []ResourceOutcome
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
	Size           int64
	Status         string
	Attempts       int
	NextAttemptAt  time.Time
	LastError      string
	LeaseOwner     string
	LeaseExpiresAt time.Time
}
