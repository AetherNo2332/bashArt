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
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"bashart/backend/capability/affiliate"
	affiliateapi "bashart/backend/capability/affiliate/api"
	"bashart/backend/capability/announcements"
	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	assetspolicy "bashart/backend/capability/assets/policy"
	assetstore "bashart/backend/capability/assets/store"
	assetssurface "bashart/backend/capability/assets/surface/http"
	"bashart/backend/capability/audit"
	auditapi "bashart/backend/capability/audit/api"
	auditstore "bashart/backend/capability/audit/store"
	auditsurface "bashart/backend/capability/audit/surface/http"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	billingstore "bashart/backend/capability/billing/store"
	billingsurface "bashart/backend/capability/billing/surface/http"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitysession "bashart/backend/capability/identity/session"
	identitystore "bashart/backend/capability/identity/store"
	identitysurface "bashart/backend/capability/identity/surface/http"
	"bashart/backend/capability/mail"
	mailapi "bashart/backend/capability/mail/api"
	mailstore "bashart/backend/capability/mail/store"
	mailsurface "bashart/backend/capability/mail/surface/http"
	"bashart/backend/capability/payment"
	paymentapi "bashart/backend/capability/payment/api"
	paymentstore "bashart/backend/capability/payment/store"
	paymentsurface "bashart/backend/capability/payment/surface/http"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	policypolicy "bashart/backend/capability/policysettings/policy"
	policystore "bashart/backend/capability/policysettings/store"
	policysurface "bashart/backend/capability/policysettings/surface/http"
	"bashart/backend/capability/storagequota"
	storagequotaapi "bashart/backend/capability/storagequota/api"
	quotastore "bashart/backend/capability/storagequota/store"
	storagequotasurface "bashart/backend/capability/storagequota/surface/http"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/redact"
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

// Objects and Local are the assembly aliases for the assets capability ports.
// The process shell supplies the infra-backed implementations; aliasing here
// keeps the shell free of an assets-api import under G2.
type (
	Objects = assetsapi.Objects
	Local   = assetsapi.Local
)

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
	ActiveStorageBuilder func(PlatformStorageSnapshot, StorageTuning) (Objects, Local, error)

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
	Providers         []identityapi.Provider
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
		platformSnap  PlatformStorageSnapshot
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
	canvasModule, canvasHandler, err := wireCanvas(handle, identityModule, catalog)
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
		objects, _, err := deps.Assets.ActiveStorageBuilder(projectPlatformRuntime(rt), resolveStorageTuning(policyModule))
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

// wireAudit adapts the audit store to the capability's declared port.
//
// The compile-time assertion records that the audit module is the injected
// governance sink itself: billing and payment name foundation/audit.Sink in
// their Deps and receive this module with no adapter in between.
var _ auditmodel.Sink = (*audit.Module)(nil)

func wireAudit(handle *sqldb.DB, now func() time.Time, newID func() (string, error),
	authorize func(context.Context, *http.Request) (string, error)) (*audit.Module, http.Handler, error) {
	store, err := auditstore.New(auditstore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.audit.store", "audit store wiring failed", err)
	}
	module, err := audit.New(auditapi.Deps{Journal: store, Now: now, NewID: newID, Redact: redact.Scrub})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.audit", "audit module wiring failed", err)
	}
	handler, err := auditsurface.New(auditsurface.Deps{Recorder: module, Authorize: authorize})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.audit.surface", "audit http wiring failed", err)
	}
	return module, handler, nil
}

// wirePolicysettings adapts the settings store.
func wirePolicysettings(handle *sqldb.DB, now func() time.Time, newID func() (string, error), audit *audit.Module,
	authorize func(context.Context, *http.Request) (string, error), codec *storageCodec) (*policysettings.Module, http.Handler, error) {
	store, err := policystore.New(policystore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.store", "settings store wiring failed", err)
	}
	module, err := policysettings.New(policysettingsapi.Deps{
		Values: store, Now: now, NewID: newID, Audit: audit, CredentialCodec: codec,
		Reset: store,
		Keys:  append(append(s2SettingSpecs(), affiliateSettingSpecs()...), capabilityPolicySettingSpecs()...),
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings", "settings module wiring failed", err)
	}
	handler, err := policysurface.New(policysurface.Deps{Store: module, Authorize: authorize})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.policysettings.surface", "settings http wiring failed", err)
	}
	return module, handler, nil
}

// seedPolicysettings ensures the built-in policy keys exist before any
// capability reads them. SeedDefaults only inserts absent keys, so a restart
// never overwrites an administrator's value. A seeding failure is a startup
// failure: serving with a half-configured policy would make switches depend on
// which startup won.
func seedPolicysettings(policy *policysettings.Module) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := policy.SeedDefaults(ctx)
	return err
}

