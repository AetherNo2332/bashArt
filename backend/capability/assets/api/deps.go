// axis: none

package api

import (
	"context"
	"io"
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

// ObjectsStream is the streaming-read extension an object backend may
// implement alongside Objects. The []byte whole-object port stays intact
// (Q11): streaming is an additive seam, not a rewrite of Read/ReadHead.
//
// ReadStream opens a bounded reader for the object byte range [start,
// start+length). length <= 0 means read from start to EOF. The caller owns the
// returned io.ReadCloser and must close it. size is the whole object size when
// known; it is negative when the backend cannot report it without a second
// round trip. A range outside the object is reported as an unsatisfiable
// classified error, never as an empty silent success.
type ObjectsStream interface {
	ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error)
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

// StorageQuota is the narrow storage-quota port the assets capability consumes.
// Its DTOs mirror the storagequota contract field-by-field; assembly maps the
// concrete capability's own values into these shapes and forwards to it. assets
// keeps no second quota rule, grant ledger, reservation or used counter.
type StorageQuota interface {
	// Status reports the current quota read model for one account.
	Status(ctx context.Context, userID string) (QuotaStatus, error)
	// ReserveUpload checks quota and records one reservation before bytes move.
	// It is idempotent on (user_id, upload_key).
	ReserveUpload(ctx context.Context, req ReserveRequest) (Reservation, error)
	// ReleaseUpload releases the reservation of an upload that will not be
	// completed (cancel, failure, expiry sweep). Releasing an absent reservation
	// is a no-op.
	ReleaseUpload(ctx context.Context, userID, uploadKey string) error
	// CommitUpload consumes the live reservation of (user_id, upload_key) and
	// adds sizeBytes to the committed used counter.
	CommitUpload(ctx context.Context, userID, uploadKey string, sizeBytes int64) error
	// ReclaimUsed subtracts sizeBytes reclaimed by a committed resource being
	// deleted. The subtraction is clamped at zero on the quota side.
	ReclaimUsed(ctx context.Context, userID string, sizeBytes int64) error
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
	// AdminStorageUsageByUserIDs aggregates the active resource count and
	// persisted / logical bytes per user for the overview read model. Ids without
	// an active resource are omitted; an empty input returns an empty map.
	AdminStorageUsageByUserIDs(ctx context.Context, userIDs []string) (map[string]AdminUserStorageUsage, error)
	// DeleteResourceRow removes one resource row. The used-counter reclaim and
	// grace-clock clear belong to the injected storagequota capability; this
	// row port only owns the resources table. A missing row is a no-op.
	DeleteResourceRow(ctx context.Context, resourceID string) error
	// DeleteResourceRowThen is DeleteResourceRow with a governance callback run
	// last inside the same transaction. A missing row is a no-op and runs no
	// callback; a callback error rolls the row deletion back.
	DeleteResourceRowThen(ctx context.Context, resourceID string, then func(tx.Tx) error) error
	// RestoreResource clears the trash seal of one owned resource in a
	// transaction after verifying the row still exists and no failed/pending
	// deletion outbox job owns it. A missing/foreign row is ErrNotFound; a row
	// owned by the deletion outbox is ErrDeletionPending.
	RestoreResource(ctx context.Context, ownerUserID, resourceID string) error
	// ListUnreferencedCandidates returns up to limit active (not trashed, not
	// blocked) resources with an object key, committed at or before cutoff and
	// carrying no durable reference (ledger binding, scope binding or catalog
	// reference). It is the unreferenced-upload retention sweep's candidate list;
	// the deletion arbitration re-checks references inside its own transaction.
	ListUnreferencedCandidates(ctx context.Context, cutoff time.Time, limit int) ([]Resource, error)
	// ListReclaimCandidates returns up to limit recycle-bin resources whose trash
	// seal is at or before cutoff, ordered by trash seal then id ascending. The
	// cutoff is inclusive. A row a pending/failed deletion outbox job still owns
	// is not returned: the outbox retry sweep owns it.
	ListReclaimCandidates(ctx context.Context, cutoff time.Time, limit int) ([]Resource, error)
	// CommitResource inserts the resource row. The used-counter move and the
	// reservation consumption belong to the injected storagequota capability,
	// called after the row lands. A unique (user_id, upload_key) conflict leaves
	// the resources table untouched.
	CommitResource(ctx context.Context, r Resource, now time.Time) error
	// UserScopeBoundBytes sums the ready resources bound to the caller's own
	// (user-scope) OSS location: the resources and storage_locations tables are
	// assets-owned, so this read never touches the quota tables. It feeds the
	// storagequota net-caliber exclusion.
	UserScopeBoundBytes(ctx context.Context, userID string) (int64, error)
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
	// ReferenceDetails returns the capability's own durable bindings and catalog
	// references of one resource: ledger rows (excluding scope: index rows),
	// asset versions and representations. External refs reported by the
	// RefChecker have no local detail and are not listed here.
	ReferenceDetails(ctx context.Context, resourceID string) ([]ResourceReference, error)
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
	// ListDeletionJobs applies the outbox filter (status, pagination) and returns
	// one ordered page for the admin operational read surface. An empty result is
	// a non-nil empty slice.
	ListDeletionJobs(ctx context.Context, filter JobFilter) (DeletionJobPage, error)

	// offload outbox
	EnqueueOffloadJob(ctx context.Context, job OffloadJob) error
	ClaimOffloadJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]OffloadJob, error)
	FinishOffloadJob(ctx context.Context, id, status, lastError string, attempts int, next time.Time) error
	// ListOffloadJobs applies the outbox filter (status, pagination) and returns
	// one ordered page for the admin operational read surface. An empty result is
	// a non-nil empty slice.
	ListOffloadJobs(ctx context.Context, filter JobFilter) (OffloadJobPage, error)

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

	// User OSS settings: append-only version rows. The latest row is the active
	// configuration; ListUserOSSSettings returns every revision newest first.
	LatestUserOSSSetting(ctx context.Context, userID string) (UserOSSSetting, error)
	ListUserOSSSettings(ctx context.Context, userID string) ([]UserOSSSetting, error)
	// InsertUserOSSSetting appends one revision. It returns the persisted row
	// with its assigned version; existing rows are never updated or deleted.
	InsertUserOSSSetting(ctx context.Context, setting UserOSSSetting) (UserOSSSetting, error)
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

