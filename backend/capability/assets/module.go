package assets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/assets/access"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/catalog"
	"bashart/backend/capability/assets/deletion"
	"bashart/backend/capability/assets/ingest"
	"bashart/backend/capability/assets/location"
	"bashart/backend/capability/assets/migrate"
	"bashart/backend/capability/assets/offload"
	"bashart/backend/capability/assets/oss"
	"bashart/backend/capability/assets/policy"
	"bashart/backend/capability/assets/probe"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
)

// Module is the assets aggregate. It holds the seven invariant subpackages and
// implements api.ResourceManager, api.ResourceReader, api.AssetCatalog,
// api.MediaProber, api.AdminResources and api.UserScopeUsage. It has no state of
// its own: every mutable fact is behind an injected port, so a second Module
// over the same ports is the same capability.
type Module struct {
	ingest   *ingest.T
	access   *access.T
	deletion *deletion.T
	offload  *offload.T
	probe    *probe.T
	catalog  *catalog.T
	location *location.T
	oss      *oss.Module
	migrate  *migrate.T
	policy   *policy.T

	// quota is the injected storagequota capability contract (QuotaReader +
	// ReservationBooker). assets owns no second quota rule, grant ledger or used
	// counter; the fail-closed requirement lives in the constructor.
	quota     api.StorageQuota
	store     api.Store
	locations api.LocationAdmin
	objects   api.Objects
	local     api.Local
	kv        api.KV
	now       func() time.Time
	newID     func() (string, error)

	// identity is the optional read-only account directory used to project
	// display names on the admin listing and to resolve a free-text user query.
	// Nil degrades the listing to user_id-only projection.
	identity api.UserDirectory
	// fetcher is the optional outbound media fetch port for the admin salvage
	// path. Nil fails closed when a salvage request carries a source URL.
	fetcher api.RemoteFetcher
	// audit is the governance audit seam for the admin salvage write.
	audit api.AuditSink

	// probeMu serializes the platform self-check: a concurrent second check must
	// not race the probe write/read-back/delete cycle against the same backing
	// store. The probe rate limit is a sliding window over the KV port.
	probeMu sync.Mutex
}

// Compile-time contract assertion for the assets runtime policy read/write face.
var _ api.AssetsPolicyAdmin = (*Module)(nil)
// Compile-time contract assertion for the H-CHANNEL-18 overview read axis.
var _ api.AdminStorageUsageReader = (*Module)(nil)

// New is the only constructor of the assets capability. It validates every port
// and builds the subpackages; a wiring mistake fails here, not at first use.
func New(deps api.Deps) (*Module, error) {
	switch {
	case deps.Objects == nil:
		return nil, wiring("api.Deps.Objects is required")
	case deps.KV == nil:
		return nil, wiring("api.Deps.KV is required")
	case deps.StorageQuota == nil:
		return nil, wiring("api.Deps.StorageQuota is required")
	case deps.Store == nil:
		return nil, wiring("api.Deps.Store is required")
	case deps.Locations == nil:
		return nil, wiring("api.Deps.Locations is required")
	case deps.Refs == nil:
		return nil, wiring("api.Deps.Refs is required")
	case deps.Clock == nil:
		return nil, wiring("api.Deps.Clock is required")
	case deps.IDGen == nil:
		return nil, wiring("api.Deps.IDGen is required")
	case deps.Local == nil:
		return nil, wiring("api.Deps.Local is required")
	case deps.LocationBackendResolver == nil:
		return nil, wiring("api.Deps.LocationBackendResolver is required")
	// D12: there is no user storage-history source in Slice 1, so the access
	// fallback is StorageSetting -> System and no user-level lookup exists.
	case deps.StorageSetting == nil || deps.SystemStorageSetting == nil:
		return nil, wiring("api.Deps storage setting lookups are required")
	case deps.Audit == nil:
		return nil, wiring("api.Deps.Audit is required")
	}

	policyT, err := policy.New(policy.Deps{Store: deps.Policy})
	if err != nil {
		return nil, err
	}
	locationT, err := location.New(location.Deps{
		Snapshots: deps.Locations,
		Backends:  deps.LocationBackendResolver,
	})
	if err != nil {
		return nil, err
	}
	ingestT, err := ingest.New(ingest.Deps{
		Sessions:  deps.Store,
		Active:    deps.Store,
		Objects:   deps.Objects,
		Resources: deps.Store,
		Locations: deps.Locations,
		Quota:     deps.StorageQuota,
		Now:       deps.Clock.Now,
		NewID:     deps.IDGen.NewID,
		ChunkSize: ChunkSize,
		Tolerance: ChunkSizeTolerance,
		SessionTTL: ChunkSessionTTL,
		MaxActive: MaxActiveChunkSessions,
	})
	if err != nil {
		return nil, err
	}
	// Signed-URL lifetimes are read from the assets runtime policy on every sign
	// call, so an administrator change applies to the next URL without a restart
	// and no second caliber is cached here. policy.T.Policy answers the built-in
	// default document when the policy store is absent or its load fails, so
	// signing stays at the api default lifetime (fail-open) instead of failing
	// the read because the policy store is unavailable.
	accessURLTTL := func(ctx context.Context) time.Duration {
		doc, _, _ := policyT.Policy(ctx)
		return policyT.AccessURLTTL(doc)
	}
	providerAccessURLTTL := func(ctx context.Context) time.Duration {
		doc, _, _ := policyT.Policy(ctx)
		return policyT.ProviderAccessURLTTL(doc)
	}
	accessT, err := access.New(access.Deps{
		Resources:      deps.Store,
		Resolver:       locationT,
		StorageSetting: deps.StorageSetting,
		System:         deps.SystemStorageSetting,
		Now:            deps.Clock.Now,
		SealKey:        deps.SealKey,
		TTL:            accessURLTTL,
		ProviderTTL:    providerAccessURLTTL,
		Divisor:        SigningWindowDivisor,
	})
	if err != nil {
		return nil, err
	}
	deletionT, err := deletion.New(deletion.Deps{
		Refs:        compositeRefs{external: deps.Refs, catalog: deps.Store},
		Rows:        deps.Store,
		Objects:     deps.Objects,
		Resolver:    locationT,
		Jobs:        deps.Store,
		Audit:       deps.Audit,
		Quota:       deps.StorageQuota,
		Now:         deps.Clock.Now,
		NewID:       deps.IDGen.NewID,
		Batch:       DeletionClaimBatch,
		Lease:       DeletionLease,
		BackoffUnit: DeletionBackoffUnit,
		MaxShift:    DeletionBackoffMaxShift,
	})
	if err != nil {
		return nil, err
	}
	offloadT, err := offload.New(offload.Deps{
		Objects:      deps.Objects,
		Resolver:     locationT,
		Local:        deps.Local,
		Counters:     deps.KV,
		Jobs:         deps.Store,
		Resources:    deps.Store,
		Now:          deps.Clock.Now,
		NewID:        deps.IDGen.NewID,
		BudgetBytes:  OffloadBudgetBytes,
		MinFreeBytes: MinDiskFreeBytes,
		Retention:    OffloadRetention,
		Batch:        OffloadClaimBatch,
		Lease:        OffloadLease,
	})
	if err != nil {
		return nil, err
	}
	probeT, err := probe.New(probe.Deps{
		Lease:   kvLease{kv: deps.KV},
		Rows:    deps.Store,
		Objects: deps.Objects,
		Now:     deps.Clock.Now,
		Limits: probe.Limits{
			Timeout:           ProbeTimeout,
			MaxDimension:      MaxDimension,
			MaxMoovSize:       MaxMoovSize,
			MaxImageBytes:     MaxImageBytes,
			RemoteHeadBytes:   RemoteHeadBytes,
			MaxVideoReadBytes: MaxVideoReadBytes,
		},
	})
	if err != nil {
		return nil, err
	}
	catalogT, err := catalog.New(catalog.Deps{
		Assets:   deps.Store,
		Versions: deps.Store,
		Folders:  deps.Store,
		Now:      deps.Clock.Now,
		NewID:    deps.IDGen.NewID,
	})
	if err != nil {
		return nil, err
	}
	ossT, err := oss.New(oss.Deps{
		Settings:    deps.Store,
		Locations:   deps.Locations,
		Resolver:    deps.LocationBackendResolver,
		Codec:       deps.CredentialCodec,
		AllowUserS3: deps.AllowUserS3,
		Now:         deps.Clock.Now,
		NewID:       deps.IDGen.NewID,
	})
	if err != nil {
		return nil, err
	}

	// The migration outbox rides the same row store as the other outboxes. A
	// store that does not yet expose the migration jobs port leaves the
	// subpackage unwired; the migration admin/worker methods then fail closed
	// instead of fabricating a second persistence path.
	var migrateT *migrate.T
	if jobs, ok := deps.Store.(migrationJobsStore); ok {
		migrateT, err = migrate.New(migrate.Deps{
			Jobs:        jobs,
			Resources:   deps.Store,
			Snapshots:   deps.Locations,
			Backends:    deps.LocationBackendResolver,
			Now:         deps.Clock.Now,
			NewID:       deps.IDGen.NewID,
			Batch:       MigrationClaimBatch,
			Lease:       MigrationLease,
			MaxRetries:  MigrationMaxRetries,
			BackoffUnit: MigrationBackoffUnit,
		})
		if err != nil {
			return nil, err
		}
	}

	return &Module{
		ingest:    ingestT,
		access:    accessT,
		deletion:  deletionT,
		offload:   offloadT,
		probe:     probeT,
		catalog:   catalogT,
		location:  locationT,
		oss:       ossT,
		migrate:   migrateT,
		policy:    policyT,
		quota:     deps.StorageQuota,
		store:     deps.Store,
		locations: deps.Locations,
		objects:   deps.Objects,
		local:     deps.Local,
		kv:        deps.KV,
		now:       deps.Clock.Now,
		newID:     deps.IDGen.NewID,
		identity:  deps.Identity,
		fetcher:   deps.Fetcher,
		audit:     deps.Audit,
	}, nil
}

