// Package api is the only public surface of capability/assets: the storage and
// media capability of bashArt. It owns object ingest (direct, server-side and
// chunked), signed read URLs, deletion arbitration, the OSS-offload outbox,
// media probing and the asset catalog. Storage quota accounting (grant ledger,
// admission, reservation and used-counter lifecycle) lives in the
// storagequota capability; assets consumes it through the injected StorageQuota
// port. The port's own DTOs mirror the storagequota contract field-by-field;
// assembly maps between them and forwards to the concrete capability (thin
// forward, no second quota rule).
//
// The contract is deliberately made of narrow ports (one capability each) plus
// plain value types. Multi-instance state is never a field of an implementation:
// every mutable fact lives behind a port that the composition root injects.
package api

import (
	"context"
	"io"
	"time"
)

// ResourceManager owns the lifecycle of stored objects: reserve, ingest, delete
// and resolve. Every method is idempotent on (user_id, upload_key) so a retried
// request never creates a second resource or a second session.
type ResourceManager interface {
	// ReserveUpload records the upload admission reservation through the injected
	// storagequota port. It is idempotent on (user_id, upload_key): a live
	// reservation of the same size is returned unchanged, a live reservation of
	// another size is ErrInvalidInput, and an expired one is released and
	// replaced. An upload that already materialised a resource is never reserved
	// again: the zero Reservation (empty ID and Size, UserID/UploadKey set) is
	// returned with nil error.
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

// UserScopeUsage supplies bytes that must be kept out of the account quota net
// caliber: ready resources bound to the caller's own (user-scope) OSS location.
// The resources and storage_locations tables are owned by assets; this narrow
// port keeps the injected storagequota capability from reading another domain's
// tables directly (R6). Q3c wires it to storagequota's UsageExclusion.
type UserScopeUsage interface {
	UserScopeBoundBytes(ctx context.Context, userID string) (int64, error)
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
	// ReadResourceStreamAsAdmin opens a bounded reader for one resource across
	// users. mode is "file" or "playback"; start/length are the requested byte
	// range (length <= 0 means to EOF). The caller owns the returned ReadCloser
	// and must close it. size is the whole object size when known, negative
	// otherwise. A bound backend that cannot stream fails closed as
	// ErrLocationUnavailable; a missing resource is ErrNotFound.
	ReadResourceStreamAsAdmin(ctx context.Context, resourceID, mode string, start, length int64) (Resource, io.ReadCloser, int64, error)
	// ListOffloadJobs applies the outbox filter and returns one ordered page of
	// offload jobs (pending/failed/done/removed/terminal). It is the admin
	// operational read surface for the local-to-remote outbox.
	ListOffloadJobs(ctx context.Context, filter JobFilter) (OffloadJobPage, error)
	// ListDeletionJobs applies the outbox filter and returns one ordered page of
	// deletion jobs (pending/failed/done). It is the admin operational read
	// surface for the deletion outbox.
	ListDeletionJobs(ctx context.Context, filter JobFilter) (DeletionJobPage, error)
}

// MigrationJob is one row of the storage migration outbox: an explicit,
// admin-triggered move of one object from its bound location snapshot to
// another. The resource binding switches only on a successful job; a failed
// job keeps the source binding and records the classified cause.
type MigrationJob struct {
	ID               string
	ResourceID       string
	UserID           string
	SourceLocationID string
	TargetLocationID string
	SourceObjectKey  string
	TargetObjectKey  string
	// Status is one of "pending", "running", "succeeded", "failed".
	Status        string
	Attempts      int
	LastError     string
	LastErrorCode string
	LeaseOwner    string
	LeaseExpiresAt time.Time
	NextAttemptAt  time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	CompletedAt   time.Time
}

// MigrationFilter narrows the migration job listing. Empty fields match every
// job. Page defaults to 1 and PageSize to 20, clamped by the store adapter.
type MigrationFilter struct {
	Status           string
	ResourceID       string
	SourceLocationID string
	TargetLocationID string
	Page             int
	PageSize         int
}

// MigrationPage is one page of migration jobs plus its total.
type MigrationPage struct {
	Items    []MigrationJob
	Total    int64
	Page     int
	PageSize int
}

// MigrationAdmin is the storage-migration operational surface: one ability axis
// (batch move between location snapshots). List/Backfill/Retry are admin
// triggers; DrainMigrations is the worker sweep seam consumed by the assembly
// scheduler. The surface never re-implements the copy, verify or binding switch
// rules owned by the migration invariant.
type MigrationAdmin interface {
	// ListMigrationJobs applies the filter and returns one ordered page.
	ListMigrationJobs(ctx context.Context, filter MigrationFilter) (MigrationPage, error)
	// BackfillMigration enqueues pending jobs for the still-unmigrated
	// candidates of the target location. It only creates jobs; a candidate whose
	// source location cannot be resolved is skipped fail-closed. Returns the
	// number of jobs enqueued and skipped.
	BackfillMigration(ctx context.Context, targetLocationID string, limit int) (enqueued, skipped int, err error)
	// RetryMigration resets one terminal failed job back to pending so the
	// worker can retry it. A job that is absent, pending, running or succeeded
	// is refused with ErrInvalidInput; the source binding is untouched.
	RetryMigration(ctx context.Context, jobID string) error
	// DrainMigrations claims one batch of due jobs for one owner and executes
	// them. It is the worker sweep seam; it returns the number processed.
	DrainMigrations(ctx context.Context, owner string, limit int) (int, error)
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

// Resource lifecycle status values recorded on resources.status (migration
// 00075). ready: committed and usable; uploading: a reservation/session still
// owns the in-flight bytes; blocked: sealed for deletion or owned by a failed
// deletion retry. An unknown fact degrades to ""; the read model must not
// fabricate a status.
const (
	ResourceStatusReady     = "ready"
	ResourceStatusUploading = "uploading"
	ResourceStatusBlocked   = "blocked"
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
	StorageProbeOK                  = "ok"
	StorageProbeReadBackMismatch    = "read_back_mismatch"
	StorageProbeCredentialsInvalid  = "credentials_invalid"
	StorageProbeBucketNotFound      = "bucket_not_found"
	StorageProbeEndpointUnreachable = "endpoint_unreachable"
	// StorageProbeSkipped marks a self-check that does not exercise a remote
	// backing store (for example the local driver): the verdict is not a
	// success or a failure of the remote round-trip.
	StorageProbeSkipped = "skipped"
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
	// Provider / Bucket / Status narrow by the migration 00075 fact columns.
	// Empty matches everything. Status is one of the ResourceStatus* constants.
	Provider string
	Bucket   string
	Status   string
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

// OffloadSummary is the offload-outbox read model: pending/failed counts, the
// pending bytes still occupying local disk, the oldest pending job and the last
// recorded failure cause.
type OffloadSummary struct {
	Pending       int64
	Failed        int64
	PendingBytes  int64
	OldestPending string
	LastErrorCode string
}

// DeletionSummary is the deletion-outbox read model: pending/failed counts, the
// oldest pending job and the last recorded failure cause.
type DeletionSummary struct {
	Pending       int64
	Failed        int64
	OldestPending string
	LastErrorCode string
}

// AdminStorageStats is the aggregate storage read model for the admin surface.
// Byte breakdowns follow the Q7 admin-OSS parity shape:
//   - LogicalBytes: bytes the resource declares (size_bytes; unknown 0 degrades
//     to StoredBytes, the persisted size).
//   - PhysicalBytes: persisted bytes actually occupying backing storage
//     (SUM(stored_bytes)); LocalBytes/RemoteBytes split PhysicalBytes by the
//     recorded storage location.
//   - ByProvider groups by the facts column provider; an empty provider degrades
//     to "local" when the location is local and "remote" otherwise, per the
//     read-model derivation below.
type AdminStorageStats struct {
	TotalResources   int64
	TotalStoredBytes int64
	ByKind           []AdminResourceStat // Key = kind
	ByLocation       []AdminResourceStat // Key = storage_location
	// ByProvider groups by the facts column provider; an empty provider degrades
	// to "local"/"remote" from the recorded location. It remains a read-model
	// derivation, not a provider registry.
	ByProvider []AdminResourceStat
	// ReadyCount mirrors ReadyResources (the ready-status head count).
	ReadyCount         int64
	LogicalBytes       int64
	PhysicalBytes      int64
	LocalBytes         int64
	RemoteBytes        int64
	ReadyResources     int64
	UploadingResources int64
	BlockedResources   int64
	Offload            OffloadSummary
	Deletion           DeletionSummary
	// PendingOffload / FailedDeletion are kept as legacy wire aliases of the
	// offload/deletion summaries.
	PendingOffload int64
	FailedDeletion int64
}

// AdminResourceStat is one group of the breakdown: a kind or a storage location.
type AdminResourceStat struct {
	Key         string
	Resources   int64
	StoredBytes int64
}

// ResourceReference is one durable consumer binding or catalog reference of a
// referenced resource, surfaced for the admin delete arbitration. Title is the
// asset name when the catalog owns the reference; it is empty when only the
// external RefChecker knows about the reference (no title is fabricated).
type ResourceReference struct {
	ResourceID string
	Kind       string
	ID         string
	Title      string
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

	// Fact columns added by migration 00075/00076. They record what the ingest or
	// upload path actually knew: an unknown fact stays empty/0 instead of being
	// inferred. Provider/Bucket/PublicURL are filled by the placement path
	// (storage_locations binding is wired in the B7b batch); until then they
	// degrade on read.
	MimeType     string
	SizeBytes    int64
	Provider     string
	Bucket       string
	PublicURL    string
	Status       string
	StorageLocID string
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
	MimeType  string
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

// DeleteResult reports which resources were removed and which were kept because
// the physical delete failed (their outbox job is now failed and retrying).
// Referenced lists the resources that were skipped because a reference still
// points at them: only the shared resources are left out, every other target
// of the same call is still deleted (the old purge semantics). NotFound lists
// targets that do not exist or do not belong to the caller (never confirmed as
// existing). Outcomes classifies every requested id (deleted / failed /
// referenced / not_found) with a stable reason, in request order.
// QuotaStatus is the read model handed back by the injected storagequota
// port. Fields mirror the storagequota contract; assembly maps the capability's
// own status into this shape.
type QuotaStatus struct {
	UserID           string
	UsedBytes        int64
	ReservedBytes    int64
	EffectiveBytes   int64
	BaseBytes        int64
	DailyUsedBytes   int64
	DailyBudgetBytes int64
	OverLimitSince   time.Time
	OverLimit        bool
	GraceExpired     bool
	ReadOnly         bool
}

// Reservation is one upload admission reservation handed back by the injected
// storagequota port. UploadKey binds it to the upload it was made for; the
// registration path consumes the reservation when the bytes are committed.
type Reservation struct {
	ID        string
	UserID    string
	UploadKey string
	Size      int64
	Day       string
	ExpiresAt time.Time
	CreatedAt time.Time
}

// ReserveRequest is the identity and size of one upload being reserved.
type ReserveRequest struct {
	UserID    string
	UploadKey string
	SizeBytes int64
}

type DeleteResult struct {
	Deleted    []string
	Failed     []string
	Referenced []string
	NotFound   []string
	Outcomes   []ResourceOutcome
	// References carries the consumer detail for the resources that stayed
	// referenced (kind/id/title), capped and totaled by the HTTP surface.
	References []ResourceReference
	// ReferenceTotal is the full count of reference details before the wire
	// cap; the surface keeps the first four for the summary.
	ReferenceTotal int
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
	CreatedAt      time.Time
	UpdatedAt      time.Time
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
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// JobFilter narrows an outbox admin listing. Status "" matches every job; the
// other values are the outbox row statuses (pending/failed/done/removed). Page
// defaults to 1 and PageSize to 20, clamped to 1..100.
type JobFilter struct {
	Status   string
	Page     int
	PageSize int
}

// OffloadJobPage is one page of offload outbox rows plus its total.
type OffloadJobPage struct {
	Items    []OffloadJob
	Total    int64
	Page     int
	PageSize int
}

// DeletionJobPage is one page of deletion outbox rows plus its total.
type DeletionJobPage struct {
	Items    []DeletionJob
	Total    int64
	Page     int
	PageSize int
}

// Location scope values recorded on storage_locations.scope. A platform row
// carries owner_id = ""; a user row carries the owning user id.
const (
	LocationScopePlatform = "platform"
	LocationScopeUser     = "user"
)

// StorageLocation is one immutable placement snapshot bound to resources. The
// sealed credential copy lives in the row's value_json and is never surfaced on
// this DTO: a listing or a read model must not expose the secret.
type StorageLocation struct {
	ID             string
	Scope          string
	OwnerID        string
	Provider       string
	LocationDigest string
	TestedDigest   string
	TestedAt       time.Time
	Active         bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// LocationPublicInfo is the admin read model of one snapshot: the resources
// still bound to it and the history of snapshots sharing its
// (scope, owner_id, provider).
type LocationPublicInfo struct {
	StorageLocation
	ReferencedResourceCount int64
	HistoryCount            int64
}

// UpsertLocationRequest is one placement snapshot to persist. ValueJSON holds
// the opaque placement snapshot (an enc:v1: ciphertext copy when it carries
// credentials); this batch stores it verbatim and never seals or opens it.
// Bucket/Endpoint/PublicBaseURL are the non-secret placement facts recorded
// alongside the snapshot; an unknown fact stays empty rather than fabricated.
// Region/S3Preset/PathStyle/PathPrefix and the delivery policy
// (CDNAuthMode/RequireCDN/AllowPrivateProxy) are non-secret placement facts
// decoded back into the snapshot; they do not recompute any platform rule.
type UpsertLocationRequest struct {
	Scope             string
	OwnerID           string
	Provider          string
	LocationDigest    string
	ValueJSON         string
	Bucket            string
	Endpoint          string
	PublicBaseURL     string
	CDNBaseURL        string
	Region            string
	S3Preset          string
	PathStyle         bool
	PathPrefix        string
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
}

// RecordLocationTestRequest records the digest and instant of the last
// successful connectivity test on an existing snapshot.
type RecordLocationTestRequest struct {
	LocationID   string
	TestedDigest string
	TestedAt     time.Time
}

// LocationFilter narrows the admin location listing. Empty fields match
// everything. Active is "" (any), "active" or "inactive".
type LocationFilter struct {
	Scope    string
	OwnerID  string
	Provider string
	Active   string
}

// LocationPlacement is the non-secret placement facts of the active snapshot a
// new resource binds to. The sealed credential copy stays on the location row;
// only the facts needed to record the resource row leave the snapshot.
type LocationPlacement struct {
	LocationID    string
	Provider      string
	Bucket        string
	Endpoint      string
	PublicBaseURL string
	Region        string
	S3Preset      string
	PathStyle     bool
	PathPrefix    string
}

// LocationSnapshot is the immutable placement snapshot a bound resource carries
// into reads, signed-URLs, deletes and offloads. The sealed credential copy
// rides in Credentials as an enc:v1: token; the capability never opens it, the
// assembly-side backend resolver does. A missing fact stays empty, never fabricated.
type LocationSnapshot struct {
	LocationID    string
	Provider      string
	Active        bool
	Bucket        string
	Endpoint      string
	PublicBaseURL string
	// CDNBaseURL is the public CDN base the placement is fronted by; when
	// empty the read exit falls back to the origin (unless RequireCDN is set).
	CDNBaseURL  string
	Credentials string
	// Region/S3Preset/PathStyle/PathPrefix are the non-secret S3-compatible
	// placement facts decoded from the snapshot; they mirror the persisted
	// driver block without recomputing a preset or endpoint rule.
	Region     string
	S3Preset   string
	PathStyle  bool
	PathPrefix string
	// Delivery policy carried by the snapshot: CDNAuthMode is "" / public /
	// qiniu; RequireCDN forbids an origin fallback; AllowPrivateProxy opens the
	// private-origin proxy read path. These are read-exit facts, not storage
	// form fields.
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
}

// LocationBackend is the resolved object-storage backend that owns the bytes of
// one resource. Objects is nil only for a legacy resource that carried no
// placement facts: the caller then keeps its existing current-default path,
// never silently reassigns the row to another provider. Bucket/Endpoint/CDNBaseURL
// are the non-secret placement facts the bound snapshot recorded; CDNBaseURL is
// empty when the bound snapshot no longer matches the active platform placement
// (the read falls back to the origin).
type LocationBackend struct {
	Objects    Objects
	Bucket     string
	Endpoint   string
	CDNBaseURL string
	// Provider and delivery policy are the read-exit facts decoded from the
	// bound snapshot. CDNAuthMode is "" / public / qiniu; RequireCDN forbids an
	// origin fallback; AllowPrivateProxy opens the private-origin proxy read.
	Provider          string
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
	// Legacy marks an unbound resource that recorded no placement facts: its
	// bytes are served from the existing current default and the fact is
	// reported, never fabricated as a bound snapshot.
	Legacy bool
}

// LocationAdmin owns the immutable placement snapshots: upsert (idempotent on
// digest), activate/deactivate, connectivity-test recording, reference
// counting and the legacy placement fallback lookup. One capability axis:
// where a resource's bytes live. Reads resolve through the snapshot bound to
// the resource, not through the current live configuration.
type LocationAdmin interface {
	// UpsertLocation persists one snapshot. The same (scope, owner, provider,
	// digest) row is reused idempotently; a new digest activated here deactivates
	// every previous active row of the same (scope, owner, provider) without
	// deleting it. A replay of the same digest refreshes the stored snapshot in
	// place on the same row ID (credential rotation never opens a second location).
	UpsertLocation(ctx context.Context, req UpsertLocationRequest) (StorageLocation, error)
	// ActivateLocation activates one snapshot and deactivates its siblings under
	// the same (scope, owner, provider). A missing row is ErrNotFound.
	ActivateLocation(ctx context.Context, locationID string) error
	// DeactivateLocation marks one snapshot inactive. A row still referenced by a
	// resource is refused with ErrLocationInUse: a referenced snapshot can only
	// be deactivated after every resource moves off it; the row is never deleted.
	DeactivateLocation(ctx context.Context, locationID string) error
	// RecordLocationTest stamps the tested digest/instant of an existing snapshot.
	// A missing row is ErrNotFound.
	RecordLocationTest(ctx context.Context, req RecordLocationTestRequest) error
	// ListLocations applies the filter and returns the snapshots, newest first.
	ListLocations(ctx context.Context, filter LocationFilter) ([]LocationPublicInfo, error)
	// ReferencedResourceCount counts the resources bound to one snapshot.
	ReferencedResourceCount(ctx context.Context, locationID string) (int64, error)
	// ResolveLocationByID reads one snapshot by identity. A missing row is
	// ErrNotFound.
	ResolveLocationByID(ctx context.Context, locationID string) (StorageLocation, error)
	// FindLegacyLocationByPlacement resolves an unbound legacy resource by its
	// recorded provider/endpoint/bucket facts. It returns ErrNotFound when no
	// snapshot matches; the caller marks the resource legacy instead of
	// fabricating a location.
	FindLegacyLocationByPlacement(ctx context.Context, provider, endpoint, bucket string) (StorageLocation, error)
	// ActivePlatformLocation reads the single active platform snapshot a new
	// resource binds to. A missing active location returns ok=false: the resource
	// stays unbound and the legacy read path keeps its existing behaviour.
	ActivePlatformLocation(ctx context.Context) (LocationPlacement, bool, error)
	// ResolveSnapshotByID reads one snapshot with its decoded placement facts and
	// sealed credential copy. A missing row is ErrNotFound.
	ResolveSnapshotByID(ctx context.Context, locationID string) (LocationSnapshot, error)
	// FindLegacySnapshotByPlacement resolves an unbound legacy resource by its
	// recorded provider/endpoint/bucket facts, returning the snapshot facts and
	// sealed credential copy. ErrNotFound when no snapshot matches.
	FindLegacySnapshotByPlacement(ctx context.Context, provider, endpoint, bucket string) (LocationSnapshot, error)
	// ActivePlatformSnapshot reads the single active platform snapshot with its
	// decoded facts and sealed credential copy. A missing active location returns
	// ok=false.
	ActivePlatformSnapshot(ctx context.Context) (LocationSnapshot, bool, error)
}

// User OSS provider vocabulary. local is a platform-side placement, never a
// user choice, and is absent from the user_oss_settings CHECK constraint.
const (
	UserOSSProviderAliyun     = "aliyun"
	UserOSSProviderTencent    = "tencent"
	UserOSSProviderQiniu      = "qiniu"
	UserOSSProviderVolcengine = "volcengine"
	UserOSSProviderS3         = "s3"
)

// UserOSSConfig is the masked read model of one user's own OSS setting. The
// secret access key never leaves the capability; only whether a credential is
// configured is reported.
type UserOSSConfig struct {
	Provider             string
	Enabled              bool
	Bucket               string
	Endpoint             string
	Region               string
	PathPrefix           string
	PublicBaseURL        string
	CDNBaseURL           string
	S3Preset             string
	PathStyle            bool
	CredentialConfigured bool
	LocationID           string
	Version              int32
	CreatedAt            time.Time
}

// UserOSSVersionMeta is the non-secret history record of one saved revision.
type UserOSSVersionMeta struct {
	Version    int32
	Provider   string
	Enabled    bool
	LocationID string
	CreatedAt  time.Time
}

// UserOSSSettingsView is the current effective masked config plus the revision
// history. Config is nil when the user never saved a setting.
type UserOSSSettingsView struct {
	Config  *UserOSSConfig
	History []UserOSSVersionMeta
}

// SaveUserOSSRequest is the user OSS save body. AccessKeyID/SecretAccessKey are
// the credentials to seal; leaving both empty preserves the sealed credential
// carried by the latest revision. SessionToken is an optional STS token.
type SaveUserOSSRequest struct {
	Provider        string
	Enabled         bool
	Bucket          string
	Endpoint        string
	Region          string
	PathPrefix      string
	PublicBaseURL   string
	CDNBaseURL      string
	S3Preset        string
	PathStyle       bool
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

// UserOSSTestResult is the connectivity self-check verdict of the saved config.
// Reason carries the stable machine-readable verdict (StorageProbeOK /
// StorageProbeCredentialsInvalid / ...); a backing-store failure surfaces as a
// classified error, not an OK=false result.
type UserOSSTestResult struct {
	OK       bool
	Message  string
	Reason   string
	TestedAt time.Time
}

// UserOSSSetting is the persisted append-only version row. Each save inserts a
// new row; existing rows are never updated or deleted. A resource bound to an
// older revision keeps resolving against that revision's snapshot.
type UserOSSSetting struct {
	ID             string
	UserID         string
	Version        int32
	Provider       string
	Enabled        bool
	LocationID     string
	CredentialsEnc string
	CreatedAt      time.Time
}

// Write route targets selected by the routing decision for a new resource.
const (
	RouteTargetUserOSS  = "user_oss"
	RouteTargetPlatform = "platform"
	RouteTargetLocal    = "local"
)

// RouteDecision is where a new resource's bytes are written. Snapshot carries
// the resolved placement facts for the user OSS or platform target; it is the
// zero value for local.
type RouteDecision struct {
	Target   string
	Snapshot LocationSnapshot
}
