// Package assembly is the single composition root: the only place allowed to
// know every implementation. Each use case gets one file with a file-private
// dependency struct, so no object here can quietly become a Host.
//
// Nothing in this package constructs a capability before it has validated its
// ports, and every cross-capability adaptation (session -> user id, settings ->
// storage bucket, mail -> policy whitelist) is written here, never inside a
// capability.
package assembly

import (
	"context"
	"crypto/rand"
	"database/sql"
	"io"
	"net/http"
	"time"

	"bashart/backend/capability/affiliate"
	"bashart/backend/capability/announcements"
	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	assetssurface "bashart/backend/capability/assets/surface/http"
	"bashart/backend/capability/audit"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/mail"
	mailapi "bashart/backend/capability/mail/api"
	"bashart/backend/capability/payment"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	policypolicy "bashart/backend/capability/policysettings/policy"
	policysurface "bashart/backend/capability/policysettings/surface/http"
	"bashart/backend/capability/skills"
	"bashart/backend/capability/storagequota"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	quotastore "bashart/backend/capability/storagequota/store"
	storagequotasurface "bashart/backend/capability/storagequota/surface/http"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/modules/canvas"
)

// KV is the shared cache/lease seam in the shape the composition root needs.
// cmd/server adapts its Redis client to it; capability packages keep their own
// narrower ports and never see this interface.
type KV interface {
	Incr(ctx context.Context, key string, delta int64, ttl time.Duration) (int64, error)
	Remember(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Lease(ctx context.Context, key string, ttl time.Duration) (release func() error, ok bool, err error)
	Get(ctx context.Context, key string) (string, bool, error)
	Put(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
	Publish(ctx context.Context, channel, payload string) error
}

// AssetsDeps are the process adapters the assets capability cannot build itself:
// the object store, the local fallback, the cross-domain reference check and the
// storage setting lookups (StorageSetting -> System; D12 has no user history
// level in Slice 1). Refs is optional: nil uses the composition root's real
// canvas+drama projection; tests may inject a fake instead.
type AssetsDeps struct {
	Objects assetsapi.Objects
	Local   assetsapi.Local
	Refs    assetsapi.RefChecker
	SealKey []byte

	StorageSetting       func(ctx context.Context, storageID string) (bucket, endpoint, cdnBaseURL string, ok bool, err error)
	SystemStorageSetting func(ctx context.Context) (bucket, endpoint, cdnBaseURL string, ok bool, err error)

	// ActiveStorageBuilder builds the active object backend from the persisted
	// platform storage runtime (storage.system). It is the shell's infra seam:
	// assembly owns the persisted-vs-env bootstrap decision and the policy
	// tuning, the shell owns the driver construction. A nil builder leaves the
	// injected Objects/Local adapters in place; a persisted row without a
	// builder fails closed rather than silently keeping the env bootstrap
	// backend.
	ActiveStorageBuilder func(policysettingsapi.PlatformStorageRuntime, StorageTuning) (Objects, Local, error)

	// LocationDriverBuilder builds one object driver from already-decoded
	// placement facts plus the assets.policy tuning. The per-location resolver
	// opens the sealed credential copy, classifies the failures and hands this
	// builder a plaintext fact set; assembly never imports a driver package. A
	// nil builder fails closed with ErrLocationUnavailable. The factory must
	// never fall back to the current active provider.
	LocationDriverBuilder func(PlacementDriverConfig, StorageTuning) (Objects, error)
}

// StorageTuning is the assets.policy-derived object-storage driver tuning the
// composition root hands to the shell's driver builders: the transfer timeout,
// the error-body ceiling and the non-seekable upload buffer. It is plain data
// so the driver package never reads a policy; the capability keeps the
// semantics, defaults and range checks.
type StorageTuning struct {
	TransferTimeout        time.Duration
	MaxErrorBodyBytes      int64
	MaxBufferedUploadBytes int64
}

// IdentityDeps are the process adapters identity needs: the federated provider
// table, the authorization scope allowlist, the rotating HMAC key set and the
// hardened HTTP egress. Secrets are injected, never read inside the capability.
type IdentityDeps struct {
	Providers         []identityapi.OAuthProvider
	Scopes            []string
	GrantKeys         [][]byte
	AcceptedGrantKeys [][]byte
	Rand              io.Reader
	// Outbound is the hardened HTTP client; assembly adapts it onto the neutral
	// request type identity declares, so cmd/ never names an identity type.
	Outbound *outbound.Client
}

// MailBootstrapConfig is the optional env-provided SMTP default. When present
// and no persisted mail_config row exists yet, wireMail seeds the row once;
// later admin saves own the configuration and the env block is never consulted
// again. From is the ready-to-validate From address (the BASHART_SMTP_FROM
// value); Encryption is "starttls" so an env-seeded relay never silently sends
// credentials in cleartext.
type MailBootstrapConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// MailDeps is the process mail configuration handed to capability/mail.
// SenderFactory builds the outbound transport from the persisted mail_config
// row on every delivery attempt; nil means no transport is wired and delivery
// fails closed without a delivery-log row. ConfigKey is the 32-byte credential
// key the mail store uses to seal the persisted SMTP password at rest; nil is
// allowed for wiring tests that never store a credential, and every credential
// operation then fails closed. Bootstrap optionally seeds the first row.
type MailDeps struct {
	SenderFactory mailapi.SenderFactory
	ConfigKey     []byte
	Bootstrap     *MailBootstrapConfig
}

// Slice1Deps is what the process shell hands to the composition root: already
// validated adapters plus the pure function seams (clock, id generator).
type Slice1Deps struct {
	DB         *sql.DB
	SQLDialect string
	KV         KV
	Now        func() time.Time
	NewID      func() (string, error)
	// SkipPolicySeed lets wiring tests use a deliberately broken DB to prove
	// route-level fail-closed behaviour without the startup seed query. The
	// process shell never sets it: a real startup always seeds built-in policy.
	SkipPolicySeed bool
	// CredentialKey is the AES-256 key sealing persisted storage/mail secrets.
	// Nil for wiring tests: the injected codec then fails closed on a credential
	// write or open.
	CredentialKey []byte
	Assets        AssetsDeps
	Identity      IdentityDeps
	Billing       BillingDeps
	Mail          MailDeps
	// Observability carries the process-owned probes of the administrator
	// performance surface (see ObservabilityDeps).
	Observability ObservabilityDeps
}

// BillingDeps is the operational configuration of billing: the active payment
// provider name and an optional per-capability threshold override. The payment
// gateway itself is a process adapter and arrives as a fail-closed default.
type BillingDeps struct {
	Provider   string
	Thresholds func(capability string) billingapi.Thresholds
	// Location is the business-day timezone for reconciliation. A nil value is
	// UTC in the billing store (standalone stores keep that default).
	Location *time.Location
	// Facts is the optional task/media evidence provider for the automatic
	// refund scan. A nil value keeps the Slice 1 default (no evidence): the S2
	// workbench graph injects its task fact source here, since billing does
	// not own task state.
	Facts func(ctx context.Context, orderIDs []string) ([]billingapi.Incident, error)
	// ModelNames projects the catalog code/name onto admin order reads. It is
	// a stable holder injected here because billing constructs before the
	// logicalmodel catalog in BuildWorkbench; nil keeps the projections empty.
	ModelNames billingapi.ModelNameReader
	// CostSource freezes the upstream cost snapshot at reserve. The workbench
	// graph injects a holder-backed source because billing constructs before
	// channeladmin exists; nil leaves every order cost line unknown.
	CostSource billingapi.CostSource
}

// Slice1 is the wired Day-0 graph. Every field is an aggregate whose own
// dependencies are already fixed by this file.
type Slice1 struct {
	Audit         *audit.Module
	Policy        *policysettings.Module
	Mail          *mail.Module
	Assets        *assets.Module
	Identity      *identity.Module
	Billing       *billing.Module
	Affiliate     *affiliate.Module
	Payment       *payment.Module
	Canvas        *canvas.Module
	Announcements *announcements.Module
	Skills        *skills.Module
	// StorageQuota is the storage-capacity capability: grant ledger, upload
	// admission and the used-counter lifecycle. assets consumes it through the
	// assembly quota adapter; payment reaches the grant ledger through its own
	// adapter.
	StorageQuota *storagequota.Module
	Routes       *http.ServeMux

	// resourceRefs is the real cross-domain reference checker when the default
	// was used (nil when a test injected AssetsDeps.Refs). BuildPlatform
	// attaches the drama projection to it once the drama module exists.
	resourceRefs *resourceReferences

	// codec seals/opens persisted storage credentials. It backs both the
	// policysettings platform row and the per-location snapshot copies; nil when
	// the shell injected no 32-byte key.
	codec *storageCodec
}

// BuildSlice1 constructs the Slice 1 capabilities and mounts their HTTP surfaces.
// It fails at construction time, never at first use.
func BuildSlice1(deps Slice1Deps) (*Slice1, error) {
	if deps.DB == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "assembly.database", "Slice1Deps.DB is required")
	}
	if deps.KV == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "assembly.kv", "Slice1Deps.KV is required: quotas, rate limits and leases are multi-instance state")
	}
	// The shared dialect-aware handle is opened once at the Slice 1 root and
	// frozen over the injected pool: empty SQLDialect defaults to postgres,
	// matching the previous store templates. Stores receive this neutral handle
	// and carry no dialect themselves.
	handle, err := sqldb.Open(deps.DB, deps.SQLDialect)
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.database", "slice1 database handle wiring failed", err)
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	newID := deps.NewID
	if newID == nil {
		generator, err := id.New(id.Deps{Now: now, Rand: rand.Reader})
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassInternal, "assembly.id", "id generator wiring failed", err)
		}
		newID = generator.UUIDv7
	}

	out := &Slice1{Routes: http.NewServeMux()}
	out.codec = newStorageCodec(deps.CredentialKey)

	// identity is constructed below, after policysettings. The admin gate is a
	// closure over the per-process module pointer: every request resolves the
	// live session and role through identity instead of trusting a header.
	var identityModule *identity.Module
	// assets and payment are wired later in this slice. The closures handed to
	// announcements and affiliate resolve these pointers at call time, so the
	// modules construct without a wiring cycle.
	var (
		assetsModule  *assets.Module
		paymentModule *payment.Module
	)
	authorizeAdmin := func(ctx context.Context, r *http.Request) (string, error) {
		return adminActor(identityModule)(ctx, r)
	}

	auditModule, auditHandler, err := wireAudit(handle, now, newID, authorizeAdmin)
	if err != nil {
		return nil, err
	}
	out.Audit = auditModule
	out.Routes.Handle("/admin/audit", auditHandler)

	policyModule, policyHandler, err := wirePolicysettings(handle, now, newID, auditModule, authorizeAdmin, out.codec)
	if err != nil {
		return nil, err
	}
	out.Policy = policyModule

	// The persisted storage.system row is the runtime authority; the env
	// storage block is the first-bootstrap default. Read the typed runtime once
	// before assets is wired so the active backend can adopt the persisted
	// configuration when a row exists. SkipPolicySeed wiring tests use a broken
	// pool and never touch persisted state.
	var (
		platformSnap  policysettingsapi.PlatformStorageRuntime
		platformFound bool
	)
	if !deps.SkipPolicySeed {
		platformCtx, cancelPlatform := context.WithTimeout(context.Background(), 5*time.Second)
		platformSnap, platformFound, err = readPlatformStorage(platformCtx, policyModule)
		cancelPlatform()
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.platform", "read persisted storage.system failed", err)
		}
	}
	out.Routes.Handle("/admin/settings", policyHandler)
	out.Routes.Handle("/admin/settings/", policyHandler)

	policyFacade, err := policypolicy.New(policypolicy.Deps{})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.policy", "policy composites wiring failed", err)
	}
	featuresHandler, err := policysurface.NewFeaturesHandler(policysurface.FeaturesDeps{Store: policyModule, Policy: policyFacade})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.features", "public features surface wiring failed", err)
	}
	out.Routes.Handle(policysurface.FeaturesRoute(), featuresHandler)

	policyPublicHandler, err := policysurface.NewPublic(policysurface.PublicDeps{
		Appearance:    policyModule,
		DrawingEngine: policyModule,
	})
	if err != nil {
		return nil, err
	}
	out.Routes.Handle("/public/appearance", policyPublicHandler)
	out.Routes.Handle("/public/drawing-engine", policyPublicHandler)

	mailModule, mailHandler, err := wireMail(deps, handle, now, newID, policyModule, authorizeAdmin)
	if err != nil {
		return nil, err
	}
	out.Mail = mailModule
	out.Routes.Handle("/admin/settings/email", mailHandler)
	out.Routes.Handle("/admin/settings/email/test", mailHandler)
	out.Routes.Handle("/admin/email-logs", mailHandler)

	announcementsModule, announcementsHandler, err := wireAnnouncements(handle, now, newID, identityModule, auditModule, func() *assets.Module { return assetsModule })
	if err != nil {
		return nil, err
	}
	out.Announcements = announcementsModule
	out.Routes.Handle("/announcements", announcementsHandler)
	out.Routes.Handle("/announcements/", announcementsHandler)
	out.Routes.Handle("/banner-announcements", announcementsHandler)
	out.Routes.Handle("/admin/announcements", announcementsHandler)
	out.Routes.Handle("/admin/announcements/", announcementsHandler)
	out.Routes.Handle("/admin/banner-announcements", announcementsHandler)
	out.Routes.Handle("/admin/banner-announcements/", announcementsHandler)

	binderSlot := &affiliateRegistrationBinder{}
	identityModule, identityHandler, err := wireIdentity(deps, handle, now, newID, policyModule, auditModule, mailModule, binderSlot)
	if err != nil {
		return nil, err
	}
	out.Identity = identityModule
	out.Routes.Handle("/identity/", identityHandler)
	// The administrator user directory lives under /admin/users but is projected
	// by the identity surface; identity's admin gate resolves the acting account
	// for every request before any directory method runs.
	out.Routes.Handle("/admin/users", identityHandler)
	out.Routes.Handle("/admin/users/", identityHandler)

	// feedback owns user_feedback and the caller's submission axis; the
	// delete-arbitration projection is attached to the assets reference checker
	// below, so an attachment's bytes survive while a feedback row still names it.
	// The attachment lookup resolves the assets module late: feedback is wired
	// before assets, so the closure breaks the construction cycle.
	feedbackModule, feedbackHandler, err := wireFeedback(handle, now, newID, identityModule, func() *assets.Module { return assetsModule })
	if err != nil {
		return nil, err
	}
	out.Routes.Handle("/feedback", feedbackHandler)
	out.Routes.Handle("/admin/feedback", feedbackHandler)
	out.Routes.Handle("/admin/feedback/", feedbackHandler)

	// The performance surface is read-only: process runtime, database pool and
	// Redis INFO. A deployment without a Redis INFO source still serves the
	// process subset and answers 503 on the full snapshot.
	observabilityHandler, err := wireObservability(deps, now, identityModule)
	if err != nil {
		return nil, err
	}
	out.Routes.Handle("/admin/system/performance", observabilityHandler)
	out.Routes.Handle("/admin/system/performance/", observabilityHandler)

	catalog, err := newCanvasModelCatalogFromHandle(handle)
	if err != nil {
		return nil, err
	}
	canvasModule, canvasHandler, err := wireCanvas(handle, identityModule, catalog, now)
	if err != nil {
		return nil, err
	}
	out.Canvas = canvasModule
	out.Routes.Handle("/api/canvases", canvasHandler)
	out.Routes.Handle("/api/canvases/", canvasHandler)

	billingModule, billingHandler, err := wireBilling(deps, handle, now, newID, identityModule, policyModule, auditModule)
	if err != nil {
		return nil, err
	}
	out.Billing = billingModule
	out.Routes.Handle("/billing/", billingHandler)

	affiliateModule, affiliateHandler, err := wireAffiliate(handle, now, newID, identityModule, policyModule, billingModule, func() *payment.Module { return paymentModule })
	if err != nil {
		return nil, err
	}
	out.Affiliate = affiliateModule
	out.Routes.Handle("/affiliate/", affiliateHandler)
	// The registration binder is bound before BuildSlice1 returns: identity is
	// built before affiliate, and affiliate only needs billing, which is already
	// wired above.
	binderSlot.set(affiliateModule)

	// The cross-domain reference checker is the data-integrity gate of assets
	// deletion arbitration. Default: the real projection assembled from this
	// graph's domains (canvas now; BuildPlatform attaches drama once built). An
	// explicitly injected AssetsDeps.Refs (tests) replaces the default.
	refs := deps.Assets.Refs
	if refs == nil {
		resourceRefs, refsErr := newResourceReferences(canvasModule)
		if refsErr != nil {
			return nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.refs", "assets reference checker wiring failed", refsErr)
		}
		resourceRefs.attachFeedback(feedbackModule)
		refs = resourceRefs
		out.resourceRefs = resourceRefs
	}

	// storagequota owns the grant ledger, upload admission and the used-counter
	// lifecycle. assets consumes it through the quota adapter; the quota
	// net-caliber exclusion reads assets-owned rows through the deferred assets
	// pointer, so the two modules construct without a wiring cycle.
	var (
		quotaModule   *storagequota.Module
		assetsHandler *assetssurface.Handler
		assetsGuard   *assetssurface.Guard
	)
	quotaExclusion := storageExclusionAdapter{assets: func() *assets.Module { return assetsModule }}
	quotaAdapter := &assetsQuotaAdapter{quota: func() *storagequota.Module { return quotaModule }}

	quotaStore, err := quotastore.New(quotastore.Deps{DB: handle, Now: now, NewID: newID})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.storagequota.store", "storagequota store wiring failed", err)
	}
	quotaModule, err = storagequota.New(storagequotaapi.Deps{
		Store:     quotaStore,
		Exclusion: quotaExclusion,
		Now:       now,
		NewID:     newID,
		Policy:    &storageQuotaPolicyStore{policy: policyModule},
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.storagequota", "storagequota module wiring failed", err)
	}
	out.StorageQuota = quotaModule

	quotaHandler, err := storagequotasurface.New(storagequotasurface.Deps{
		Ports:      quotaModule,
		UserID:     sessionUserID(identityModule),
		AdminActor: func(r *http.Request) (string, error) { return adminActor(identityModule)(r.Context(), r) },
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.storagequota.surface", "storagequota http wiring failed", err)
	}
	out.Routes.Handle("/storage-quota/", quotaHandler)

	assetsModule, assetsHandler, assetsGuard, err = wireAssets(deps, handle, now, newID, policyModule, identityModule, auditModule, refs, out.codec, platformSnap, platformFound, resolveStorageTuning(policyModule), quotaAdapter)
	if err != nil {
		return nil, err
	}
	out.Assets = assetsModule

	// Mirror the active persisted platform configuration onto its platform
	// placement snapshot. A missing storage.system row leaves the placement
	// table untouched; the startup seed and this reconcile share the same
	// bounded context so a half-wired policy cannot serve a half-bound asset.
	if !deps.SkipPolicySeed {
		reconcileCtx, cancelReconcile := context.WithTimeout(context.Background(), 5*time.Second)
		err := reconcilePlatformLocation(reconcileCtx, assetsModule, policyModule, out.codec)
		cancelReconcile()
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassInternal, "assembly.assets.platform", "platform location snapshot reconcile failed", err)
		}
	}
	// The administrator routes skip the write guard (raising a grant must stay
	// possible for an account that is over its limit); the guarded handler
	// covers every caller-facing route, where DELETE is the guard's explicit
	// exemption.
	out.Routes.Handle("/assets/admin/", http.HandlerFunc(assetsHandler.ServeAdminHTTP))
	out.Routes.Handle("/assets/", assetsGuard.Wrap(assetsHandler))

	// Platform storage configuration admin axis: masked read, CAS save followed
	// by the platform location snapshot reconcile, and a draft self-check. The
	// probe builder turns the draft runtime into a temporary driver through the
	// same ActiveStorageBuilder the startup active backend uses; a missing builder
	// fails closed instead of inventing an OK verdict.
	probeBuilder := func(rt policysettingsapi.PlatformStorageRuntime) (policysurface.ProbeRunner, error) {
		if deps.Assets.ActiveStorageBuilder == nil {
			return nil, errclass.NewError(errclass.ClassUnavailable, "assembly.assets", "active storage builder is not wired")
		}
		objects, _, err := deps.Assets.ActiveStorageBuilder(rt, resolveStorageTuning(policyModule))
		if err != nil {
			return nil, err
		}
		return objects, nil
	}
	storageHandler, err := policysurface.NewStorageHandler(policysurface.StorageDeps{
		Service:      policyModule,
		Authorize:    adminActorAuthFirst(identityModule),
		ProbeBuilder: probeBuilder,
		Reconcile:    out.ReconcilePlatformLocation,
		NewID:        newID,
		Now:          now,
	})
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.storage", "storage config http wiring failed", err)
	}
	out.Routes.Handle(policysurface.StorageRoute, storageHandler)
	out.Routes.Handle(policysurface.StorageTestRoute, storageHandler)

	// Compile-time alignment: the assets Objects port satisfies the probe runner
	// seam verbatim, so the builder injects the real backend with no adapter.
	var _ policysurface.ProbeRunner = (assetsapi.Objects)(nil)
	// The policy module satisfies the storage admin service port verbatim; inject
	// it directly instead of wrapping it in an adapter.
	var _ policysurface.StorageService = (*policysettings.Module)(nil)

	var paymentHandler http.Handler
	paymentModule, paymentHandler, err = wirePayment(deps, handle, now, newID, identityModule, billingModule, affiliateModule, auditModule, quotaModule)
	if err != nil {
		return nil, err
	}
	out.Payment = paymentModule
	// Payment owns its own /payment/ prefix: the provider callback
	// (POST /payment/notify) and the administrator read routes
	// (/payment/admin/*). No legacy /billing/* alias is kept.
	out.Routes.Handle("/payment/", paymentHandler)

	skillsModule, skillsHandler, err := wireSkills(handle, now, newID, identityModule, auditModule)
	if err != nil {
		return nil, err
	}
	out.Skills = skillsModule
	out.Routes.Handle("/skills", skillsHandler)
	out.Routes.Handle("/skills/", skillsHandler)
	out.Routes.Handle("/admin/skills", skillsHandler)
	out.Routes.Handle("/admin/skills/", skillsHandler)
	out.Routes.Handle("/admin/skill-curation", skillsHandler)
	out.Routes.Handle("/admin/agent/skill-defaults", skillsHandler)

	out.Routes.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","slice":1}`))
	})
	if !deps.SkipPolicySeed {
		if err := seedPolicysettings(policyModule); err != nil {
			return nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.seed", "policysettings default seeding failed", err)
		}
	}
	return out, nil
}

// --- adapters (injection edges; every one is a one-job value type) ---

type clockAdapter struct{ now func() time.Time }

func (c clockAdapter) Now() time.Time { return c.now() }

type idAdapter struct{ newID func() (string, error) }

func (a idAdapter) NewID() (string, error) { return a.newID() }