// ReserveUpload records the upload admission reservation through the injected
// storagequota port. It is idempotent on (user_id, upload_key): a live
// reservation of the same size is returned unchanged; an upload that already
// materialised a resource is never reserved again (the zero Reservation is
// returned and any ghost reservation left for that key is released); a live
// reservation of another size is ErrInvalidInput; an expired one is released
// and replaced.
func (m *Module) ReserveUpload(ctx context.Context, req api.UploadRequest) (api.Reservation, error) {
	if req.UserID == "" || req.UploadKey == "" {
		return api.Reservation{}, fmt.Errorf("%w: user_id and upload_key are required", api.ErrInvalidInput)
	}
	if req.TotalSize <= 0 {
		return api.Reservation{}, fmt.Errorf("%w: total_size must be positive", api.ErrInvalidInput)
	}
	// A completed upload already owns its bytes. Re-reserving it would create a
	// ghost reservation that no registration will consume (registration returns
	// the existing resource before CommitResource), so it would hold capacity
	// and the daily budget until its TTL. Answer with the zero Reservation
	// instead and sweep any ghost that is still lying around for this key.
	if _, err := m.store.ResourceByUploadKey(ctx, req.UserID, req.UploadKey); err == nil {
		if err := m.ReleaseUpload(ctx, req.UserID, req.UploadKey); err != nil {
			return api.Reservation{}, err
		}
		return api.Reservation{UserID: req.UserID, UploadKey: req.UploadKey}, nil
	} else if !errors.Is(err, api.ErrNotFound) {
		return api.Reservation{}, storeError(err)
	}
	return m.quota.ReserveUpload(ctx, api.UploadReserveRequest{
		UserID:    req.UserID,
		UploadKey: req.UploadKey,
		SizeBytes: req.TotalSize,
	})
}

// ReleaseUpload releases the reservation of an upload that will not complete
// (cancel, failure, expiry sweep). Releasing an absent reservation is a
// no-op. The durable row release and the usage counter rollback belong to the
// injected storagequota capability.
func (m *Module) ReleaseUpload(ctx context.Context, userID, uploadKey string) error {
	return m.quota.ReleaseUpload(ctx, userID, uploadKey)
}

// UserScopeBoundBytes sums the ready resources bound to the caller's own
// (user-scope) OSS location for the storagequota net-caliber exclusion.
func (m *Module) UserScopeBoundBytes(ctx context.Context, userID string) (int64, error) {
	return m.store.UserScopeBoundBytes(ctx, userID)
}

// UploadChunk stores one chunk of a chunked upload.
func (m *Module) UploadChunk(ctx context.Context, req api.ChunkRequest) (api.ChunkState, error) {
	return m.ingest.UploadChunk(ctx, req)
}

// CompleteChunk joins the chunks and registers the resource.
func (m *Module) CompleteChunk(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	return m.ingest.CompleteChunk(ctx, req)
}

// RegisterDirect records a client-side upload.
func (m *Module) RegisterDirect(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	req.Mode = IngestDirect
	return m.ingest.Register(ctx, req, nil)
}

// RegisterStore records a server-side stored object.
func (m *Module) RegisterStore(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	req.Mode = IngestStore
	return m.ingest.Register(ctx, req, nil)
}

// Resource reads one resource owned by userID. A foreign resource and a
// missing one are both ErrNotFound: the capability never confirms that another
// user's resource exists. The row is created only by a committed registration,
// so a returned row means the resource is ready; the caller compares Kind.
func (m *Module) Resource(ctx context.Context, userID, resourceID string) (api.Resource, error) {
	if userID == "" || resourceID == "" {
		return api.Resource{}, fmt.Errorf("%w: user_id and resource_id are required", api.ErrInvalidInput)
	}
	resource, err := m.store.Resource(ctx, userID, resourceID)
	if errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
	}
	if err != nil {
		return api.Resource{}, storeError(err)
	}
	if resource.UserID != userID {
		return api.Resource{}, fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
	}
	return resource, nil
}

// objectBackend resolves the bound object-storage backend for one resource. A
// legacy resource with no recorded facts keeps the injected current-default
// driver; a classified location/credential failure passes through unchanged.
func (m *Module) objectBackend(ctx context.Context, resource api.Resource) (api.Objects, error) {
	backend, err := m.location.Resolve(ctx, resource)
	if err != nil {
		return nil, err
	}
	if backend.Objects != nil {
		return backend.Objects, nil
	}
	return m.objects, nil
}

