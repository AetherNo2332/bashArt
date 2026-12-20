package assets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/assets/access"
	"bashart/backend/capability/assets/api"
	"bashart/backend/capability/assets/catalog"
	"bashart/backend/capability/assets/deletion"
	"bashart/backend/capability/assets/ingest"
	"bashart/backend/capability/assets/offload"
	"bashart/backend/capability/assets/probe"
	"bashart/backend/capability/assets/quota"
	"bashart/backend/foundation/errclass"
)

// Module is the assets aggregate. It holds the seven invariant subpackages and
// implements api.ResourceManager, api.ResourceReader, api.QuotaChecker,
// api.AssetCatalog, api.MediaProber and api.AdminResources. It has no state of
// its own: every
// mutable fact is behind an injected port, so a second Module over the same
// ports is the same capability.
type Module struct {
	quota    *quota.T
	ingest   *ingest.T
	access   *access.T
	deletion *deletion.T
	offload  *offload.T
	probe    *probe.T
	catalog  *catalog.T

	// Granting capacity is an admin write to user_storage_grants that does not
	// belong to a single invariant subpackage facade; it is expressed over the
	// same reservations port the quota subpackage uses. Releasing a reservation
	// (durable row + shared day-counter rollback) is owned by quota.Release.
	// store is kept for ReserveUpload's idempotent short-circuit on an upload
	// that already materialised a resource.
	reservations api.Reservations
	store        api.Store
	objects      api.Objects
	local        api.Local
	now          func() time.Time
	newID        func() (string, error)
}

