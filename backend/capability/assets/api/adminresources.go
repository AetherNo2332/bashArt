// axis: assets.api.admin-resources | root: AdminResources

package api

import (
	"context"
	"io"
	"time"
)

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
	// AdminSalvage re-seals an upstream object into the asset store and registers
	// it for OwnerUserID under the idempotency ReferenceKey. The actor is the
	// live administrator resolved by the admin gate; it never comes from the
	// request body. Validation fails closed on a non-http(s) scheme, an oversized
	// object, an unknown kind or an empty owner.
	AdminSalvage(ctx context.Context, actor string, req SalvageRequest) (SalvageResult, error)
}

// StorageProbeResult is the admin-facing connection self-check verdict.
// TestedAt stamps the check; Message carries a human-readable verdict when OK
// is false. The probe object is removed on every path, so no test residue
// persists in the backing store.
type StorageProbeResult struct {
	OK       bool      `json:"ok"`
	Message  string    `json:"message"`
	TestedAt time.Time `json:"tested_at"`
	Digest   string    `json:"digest"`
	Bytes    int64     `json:"bytes"`
	// Reason is the machine-readable verdict: StorageProbeOK on a successful
	// round-trip or StorageProbeReadBackMismatch when the read-back bytes
	// differed from the sample. A failed backing store returns a classified
	// error (ErrStorageConnectionFailed), not an OK=false result.
	Reason string `json:"reason"`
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
	UserID   string `json:"user_id,omitempty"`
	Keyword  string `json:"keyword,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Location string `json:"location,omitempty"` // "local" | "object_storage" | ""
	State    string `json:"state,omitempty"`   // "" | ResourceStateActive | ResourceStateTrashed
	// Provider / Bucket narrow by the placement fact derived from the bound
	// storage_locations snapshot; an unbound row keeps its frozen facts as a
	// legacy fallback. Empty matches everything. Status is one of the
	// ResourceStatus* constants.
	Provider string          `json:"provider,omitempty"`
	Bucket   string          `json:"bucket,omitempty"`
	Status   string          `json:"status,omitempty"`
	Scopes   []ResourceScope `json:"scopes,omitempty"`
	Sort     string          `json:"sort,omitempty"`
	Page     int             `json:"page,omitempty"`     // default 1
	PageSize int             `json:"page_size,omitempty"` // default 20, clamp 1..100

	// UserQuery is the free-text account search term. The capability resolves it
	// through the injected directory port into UserIDs (user_id IN (...)); an
	// empty query matches every account. UserIDs is the resolved id list the
	// store filters on; callers only set UserQuery.
	UserQuery string   `json:"user_query,omitempty"`
	UserIDs   []string `json:"user_ids,omitempty"`
}

// AdminResourceItem is one listed resource row plus the read-time display-name
// projection. UserName is empty when the directory port is absent or the
// account is unknown; it never falls back to a fabricated name.
type AdminResourceItem struct {
	Resource
	UserName string `json:"user_name,omitempty"`
}

// AdminResourcePage is one page of the admin resource listing plus its totals.
type AdminResourcePage struct {
	Items    []AdminResourceItem `json:"items"`
	Total    int64               `json:"total"`
	Page     int                 `json:"page"`
	PageSize int                 `json:"page_size"`
}

// AdminStorageStats is the aggregate storage read model for the admin surface.
// Byte breakdowns follow the Q7 admin-OSS parity shape:
//   - LogicalBytes: bytes the resource declares (size_bytes; unknown 0 degrades
//     to StoredBytes, the persisted size).
//   - PhysicalBytes: persisted bytes actually occupying backing storage
//     (SUM(stored_bytes)); LocalBytes/RemoteBytes split PhysicalBytes by the
//     recorded storage location.
//   - ByProvider groups by the provider derived from the bound snapshot; an
//     unbound row falls back to its frozen facts; an empty provider degrades
//     to "local" when the location is local and "remote" otherwise, per the
//     read-model derivation below.
type AdminStorageStats struct {
	TotalResources   int64                `json:"total_resources"`
	TotalStoredBytes int64                `json:"total_stored_bytes"`
	ByKind           []AdminResourceStat  `json:"by_kind"` // Key = kind
	ByLocation       []AdminResourceStat  `json:"by_location"` // Key = storage_location
	// ByProvider groups by the snapshot-derived provider (facts are the legacy
	// fallback for unbound rows); an empty provider degrades to
	// "local"/"remote" from the recorded location. It remains a read-model
	// derivation, not a provider registry.
	ByProvider []AdminResourceStat `json:"by_provider"`
	// ReadyCount mirrors ReadyResources (the ready-status head count).
	ReadyCount         int64           `json:"ready_count"`
	LogicalBytes       int64           `json:"logical_bytes"`
	PhysicalBytes      int64           `json:"physical_bytes"`
	LocalBytes         int64           `json:"local_bytes"`
	RemoteBytes        int64           `json:"remote_bytes"`
	ReadyResources     int64           `json:"ready_resources"`
	UploadingResources int64          `json:"uploading_resources"`
	BlockedResources   int64          `json:"blocked_resources"`
	Offload            OffloadSummary  `json:"offload"`
	Deletion           DeletionSummary `json:"deletion"`
	// PendingOffload / FailedDeletion are kept as legacy wire aliases of the
	// offload/deletion summaries.
	PendingOffload int64 `json:"pending_offload"`
	FailedDeletion int64 `json:"failed_deletion"`
}

// AdminResourceStat is one group of the breakdown: a kind or a storage location.
type AdminResourceStat struct {
	Key         string `json:"key"`
	Resources   int64  `json:"resources"`
	StoredBytes int64  `json:"stored_bytes"`
}

// AdminUserStorageUsage is the read-only per-user storage usage the admin
// overview aggregates. Both figures are aggregated on read from the resources
// rows assets owns; there is no persisted usage or analytics table. A user with
// no active resource contributes no entry rather than a fabricated zero row.
// seam: assets/admin-resources / 按用户用量聚合读模型（端口 map 值），不出 wire
type AdminUserStorageUsage struct {
	// ResourceCount counts the active (not trashed/sealed) resources of the user.
	ResourceCount int64
	// StoredBytes sums persisted bytes (stored_bytes) of those active resources.
	StoredBytes int64
	// LogicalBytes sums the declared visible size of those active resources, the
	// same caliber as AdminStorageStats.LogicalBytes: size_bytes > 0 ? size_bytes
	// : stored_bytes. An unknown size (size_bytes = 0) degrades to StoredBytes.
	LogicalBytes int64
}

// AdminStorageUsageReader is the H-CHANNEL-18 overview read axis over the
// storage facts assets owns. It reads only resources rows; it never joins another
// capability's table, writes no second ledger, and does not resolve account
// identity (that stays in the identity directory port). It is a separate narrow
// interface from AdminResources so the frozen admin read shape stays untouched.
type AdminStorageUsageReader interface {
	// AdminStorageUsageByUserIDs returns the active resource count and persisted
	// / logical bytes for each trimmed, deduplicated, non-empty user id. Requested
	// ids without an active resource are omitted; an empty input returns an empty map.
	AdminStorageUsageByUserIDs(ctx context.Context, userIDs []string) (map[string]AdminUserStorageUsage, error)
}

// JobFilter narrows an outbox admin listing. Status "" matches every job; the
// other values are the outbox row statuses (pending/failed/done/removed). Page
// defaults to 1 and PageSize to 20, clamped to 1..100.
type JobFilter struct {
	Status   string `json:"status,omitempty"`
	Page     int    `json:"page,omitempty"`
	PageSize int    `json:"page_size,omitempty"`
}

// OffloadSummary is the offload-outbox read model: pending/failed counts, the
// pending bytes still occupying local disk, the oldest pending job and the last
// recorded failure cause.
type OffloadSummary struct {
	Pending       int64  `json:"pending"`
	Failed        int64  `json:"failed"`
	PendingBytes  int64  `json:"pending_bytes"`
	OldestPending string `json:"oldest_pending"`
	LastErrorCode string `json:"last_error_code"`
}

// DeletionSummary is the deletion-outbox read model: pending/failed counts, the
// oldest pending job and the last recorded failure cause.
type DeletionSummary struct {
	Pending       int64  `json:"pending"`
	Failed        int64  `json:"failed"`
	OldestPending string `json:"oldest_pending"`
	LastErrorCode string `json:"last_error_code"`
}