// ReadResource returns the stored bytes of one owner-scoped resource. The row's
// StorageLocation decides where the bytes come from: local resources read
// through the local port, object_storage resources read through the
// object-storage port. Unknown locations and backing-store read failures fail
// closed as ErrStoreUnavailable; a missing or foreign resource is ErrNotFound.
// An empty StorageLocation is the schema default, local.
func (m *Module) ReadResource(ctx context.Context, userID, resourceID string) ([]byte, error) {
	resource, err := m.Resource(ctx, userID, resourceID)
	if err != nil {
		return nil, err
	}
	switch resource.StorageLocation {
	case "", StorageLocationLocal:
		if m.local == nil {
			return nil, fmt.Errorf("%w: local store is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := m.local.Read(ctx, resource.ObjectKey)
		if err != nil {
			return nil, fmt.Errorf("%w: read local resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		return data, nil
	case StorageLocationObjectStorage:
		backend, err := m.objectBackend(ctx, resource)
		if err != nil {
			return nil, storeError(err)
		}
		if backend == nil {
			return nil, fmt.Errorf("%w: object storage is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := backend.Read(ctx, resource.ObjectKey)
		if err != nil {
			return nil, fmt.Errorf("%w: read object-storage resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		return data, nil
	default:
		return nil, fmt.Errorf("%w: resource %s has unknown storage location %q",
			api.ErrStoreUnavailable, resourceID, resource.StorageLocation)
	}
}

// PutBytes stores server-supplied bytes and registers their resource (task
// result persistence, media recovery). Admission runs before the object is
// written; only after it passes are the bytes stored and the resource row,
// used bytes and reservation consumption committed together. Repeating the
// call on (user_id, upload_key) returns the existing resource untouched.
func (m *Module) PutBytes(ctx context.Context, req api.UploadRequest, data []byte) (api.Resource, error) {
	if len(data) == 0 {
		return api.Resource{}, fmt.Errorf("%w: data must not be empty", api.ErrInvalidInput)
	}
	req.Mode = IngestStore
	return m.ingest.Register(ctx, req, data)
}

// DeleteResources arbitrates references and deletes physical objects first.
func (m *Module) DeleteResources(ctx context.Context, userID string, resourceIDs []string) (api.DeleteResult, error) {
	return m.deletion.Delete(ctx, userID, resourceIDs)
}

// ListResources applies the admin filter and returns one ordered page of
// resources across users. A free-text user query is resolved through the
// injected account directory into a bounded id list before the store filters on
// user_id; the page's display names are resolved in one batch, never per row.
// When the directory port is absent the listing degrades to user_id-only rows;
// a directory read failure fails the listing instead of serving fabricated names.
func (m *Module) ListResources(ctx context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error) {
	for _, scope := range filter.Scopes {
		if _, err := normalizeResourceScope(scope); err != nil {
			return api.AdminResourcePage{}, err
		}
	}
	filter.UserQuery = strings.TrimSpace(filter.UserQuery)
	if filter.UserQuery != "" {
		if m.identity == nil {
			return api.AdminResourcePage{Page: pageNo(filter.Page), PageSize: pageSizeNo(filter.PageSize)}, nil
		}
		ids, err := m.identity.SearchIDs(ctx, filter.UserQuery, api.SalvageSearchLimit)
		if err != nil {
			return api.AdminResourcePage{}, fmt.Errorf("%w: resolve user query", api.ErrStoreUnavailable)
		}
		if len(ids) == 0 {
			return api.AdminResourcePage{Page: pageNo(filter.Page), PageSize: pageSizeNo(filter.PageSize)}, nil
		}
		filter.UserIDs = ids
	}
	page, err := m.store.ListResourcesAdmin(ctx, filter)
	if err != nil {
		return api.AdminResourcePage{}, storeError(err)
	}
	if m.identity == nil || len(page.Items) == 0 {
		return page, nil
	}
	idSet := make(map[string]struct{}, len(page.Items))
	for _, item := range page.Items {
		idSet[item.UserID] = struct{}{}
	}
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	summaries, err := m.identity.BatchByIDs(ctx, ids)
	if err != nil {
		return api.AdminResourcePage{}, fmt.Errorf("%w: resolve resource owners", api.ErrStoreUnavailable)
	}
	for i := range page.Items {
		if summary, ok := summaries[page.Items[i].UserID]; ok {
			page.Items[i].UserName = firstNonEmpty(summary.DisplayName, summary.UserName, summary.Email)
		}
	}
	return page, nil
}

// pageNo / pageSizeNo mirror the store's pagination defaults so an early-empty
// result still carries the requested page geometry.
func pageNo(p int) int {
	if p < 1 {
		return 1
	}
	return p
}

func pageSizeNo(s int) int {
	if s < 1 {
		return 20
	}
	if s > 100 {
		return 100
	}
	return s
}

// requireReady rejects an admin preview/download against a resource that is not
// committed and materialised: an uploading or blocked row, or a row with no
// object key yet. The failure is a classified conflict, not a generic store error.
func requireReady(resource api.Resource) error {
	if resource.Status != api.ResourceStatusReady || resource.ObjectKey == "" {
		return fmt.Errorf("%w: resource %s is not ready", api.ErrResourceNotReady, resource.ID)
	}
	return nil
}

// firstNonEmpty returns the first non-empty trimmed value, or "".
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// ListFolders returns one page of the owner's catalog folders. The owner is
// always the caller (or the explicit owner passed by the capability); a foreign
// folder is never returned.
func (m *Module) ListFolders(ctx context.Context, ownerUserID string, filter api.AssetFolderFilter) (api.AssetFolderPage, error) {
	page, err := m.catalog.ListFolders(ctx, ownerUserID, filter)
	if err != nil {
		return api.AssetFolderPage{}, err
	}
	return page, nil
}

// TrashResources moves owned, unreferenced resources into the recycle bin.
// Reference arbitration, the seal and the classified outcomes belong to the
// deletion invariant; usage is untouched until a real hard delete.
func (m *Module) TrashResources(ctx context.Context, userID string, resourceIDs []string) (api.TrashResult, error) {
	return m.deletion.Trash(ctx, userID, resourceIDs)
}

// RestoreResources clears the trash seal of owned resources through the
// deletion invariant; a row owned by a failed deletion retry is refused.
func (m *Module) RestoreResources(ctx context.Context, userID string, resourceIDs []string) (api.RestoreResult, error) {
	return m.deletion.Restore(ctx, userID, resourceIDs)
}

// BindResourceScope records one opaque ownership scope on an owned, active
// resource. The scope vocabulary belongs to the calling domain; assets only
// validates the opaque token shape and keeps the binding in its ledger.
func (m *Module) BindResourceScope(ctx context.Context, userID, resourceID string, scope api.ResourceScope) error {
	userID, resourceID = strings.TrimSpace(userID), strings.TrimSpace(resourceID)
	if userID == "" || resourceID == "" {
		return fmt.Errorf("%w: user_id and resource_id are required", api.ErrInvalidInput)
	}
	normalized, err := normalizeResourceScope(scope)
	if err != nil {
		return err
	}
	if err := m.store.BindResourceScope(ctx, userID, resourceID, normalized.Type, normalized.ID, m.now()); err != nil {
		return storeError(err)
	}
	return nil
}

// UnbindResourceScope removes one opaque ownership scope binding from an owned
// resource. A missing binding is a no-op; a foreign resource is ErrNotFound.
func (m *Module) UnbindResourceScope(ctx context.Context, userID, resourceID string, scope api.ResourceScope) error {
	userID, resourceID = strings.TrimSpace(userID), strings.TrimSpace(resourceID)
	if userID == "" || resourceID == "" {
		return fmt.Errorf("%w: user_id and resource_id are required", api.ErrInvalidInput)
	}
	normalized, err := normalizeResourceScope(scope)
	if err != nil {
		return err
	}
	if err := m.store.UnbindResourceScope(ctx, userID, resourceID, normalized.Type, normalized.ID); err != nil {
		return storeError(err)
	}
	return nil
}

// normalizeResourceScope validates the opaque scope token shape (no domain
// vocabulary): Type is [a-z0-9_-]{1,32}, ID is [A-Za-z0-9._-]{1,128}.
func normalizeResourceScope(scope api.ResourceScope) (api.ResourceScope, error) {
	scope.Type = strings.TrimSpace(scope.Type)
	scope.ID = strings.TrimSpace(scope.ID)
	if scope.Type == "" || scope.ID == "" {
		return api.ResourceScope{}, fmt.Errorf("%w: scope_type and scope_id are required", api.ErrInvalidInput)
	}
	if len(scope.Type) > 32 {
		return api.ResourceScope{}, fmt.Errorf("%w: scope_type is longer than 32 bytes", api.ErrInvalidInput)
	}
	for i := 0; i < len(scope.Type); i++ {
		c := scope.Type[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return api.ResourceScope{}, fmt.Errorf("%w: scope_type must match [a-z0-9_-]{1,32}", api.ErrInvalidInput)
	}
	if len(scope.ID) > 128 {
		return api.ResourceScope{}, fmt.Errorf("%w: scope_id is longer than 128 bytes", api.ErrInvalidInput)
	}
	for i := 0; i < len(scope.ID); i++ {
		c := scope.ID[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			continue
		}
		return api.ResourceScope{}, fmt.Errorf("%w: scope_id must match [A-Za-z0-9._-]{1,128}", api.ErrInvalidInput)
	}
	return scope, nil
}

// StorageStats returns the aggregate resource and outbox counters.
func (m *Module) StorageStats(ctx context.Context) (api.AdminStorageStats, error) {
	stats, err := m.store.AdminStorageStats(ctx)
	if err != nil {
		return api.AdminStorageStats{}, storeError(err)
	}
	return stats, nil
}

// AdminStorageUsageByUserIDs returns the active resource count and persisted /
// logical bytes per owner for the overview read model. The account identity
// itself is resolved by the injected directory port, not here.
func (m *Module) AdminStorageUsageByUserIDs(ctx context.Context, userIDs []string) (map[string]api.AdminUserStorageUsage, error) {
	usage, err := m.store.AdminStorageUsageByUserIDs(ctx, userIDs)
	if err != nil {
		return nil, storeError(err)
	}
	return usage, nil
}

// ListOffloadJobs returns one ordered page of offload outbox jobs for the admin
// operational read surface.
func (m *Module) ListOffloadJobs(ctx context.Context, filter api.JobFilter) (api.OffloadJobPage, error) {
	page, err := m.store.ListOffloadJobs(ctx, filter)
	if err != nil {
		return api.OffloadJobPage{}, storeError(err)
	}
	return page, nil
}

// ListDeletionJobs returns one ordered page of deletion outbox jobs for the
// admin operational read surface.
func (m *Module) ListDeletionJobs(ctx context.Context, filter api.JobFilter) (api.DeletionJobPage, error) {
	page, err := m.store.ListDeletionJobs(ctx, filter)
	if err != nil {
		return api.DeletionJobPage{}, storeError(err)
	}
	return page, nil
}

// UpsertLocation persists one immutable placement snapshot. The same
// (scope, owner, provider, digest) row is reused idempotently; a credential
// rotation refreshes the snapshot in place on the same row ID.
func (m *Module) UpsertLocation(ctx context.Context, req api.UpsertLocationRequest) (api.StorageLocation, error) {
	location, err := m.locations.UpsertLocation(ctx, req)
	if err != nil {
		return api.StorageLocation{}, storeError(err)
	}
	return location, nil
}

// ActivateLocation activates one snapshot and deactivates its siblings under the
// same (scope, owner, provider).
func (m *Module) ActivateLocation(ctx context.Context, locationID string) error {
	return storeError(m.locations.ActivateLocation(ctx, locationID))
}

// DeactivateLocation marks one snapshot inactive. A row still referenced by a
// resource is refused with ErrLocationInUse; the row is never deleted.
func (m *Module) DeactivateLocation(ctx context.Context, locationID string) error {
	return storeError(m.locations.DeactivateLocation(ctx, locationID))
}

// RecordLocationTest stamps the tested digest/instant of an existing snapshot.
func (m *Module) RecordLocationTest(ctx context.Context, req api.RecordLocationTestRequest) error {
	return storeError(m.locations.RecordLocationTest(ctx, req))
}

// ListLocations applies the filter and returns the snapshots with reference and
// history counts.
func (m *Module) ListLocations(ctx context.Context, filter api.LocationFilter) ([]api.LocationPublicInfo, error) {
	items, err := m.locations.ListLocations(ctx, filter)
	if err != nil {
		return nil, storeError(err)
	}
	return items, nil
}

// ReferencedResourceCount counts the resources bound to one snapshot.
func (m *Module) ReferencedResourceCount(ctx context.Context, locationID string) (int64, error) {
	return m.locations.ReferencedResourceCount(ctx, locationID)
}

// ResolveLocationByID reads one snapshot by identity.
func (m *Module) ResolveLocationByID(ctx context.Context, locationID string) (api.StorageLocation, error) {
	location, err := m.locations.ResolveLocationByID(ctx, locationID)
	if err != nil {
		return api.StorageLocation{}, storeError(err)
	}
	return location, nil
}

// FindLegacyLocationByPlacement resolves an unbound legacy resource by its
// recorded provider/endpoint/bucket facts.
func (m *Module) FindLegacyLocationByPlacement(ctx context.Context, provider, endpoint, bucket string) (api.StorageLocation, error) {
	location, err := m.locations.FindLegacyLocationByPlacement(ctx, provider, endpoint, bucket)
	if err != nil {
		return api.StorageLocation{}, storeError(err)
	}
	return location, nil
}

// ActivePlatformLocation reads the single active platform snapshot a new
// resource binds to. A missing active location returns ok=false.
func (m *Module) ActivePlatformLocation(ctx context.Context) (api.LocationPlacement, bool, error) {
	return m.locations.ActivePlatformLocation(ctx)
}

// ResolveSnapshotByID reads one snapshot with its decoded facts and sealed
// credential copy.
func (m *Module) ResolveSnapshotByID(ctx context.Context, locationID string) (api.LocationSnapshot, error) {
	snapshot, err := m.locations.ResolveSnapshotByID(ctx, locationID)
	if err != nil {
		return api.LocationSnapshot{}, storeError(err)
	}
	return snapshot, nil
}

// FindLegacySnapshotByPlacement resolves an unbound legacy resource by its
// recorded provider/endpoint/bucket facts.
func (m *Module) FindLegacySnapshotByPlacement(ctx context.Context, provider, endpoint, bucket string) (api.LocationSnapshot, error) {
	snapshot, err := m.locations.FindLegacySnapshotByPlacement(ctx, provider, endpoint, bucket)
	if err != nil {
		return api.LocationSnapshot{}, storeError(err)
	}
	return snapshot, nil
}

// ActivePlatformSnapshot reads the single active platform snapshot with its
// decoded facts and sealed credential copy. A missing active location returns
// ok=false.
func (m *Module) ActivePlatformSnapshot(ctx context.Context) (api.LocationSnapshot, bool, error) {
	return m.locations.ActivePlatformSnapshot(ctx)
}

// CurrentUserOSS returns the caller's active (newest) masked OSS config plus the
// non-secret revision history.
func (m *Module) CurrentUserOSS(ctx context.Context, userID string) (api.UserOSSSettingsView, error) {
	return m.oss.Current(ctx, userID)
}

// SaveUserOSS appends one OSS revision. A blank credential pair preserves the
// previous sealed credential; an enabled-but-incomplete placement fails closed.
func (m *Module) SaveUserOSS(ctx context.Context, userID string, req api.SaveUserOSSRequest) (api.UserOSSConfig, error) {
	return m.oss.Save(ctx, userID, req)
}

// TestUserOSS exercises the saved configuration over a write → read-back →
// delete probe cycle.
func (m *Module) TestUserOSS(ctx context.Context, userID string) (api.UserOSSTestResult, error) {
	return m.oss.TestConnection(ctx, userID)
}

// RouteResourceWrite decides where a new resource's bytes are written: user OSS
// → platform → local.
func (m *Module) RouteResourceWrite(ctx context.Context, userID string) (api.RouteDecision, error) {
	return m.oss.Route(ctx, userID)
}

// DeleteResourcesAsAdmin resolves each ID across users and runs the existing
// deletion arbitration per owner. A missing resource is reported in Failed; a
// referenced resource stays in Referenced; a physically undeletable resource
// lands in Failed after the outbox records the retry. The arbitration itself
// (reference checks, seal, physical delete, row reclaim) belongs to the
// deletion invariant and is never re-implemented here.
func (m *Module) DeleteResourcesAsAdmin(ctx context.Context, resourceIDs []string) (api.DeleteResult, error) {
	seen := make(map[string]bool, len(resourceIDs))
	ordered := make([]string, 0, len(resourceIDs))
	for _, id := range resourceIDs {
		if id = strings.TrimSpace(id); id != "" {
			if !seen[id] {
				seen[id] = true
				ordered = append(ordered, id)
			}
		}
	}
	if len(seen) == 0 {
		return api.DeleteResult{}, fmt.Errorf("%w: at least one resource_id is required", api.ErrInvalidInput)
	}
	if len(ordered) > api.AdminMaxDeleteBatch {
		return api.DeleteResult{}, fmt.Errorf("%w: delete batch exceeds the %d-resource limit", api.ErrInvalidInput, api.AdminMaxDeleteBatch)
	}
	var result api.DeleteResult
	for _, id := range ordered {
		resource, err := m.store.ResourceByID(ctx, id)
		if errors.Is(err, api.ErrNotFound) {
			result.Failed = append(result.Failed, id)
			result.Outcomes = append(result.Outcomes, api.ResourceOutcome{
				ResourceID: id, Outcome: api.OutcomeFailed, Reason: api.ReasonNotFound,
			})
			continue
		}
		if err != nil {
			return api.DeleteResult{}, storeError(err)
		}
		owned, err := m.deletion.Delete(ctx, resource.UserID, []string{id})
		if err != nil {
			return result, err
		}
		result.Deleted = append(result.Deleted, owned.Deleted...)
		result.Failed = append(result.Failed, owned.Failed...)
		result.Referenced = append(result.Referenced, owned.Referenced...)
		result.NotFound = append(result.NotFound, owned.NotFound...)
		result.Outcomes = append(result.Outcomes, owned.Outcomes...)
	}
	// Attach the durable binding/catalog detail for every resource that stayed
	// referenced. External-only refs have no local row; their title/detail is
	// left empty rather than fabricated.
	for _, referencedID := range result.Referenced {
		details, err := m.store.ReferenceDetails(ctx, referencedID)
		if err != nil {
			return result, storeError(err)
		}
		result.References = append(result.References, details...)
	}
	result.ReferenceTotal = len(result.References)
	return result, nil
}

// AdminSalvage re-seals an upstream object into the asset store and registers it
// for OwnerUserID under the idempotency ReferenceKey. The actor is the
// administrator resolved by the admin gate; the request body cannot set it.
// Validation fails closed on a non-http(s) scheme, an oversized object, an unknown
// kind, an empty owner or a source that supplies no bytes. The write reuses the
// existing ingest registration path (admission, object put, row commit); no
// second storage or quota rule is built here.
func (m *Module) AdminSalvage(ctx context.Context, actor string, req api.SalvageRequest) (api.SalvageResult, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return api.SalvageResult{}, fmt.Errorf("%w: actor is required", api.ErrInvalidInput)
	}
	req.OwnerUserID = strings.TrimSpace(req.OwnerUserID)
	req.Kind = strings.TrimSpace(req.Kind)
	req.ReferenceKey = strings.TrimSpace(req.ReferenceKey)
	req.SourceURL = strings.TrimSpace(req.SourceURL)
	if req.OwnerUserID == "" {
		return api.SalvageResult{}, fmt.Errorf("%w: owner_user_id is required", api.ErrInvalidInput)
	}
	if req.ReferenceKey == "" {
		return api.SalvageResult{}, fmt.Errorf("%w: reference_key is required", api.ErrInvalidInput)
	}
	if !salvageKindAllowed(req.Kind) {
		return api.SalvageResult{}, fmt.Errorf("%w: unknown salvage kind %q", api.ErrInvalidInput, req.Kind)
	}
	if len(req.Bytes) == 0 && req.SourceURL == "" {
		return api.SalvageResult{}, fmt.Errorf("%w: one of bytes or source_url is required", api.ErrInvalidInput)
	}
	if int64(len(req.Bytes)) > api.SalvageMaxBytes {
		return api.SalvageResult{}, fmt.Errorf("%w: salvaged object exceeds the %d-byte limit", api.ErrInvalidInput, api.SalvageMaxBytes)
	}

	// Idempotent replay: the same (owner, reference_key) returns the existing row
	// without a second object write or a second audit entry.
	existing, err := m.store.ResourceByUploadKey(ctx, req.OwnerUserID, req.ReferenceKey)
	if err != nil && !errors.Is(err, api.ErrNotFound) {
		return api.SalvageResult{}, storeError(err)
	}
	if err == nil {
		return api.SalvageResult{Resource: existing, Existing: true}, nil
	}

	var data []byte
	switch {
	case len(req.Bytes) > 0:
		data = req.Bytes
	default:
		if !validSalvageSourceURL(req.SourceURL) {
			return api.SalvageResult{}, fmt.Errorf("%w: source_url must be an http(s) URL with a host", api.ErrInvalidInput)
		}
		if m.fetcher == nil {
			return api.SalvageResult{}, fmt.Errorf("%w: outbound media fetch is not wired", api.ErrStoreUnavailable)
		}
		data, err = m.fetcher.Fetch(ctx, req.SourceURL, api.SalvageMaxBytes)
		if err != nil {
			return api.SalvageResult{}, fmt.Errorf("%w: fetch upstream media: %w", api.ErrStoreUnavailable, err)
		}
		if len(data) == 0 {
			return api.SalvageResult{}, fmt.Errorf("%w: upstream media is empty", api.ErrInvalidInput)
		}
		if int64(len(data)) > api.SalvageMaxBytes {
			return api.SalvageResult{}, fmt.Errorf("%w: fetched object exceeds the %d-byte limit", api.ErrInvalidInput, api.SalvageMaxBytes)
		}
	}

	resource, err := m.ingest.Register(ctx, api.UploadRequest{
		UserID:    req.OwnerUserID,
		UploadKey: req.ReferenceKey,
		Kind:      req.Kind,
		TotalSize: int64(len(data)),
		Mode:      IngestStore,
	}, data)
	if err != nil {
		return api.SalvageResult{}, err
	}

	requestID, err := m.newID()
	if err != nil {
		return api.SalvageResult{}, storeError(err)
	}
	if err := m.audit.Append(ctx, auditmodel.Entry{
		ActorUserID: actor,
		Action:      api.ActionAdminSalvage,
		TargetType:  api.TargetTypeAssetResource,
		TargetID:    resource.ID,
		Summary:     "admin salvage resource " + resource.ID,
		RequestID:   requestID,
		TraceID:     requestID,
		Metadata: map[string]string{
			"resource_id":   resource.ID,
			"owner_user_id": req.OwnerUserID,
			"kind":         req.Kind,
		},
		CreatedAt: m.now(),
	}); err != nil {
		return api.SalvageResult{}, storeError(err)
	}
	return api.SalvageResult{Resource: resource, Existing: false}, nil
}

// salvageKindAllowed closes the media kinds the admin salvage may register.
func salvageKindAllowed(kind string) bool {
	switch kind {
	case "image", "video", "audio", "file":
		return true
	}
	return false
}

// validSalvageSourceURL fails closed on anything but an http(s) URL with a host
// and no embedded credentials; literal private/loopback/link-local IP hosts are
// still refused (AllowPrivate stays false). The scheme/host/userinfo check goes
// through the shared foundation outbound guard; this package only performs that
// shared pre-check. The injected fetcher (RemoteFetcher.Fetch) owns the deeper
// SSRF dial-time check, DNS-rebinding revalidation, private ranges and redirect
// policy via its own outbound client.
func validSalvageSourceURL(raw string) bool {
	_, err := outbound.CheckURL(raw, outbound.Policy{AllowInsecure: true})
	return err == nil
}

// localBackendProbe is an optional marker the local backend driver exposes: its
// verify cycle touches local disk, not a remote backing store, so the admin
// self-check reports skipped rather than a remote round-trip verdict. The
// capability never imports the driver package; the assertion is duck-typed.
type localBackendProbe interface {
	IsLocalBackend() bool
}

// reasonClassifier classifies a backing-store failure into a stable probe
// reason token without the capability importing the driver package.
type reasonClassifier interface {
	ClassifyReason(error) string
}

// probeRateLimitPerMinute bounds the platform self-check to the old admin
// console's 6-per-minute cadence; probeRateWindow is the sliding window.
const (
	probeRateLimitPerMinute = 6
	probeRateWindow         = time.Minute
)

// TestPlatformStorage exercises one write → read-back → delete cycle over the
// active backing store. The probe key and sample are minted here; the verdict
// carries the digest and round-trip byte count, stamped with the current time.
// A backing-store failure is classified as ErrStorageConnectionFailed (wire
// code assets.storage_unavailable), never a false OK; a read-back mismatch
// reports OK=false with Reason read_back_mismatch. The probe object is removed
// on every path, so no test residue persists. The check is serialized behind a
// mutex and limited to probeRateLimitPerMinute per sliding window.
func (m *Module) TestPlatformStorage(ctx context.Context) (api.StorageProbeResult, error) {
	m.probeMu.Lock()
	defer m.probeMu.Unlock()

	if m.objects == nil {
		return api.StorageProbeResult{}, fmt.Errorf("%w: object storage is not wired", api.ErrStorageConnectionFailed)
	}

	// Local backend: the verify cycle is a local disk round-trip, not a remote
	// backing-store self-check; report skipped instead of a false OK or failure.
	if local, ok := m.objects.(localBackendProbe); ok && local.IsLocalBackend() {
		return api.StorageProbeResult{
			OK:       false,
			TestedAt: m.now(),
			Reason:   api.StorageProbeSkipped,
			Message:  "local backend: no remote backing store to self-check",
		}, nil
	}

	count, err := m.kv.Incr(ctx, "probe:platform:storage", 1, probeRateWindow)
	if err != nil {
		return api.StorageProbeResult{}, fmt.Errorf("%w: probe rate-limit counter: %w", api.ErrStorageConnectionFailed, err)
	}
	if count > probeRateLimitPerMinute {
		return api.StorageProbeResult{}, fmt.Errorf("%w: storage self-check rate limited (%d per minute)", api.ErrInvalidInput, probeRateLimitPerMinute)
	}

	id, err := m.newID()
	if err != nil {
		return api.StorageProbeResult{}, err
	}
	sample := []byte("bashart storage self-check probe")
	ok, digest, size, err := m.objects.Verify(ctx, "probe/"+id, sample)
	if err != nil {
		reason := ""
		if c, ok := m.objects.(reasonClassifier); ok {
			reason = c.ClassifyReason(err)
		}
		return api.StorageProbeResult{}, fmt.Errorf("%w: %s: %w", api.ErrStorageConnectionFailed, reason, err)
	}
	result := api.StorageProbeResult{
		OK:       ok,
		TestedAt: m.now(),
		Digest:   digest,
		Bytes:    size,
		Reason:   api.StorageProbeOK,
	}
	if !ok {
		result.Message = "read-back mismatch: probe object bytes did not match the sample"
		result.Reason = api.StorageProbeReadBackMismatch
	}
	return result, nil
}

// ReadResourceAsAdmin returns one resource across users and its stored bytes.
// The location rule mirrors ReadResource: local reads through the local port,
// object_storage through the object-storage port; an unknown location or a
// failed backing read is ErrStoreUnavailable. A missing resource is ErrNotFound.
func (m *Module) ReadResourceAsAdmin(ctx context.Context, resourceID string) (api.Resource, []byte, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return api.Resource{}, nil, fmt.Errorf("%w: resource_id is required", api.ErrInvalidInput)
	}
	resource, err := m.store.ResourceByID(ctx, resourceID)
	if errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, nil, fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
	}
	if err != nil {
		return api.Resource{}, nil, storeError(err)
	}
	if err := requireReady(resource); err != nil {
		return api.Resource{}, nil, err
	}
	switch resource.StorageLocation {
	case "", StorageLocationLocal:
		if m.local == nil {
			return api.Resource{}, nil, fmt.Errorf("%w: local store is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := m.local.Read(ctx, resource.ObjectKey)
		if err != nil {
			return api.Resource{}, nil, fmt.Errorf("%w: read local resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		return resource, data, nil
	case StorageLocationObjectStorage:
		backend, err := m.objectBackend(ctx, resource)
		if err != nil {
			return api.Resource{}, nil, storeError(err)
		}
		if backend == nil {
			return api.Resource{}, nil, fmt.Errorf("%w: object storage is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := backend.Read(ctx, resource.ObjectKey)
		if err != nil {
			return api.Resource{}, nil, fmt.Errorf("%w: read object-storage resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		return resource, data, nil
	default:
		return api.Resource{}, nil, fmt.Errorf("%w: resource %s has unknown storage location %q",
			api.ErrStoreUnavailable, resourceID, resource.StorageLocation)
	}
}

// ReadResourceStreamAsAdmin opens a bounded reader for one resource across
// users. The location rule mirrors ReadResourceAsAdmin: local reads through
// the local port (the whole local object is buffered behind the reader),
// object_storage through the object-storage streamer; a backend that cannot
// stream fails closed as ErrLocationUnavailable. A missing resource is
// ErrNotFound. The caller owns the returned ReadCloser.
func (m *Module) ReadResourceStreamAsAdmin(ctx context.Context, resourceID, mode string, start, length int64) (api.Resource, io.ReadCloser, int64, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return api.Resource{}, nil, 0, fmt.Errorf("%w: resource_id is required", api.ErrInvalidInput)
	}
	resource, err := m.store.ResourceByID(ctx, resourceID)
	if errors.Is(err, api.ErrNotFound) {
		return api.Resource{}, nil, 0, fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
	}
	if err != nil {
		return api.Resource{}, nil, 0, storeError(err)
	}
	if err := requireReady(resource); err != nil {
		return api.Resource{}, nil, 0, err
	}
	key := resource.ObjectKey
	if strings.EqualFold(strings.TrimSpace(mode), "playback") && resource.PlaybackObjectKey != "" {
		key = resource.PlaybackObjectKey
	}
	switch resource.StorageLocation {
	case "", StorageLocationLocal:
		if m.local == nil {
			return api.Resource{}, nil, 0, fmt.Errorf("%w: local store is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := m.local.Read(ctx, key)
		if err != nil {
			return api.Resource{}, nil, 0, fmt.Errorf("%w: read local resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		reader, size, err := boundedSectionReader(bytes.NewReader(data), start, length)
		if err != nil {
			return api.Resource{}, nil, 0, err
		}
		return resource, io.NopCloser(reader), size, nil
	case StorageLocationObjectStorage:
		backend, err := m.objectBackend(ctx, resource)
		if err != nil {
			return api.Resource{}, nil, 0, storeError(err)
		}
		if backend == nil {
			return api.Resource{}, nil, 0, fmt.Errorf("%w: object storage is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		streamer, ok := backend.(api.ObjectsStream)
		if !ok {
			return api.Resource{}, nil, 0, fmt.Errorf("%w: bound object-storage backend does not support streaming", api.ErrLocationUnavailable)
		}
		reader, size, err := streamer.ReadStream(ctx, key, start, length)
		if err != nil {
			return api.Resource{}, nil, 0, fmt.Errorf("%w: read object-storage resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		return resource, reader, size, nil
	default:
		return api.Resource{}, nil, 0, fmt.Errorf("%w: resource %s has unknown storage location %q",
			api.ErrStoreUnavailable, resourceID, resource.StorageLocation)
	}
}

// boundedSectionReader returns a reader over the [start, start+length) section
// of data, plus the whole object size. length <= 0 reads to EOF. A negative or
// out-of-range start is rejected as invalid input rather than silently truncated.
func boundedSectionReader(data *bytes.Reader, start, length int64) (io.Reader, int64, error) {
	total := data.Size()
	if start < 0 || start > total {
		return nil, total, fmt.Errorf("%w: range start %d exceeds the %d-byte object", api.ErrInvalidInput, start, total)
	}
	if _, err := data.Seek(start, io.SeekStart); err != nil {
		return nil, total, err
	}
	var reader io.Reader = data
	if length > 0 {
		reader = io.LimitReader(data, length)
	}
	return reader, total, nil
}

// AcquireAssetReference records one durable consumer binding before that
// consumer commits its own record. The store atomically verifies the owned
// resource and the delete seal, so a resource deletion that won first refuses
// this acquire and an acquired binding blocks a later seal.
func (m *Module) AcquireAssetReference(ctx context.Context, ownerUserID, refID, resourceID, kind, assetID, versionID string) error {
	ownerUserID, refID, resourceID = strings.TrimSpace(ownerUserID), strings.TrimSpace(refID), strings.TrimSpace(resourceID)
	if ownerUserID == "" || refID == "" || resourceID == "" {
		return fmt.Errorf("%w: owner_user_id, ref_id and resource_id are required", api.ErrInvalidInput)
	}
	return m.store.AcquireAssetReference(ctx, ownerUserID, refID, resourceID,
		strings.TrimSpace(kind), strings.TrimSpace(assetID), strings.TrimSpace(versionID))
}

// ReleaseAssetReference removes exactly one binding (owner_user_id + ref_id)
// from the assets ledger. It never deletes the resource and never another
// binding; repeating it is idempotent.
func (m *Module) ReleaseAssetReference(ctx context.Context, ownerUserID, refID string) error {
	ownerUserID, refID = strings.TrimSpace(ownerUserID), strings.TrimSpace(refID)
	if ownerUserID == "" || refID == "" {
		return fmt.Errorf("%w: owner_user_id and ref_id are required", api.ErrInvalidInput)
	}
	return m.store.ReleaseAssetReference(ctx, ownerUserID, refID)
}

// ResourceByID returns one resource by its own id, cross-user read for the
// ledger/announcement consumers. A missing row is ErrNotFound. The store port
// owns the row facts; this is a thin forwarding seam, no second read rule.
func (m *Module) ResourceByID(ctx context.Context, resourceID string) (api.Resource, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return api.Resource{}, fmt.Errorf("%w: resource_id is required", api.ErrInvalidInput)
	}
	return m.store.ResourceByID(ctx, resourceID)
}

// ReferenceDetails returns the durable bindings of one resource: ledger rows
// plus version/representation facts. An empty slice means no reference; the
// store port owns the arbitration facts.
func (m *Module) ReferenceDetails(ctx context.Context, resourceID string) ([]api.ResourceReference, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return nil, fmt.Errorf("%w: resource_id is required", api.ErrInvalidInput)
	}
	return m.store.ReferenceDetails(ctx, resourceID)
}

// ResolveURL signs one stable read URL for the browser. The lifetime is the
// assets access_url_ttl_seconds policy leaf.
func (m *Module) ResolveURL(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
	return m.access.Sign(ctx, userID, resourceID, mode)
}

// ResolveProviderURL signs one stable read URL for an external provider
// (generation input, model asset input): the caller hands the URL to an upstream
// service, never to the browser. The lifetime is the assets
// provider_access_url_ttl_seconds policy leaf. Ownership, the signing window and
// the sealed descriptor are the same rules ResolveURL applies.
func (m *Module) ResolveProviderURL(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
	return m.access.SignForProvider(ctx, userID, resourceID, mode)
}

// DecodeReadToken authenticates a sealed read descriptor (the `?d=` parameter
// of a signed URL) and returns it only to the user it was issued for. A token
// issued to another user is reported as ErrNotFound so the endpoint never
// confirms a foreign token; decryption and the descriptor format stay in the
// access invariant (AES-256-GCM), never in the HTTP surface.
func (m *Module) DecodeReadToken(ctx context.Context, userID, token string) (access.Descriptor, error) {
	if userID == "" || token == "" {
		return access.Descriptor{}, fmt.Errorf("%w: user_id and token are required", api.ErrInvalidInput)
	}
	descriptor, err := m.access.Open(token)
	if err != nil {
		return access.Descriptor{}, err
	}
	if descriptor.UserID != userID {
		return access.Descriptor{}, fmt.Errorf("%w: read descriptor not found", api.ErrNotFound)
	}
	return descriptor, nil
}


// Create registers one catalog asset.
func (m *Module) Create(ctx context.Context, ownerUserID, folderID, name, kind string) (api.Asset, error) {
	return m.catalog.Create(ctx, ownerUserID, folderID, name, kind)
}

// Get reads one catalog asset of ownerUserID.
func (m *Module) Get(ctx context.Context, ownerUserID, assetID string) (api.Asset, error) {
	return m.catalog.Get(ctx, ownerUserID, assetID)
}

// Pin validates that an asset version exists before a consumer references it.
func (m *Module) Pin(ctx context.Context, ownerUserID, assetID string, version int32) (api.AssetVersion, error) {
	return m.catalog.Pin(ctx, ownerUserID, assetID, version)
}

// AssetVersionByResource returns the owner's earliest catalog version linked to
// a stored resource. It is the narrow read seam for consumers that only hold a
// produced task resource id; a foreign or unlinked resource is ErrNotFound.
func (m *Module) AssetVersionByResource(ctx context.Context, ownerUserID, resourceID string) (api.AssetVersion, error) {
	ownerUserID, resourceID = strings.TrimSpace(ownerUserID), strings.TrimSpace(resourceID)
	if ownerUserID == "" || resourceID == "" {
		return api.AssetVersion{}, fmt.Errorf("%w: owner_user_id and resource_id are required", api.ErrInvalidInput)
	}
	version, err := m.store.AssetVersionByResource(ctx, ownerUserID, resourceID)
	if err != nil {
		return api.AssetVersion{}, storeError(err)
	}
	return version, nil
}

// CreateFolder registers one catalog folder of ownerUserID. A parent folder must
// exist and belong to the same owner; a foreign parent is reported as missing.
func (m *Module) CreateFolder(ctx context.Context, ownerUserID, parentID, name string) (api.AssetFolder, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	name = strings.TrimSpace(name)
	parentID = strings.TrimSpace(parentID)
	if ownerUserID == "" || name == "" {
		return api.AssetFolder{}, fmt.Errorf("%w: owner_user_id and name are required", api.ErrInvalidInput)
	}
	if len(name) > 255 {
		return api.AssetFolder{}, fmt.Errorf("%w: name is longer than 255 bytes", api.ErrInvalidInput)
	}
	if parentID != "" {
		parent, err := m.store.AssetFolder(ctx, parentID)
		if errors.Is(err, api.ErrNotFound) {
			return api.AssetFolder{}, fmt.Errorf("%w: folder %s does not exist", api.ErrNotFound, parentID)
		}
		if err != nil {
			return api.AssetFolder{}, storeError(err)
		}
		if parent.OwnerUserID != ownerUserID {
			return api.AssetFolder{}, fmt.Errorf("%w: folder %s does not exist", api.ErrNotFound, parentID)
		}
	}
	id, err := m.newID()
	if err != nil {
		return api.AssetFolder{}, err
	}
	folder := api.AssetFolder{
		ID:          id,
		OwnerUserID: ownerUserID,
		ParentID:    parentID,
		Name:        name,
		CreatedAt:   m.now(),
	}
	if err := m.store.InsertAssetFolder(ctx, folder); err != nil {
		return api.AssetFolder{}, storeError(err)
	}
	return folder, nil
}

// AddVersion appends the next version of an asset the caller owns, binding it
// to a resource of the same owner. This is the write-side gap the catalog had:
// Pin could never succeed because no version row could ever be written. The
// catalog facade is G1-capped at three methods, so the write lives on the
// aggregate over the same api.Store port (like ReleaseUpload).
func (m *Module) AddVersion(ctx context.Context, ownerUserID, assetID, resourceID string) (api.AssetVersion, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	assetID = strings.TrimSpace(assetID)
	resourceID = strings.TrimSpace(resourceID)
	if ownerUserID == "" || assetID == "" || resourceID == "" {
		return api.AssetVersion{}, fmt.Errorf("%w: owner_user_id, asset_id and resource_id are required", api.ErrInvalidInput)
	}
	if _, err := m.ownedAsset(ctx, ownerUserID, assetID); err != nil {
		return api.AssetVersion{}, err
	}
	if err := m.ownedResource(ctx, ownerUserID, resourceID); err != nil {
		return api.AssetVersion{}, err
	}
	id, err := m.newID()
	if err != nil {
		return api.AssetVersion{}, err
	}
	now := m.now()
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		current, err := m.store.NextAssetVersion(ctx, assetID)
		if err != nil {
			return api.AssetVersion{}, storeError(err)
		}
		version := api.AssetVersion{
			ID:         id,
			AssetID:    assetID,
			Version:    current + 1,
			ResourceID: resourceID,
			CreatedAt:  now,
		}
		if err := m.store.InsertAssetVersion(ctx, version); err != nil {
			// A concurrent writer took the same version number: re-read the
			// maximum and try again. (asset_id, version) is the unique arbiter.
			lastErr = err
			continue
		}
		return version, nil
	}
	return api.AssetVersion{}, storeError(lastErr)
}

// AddRepresentation appends one derivative resource to a version whose asset
// belongs to the caller. Both the version's asset and the derivative resource
// must be owned by ownerUserID.
func (m *Module) AddRepresentation(ctx context.Context, ownerUserID, versionID, kind, resourceID string) (api.AssetRepresentation, error) {
	ownerUserID = strings.TrimSpace(ownerUserID)
	versionID = strings.TrimSpace(versionID)
	kind = strings.TrimSpace(kind)
	resourceID = strings.TrimSpace(resourceID)
	if ownerUserID == "" || versionID == "" || kind == "" || resourceID == "" {
		return api.AssetRepresentation{}, fmt.Errorf("%w: owner_user_id, version_id, kind and resource_id are required", api.ErrInvalidInput)
	}
	if len(kind) > 64 {
		return api.AssetRepresentation{}, fmt.Errorf("%w: kind is longer than 64 bytes", api.ErrInvalidInput)
	}
	version, err := m.store.AssetVersionByID(ctx, versionID)
	if errors.Is(err, api.ErrNotFound) {
		return api.AssetRepresentation{}, fmt.Errorf("%w: version %s does not exist", api.ErrNotFound, versionID)
	}
	if err != nil {
		return api.AssetRepresentation{}, storeError(err)
	}
	if _, err := m.ownedAsset(ctx, ownerUserID, version.AssetID); err != nil {
		return api.AssetRepresentation{}, err
	}
	if err := m.ownedResource(ctx, ownerUserID, resourceID); err != nil {
		return api.AssetRepresentation{}, err
	}
	id, err := m.newID()
	if err != nil {
		return api.AssetRepresentation{}, err
	}
	rep := api.AssetRepresentation{
		ID:             id,
		AssetVersionID: versionID,
		Kind:           kind,
		ResourceID:     resourceID,
		CreatedAt:      m.now(),
	}
	if err := m.store.InsertAssetRepresentation(ctx, rep); err != nil {
		return api.AssetRepresentation{}, storeError(err)
	}
	return rep, nil
}

// ownedAsset reads one asset and enforces that it belongs to ownerUserID. A
// foreign asset is ErrNotFound: the capability never confirms it exists.
func (m *Module) ownedAsset(ctx context.Context, ownerUserID, assetID string) (api.Asset, error) {
	asset, err := m.store.Asset(ctx, assetID)
	if errors.Is(err, api.ErrNotFound) {
		return api.Asset{}, fmt.Errorf("%w: asset %s", api.ErrNotFound, assetID)
	}
	if err != nil {
		return api.Asset{}, storeError(err)
	}
	if asset.OwnerUserID != ownerUserID {
		return api.Asset{}, fmt.Errorf("%w: asset %s", api.ErrNotFound, assetID)
	}
	return asset, nil
}

// ownedResource enforces that a resource exists and belongs to ownerUserID.
func (m *Module) ownedResource(ctx context.Context, ownerUserID, resourceID string) error {
	if _, err := m.store.Resource(ctx, ownerUserID, resourceID); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return fmt.Errorf("%w: resource %s", api.ErrNotFound, resourceID)
		}
		return storeError(err)
	}
	return nil
}

// Probe inspects media bytes with the pure-Go MP4 parser.
func (m *Module) Probe(data []byte) (api.ProbeInfo, error) {
	return m.probe.Probe(data)
}

// RetryDeletions runs one leased sweep of the deletion outbox.
func (m *Module) RetryDeletions(ctx context.Context, owner string, limit int) (int, error) {
	return m.deletion.RetryDue(ctx, owner, limit)
}

// OffloadLocal tries object storage and keeps the bytes local when it is down.
func (m *Module) OffloadLocal(ctx context.Context, req offload.Request) (offload.Result, error) {
	return m.offload.Fallback(ctx, req)
}

// DrainOffloads runs one leased sweep of the offload outbox.
func (m *Module) DrainOffloads(ctx context.Context, owner string, limit int) (int, error) {
	return m.offload.Drain(ctx, owner, limit)
}

// BackfillProbe is the startup backfill contract: it only runs while this
// instance holds the distributed lease.
func (m *Module) BackfillProbe(ctx context.Context, owner string) (int, error) {
	return m.probe.Backfill(ctx, owner)
}

// ReclaimTrash runs one recycle-bin retention sweep and returns the number of
// resources that were permanently deleted. The retention window comes from the
// assets runtime policy read at call time: an absent (nil) or negative
// recycle_bin_retention_days resolves to the 30-day default, and an explicit 0
// means "never clean up", which skips the sweep entirely. A policy store that
// cannot be read keeps the default caliber (the policy facade never fails a read
// closed), so an unreachable settings store does not stop trash from expiring.
//
// Each candidate is purged through the existing deletion path (object first,
// then row), so a failed physical delete becomes a retryable outbox job and one
// failing resource never aborts the batch.
func (m *Module) ReclaimTrash(ctx context.Context, limit int) (int, error) {
	doc, _, _ := m.policy.Policy(ctx)
	days := m.policy.RecycleBinRetentionDays(doc)
	if days <= 0 {
		return 0, nil
	}
	cutoff := m.now().Add(-time.Duration(days) * 24 * time.Hour)
	return m.deletion.ReclaimTrash(ctx, cutoff, limit)
}

// ReclaimUnreferenced runs one unreferenced-upload retention sweep: active rows
// committed at or before the orphan-grace cutoff that still carry no durable
// reference are purged through the deletion arbitration. The arbitration re-checks
// references in its own transaction, so a row that became referenced after the
// candidate snapshot survives. It is the worker sweep seam consumed by the
// assembly maintenance schedule.
func (m *Module) ReclaimUnreferenced(ctx context.Context, limit int) (int, error) {
	cutoff := m.now().Add(-UnreferencedGrace)
	return m.deletion.ReclaimUnreferenced(ctx, cutoff, limit)
}

// ListMigrationJobs returns one ordered page of storage migration jobs.
func (m *Module) ListMigrationJobs(ctx context.Context, filter api.MigrationFilter) (api.MigrationPage, error) {
	if m.migrate == nil {
		return api.MigrationPage{}, fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable)
	}
	page, err := m.migrate.List(ctx, migrate.Filter{
		Status:           filter.Status,
		ResourceID:       filter.ResourceID,
		SourceLocationID: filter.SourceLocationID,
		TargetLocationID: filter.TargetLocationID,
		Page:             filter.Page,
		PageSize:         filter.PageSize,
	})
	if err != nil {
		return api.MigrationPage{}, err
	}
	out := api.MigrationPage{
		Items:    make([]api.MigrationJob, 0, len(page.Items)),
		Total:    page.Total,
		Page:     page.Page,
		PageSize: page.PageSize,
	}
	for _, job := range page.Items {
		out.Items = append(out.Items, migrateJobDTO(job))
	}
	return out, nil
}

// BackfillMigration enqueues pending migration jobs for the still-unmigrated
// candidates of the target location.
func (m *Module) BackfillMigration(ctx context.Context, targetLocationID string, limit int) (int, int, error) {
	if m.migrate == nil {
		return 0, 0, fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable)
	}
	return m.migrate.Backfill(ctx, targetLocationID, limit)
}

// RetryMigration resets one terminal failed migration job back to pending.
func (m *Module) RetryMigration(ctx context.Context, jobID string) error {
	if m.migrate == nil {
		return fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable)
	}
	return m.migrate.Retry(ctx, jobID)
}

// DrainMigrations claims one batch of due migration jobs for one owner and
// executes them. It is the worker sweep seam consumed by the assembly scheduler.
func (m *Module) DrainMigrations(ctx context.Context, owner string, limit int) (int, error) {
	if m.migrate == nil {
		return 0, fmt.Errorf("%w: storage migration is not wired", api.ErrStoreUnavailable)
	}
	return m.migrate.Drain(ctx, owner, limit)
}

// GetPolicy reads the current assets runtime policy document and its revision.
// An absent row or a store failure serves the built-in default at revision 0.
func (m *Module) GetPolicy(ctx context.Context) (api.AssetsPolicy, int64, error) {
	return m.policy.Policy(ctx)
}

// SavePolicy validates, normalizes and persists one assets runtime policy
// document under CAS, returning the new revision.
func (m *Module) SavePolicy(ctx context.Context, actorID string, doc api.AssetsPolicy, expectedRevision int64) (int64, error) {
	return m.policy.SavePolicy(ctx, actorID, doc, expectedRevision)
}

// ResetPolicy restores the built-in default assets runtime policy under CAS.
func (m *Module) ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.policy.ResetPolicy(ctx, actorID, expectedRevision)
}

// migrationJobsStore is the persistence seam the migration outbox consumes. It
// mirrors the store adapter; the row port exposes migration facts as api DTOs so
// the internal job/filter types never leave the capability.
type migrationJobsStore interface {
	InsertMigrationJob(ctx context.Context, job migrate.Job) (bool, error)
	ClaimMigrationJobs(ctx context.Context, owner string, now time.Time, limit int, lease time.Duration) ([]migrate.Job, error)
	FinishMigrationJob(ctx context.Context, id, status, lastError, lastErrorCode string, attempts int, next, completedAt time.Time) error
	SucceedMigrationJob(ctx context.Context, job migrate.Job, snapshot api.LocationSnapshot, now time.Time) (bool, error)
	ListMigrationJobs(ctx context.Context, filter migrate.Filter) (migrate.Page, error)
	ListResourcesForMigration(ctx context.Context, targetLocationID string, limit int) ([]api.Resource, error)
	GetMigrationJob(ctx context.Context, id string) (migrate.Job, error)
	ResetMigrationJob(ctx context.Context, id string, next time.Time) error
}

// migrateJobDTO projects one internal migration row onto the api DTO.
func migrateJobDTO(job migrate.Job) api.MigrationJob {
	return api.MigrationJob{
		ID:               job.ID,
		ResourceID:       job.ResourceID,
		UserID:           job.UserID,
		SourceLocationID: job.SourceLocationID,
		TargetLocationID: job.TargetLocationID,
		SourceObjectKey:  job.SourceObjectKey,
		TargetObjectKey:  job.TargetObjectKey,
		Status:           job.Status,
		Attempts:         job.Attempts,
		LastError:         job.LastError,
		LastErrorCode:    job.LastErrorCode,
		LeaseOwner:       job.LeaseOwner,
		LeaseExpiresAt:   job.LeaseExpiresAt,
		NextAttemptAt:    job.NextAttemptAt,
		CreatedAt:        job.CreatedAt,
		UpdatedAt:        job.UpdatedAt,
		CompletedAt:      job.CompletedAt,
	}
}

// compositeRefs combines the externally injected cross-domain reference checker
// with the capability's own catalog reference source (asset versions and
// representations). A resource is referenced when either says so: an injected
// checker can only add protection, never hide a pinned catalog reference.
type compositeRefs struct {
	external api.RefChecker
	catalog  interface {
		CatalogReferenced(ctx context.Context, resourceID string) (bool, error)
	}
}

// Referenced reports whether any reference still points at the resource. A
// checker error is returned as-is so deletion fails closed.
func (c compositeRefs) Referenced(ctx context.Context, resourceID string) (bool, error) {
	referenced, err := c.external.Referenced(ctx, resourceID)
	if err != nil || referenced {
		return referenced, err
	}
	return c.catalog.CatalogReferenced(ctx, resourceID)
}

// kvLease adapts the shared atomic counter to the probe lease port: the first
// increment of a free key wins the lease, later increments do not.
type kvLease struct {
	kv api.KV
}

// TryAcquire claims the lease when the counter was absent.
func (l kvLease) TryAcquire(ctx context.Context, key, owner string, ttl time.Duration) (bool, error) {
	count, err := l.kv.Incr(ctx, key, 1, ttl)
	if err != nil {
		return false, err
	}
	return count == 1, nil
}

func wiring(message string) error {
	return errclass.NewError(errclass.ClassInternal, "assets.wiring", message)
}

// storeError wraps a persistence failure in the capability sentinel while
// keeping its already-classified errors.
func storeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) ||
		errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrDeletionPending) ||
		errors.Is(err, api.ErrReferenced) || errors.Is(err, api.ErrStorageConnectionFailed) ||
		errors.Is(err, api.ErrLocationInUse) ||
		errors.Is(err, api.ErrLocationUnavailable) || errors.Is(err, api.ErrCredentialsUnavailable) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