// Compile-time alignment pins: *mail.Module satisfies both its own public
// contract and identity's narrow Mail port verbatim over foundation/mail.Delivery,
// so there is no adapter between the two capabilities (§3.3 tier ②).
var (
	_ mailapi.Mail     = (*mail.Module)(nil)
	_ identityapi.Mail = (*mail.Module)(nil)
)

// wireMail adapts the delivery-log store, the shared KV lease, the process
// transport and the policy-backed domain whitelist. The whitelist closure is
// the only seam between mail and policysettings: mail asks, policy answers,
// and neither imports the other.
func wireMail(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), policy *policysettings.Module, authorize func(context.Context, *http.Request) (string, error)) (*mail.Module, *mailsurface.Handler, error) {
	if policy == nil {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.mail", "policy module is required for the email domain whitelist")
	}
	store, err := mailstore.New(mailstore.Deps{
		DB:  handle,
		Key: deps.Mail.ConfigKey,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.mail.store", "mail store wiring failed", err)
	}
	module, err := mail.New(mailapi.Deps{
		Store:         store,
		Lease:         mailLease{kv: deps.KV},
		SenderFactory: deps.Mail.SenderFactory,
		Whitelist: func(ctx context.Context) ([]string, error) {
			return policy.List(ctx, policysettingsapi.KeyEmailDomainWhitelist)
		},
		Now:   now,
		NewID: newID,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.mail", "mail module wiring failed", err)
	}
	if err := seedMailBootstrap(store, module, deps.Mail.Bootstrap); err != nil {
		return nil, nil, err
	}
	handler, err := mailsurface.New(mailsurface.Deps{Ports: module, Authorize: authorize})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.mail.http", "mail http surface wiring failed", err)
	}
	return module, handler, nil
}

// seedMailBootstrap writes the env-provided SMTP default into mail_config only
// when no row exists yet. It runs through the capability's own admin-config
// write so validation, revision=1 and password sealing are the same path the
// admin panel uses. A read or write failure stops wiring; an existing row is
// left untouched (the admin-managed config is the source of truth).
func seedMailBootstrap(store mailapi.Store, module *mail.Module, bootstrap *MailBootstrapConfig) error {
	if bootstrap == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, ok, err := store.GetConfig(ctx); err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.mail.bootstrap", "mail bootstrap config read failed", err)
	} else if ok {
		return nil
	}
	_, err := module.UpdateAdminConfig(ctx, "env-bootstrap", mailapi.AdminConfigRequest{
		Enabled:    true,
		Host:       bootstrap.Host,
		Port:       bootstrap.Port,
		Username:   bootstrap.Username,
		Password:   bootstrap.Password,
		Encryption: "starttls",
		FromEmail:  bootstrap.From,
	})
	if err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.mail.bootstrap", "mail bootstrap config seed failed", err)
	}
	return nil
}

