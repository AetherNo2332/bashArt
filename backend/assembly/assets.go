package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	assetspolicy "bashart/backend/capability/assets/policy"
	assetstore "bashart/backend/capability/assets/store"
	assetssurface "bashart/backend/capability/assets/surface/http"
	"bashart/backend/capability/audit"
	"bashart/backend/capability/identity"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/storagequota"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
)

// Objects and Local are the assembly aliases for the assets capability ports.
// The process shell supplies the infra-backed implementations; aliasing here
// keeps the shell free of an assets-api import under G2.
type (
	Objects = assetsapi.Objects
	Local   = assetsapi.Local
)

// wireAssets adapts the assets store, the injected storage adapters and the
// bucket lookups, whose top level is the policysettings module, then builds the
// assets HTTP surface and its write guard over the same module.
func wireAssets(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), policy *policysettings.Module, auth *identity.Module, audit *audit.Module, refs assetsapi.RefChecker, codec *storageCodec, snap policysettingsapi.PlatformStorageRuntime, snapFound bool, tuning StorageTuning, quota assetsapi.StorageQuota) (*assets.Module, *assetssurface.Handler, *assetssurface.Guard, error) {
	if refs == nil {
		return nil, nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.assets", "assets reference checker is required (fail-closed)")
	}
	// The persisted storage.system row, when present, is the active backend
	// authority. The env bootstrap adapters stay in place only for the
	// first-boot path with no persisted row.
	objects, local := deps.Assets.Objects, deps.Assets.Local
	if snapFound {
		if deps.Assets.ActiveStorageBuilder == nil {
			return nil, nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.assets", "persisted storage.system requires an ActiveStorageBuilder")
		}
		builtObjects, builtLocal, err := deps.Assets.ActiveStorageBuilder(snap, tuning)
		if err != nil {
			return nil, nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets", "build persisted platform storage backend failed", err)
		}
		objects, local = builtObjects, builtLocal
	}
	if objects == nil || local == nil {
		return nil, nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.assets", "AssetsDeps.Objects and AssetsDeps.Local are required")
	}
	store, err := assetstore.New(assetstore.Deps{
		DB:  handle,
		Now: now,
	})
	if err != nil {
		return nil, nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.store", "assets store wiring failed", err)
	}
	// Salvage fetches upstream media URLs, which may legitimately be plain
	// http; a dedicated outbound client allows that scheme while keeping the
	// private/loopback/link-local guard and the default body/timeout bounds.
	// The process-wide Identity.Outbound client stays strict HTTPS.
	salvageClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{AllowInsecure: true}})
	if err != nil {
		return nil, nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.fetcher", "assets salvage outbound client wiring failed", err)
	}
	module, err := assets.New(assetsapi.Deps{
		Objects:         objects,
		KV:              assetsKV{kv: deps.KV},
		StorageQuota:    quota,
		Store:           store,
		Locations:       store,
		Refs:            refs,
		Clock:           clockAdapter{now: now},
		IDGen:           idAdapter{newID: newID},
		Local:           local,
		Audit:           audit,
		CredentialCodec: codec,
		Identity:        assetsDirectory{identity: auth},
		Fetcher:         assetsFetcher{client: salvageClient},
		AllowUserS3: func(ctx context.Context) (bool, error) {
			return policy.Feature(ctx, policysettingsapi.KeyAllowUserS3)
		},
		StorageSetting:          lookupFromPolicy(policy, "storage.setting."),
		SystemStorageSetting:    systemLookup(policy),
		Policy:                  &assetsPolicyStore{policy: policy},
		SealKey:                 deps.Assets.SealKey,
		LocationBackendResolver: newLocationBackendResolver(codec, locationDriverBuilder(deps.Assets.LocationDriverBuilder, policy)),
	})
	if err != nil {
		return nil, nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets", "assets module wiring failed", err)
	}
	userID := sessionUserID(auth)
	handler, err := assetssurface.New(assetssurface.Deps{
		Resources:   module,
		Admin:       module,
		Catalog:     module,
		Media:       module,
		Maintenance: module,
		ReadTokens:  module,
		Migration:   module,
		Policy:      module,
		UserID:      userID,
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(auth)(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.surface", "assets http wiring failed", err)
	}
	guard, err := assetssurface.NewGuard(assetssurface.GuardDeps{Quota: quota, UserID: userID})
	if err != nil {
		return nil, nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.surface", "assets guard wiring failed", err)
	}
	return module, handler, guard, nil
}

// resolveStorageTuning projects the assets.policy document onto the plain
// driver tuning the shell's builders consume. The capability facade owns the
// defaults, normalization and range checks; a nil policy module or an unreadable
// document degrades to the built-in defaults, matching the capability's own
// fail-safe read path.
func resolveStorageTuning(policy policyDocumentSettings) StorageTuning {
	if policy == nil {
		return StorageTuning{}
	}
	facade, err := assetspolicy.New(assetspolicy.Deps{Store: &assetsPolicyStore{policy: policy}})
	if err != nil {
		return StorageTuning{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	doc, _, err := facade.Policy(ctx)
	if err != nil {
		return StorageTuning{}
	}
	return StorageTuning{
		TransferTimeout:        facade.TransferTimeout(doc),
		MaxErrorBodyBytes:      facade.ErrorBodyBytes(doc),
		MaxBufferedUploadBytes: facade.NonSeekableBufferBytes(doc),
	}
}

// locationDriverBuilder narrows the shell's tuning-aware per-location builder to
// the placement-only shape the resolver consumes, re-resolving the tuning on
// every build so an administrator's policy change applies without a restart.
func locationDriverBuilder(builder func(PlacementDriverConfig, StorageTuning) (Objects, error), policy policyDocumentSettings) func(PlacementDriverConfig) (Objects, error) {
	if builder == nil {
		return nil
	}
	return func(cfg PlacementDriverConfig) (Objects, error) {
		return builder(cfg, resolveStorageTuning(policy))
	}
}

// knownPlacementProviders are the drivers a placement snapshot may bind to.
// The list mirrors the persisted storage.system driver vocabulary; an unknown
// provider fails closed instead of reaching the driver builder.
var knownPlacementProviders = map[string]bool{
	policysettingsapi.DriverLocal:      true,
	policysettingsapi.DriverS3:         true,
	policysettingsapi.DriverAliyun:     true,
	policysettingsapi.DriverTencent:    true,
	policysettingsapi.DriverQiniu:      true,
	policysettingsapi.DriverVolcengine: true,
}

// locationBackendResolver is the assembly-side LocationBackendResolver: it maps
// a placement snapshot to its live object driver through the injected builder,
// caching one driver per snapshot. The resolver opens the sealed credential
// copy, classifies the failure and hands the builder a plaintext fact set; it
// never reuses the current active provider when a snapshot cannot be resolved.
// A nil builder fails closed with ErrLocationUnavailable.
type locationBackendResolver struct {
	codec   *storageCodec
	builder func(PlacementDriverConfig) (Objects, error)
	mu      sync.Mutex
	cache   map[string]Objects
}

func newLocationBackendResolver(codec *storageCodec, builder func(PlacementDriverConfig) (Objects, error)) *locationBackendResolver {
	return &locationBackendResolver{codec: codec, builder: builder, cache: map[string]Objects{}}
}

func (r *locationBackendResolver) Backend(_ context.Context, snapshot assetsapi.LocationSnapshot) (assetsapi.LocationBackend, error) {
	if r.builder == nil {
		return assetsapi.LocationBackend{}, fmt.Errorf("%w: per-location backend is not wired", assetsapi.ErrLocationUnavailable)
	}
	if !knownPlacementProviders[snapshot.Provider] {
		return assetsapi.LocationBackend{}, fmt.Errorf("%w: unknown provider %q", assetsapi.ErrLocationUnavailable, snapshot.Provider)
	}

	var creds locationCredentialsDoc
	if strings.TrimSpace(snapshot.Credentials) != "" {
		var err error
		creds, err = openLocationCredentials(r.codec, snapshot.LocationID, snapshot.Credentials)
		if err != nil {
			return assetsapi.LocationBackend{}, fmt.Errorf("%w: open location credential: %v", assetsapi.ErrCredentialsUnavailable, err)
		}
	} else if snapshot.Provider != policysettingsapi.DriverLocal {
		return assetsapi.LocationBackend{}, fmt.Errorf("%w: location %s has no sealed credential", assetsapi.ErrCredentialsUnavailable, snapshot.LocationID)
	}

	cdnBaseURL := snapshot.CDNBaseURL
	if cdnBaseURL == "" && snapshot.Provider == "local" {
		// The local driver has no separate CDN field: its public origin is
		// the browser-facing base it serves objects from.
		cdnBaseURL = snapshot.PublicBaseURL
	}
	r.mu.Lock()
	driver, ok := r.cache[snapshot.LocationID]
	r.mu.Unlock()
	if !ok {
		cfg := PlacementDriverConfig{
			Provider:          snapshot.Provider,
			Bucket:            snapshot.Bucket,
			Endpoint:          snapshot.Endpoint,
			Region:            snapshot.Region,
			PathPrefix:        snapshot.PathPrefix,
			PublicBaseURL:     snapshot.PublicBaseURL,
			CDNBaseURL:        cdnBaseURL,
			CDNAuthMode:       snapshot.CDNAuthMode,
			RequireCDN:        snapshot.RequireCDN,
			AllowPrivateProxy: snapshot.AllowPrivateProxy,
			AccessKeyID:       creds.AccessKeyID,
			AccessKeySecret:   creds.AccessKeySecret,
			SessionToken:      creds.SessionToken,
			S3Preset:          snapshot.S3Preset,
			PathStyle:         snapshot.PathStyle,
		}
		var err error
		driver, err = r.builder(cfg)
		if err != nil {
			return assetsapi.LocationBackend{}, err
		}
		r.mu.Lock()
		r.cache[snapshot.LocationID] = driver
		r.mu.Unlock()
	}
	return assetsapi.LocationBackend{
		Objects:           driver,
		Bucket:            snapshot.Bucket,
		Endpoint:          snapshot.Endpoint,
		CDNBaseURL:        cdnBaseURL,
		CDNAuthMode:       snapshot.CDNAuthMode,
		RequireCDN:        snapshot.RequireCDN,
		AllowPrivateProxy: snapshot.AllowPrivateProxy,
	}, nil
}

// readPlatformStorage reads the persisted storage.system runtime. A missing
// row reports ok=false; a corrupt row or an unopenable sealed credential fails
// closed.
func readPlatformStorage(ctx context.Context, policy *policysettings.Module) (policysettingsapi.PlatformStorageRuntime, bool, error) {
	if policy == nil {
		return policysettingsapi.PlatformStorageRuntime{}, false, nil
	}
	runtime, ok, err := policy.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		return policysettingsapi.PlatformStorageRuntime{}, false, err
	}
	return runtime, true, nil
}

// reconcilePlatformLocation mirrors the active persisted platform storage
// configuration onto one scope=platform placement snapshot and activates it.
// The same (scope, provider, digest) row is reused idempotently; a new digest
// keeps the previous row inactive instead of deleting it. An absent
// storage.system row leaves the placement table untouched.
func reconcilePlatformLocation(ctx context.Context, locations assetsapi.LocationAdmin, policy *policysettings.Module, codec *storageCodec) error {
	if policy == nil {
		return nil
	}
	runtime, ok, err := policy.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		return err
	}
	provider := strings.TrimSpace(runtime.Driver)
	if provider == "" {
		// Legacy bucket-only row: no driver identity to bind a snapshot to.
		return nil
	}
	digest := platformLocationDigest(runtime)
	first := assetsapi.UpsertLocationRequest{
		Scope:             assetsapi.LocationScopePlatform,
		Provider:          provider,
		LocationDigest:    digest,
		Bucket:            runtime.Bucket,
		Endpoint:          runtime.Endpoint,
		PublicBaseURL:     runtime.PublicBaseURL,
		CDNBaseURL:        runtime.CDNBaseURL,
		Region:            runtime.Region,
		S3Preset:          runtime.S3Preset,
		PathStyle:         runtime.PathStyle,
		PathPrefix:        runtime.PathPrefix,
		CDNAuthMode:       runtime.CDNAuthMode,
		RequireCDN:        runtime.RequireCDN,
		AllowPrivateProxy: runtime.AllowPrivateProxy,
		ValueJSON:         json.RawMessage("{}"),
	}
	row, err := locations.UpsertLocation(ctx, first)
	if err != nil {
		return err
	}
	sealed, err := sealLocationCredentials(codec, row.ID, runtime.AccessKeyID, runtime.AccessKeySecretPlain, runtime.SessionTokenPlain)
	if err != nil {
		return err
	}
	valueDoc := map[string]string{}
	if sealed != "" {
		valueDoc["credentials"] = sealed
	}
	valueJSON, err := json.Marshal(valueDoc)
	if err != nil {
		return err
	}
	second := first
	second.ValueJSON = json.RawMessage(valueJSON)
	if _, err := locations.UpsertLocation(ctx, second); err != nil {
		return err
	}
	return locations.ActivateLocation(ctx, row.ID)
}

// ReconcilePlatformLocation re-mirrors the current persisted platform storage
// configuration onto its platform placement snapshot. It runs at startup and
// may be reused after an admin save (the B9b HTTP axis); a missing row leaves
// existing snapshots untouched.
func (s *Slice1) ReconcilePlatformLocation(ctx context.Context) error {
	if s.Assets == nil || s.Policy == nil {
		return nil
	}
	return reconcilePlatformLocation(ctx, s.Assets, s.Policy, s.codec)
}

// assetsQuotaAdapter adapts the storagequota module onto the assets-owned
// StorageQuota port and the assets HTTP write-guard Quota port. It maps the
// DTOs field by field and forwards every method; no second quota rule, grant
// ledger or used counter lives here. The module pointer is deferred so assets
// and storagequota can construct without a wiring cycle.
type assetsQuotaAdapter struct{ quota func() *storagequota.Module }

// Compile-time alignment: the adapter satisfies both the assets capability port
// and the assets guard's narrow Status port.
var (
	_ assetsapi.StorageQuota = (*assetsQuotaAdapter)(nil)
	_ assetssurface.Quota    = (*assetsQuotaAdapter)(nil)
)

func (a *assetsQuotaAdapter) Status(ctx context.Context, userID string) (assetsapi.QuotaStatus, error) {
	st, err := a.quota().Status(ctx, userID)
	if err != nil {
		return assetsapi.QuotaStatus{}, err
	}
	return assetsapi.QuotaStatus(st), nil
}

func (a *assetsQuotaAdapter) ReserveUpload(ctx context.Context, req assetsapi.UploadReserveRequest) (assetsapi.Reservation, error) {
	res, err := a.quota().ReserveUpload(ctx, storagequotaapi.UploadReserveRequest(req))
	if err != nil {
		return assetsapi.Reservation{}, err
	}
	return assetsapi.Reservation(res), nil
}

func (a *assetsQuotaAdapter) ReleaseUpload(ctx context.Context, userID, uploadKey string) error {
	return a.quota().ReleaseUpload(ctx, userID, uploadKey)
}

func (a *assetsQuotaAdapter) CommitUpload(ctx context.Context, userID, uploadKey string, sizeBytes int64) error {
	return a.quota().CommitUpload(ctx, userID, uploadKey, sizeBytes)
}

func (a *assetsQuotaAdapter) ReclaimUsed(ctx context.Context, userID string, sizeBytes int64) error {
	return a.quota().ReclaimUsed(ctx, userID, sizeBytes)
}

// storageExclusionAdapter feeds the storagequota net-caliber exclusion with the
// assets-owned ready-resource bytes. The assets module pointer is deferred so
// the two capabilities construct without a cycle; the read happens at runtime.
type storageExclusionAdapter struct{ assets func() *assets.Module }

var _ storagequotaapi.UsageExclusion = storageExclusionAdapter{}

func (e storageExclusionAdapter) UserScopeBoundBytes(ctx context.Context, userID string) (int64, error) {
	return e.assets().UserScopeBoundBytes(ctx, userID)
}

type assetsKV struct{ kv KV }

func (a assetsKV) Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error) {
	return a.kv.Incr(ctx, key, delta, ttl)
}

func (a assetsKV) Get(ctx context.Context, key string) (int64, bool, error) {
	raw, ok, err := a.kv.Get(ctx, key)
	if err != nil || !ok {
		return 0, false, err
	}
	var value int64
	for _, r := range raw {
		if r < '0' || r > '9' {
			return 0, false, errclass.NewError(errclass.ClassInternal, "assembly.assets.kv", "counter value is not numeric")
		}
		value = value*10 + int64(r-'0')
	}
	return value, true, nil
}

func (a assetsKV) Del(ctx context.Context, keys ...string) error { return a.kv.Delete(ctx, keys...) }