// UserSummary is the read-only account identity projection the admin resource
// listing resolves in one batch. A missing account leaves the map entry absent;
// the caller falls back to the user_id rather than fabricating a display name.
type UserSummary struct {
	UserName    string
	DisplayName string
	Email       string
}

// UserDirectory is the read-only account-directory narrow port. assets never
// reads the account table itself or joins users in SQL: BatchByIDs projects one
// batch of ids, SearchIDs resolves a free-text admin query to a bounded id
// list. The port is optional (nil = degrade to user_id only); a directory read
// failure fails the listing rather than serving a fabricated name.
type UserDirectory interface {
	BatchByIDs(ctx context.Context, ids []string) (map[string]UserSummary, error)
	SearchIDs(ctx context.Context, query string, limit int) ([]string, error)
}

// RemoteFetcher is the outbound media fetch port the admin salvage path uses
// to copy an upstream object into the asset store. The injected client owns the
// deeper SSRF guard (dial-time address revalidation, private ranges), body cap
// and redirect policy; the capability performs only the shared URL pre-check and
// hands it the source URL and the byte ceiling.
type RemoteFetcher interface {
	Fetch(ctx context.Context, sourceURL string, maxBytes int64) ([]byte, error)
}

// AuditSink is the governance audit seam. AppendTx appends one entry inside the
// caller's open transaction; Append records one entry outside a transaction
// (the admin salvage row commit has no open caller tx). capability/audit.Module
// satisfies both.
type AuditSink interface {
	AppendTx(ctx context.Context, txn tx.Tx, entry auditmodel.Entry) error
	Append(ctx context.Context, entry auditmodel.Entry) error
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

// LocationBackendResolver is the one axis that maps a placement snapshot to a
// live object-storage driver. The capability decides which snapshot applies;
// the resolver opens the sealed credential and builds/caches the driver. It
// must never fall back to the current active provider when a snapshot cannot be
// resolved: a missing or undecodable credential surfaces as ErrCredentialsUnavailable,
// an unknown provider or missing snapshot as ErrLocationUnavailable.
type LocationBackendResolver interface {
	Backend(ctx context.Context, snapshot LocationSnapshot) (LocationBackend, error)
}

// CredentialCodec seals and opens the user OSS access credentials at rest. The
// keying material lives in the assembly-side implementation; the capability
// never writes a plaintext secret. A nil codec in Deps means sealing or opening
// fails closed when a credential is required.
type CredentialCodec interface {
	Seal(association, plaintext string) (string, error)
	Open(association, token string) (string, error)
}

// PolicyStore is the persistence slice for the assets runtime policy document
// (key assets.policy). The adapter is assembled by assembly over the
// policysettings typed settings key; this capability never imports that
// sibling's implementation. A nil store, or a load failure, falls back to the
// built-in default policy.
type PolicyStore interface {
	// Load reads the current policy document and its revision. An absent row
	// reports the built-in default at revision 0.
	Load(ctx context.Context) (AssetsPolicy, int64, error)
	// Save persists one normalized, validated policy under CAS.
	Save(ctx context.Context, actorID string, policy AssetsPolicy, expectedRevision int64) (int64, error)
	// Reset restores the built-in default policy under CAS.
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// Deps is the complete dependency statement of the assets capability: the row
// ports plus the object-storage setting lookups, no option bag, no
// post-construction injection. Every mutable fact the capability needs (quota
// counters, sessions, outbox leases, breaker windows, placement snapshots)
// lives behind one of these ports, so two Module instances over the same ports
// behave as one.
//
// The setting lookups are function values, not a port, because the levels live
// in another capability (policysettings) and assembly wires them in: assets
// never imports a business domain to read a bucket name. D12: Slice 1 has no
// user storage-history source, so access consults StorageSetting then
// SystemStorageSetting; there is no user-level lookup field.
type Deps struct {
	Objects      Objects
	KV           KV
	StorageQuota StorageQuota
	Store        Store
	Locations    LocationAdmin
	Refs         RefChecker
	Clock        Clock
	IDGen        IDGen
	Local        Local

	// Identity is the optional read-only account directory used to project
	// display names on the admin resource listing and to resolve a free-text
	// user query. A nil port degrades to user_id-only projection.
	Identity UserDirectory
	// Fetcher is the optional outbound media fetch port for the admin salvage
	// path. A nil port fails closed when salvage requests an upstream URL.
	Fetcher RemoteFetcher

	// LocationBackendResolver maps a bound placement snapshot to its live object
	// driver. It is the one per-location backend seam; the capability never builds
	// a driver itself.
	LocationBackendResolver LocationBackendResolver

	// CredentialCodec seals/opens the user OSS credentials. Nil fails closed on a
	// save that needs a new sealed credential; it is injected by assembly.
	CredentialCodec CredentialCodec

	// AllowUserS3 reports whether the platform permits users to bind their own S3
	// (S3-compatible) placement, read from policysettings through assembly. A nil
	// lookup treats the gate as closed (false): a user s3 setting then falls back
	// to the platform placement.
	AllowUserS3 func(ctx context.Context) (bool, error)

	StorageSetting       func(ctx context.Context, id string) (bucket, endpoint, cdnBaseURL string, ok bool, err error)
	SystemStorageSetting func(ctx context.Context) (bucket, endpoint, cdnBaseURL string, ok bool, err error)

	// Policy is the injected policy persistence port (key assets.policy). A nil
	// store, or a load failure, falls back to the built-in default policy rather
	// than failing closed: the capability keeps serving a usable runtime caliber
	// while policies are not injected.
	Policy PolicyStore

	// SealKey is the AES-256 key of the signed-URL descriptor (32 bytes). It is
	// a value, not a port: it is injected once and never rotated in place.
	SealKey []byte
	// Audit receives one governance entry for each resource row actually
	// deleted (including retry sweeps), in the same transaction as the row
	// deletion and usage reclaim. It is required: New fails when it is nil.
	Audit AuditSink
}