// wireIdentity adapts the identity store, the shared KV, the mail capability
// and the optional affiliate registration binder.
func wireIdentity(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), policy *policysettings.Module, auditModule *audit.Module, mailModule *mail.Module, promoterBinder *affiliateRegistrationBinder) (*identity.Module, http.Handler, error) {
	if deps.Identity.Outbound == nil {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.identity", "IdentityDeps.Outbound is required (foundation/outbound client)")
	}
	if len(deps.Identity.Providers) == 0 {
		return nil, nil, errclass.NewError(errclass.ClassInternal, "assembly.identity", "IdentityDeps.Providers must contain at least one provider")
	}
	store, err := identitystore.New(identitystore.Deps{
		DB: handle,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.identity.store", "identity store wiring failed", err)
	}
	rnd := deps.Identity.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	module, err := identity.New(identityapi.Deps{
		Directory:           store,
		Registrar:           store,
		Sessions:            store,
		Identities:          store,
		Codes:               store,
		States:              store,
		KV:                  identityKV{kv: deps.KV},
		Mail:                mailModule,
		PromoterBinder:      promoterBinder,
		SignupHook:          promoterBinder,
		Policy:              policySource{policy: policy},
		RatePolicy:          &identityPolicyStore{policy: policy},
		Audit:               auditModule,
		Admin:               store,
		Activity:            store,
		Now:                 now,
		NewID:               newID,
		Fetch:               identityFetch(deps.Identity.Outbound),
		Rand:                rnd,
		Providers:           deps.Identity.Providers,
		OAuthProviderSource: oauthProviderSource(policy, deps.Identity.Providers),
		Scopes:              deps.Identity.Scopes,
		GrantKeys:           deps.Identity.GrantKeys,
		AcceptedGrantKeys:   deps.Identity.AcceptedGrantKeys,
		RegistrationGate: func(ctx context.Context) (bool, error) {
			enabled, err := policy.Feature(ctx, policysettingsapi.KeySMSEmailRegistration)
			if errors.Is(err, policysettingsapi.ErrMissingKey) {
				return false, nil // unset switch = closed after the bootstrap account
			}
			return enabled, err
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.identity", "identity module wiring failed", err)
	}
	avatars := avatarStore{objects: deps.Assets.Objects, profile: module.Profile}
	handler, err := identitysurface.New(identitysurface.Deps{
		Auth: module, Issuer: module, Avatars: avatars, PublicSettings: module,
		Admin: module, Activity: module, Overview: module, Authorize: adminActor(module), Policy: module,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.identity.surface", "identity http wiring failed", err)
	}
	return module, handler, nil
}

// wireAssets adapts the assets store, the injected storage adapters and the
// bucket lookups, whose top level is the policysettings module, then builds the
// assets HTTP surface and its write guard over the same module.
func wireAssets(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), policy *policysettings.Module, auth *identity.Module, audit *audit.Module, refs assetsapi.RefChecker, codec *storageCodec, snap PlatformStorageSnapshot, snapFound bool, tuning StorageTuning, quota assetsapi.StorageQuota) (*assets.Module, *assetssurface.Handler, *assetssurface.Guard, error) {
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
		DB: handle,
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

// readPlatformStorage projects the persisted storage.system runtime onto the
// neutral snapshot. A missing row reports ok=false; a corrupt row or an
// unopenable sealed credential fails closed.
func readPlatformStorage(ctx context.Context, policy *policysettings.Module) (PlatformStorageSnapshot, bool, error) {
	if policy == nil {
		return PlatformStorageSnapshot{}, false, nil
	}
	runtime, ok, err := policy.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		return PlatformStorageSnapshot{}, false, err
	}
	return projectPlatformRuntime(runtime), true, nil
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

// oauthProviderConfig is the decode-only wire shape of one row of
// BASHART_OAUTH_PROVIDERS_JSON. It exists because api.Provider is also a DTO
// that must never serialize its secret (ClientSecret has `json:"-"`): decoding
// the environment table straight into api.Provider would silently drop
// client_secret and leave a confidential OIDC client failing at the token
// endpoint. Decoding goes through this private type and mapping hands the
// secret to the runtime DTO, whose json:"-" keeps it out of every marshalled
// value. This type additionally redacts the secret from JSON encoding and from
// %v/%+v/%#v formatting so config values can never leak it accidentally.
type oauthProviderConfig struct {
	Name         string `json:"name"`
	AuthorizeURL string `json:"authorize_url"`
	TokenURL     string `json:"token_url"`
	UserInfoURL  string `json:"user_info_url"`
	RedirectURL  string `json:"redirect_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// ClientAuthMethod selects client_secret_post (default) or
	// client_secret_basic at the token endpoint.
	ClientAuthMethod string `json:"client_auth_method"`
	Scopes           string `json:"scopes"`
	Issuer           string `json:"issuer"`
	JWKSURL          string `json:"jwks_url"`
}

func (c oauthProviderConfig) provider() identityapi.Provider {
	return identityapi.Provider{
		Name:             c.Name,
		AuthorizeURL:     c.AuthorizeURL,
		TokenURL:         c.TokenURL,
		UserInfoURL:      c.UserInfoURL,
		RedirectURL:      c.RedirectURL,
		ClientID:         c.ClientID,
		ClientSecret:     c.ClientSecret,
		ClientAuthMethod: c.ClientAuthMethod,
		Scopes:           c.Scopes,
		Issuer:           c.Issuer,
		JWKSURL:          c.JWKSURL,
	}
}

// MarshalJSON re-encodes the public fields only: client_secret is never
// serialized, even if a config value is logged or copied as JSON.
func (c oauthProviderConfig) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name             string `json:"name"`
		AuthorizeURL     string `json:"authorize_url"`
		TokenURL         string `json:"token_url"`
		UserInfoURL      string `json:"user_info_url"`
		RedirectURL      string `json:"redirect_url"`
		ClientID         string `json:"client_id"`
		ClientAuthMethod string `json:"client_auth_method,omitempty"`
		Scopes           string `json:"scopes"`
		Issuer           string `json:"issuer"`
		JWKSURL          string `json:"jwks_url"`
	}{
		Name: c.Name, AuthorizeURL: c.AuthorizeURL, TokenURL: c.TokenURL,
		UserInfoURL: c.UserInfoURL, RedirectURL: c.RedirectURL, ClientID: c.ClientID,
		ClientAuthMethod: c.ClientAuthMethod, Scopes: c.Scopes, Issuer: c.Issuer, JWKSURL: c.JWKSURL,
	})
}

// String redacts the secret: formatting a config must never print it.
func (c oauthProviderConfig) String() string {
	return "oauthProviderConfig{name=" + strconv.Quote(c.Name) +
		", authorize_url=" + strconv.Quote(c.AuthorizeURL) +
		", token_url=" + strconv.Quote(c.TokenURL) +
		", user_info_url=" + strconv.Quote(c.UserInfoURL) +
		", redirect_url=" + strconv.Quote(c.RedirectURL) +
		", client_id=" + strconv.Quote(c.ClientID) +
		", client_secret=<redacted>" +
		", client_auth_method=" + strconv.Quote(c.ClientAuthMethod) +
		", scopes=" + strconv.Quote(c.Scopes) +
		", issuer=" + strconv.Quote(c.Issuer) +
		", jwks_url=" + strconv.Quote(c.JWKSURL) + "}"
}

func (c oauthProviderConfig) GoString() string { return c.String() }

// OAuthProviders decodes the federated provider table. Without configuration it
// returns the reserved .invalid provider, which can never resolve: OAuth stays
// wired but fail-closed instead of silently guessing a provider.
//
// The returned rows are identityapi.Provider values (ClientSecret json:"-"), so
// a caller that marshals them or logs them cannot expose the secret. Provider
// validity (HTTPS endpoints, complete OIDC issuer/JWKS pair, client id) is
// enforced fail-closed by identity.New at construction: a malformed table makes
// BuildSlice1 fail instead of starting with a silently broken provider.
func OAuthProviders(rawJSON string) ([]identityapi.Provider, string, error) {
	if strings.TrimSpace(rawJSON) == "" {
		return []identityapi.Provider{{
			Name:         "disabled",
			AuthorizeURL: "https://oauth.invalid/authorize",
			TokenURL:     "https://oauth.invalid/token",
			UserInfoURL:  "https://oauth.invalid/userinfo",
			RedirectURL:  "https://oauth.invalid/callback",
			ClientID:     "disabled",
			ClientSecret: "disabled",
			Scopes:       "openid profile email",
		}}, "BASHART_OAUTH_PROVIDERS_JSON is unset; OAuth is wired but unreachable (oauth.invalid)", nil
	}
	var configs []oauthProviderConfig
	if err := json.Unmarshal([]byte(rawJSON), &configs); err != nil {
		return nil, "", errclass.Wrap(errclass.ClassInvalid, "assembly.identity.providers", "provider table is not valid JSON", err)
	}
	if len(configs) == 0 {
		return nil, "", errclass.NewError(errclass.ClassInvalid, "assembly.identity.providers", "provider table is empty")
	}
	providers := make([]identityapi.Provider, 0, len(configs))
	for _, config := range configs {
		providers = append(providers, config.provider())
	}
	return providers, "", nil
}

// wireBilling adapts the billing store and the KV refund backoff, then mounts
// the billing HTTP surface. Order evidence (Facts) is empty in Slice 1 because
// no task or media capability exists yet: absence of evidence never blocks a
// refund.
//
// The billing surface never parses a credential itself: it receives the same
// sessionUserID and adminActor adapters the assets and admin surfaces use, so
// the live identity session is the only source of a caller or an administrator.
func wireBilling(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), auth *identity.Module, policy *policysettings.Module, audit *audit.Module) (*billing.Module, http.Handler, error) {
	facts := deps.Billing.Facts
	if facts == nil {
		facts = noEvidence
	}
	store, err := billingstore.New(billingstore.Deps{
		DB:       handle,
		Now:      now,
		Location: deps.Billing.Location,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.billing.store", "billing store wiring failed", err)
	}
	module, err := billing.New(billingapi.Deps{
		Ledger:     store,
		Orders:     store,
		Patrol:     store,
		Backoff:    billingBackoff{kv: deps.KV, now: now},
		Shop:       store,
		Audit:      audit,
		Now:        now,
		NewID:      newID,
		Thresholds: billingThresholds(policy, deps.Billing.Thresholds),
		Facts:      facts,
		ModelNames: deps.Billing.ModelNames,
		CostSource: deps.Billing.CostSource,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.billing", "billing module wiring failed", err)
	}
	authorizeAdmin := adminActor(auth)
	handler, err := billingsurface.New(billingsurface.Deps{
		Wallet:        module,
		Orders:        module,
		Admin:         module,
		AdminAccounts: module,
		MetricsReader: module,
		OverviewReader: module,
		UserID:        sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return authorizeAdmin(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.billing.surface", "billing http wiring failed", err)
	}
	return module, handler, nil
}

// wirePayment adapts the payment store, the fail-closed provider gateway and
// the callback/reconciliation/administrator HTTP surface. The ledger landing and
// the affiliate commission reach billing and affiliate through injected narrow
// adapters: payment never imports either implementation. The future affiliate
// capability only replaces the commission adapter, not the payment port.
//
// The governance audit sink is the audit capability's own module: it already
// satisfies foundation/audit.Sink, so an administrator write appends its entry
// inside the payment write transaction with no adapter in between.
func wirePayment(deps Slice1Deps, handle *sqldb.DB, now func() time.Time, newID func() (string, error), auth *identity.Module,
	billingModule *billing.Module, affiliateModule *affiliate.Module, auditModule *audit.Module,
	quotaModule *storagequota.Module) (*payment.Module, http.Handler, error) {
	store, err := paymentstore.New(paymentstore.Deps{
		DB:       handle,
		Now:      now,
		Location: deps.Billing.Location,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment.store", "payment store wiring failed", err)
	}
	// payment.New (P1a) requires a full 32-byte credential key. The process
	// shell always validates and supplies it; wiring tests pass nil, so a
	// deterministic placeholder keeps the composition root constructible. No
	// real secret is sealed in those tests, and any token sealed with another
	// key still fails to open (fail-closed).
	credentialKey := deps.CredentialKey
	if len(credentialKey) != credential.KeySize {
		credentialKey = bytes.Repeat([]byte("k"), credential.KeySize)
	}
	routing, prober, err := NewPaymentRouting(RoutingDeps{
		Configs:       store,
		CredentialKey: credentialKey,
		Now:           now,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment.routing", "payment routing wiring failed", err)
	}
	module, err := payment.New(paymentapi.Deps{
		Payments:              store,
		Shop:                  store,
		Gateway:               routing,
		Patrol:                store,
		Creditor:              billingCreditor{module: billingModule},
		Commissions:           affiliateCommissionSink{module: affiliateModule},
		StorageGrant:          paymentStorageGrant{quota: quotaModule},
		StorageGrantReclaimer: paymentStorageGrant{quota: quotaModule},
		Audit:                 auditModule,
		ChannelConfigs:        store,
		ShopProductWrite:      store,
		Prober:                prober,
		CredentialKey:         credentialKey,
		Now:                   now,
		NewID:                 newID,
		Provider:              deps.Billing.Provider,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment", "payment module wiring failed", err)
	}
	authorizeAdmin := adminActor(auth)
	handler, err := paymentsurface.New(paymentsurface.Deps{
		Pay:               module,
		Admin:             module,
		AdminWrite:        module,
		AdminExport:       module,
		AdminChannelRead:  module,
		AdminChannelWrite: module,
		AdminProductWrite: module,
		UserID:            sessionUserID(auth),
		AdminActor:        func(r *http.Request) (string, error) { return authorizeAdmin(r.Context(), r) },
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.payment.surface", "payment http wiring failed", err)
	}
	return module, handler, nil
}

// billingThresholds resolves the billing clocks and the auto-refund switch.
// The switch is read from policysettings on every scan: a missing, false or
// malformed value fails closed to disabled, so automatic refunds stop unless
// an administrator explicitly enabled them. The optional per-capability
// override still supplies the clocks; the switch always comes from policy.
func billingThresholds(policy *policysettings.Module, override func(string) billingapi.Thresholds) func(string) billingapi.Thresholds {
	return func(capability string) billingapi.Thresholds {
		var thresholds billingapi.Thresholds
		if override != nil {
			thresholds = override(capability)
		}
		thresholds.AutoRefundDisabled = !autoRefundEnabled(policy)
		return thresholds.Normalized()
	}
}

// autoRefundEnabled reads the live auto_refund_enabled switch. An unset key, a
// non-boolean value or a store failure all fail closed (false); the policy
// module's Feature is the one boolean reader, so "invalid" is ErrInvalidValue
// rather than a truthy string.
func autoRefundEnabled(policy *policysettings.Module) bool {
	if policy == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	enabled, err := policy.Feature(ctx, policysettingsapi.KeyAutoRefundEnabled)
	if err != nil {
		return false
	}
	return enabled
}

// billingBackoff keeps the refund retry state in the shared KV: Load/Store/Clear
// behave like Redis SET/GET with an absolute expiry, never a process map. The
// stored value carries both the window end and the consecutive-failure attempt;
// the KV TTL outlives the window by backoffRetention so an elapsed window does
// not erase the attempt counter (the next failure continues doubling where it
// left off instead of restarting at the base delay).
type billingBackoff struct {
	kv  KV
	now func() time.Time
}

// backoffRetention keeps an elapsed backoff record around after its window so
// the attempt count survives until a success clears it.
const backoffRetention = 24 * time.Hour

// backoffRecord is the JSON value stored in the KV for one order.
type backoffRecord struct {
	Until    time.Time `json:"until"`
	Attempts int       `json:"attempts"`
}

func (b billingBackoff) Load(ctx context.Context, key string) (time.Time, int, bool, error) {
	raw, ok, err := b.kv.Get(ctx, key)
	if err != nil || !ok {
		return time.Time{}, 0, false, err
	}
	var record backoffRecord
	if parseErr := json.Unmarshal([]byte(raw), &record); parseErr != nil {
		return time.Time{}, 0, false, errclass.Wrap(errclass.ClassInternal, "assembly.billing.backoff", "stored backoff is not a valid record", parseErr)
	}
	return record.Until, record.Attempts, true, nil
}

func (b billingBackoff) Store(ctx context.Context, key string, until time.Time, attempt int) error {
	encoded, err := json.Marshal(backoffRecord{Until: until.UTC(), Attempts: attempt})
	if err != nil {
		return errclass.Wrap(errclass.ClassInternal, "assembly.billing.backoff", "backoff record encoding failed", err)
	}
	ttl := until.Sub(b.now()) + backoffRetention
	if ttl <= 0 {
		ttl = backoffRetention
	}
	return b.kv.Put(ctx, key, string(encoded), ttl)
}

func (b billingBackoff) Clear(ctx context.Context, key string) error {
	return b.kv.Delete(ctx, key)
}

// billingCreditor adapts the payment idempotent ledger port onto the billing
// ledger. The reference key is "payment:<orderID>"; a repeat call applies
// nothing a second time. Payment owns the checkout and callback; billing owns
// the wallet movement.
type billingCreditor struct{ module *billing.Module }

func (c billingCreditor) CreditTopup(ctx context.Context, credit paymentapi.TopupCredit) (paymentapi.CreditResult, error) {
	result, err := c.module.CreditTopup(ctx, billingapi.TopupEntry{
		UserID:             credit.UserID,
		OrderID:            credit.OrderID,
		ReferenceKey:       credit.ReferenceKey,
		AmountMicrocredits: credit.AmountMicrocredits,
		Memo:               credit.Memo,
	})
	if err != nil {
		return paymentapi.CreditResult{}, err
	}
	return paymentapi.CreditResult{
		AvailableMicrocredits: result.AvailableMicrocredits,
		AlreadyCredited:       result.AlreadyCredited,
	}, nil
}

// affiliateCommissionSink adapts the payment commission port onto affiliate.
// The referral binding lookup and commission rule stay in affiliate; payment
// never imports it, so assembly is the only place the two meet.
type affiliateCommissionSink struct{ module *affiliate.Module }

func (s affiliateCommissionSink) RecordCommission(ctx context.Context, req paymentapi.CommissionRequest) error {
	_, err := s.module.CommissionForOrder(ctx, affiliateapi.CommissionForOrderRequest{
		OrderID:          req.OrderID,
		ReferredUserID:   req.ReferredUserID,
		BaseMicrocredits: req.BaseMicrocredits,
	})
	return err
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
	return assetsapi.QuotaStatus{
		UserID:           st.UserID,
		UsedBytes:        st.UsedBytes,
		ReservedBytes:    st.ReservedBytes,
		EffectiveBytes:   st.EffectiveBytes,
		BaseBytes:        st.BaseBytes,
		DailyUsedBytes:   st.DailyUsedBytes,
		DailyBudgetBytes: st.DailyBudgetBytes,
		OverLimitSince:   st.OverLimitSince,
		OverLimit:        st.OverLimit,
		GraceExpired:     st.GraceExpired,
		ReadOnly:         st.ReadOnly,
	}, nil
}

func (a *assetsQuotaAdapter) ReserveUpload(ctx context.Context, req assetsapi.ReserveRequest) (assetsapi.Reservation, error) {
	res, err := a.quota().ReserveUpload(ctx, storagequotaapi.ReserveRequest{
		UserID:    req.UserID,
		UploadKey: req.UploadKey,
		SizeBytes: req.SizeBytes,
	})
	if err != nil {
		return assetsapi.Reservation{}, err
	}
	return assetsapi.Reservation{
		ID:        res.ID,
		UserID:    res.UserID,
		UploadKey: res.UploadKey,
		Size:      res.Size,
		Day:       res.Day,
		ExpiresAt: res.ExpiresAt,
		CreatedAt: res.CreatedAt,
	}, nil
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

// paymentStorageGrant adapts the payment storage-grant port onto the storagequota
// grant ledger. The reference key is "payment:<orderID>"; a repeat call applies
// nothing a second time. Payment owns the checkout and callback; storagequota
// owns the grant ledger. A reference-key conflict is the idempotent replay, not
// a failure, so it normalizes to AlreadyIssued instead of propagating an error.
type paymentStorageGrant struct{ quota *storagequota.Module }

// Compile-time alignment: the adapter satisfies both halves of the
// payment-owned storage port.
var (
	_ paymentapi.StorageGrant          = paymentStorageGrant{}
	_ paymentapi.StorageGrantReclaimer = paymentStorageGrant{}
)

func (a paymentStorageGrant) IssueStorageGrant(ctx context.Context, req paymentapi.StorageGrantRequest) (paymentapi.StorageGrantResult, error) {
	source := req.Source
	if source == "" {
		source = storagequotaapi.GrantSourcePayment
	}
	_, err := a.quota.IssueGrant(ctx, storagequotaapi.IssueGrantRequest{
		UserID:         req.UserID,
		Source:         source,
		PaymentOrderID: req.PaymentOrderID,
		ProductID:      req.ProductID,
		ProductName:    req.ProductName,
		Bytes:          req.Bytes,
		DurationDays:   int32(req.DurationDays),
		Note:           req.Note,
		ReferenceKey:   req.ReferenceKey,
		CreatedBy:      req.CreatedBy,
	})
	if err != nil {
		if errors.Is(err, storagequotaapi.ErrGrantReferenceKeyTaken) {
			return paymentapi.StorageGrantResult{AlreadyIssued: true}, nil
		}
		if errors.Is(err, storagequotaapi.ErrInvalidInput) {
			return paymentapi.StorageGrantResult{}, fmt.Errorf("%w: %v", paymentapi.ErrInvalidRequest, err)
		}
		return paymentapi.StorageGrantResult{}, err
	}
	return paymentapi.StorageGrantResult{}, nil
}

// RevokeStorageGrant maps the payment-owned reclaim request onto the
// storagequota by-reference revoke. The storagequota ledger owns whether the
// grant may be reclaimed (payment source only, idempotent on a repeated
// revoke, row kept with revoked_at/by/reason).
func (a paymentStorageGrant) RevokeStorageGrant(ctx context.Context, req paymentapi.StorageGrantReclaimRequest) error {
	err := a.quota.RevokeGrantByReference(ctx, req.ReferenceKey, req.RevokedBy, req.Reason)
	if err != nil {
		if errors.Is(err, storagequotaapi.ErrNotFound) {
			return fmt.Errorf("%w: %v", paymentapi.ErrNotFound, err)
		}
		if errors.Is(err, storagequotaapi.ErrInvalidInput) {
			return fmt.Errorf("%w: %v", paymentapi.ErrInvalidRequest, err)
		}
		return err
	}
	return nil
}

// noEvidence reports no task/media evidence for any order.
func noEvidence(context.Context, []string) ([]billingapi.Incident, error) { return nil, nil }

// --- adapters (injection edges; every one is a one-job value type) ---

type clockAdapter struct{ now func() time.Time }

func (c clockAdapter) Now() time.Time { return c.now() }

type idAdapter struct{ newID func() (string, error) }

func (a idAdapter) NewID() (string, error) { return a.newID() }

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

type identityKV struct{ kv KV }

func (i identityKV) Increment(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return i.kv.Incr(ctx, key, 1, ttl)
}

func (i identityKV) Remember(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return i.kv.Remember(ctx, key, ttl)
}

// Exists reports whether a key is still recorded. The control-grant revocation
// marker is a short-lived KV presence flag, so a read failure must surface as
// an error (fail closed) rather than as "not revoked".
func (i identityKV) Exists(ctx context.Context, key string) (bool, error) {
	_, ok, err := i.kv.Get(ctx, key)
	return ok, err
}

// mailLease adapts the shared KV lease to capability/mail's retention port:
// several instances may run the sweep, exactly one holds the key and deletes.
type mailLease struct{ kv KV }

func (l mailLease) TryAcquire(ctx context.Context, key string, ttl time.Duration) (func() error, bool, error) {
	return l.kv.Lease(ctx, key, ttl)
}

// identityFetch adapts the neutral identity request onto the hardened outbound
// client: SSRF checks, the no-redirect rule, the body cap and the timeout all
// stay in foundation/outbound.
func identityFetch(client *outbound.Client) func(ctx context.Context, request identityapi.OutboundRequest) (*outbound.Response, error) {
	return func(ctx context.Context, request identityapi.OutboundRequest) (*outbound.Response, error) {
		if client == nil {
			return nil, errclass.NewError(errclass.ClassUnavailable, "assembly.identity.fetch", "no outbound client wired")
		}
		httpRequest, err := http.NewRequestWithContext(ctx, request.Method, request.URL, bytes.NewReader(request.Body))
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassInvalid, "assembly.identity.fetch", "build upstream request failed", err)
		}
		for key, value := range request.Header {
			httpRequest.Header.Set(key, value)
		}
		return client.Do(ctx, httpRequest)
	}
}

// avatarStore keeps profile avatar bytes in the object store under a versioned
// key. The current version comes from identity's own profile projection, so the
// surface needs no second table and the two capabilities stay decoupled: this
// adapter is the only place that knows both.
type avatarStore struct {
	objects assetsapi.Objects
	profile func(ctx context.Context, userID string) (identityapi.Profile, error)
}

func avatarKey(userID string, version int64) string {
	return "avatars/" + userID + "/" + strconv.FormatInt(version, 10) + ".png"
}

func (a avatarStore) Put(ctx context.Context, userID string, version int64, png []byte) error {
	if a.objects == nil {
		return errclass.NewError(errclass.ClassUnavailable, "assembly.identity.avatar", "no object store wired")
	}
	return a.objects.Put(ctx, avatarKey(userID, version), png)
}

func (a avatarStore) Load(ctx context.Context, userID string) ([]byte, bool, error) {
	if a.objects == nil || a.profile == nil {
		return nil, false, nil
	}
	profile, err := a.profile(ctx, userID)
	if err != nil {
		return nil, false, err
	}
	if profile.AvatarVersion <= 0 {
		return nil, false, nil
	}
	body, err := a.objects.Read(ctx, avatarKey(userID, profile.AvatarVersion))
	if err != nil {
		// A missing object is a normal state (avatar never uploaded or pruned).
		// Any other read failure is a real storage fault and must surface to the
		// identity surface as unavailable rather than masquerade as no avatar.
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return body, true, nil
}

// sessionUserID is the cross-capability adapter for the assets write guard: the
// caller is always the account the identity module resolved, never a request field.
func sessionUserID(auth *identity.Module) func(r *http.Request) (string, bool) {
	return func(r *http.Request) (string, bool) {
		if auth == nil {
			return "", false
		}
		const bearer = "Bearer "
		if header := r.Header.Get("Authorization"); strings.HasPrefix(header, bearer) {
			token := strings.TrimSpace(strings.TrimPrefix(header, bearer))
			if token != "" {
				if principal, err := auth.ResolveSession(r.Context(), token); err == nil && principal.UserID != "" {
					return principal.UserID, true
				}
			}
		}
		cookie, err := r.Cookie(identitysession.CookieName)
		if err != nil || cookie.Value == "" {
			return "", false
		}
		principal, err := auth.ResolveSession(r.Context(), cookie.Value)
		if err != nil || principal.UserID == "" {
			return "", false
		}
		return principal.UserID, true
	}
}

// storageSettingValue is the JSON shape stored in policysettings for a bucket.
type storageSettingValue struct {
	Bucket     string `json:"bucket"`
	Endpoint   string `json:"endpoint"`
	CDNBaseURL string `json:"cdn_base_url"`
}

func lookupFromPolicy(policy *policysettings.Module, prefix string) func(ctx context.Context, id string) (string, string, string, bool, error) {
	return func(ctx context.Context, id string) (string, string, string, bool, error) {
		if policy == nil || id == "" {
			return "", "", "", false, nil
		}
		return storageSettingByKey(ctx, policy, prefix+id)
	}
}

// storageSettingByKey reads one complete setting key and decodes the bucket
// descriptor. Keeping it separate means the system-level lookup uses a full key
// and never trips the "empty id" guard of the prefix helper.
func storageSettingByKey(ctx context.Context, policy *policysettings.Module, key string) (string, string, string, bool, error) {
	{
		setting, ok, err := policy.Get(ctx, key)
		if err != nil || !ok {
			return "", "", "", false, err
		}
		var value storageSettingValue
		if err := json.Unmarshal(setting.Value, &value); err != nil {
			return "", "", "", false, errclass.Wrap(errclass.ClassInternal, "assembly.assets.setting", "storage setting is not valid JSON", err)
		}
		return value.Bucket, value.Endpoint, value.CDNBaseURL, true, nil
	}
}

// systemLookup reads the exact storage.system key (the third level of the
// bucket fallback).
func systemLookup(policy *policysettings.Module) func(ctx context.Context) (string, string, string, bool, error) {
	return func(ctx context.Context) (string, string, string, bool, error) {
		if policy == nil {
			return "", "", "", false, nil
		}
		return storageSettingByKey(ctx, policy, "storage.system")
	}
}

// SystemStorageSetting reads the persisted system-level storage descriptor
// (storage.system) for the startup env↔policy consistency check. An absent row
// reports ok=false; assembly owns this read so capability code never imports
// policysettings.
func (s *Slice1) SystemStorageSetting(ctx context.Context) (bucket, endpoint, cdnBaseURL string, ok bool, err error) {
	if s.Policy == nil {
		return "", "", "", false, nil
	}
	return storageSettingByKey(ctx, s.Policy, "storage.system")
}