// New is the only constructor of the assets capability. It validates every port
// and builds the subpackages; a wiring mistake fails here, not at first use.
func New(deps api.Deps) (*Module, error) {
	switch {
	case deps.Objects == nil:
		return nil, wiring("api.Deps.Objects is required")
	case deps.KV == nil:
		return nil, wiring("api.Deps.KV is required")
	case deps.Reservations == nil:
		return nil, wiring("api.Deps.Reservations is required")
	case deps.Store == nil:
		return nil, wiring("api.Deps.Store is required")
	case deps.Refs == nil:
		return nil, wiring("api.Deps.Refs is required")
	case deps.Clock == nil:
		return nil, wiring("api.Deps.Clock is required")
	case deps.IDGen == nil:
		return nil, wiring("api.Deps.IDGen is required")
	case deps.Local == nil:
		return nil, wiring("api.Deps.Local is required")
	// D12: there is no user storage-history source in Slice 1, so the access
	// fallback is StorageSetting -> System and no user-level lookup exists.
	case deps.StorageSetting == nil || deps.SystemStorageSetting == nil:
		return nil, wiring("api.Deps storage setting lookups are required")
	case deps.Audit == nil:
		return nil, wiring("api.Deps.Audit is required")
	}

	quotaT, err := quota.New(quota.Deps{
		Reservations:   deps.Reservations,
		Counters:       deps.KV,
		Now:            deps.Clock.Now,
		NewID:          deps.IDGen.NewID,
		DailyBudget:    DailyUploadBudgetBytes,
		ReservationTTL: ReservationTTL,
	})
	if err != nil {
		return nil, err
	}
	ingestT, err := ingest.New(ingest.Deps{
		Sessions:     deps.Store,
		Active:       deps.Store,
		Objects:      deps.Objects,
		Resources:    deps.Store,
		Quota:        quotaT,
		Reservations: deps.Reservations,
		Now:          deps.Clock.Now,
		NewID:        deps.IDGen.NewID,
		ChunkSize:    ChunkSize,
		Tolerance:    ChunkSizeTolerance,
		SessionTTL:   ChunkSessionTTL,
		MaxActive:    MaxActiveChunkSessions,
	})
	if err != nil {
		return nil, err
	}
	accessT, err := access.New(access.Deps{
		Resources:      deps.Store,
		StorageSetting: deps.StorageSetting,
		System:         deps.SystemStorageSetting,
		Now:            deps.Clock.Now,
		SealKey:        deps.SealKey,
		TTL:            SignedURLTTL,
		Divisor:        SigningWindowDivisor,
	})
	if err != nil {
		return nil, err
	}
	deletionT, err := deletion.New(deletion.Deps{
		Refs:        compositeRefs{external: deps.Refs, catalog: deps.Store},
		Rows:        deps.Store,
		Objects:     deps.Objects,
		Jobs:        deps.Store,
		Audit:       deps.Audit,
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
	return &Module{
		quota:        quotaT,
		ingest:       ingestT,
		access:       accessT,
		deletion:     deletionT,
		offload:      offloadT,
		probe:        probeT,
		catalog:      catalogT,
		reservations: deps.Reservations,
		store:        deps.Store,
		objects:      deps.Objects,
		local:        deps.Local,
		now:          deps.Clock.Now,
		newID:        deps.IDGen.NewID,
	}, nil
}

// ReserveUpload checks quota and records the reservation of one upload. It is
// idempotent on (user_id, upload_key): a live reservation of the same size is
// returned unchanged; an upload that already materialised a resource is never
// reserved again (the zero Reservation is returned and any ghost reservation
// left for that key is released); a live reservation of another size is
// ErrInvalidInput; an expired one is released and replaced.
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
	return m.quota.Reserve(ctx, req)
}

// ReleaseUpload releases the reservation of an upload that will not complete
// and subtracts only its share from the shared day counter, so the day's other
// (and already consumed) usage survives. Releasing an absent reservation is a
// no-op (release is idempotent). The durable row release and the day-counter
// rollback (key, TTL and clamp) are owned by the quota subpackage.
func (m *Module) ReleaseUpload(ctx context.Context, userID, uploadKey string) error {
	return m.quota.Release(ctx, userID, uploadKey)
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
		if m.objects == nil {
			return nil, fmt.Errorf("%w: object storage is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := m.objects.Read(ctx, resource.ObjectKey)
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
// resources across users.
func (m *Module) ListResources(ctx context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error) {
	for _, scope := range filter.Scopes {
		if _, err := normalizeResourceScope(scope); err != nil {
			return api.AdminResourcePage{}, err
		}
	}
	page, err := m.store.ListResourcesAdmin(ctx, filter)
	if err != nil {
		return api.AdminResourcePage{}, storeError(err)
	}
	return page, nil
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
	return result, nil
}

// TestPlatformStorage exercises one write → read-back → delete cycle over the
// active backing store. The probe key and sample are minted here; the verdict
// carries the digest and round-trip byte count, stamped with the current time.
// A backing-store failure is classified as ErrStorageConnectionFailed (wire
// code assets.storage_unavailable), never a false OK; a read-back mismatch
// reports OK=false with Reason read_back_mismatch. The probe object is removed
// on every path, so no test residue persists.
func (m *Module) TestPlatformStorage(ctx context.Context) (api.StorageProbeResult, error) {
	if m.objects == nil {
		return api.StorageProbeResult{}, fmt.Errorf("%w: object storage is not wired", api.ErrStorageConnectionFailed)
	}
	id, err := m.newID()
	if err != nil {
		return api.StorageProbeResult{}, err
	}
	sample := []byte("bashart storage self-check probe")
	ok, digest, size, err := m.objects.Verify(ctx, "probe/"+id, sample)
	if err != nil {
		return api.StorageProbeResult{}, fmt.Errorf("%w: %v", api.ErrStorageConnectionFailed, err)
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
		if m.objects == nil {
			return api.Resource{}, nil, fmt.Errorf("%w: object storage is not wired for resource %s", api.ErrStoreUnavailable, resourceID)
		}
		data, err := m.objects.Read(ctx, resource.ObjectKey)
		if err != nil {
			return api.Resource{}, nil, fmt.Errorf("%w: read object-storage resource %s: %w", api.ErrStoreUnavailable, resourceID, err)
		}
		return resource, data, nil
	default:
		return api.Resource{}, nil, fmt.Errorf("%w: resource %s has unknown storage location %q",
			api.ErrStoreUnavailable, resourceID, resource.StorageLocation)
	}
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

// ResolveURL signs one stable read URL.
func (m *Module) ResolveURL(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
	return m.access.Sign(ctx, userID, resourceID, mode)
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

// Status reports the storage quota of one user.
func (m *Module) Status(ctx context.Context, userID string) (api.QuotaStatus, error) {
	return m.quota.Status(ctx, userID)
}

// CanWrite admits or refuses one write.
func (m *Module) CanWrite(ctx context.Context, userID string, size int64) error {
	return m.quota.CanWrite(ctx, userID, size)
}

// GrantStorage is the write path to user_storage_grants: it sets the user's
// storage grant in bytes. A positive value replaces the finite default base
// grant, zero resets the user to that default. Raising the grant above usage
// clears the over-limit clock; lowering it below usage starts the grace clock.
func (m *Module) GrantStorage(ctx context.Context, userID string, grantedBytes int64) error {
	if userID == "" {
		return fmt.Errorf("%w: user_id is required", api.ErrInvalidInput)
	}
	if grantedBytes < 0 {
		return fmt.Errorf("%w: granted_bytes must be >= 0", api.ErrInvalidInput)
	}
	if err := m.reservations.Grant(ctx, userID, grantedBytes, m.now()); err != nil {
		return storeError(err)
	}
	return nil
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
// aggregate over the same api.Store port (like GrantStorage / ReleaseUpload).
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
// keeping its already-classified errors (see quota/internal.StoreError).
func storeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrStoreUnavailable) || errors.Is(err, api.ErrNotFound) ||
		errors.Is(err, api.ErrInvalidInput) || errors.Is(err, api.ErrDeletionPending) ||
		errors.Is(err, api.ErrReferenced) || errors.Is(err, api.ErrStorageConnectionFailed) {
		return err
	}
	return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
}
