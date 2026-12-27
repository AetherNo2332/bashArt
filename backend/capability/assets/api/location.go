// axis: assets.api.location | root: StorageLocation

package api

import (
	"context"
	"encoding/json"
	"time"
)

// Location scope values recorded on storage_locations.scope. A platform row
// carries owner_id = ""; a user row carries the owning user id.
const (
	LocationScopePlatform = "platform"
	LocationScopeUser     = "user"
)

// StorageLocation is one immutable placement snapshot bound to resources. The
// sealed credential copy lives in the row's value_json and is never surfaced on
// this DTO: a listing or a read model must not expose the secret.
// seam: assets/location / 持久化位置快照行（store 行形状），不出 wire
type StorageLocation struct {
	ID             string
	Scope          string
	OwnerID        string
	Provider       string
	LocationDigest string
	// Bucket is the typed placement fact promoted out of value_json (migration
	// 00096). An empty value degrades to the value_json snapshot on read; a
	// missing bucket is never fabricated.
	Bucket         string
	TestedDigest   string
	TestedAt       time.Time
	Active         bool
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// LocationPublicInfo is the admin read model of one snapshot: the resources
// still bound to it and the history of snapshots sharing its
// (scope, owner_id, provider).
// seam: assets/location / location 管理面读模型（当前无可观察 HTTP 引用），不出 wire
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
// seam: assets/location / 持久化写入端口请求，不出 wire
type UpsertLocationRequest struct {
	Scope             string
	OwnerID           string
	Provider          string
	LocationDigest    string
	ValueJSON         json.RawMessage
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
// seam: assets/location / 连通性测试内部端口入参，不出 wire
type RecordLocationTestRequest struct {
	LocationID   string
	TestedDigest string
	TestedAt     time.Time
}

// LocationFilter narrows the admin location listing. Empty fields match
// everything. Active is "" (any), "active" or "inactive".
// seam: assets/location / 端口过滤参数，不出 wire
type LocationFilter struct {
	Scope    string
	OwnerID  string
	Provider string
	Active   string
}

// LocationPlacement is the non-secret placement facts of the active snapshot a
// new resource binds to. The sealed credential copy stays on the location row;
// only the facts needed to record the resource row leave the snapshot.
// seam: assets/location / store→ingest 放置事实端口，不出 wire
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
// seam: assets/location / 含密封凭据的内部快照，严禁进 wire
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
