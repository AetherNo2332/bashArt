package assets

import (
	"context"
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
// implements api.ResourceManager, api.QuotaChecker, api.AssetCatalog and
// api.MediaProber. It has no state of its own: every mutable fact is behind an
// injected port, so a second Module over the same ports is the same capability.
type Module struct {
	store    api.Store
	quota    *quota.T
	ingest   *ingest.T
	access   *access.T
	deletion *deletion.T
	offload  *offload.T
	probe    *probe.T
	catalog  *catalog.T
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
	case deps.StorageSetting == nil || deps.UserStorageSetting == nil || deps.SystemStorageSetting == nil:
		return nil, wiring("api.Deps storage setting lookups are required")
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
		Sessions:   deps.Store,
		Active:     deps.Store,
		Objects:    deps.Objects,
		Resources:  deps.Store,
		Usage:      deps.Store,
		Now:        deps.Clock.Now,
		NewID:      deps.IDGen.NewID,
		ChunkSize:  ChunkSize,
		Tolerance:  ChunkSizeTolerance,
		SessionTTL: ChunkSessionTTL,
		MaxActive:  MaxActiveChunkSessions,
	})
	if err != nil {
		return nil, err
	}
	accessT, err := access.New(access.Deps{
		Resources:      deps.Store,
		StorageSetting: deps.StorageSetting,
		UserHistory:    deps.UserStorageSetting,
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
		Refs:        deps.Refs,
		Rows:        deps.Store,
		Objects:     deps.Objects,
		Jobs:        deps.Store,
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
		Lease: kvLease{kv: deps.KV},
		Now:   deps.Clock.Now,
		Limits: probe.Limits{
			Timeout:      ProbeTimeout,
			MaxDimension: MaxDimension,
			MaxMoovSize:  MaxMoovSize,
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
		store:    deps.Store,
		quota:    quotaT,
		ingest:   ingestT,
		access:   accessT,
		deletion: deletionT,
		offload:  offloadT,
		probe:    probeT,
		catalog:  catalogT,
	}, nil
}

// Resource reads one owned resource row for trusted consumer adapters. It is a
// concrete assembly-facing method, not a replacement for the signed-URL
// ResourceManager contract: it never returns a URL or object key to a client.
func (m *Module) Resource(ctx context.Context, userID, resourceID string) (api.Resource, error) {
	resource, err := m.store.Resource(ctx, userID, resourceID)
	if err != nil {
		return api.Resource{}, err
	}
	if resource.ID == "" || resource.UserID != userID {
		return api.Resource{}, api.ErrNotFound
	}
	return resource, nil
}

// ReserveUpload checks quota and records the reservation of one upload.
func (m *Module) ReserveUpload(ctx context.Context, req api.UploadRequest) (api.Reservation, error) {
	return m.quota.Reserve(ctx, req)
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
	return m.ingest.Register(ctx, req)
}

// RegisterStore records a server-side stored object.
func (m *Module) RegisterStore(ctx context.Context, req api.UploadRequest) (api.Resource, error) {
	req.Mode = IngestStore
	return m.ingest.Register(ctx, req)
}

// DeleteResources arbitrates references and deletes physical objects first.
func (m *Module) DeleteResources(ctx context.Context, userID string, resourceIDs []string) (api.DeleteResult, error) {
	return m.deletion.Delete(ctx, userID, resourceIDs)
}

// ResolveURL signs one stable read URL.
func (m *Module) ResolveURL(ctx context.Context, userID, resourceID, mode string) (api.ResolvedURL, error) {
	return m.access.Sign(ctx, userID, resourceID, mode)
}

// Status reports the storage quota of one user.
func (m *Module) Status(ctx context.Context, userID string) (api.QuotaStatus, error) {
	return m.quota.Status(ctx, userID)
}

// CanWrite admits or refuses one write.
func (m *Module) CanWrite(ctx context.Context, userID string, size int64) error {
	return m.quota.CanWrite(ctx, userID, size)
}

// Create registers one catalog asset.
func (m *Module) Create(ctx context.Context, ownerUserID, folderID, name, kind string) (api.Asset, error) {
	return m.catalog.Create(ctx, ownerUserID, folderID, name, kind)
}

// Get reads one catalog asset.
func (m *Module) Get(ctx context.Context, assetID string) (api.Asset, error) {
	return m.catalog.Get(ctx, assetID)
}

// Pin validates that an asset version exists before a consumer references it.
func (m *Module) Pin(ctx context.Context, assetID string, version int32) (api.AssetVersion, error) {
	return m.catalog.Pin(ctx, assetID, version)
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
