// Workbench assembly is the single W1 composition root. It constructs each
// capability with explicit deps, adapts cross-capability ports here, mounts the
// HTTP surfaces and builds one worker runtime. No Host object is stored globally.
package assembly

import (
	"context"
	"crypto/rand"
	"database/sql"
	"log"
	"net/http"
	"strings"
	"time"

	"bashart/backend/capability/assets"
	"bashart/backend/capability/channeladmin"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	channeladminstore "bashart/backend/capability/channeladmin/store"
	channelsurface "bashart/backend/capability/channeladmin/surface/http"
	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	"bashart/backend/capability/logicalmodel"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	logicalmodelstore "bashart/backend/capability/logicalmodel/store"
	logicalsurface "bashart/backend/capability/logicalmodel/surface/http"
	"bashart/backend/capability/policysettings/policy"
	"bashart/backend/capability/protocol"
	protocolapi "bashart/backend/capability/protocol/api"
	protocolsurface "bashart/backend/capability/protocol/surface/http"
	"bashart/backend/capability/provider"
	providerapi "bashart/backend/capability/provider/api"
	providersurface "bashart/backend/capability/provider/surface/http"
	"bashart/backend/capability/providercatalog"
	providercatalogapi "bashart/backend/capability/providercatalog/api"
	providercatalogsurface "bashart/backend/capability/providercatalog/surface/http"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/capability/task/authorization"
	"bashart/backend/capability/task/delivery"
	taskstore "bashart/backend/capability/task/store"
	taskhttp "bashart/backend/capability/task/surface/http"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	"bashart/backend/modules/workbench"
	workbenchapi "bashart/backend/modules/workbench/api"
	workbenchstore "bashart/backend/modules/workbench/store"
	workbenchohttp "bashart/backend/modules/workbench/surface/http"
)

// WorkbenchDeps is the process input to the W1 composition root. The Slice 1
// dependencies are carried unchanged; worker identity and lease default in
// BuildWorkbench while the polling knobs keep their zero-value semantics
// documented on each field.
type WorkbenchDeps struct {
	Slice1 Slice1Deps
	// ProviderOutbound executes upstream generation calls. It is separate from
	// identity's 15s/8 MiB egress client so provider calls can use their full
	// 5m/64 MiB envelope without weakening other outbound traffic.
	ProviderOutbound            *outbound.Client
	AllowInsecureChannelBaseURL bool
	AllowPrivateChannelBaseURL  bool
	// ProviderCatalogURL is the https URL of the hosted static provider catalog.
	// Empty (the default) leaves the catalog fail-closed with source=unavailable;
	// no legacy host is hardcoded here.
	ProviderCatalogURL string
	// ProviderCatalogDisabled turns the catalog off explicitly without egress.
	ProviderCatalogDisabled bool
	WorkerID                string
	WorkerLease             time.Duration
	// PollInterval is an explicit override of the capability polling cadence.
	// Zero (the production default) follows the polling state machine's
	// Interval/NextPollAt, which the adapter's real declarative execution fact
	// decides (2.5s for non-video declarative, 30s otherwise). Tests set a
	// small positive value when they need bounded real waits.
	PollInterval time.Duration
	// PollTimeout caps one task's polling lifetime. Zero uses the task
	// execution timeout alone; a positive value is applied as
	// min(PollTimeout, task execution timeout), never zero.
	PollTimeout time.Duration
	// TaskSinks is the shared terminal-result sink router. When nil,
	// BuildWorkbench allocates one and exposes it as Workbench.TaskSinks;
	// consumers register after construction through the same *Router instance,
	// so no copy of the registry is ever taken. A consumer with no registered
	// sink fails closed and the terminal delivery stays pending with its last
	// error; Task core carries no business branch.
	TaskSinks *delivery.Router
}

// Workbench is the wired W1 graph. It is a per-process value, not a global
// container; every field is one constructed aggregate of this graph.
type Workbench struct {
	Slice1       *Slice1
	ChannelAdmin *channeladmin.Module
	LogicalModel *logicalmodel.Module
	Provider     *provider.Module
	// ProviderCatalog is the hosted provider catalog behind the admin wizard.
	ProviderCatalog *providercatalog.Module
	Protocol        *protocol.Module
	Generation      *generation.Module
	Task            *task.Module
	TaskSinks       *delivery.Router
	Workbench       *workbench.Module
	Worker          *WorkerRuntime
	Routes          *http.ServeMux
}

// ApplyMigrations is the process-shell migration entry. cmd/ cannot import the
// migrations asset package under G2, so this one-line composition-root wrapper
// is the explicit startup call.
func ApplyMigrations(ctx context.Context, db *sql.DB) error {
	return migrations.Apply(ctx, db)
}

// NewProviderOutbound builds the provider egress client with the transport's
// documented 5m timeout and 64 MiB response bound. Channel URL validation and
// actual egress share the same AllowInsecure and AllowPrivate settings.
func NewProviderOutbound(allowInsecure, allowPrivate bool) (*outbound.Client, error) {
	return outbound.New(outbound.Deps{Policy: outbound.Policy{
		Timeout:       5 * time.Minute,
		MaxBodyBytes:  64 << 20,
		AllowInsecure: allowInsecure,
		AllowPrivate:  allowPrivate,
	}})
}

func selectProviderOutbound(deps WorkbenchDeps) *outbound.Client {
	if deps.ProviderOutbound != nil {
		return deps.ProviderOutbound
	}
	return deps.Slice1.Identity.Outbound
}

// BuildWorkbench builds every W1 capability and mounts all W1 HTTP routes.
func BuildWorkbench(deps WorkbenchDeps) (*Workbench, error) {
	if deps.Slice1.DB == nil {
		return nil, errclassInternal("assembly.workbench", "WorkbenchDeps.Slice1.DB is required")
	}
	now := deps.Slice1.Now
	if now == nil {
		now = time.Now
	}
	newID := deps.Slice1.NewID
	if newID == nil {
		generator, err := id.New(id.Deps{Now: now, Rand: rand.Reader})
		if err != nil {
			return nil, err
		}
		newID = generator.UUIDv7
	}
	dialect := deps.Slice1.SQLDialect
	if dialect == "" {
		dialect = "postgres"
	}
	handle, err := sqldb.Open(deps.Slice1.DB, dialect)
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInternal, "assembly.workbench", "workbench database handle wiring failed", err)
	}

	// Billing's refund scan asks for task facts at call time. The closure holder
	// is a local pointer assigned after the task capability exists; there is no
	// package-level state and no post-construction dependency injection.
	facts := &taskFactSource{upstream: deps.Slice1.Billing.Facts}
	deps.Slice1.Billing.Facts = facts.Facts
	// Billing constructs inside BuildSlice1 before the logicalmodel catalog
	// exists; the model-name holder resolves the catalog at read time once the
	// workbench graph assigns it below.
	logicalNames := &logicalModelNameHolder{}
	deps.Slice1.Billing.ModelNames = billingModelNames{holder: logicalNames}
	// Billing constructs inside BuildSlice1 before channeladmin exists; the
	// cost source resolves the channeladmin tier matcher at reserve time once
	// the workbench graph fills the holder below.
	channelHolder := &channelAdminHolder{}
	deps.Slice1.Billing.CostSource = billingCostSource{holder: channelHolder}
	slice1, err := BuildSlice1(deps.Slice1)
	if err != nil {
		return nil, err
	}
	out := &Workbench{Slice1: slice1, Routes: slice1.Routes}

	auditSink := auditSink{recorder: slice1.Audit}

	outboundClient := selectProviderOutbound(deps)
	if outboundClient == nil {
		return nil, errclassInternal("assembly.workbench", "ProviderOutbound or IdentityDeps.Outbound is required for provider execution")
	}

	channelStore, err := channeladminstore.New(channeladminstore.Deps{DB: handle})
	if err != nil {
		return nil, err
	}

	taskSQL, err := taskstore.New(taskstore.Deps{
		DB: handle, Now: now, NewID: newID,
	})
	if err != nil {
		return nil, err
	}

	// callLogMedia resolves the produced media for an admin call-log read from
	// the task snapshot and assets. It is injected as a narrow port so the
	// channeladmin capability never imports another capability's implementation.
	callLogMedia := callLogMediaSource{tasks: taskSQL, assets: slice1.Assets}

	// taskRecoveryPort breaks the channeladmin -> task construction order: the
	// channeladmin module is built before task.New, so its recovery port reads
	// this local pointer assigned once the task capability exists.
	taskRecoveryPort := &taskRecoveryHolder{}

	// Probe stays unwired this round: the upstream probe reuses the neutral
	// provider/protocol execution transport and is registered as follow-up debt.
	// POST /admin/channel-models/{id}/probe therefore fails closed with
	// api.ErrOutboundUnavailable (HTTP 503) instead of fabricating a verdict.
	// Fetch lists upstream models through the hardened outbound client.
	channelModule, err := channeladmin.New(channeladminapi.Deps{
		Store: channelStore, Audit: auditSink, Now: now, NewID: newID,
		Fetch:                channelUpstreamFetch{client: outboundClient},
		Media:                callLogMedia,
		BillingOrders:        billingOrderProjectionReader{billing: slice1.Billing},
		TaskFacts:            callLogTaskFacts{tasks: taskSQL},
		UserNames:            callLogUserNames{identity: slice1.Identity},
		ModelNames:           callLogModelNames{holder: logicalNames},
		MediaRecovery:        callLogMediaRecovery{holder: taskRecoveryPort},
		AllowInsecureBaseURL: deps.AllowInsecureChannelBaseURL,
		AllowPrivateBaseURL:  deps.AllowPrivateChannelBaseURL,
	})
	if err != nil {
		return nil, err
	}
	out.ChannelAdmin = channelModule
	channelHolder.channel = channelModule

	logicalStore, err := logicalmodelstore.New(logicalmodelstore.Deps{DB: handle})
	if err != nil {
		return nil, err
	}
	logicalModule, err := logicalmodel.New(logicalmodelapi.Deps{
		Store: logicalStore, Audit: auditSink, Channels: NewLogicalModelChannelAccess(channelModule), Now: now, NewID: newID,
		GroupUsers:         slice1.Identity,
		DefaultStore:       logicalStore,
		ValidateModel:      logicalModelDefaultValidator(logicalStore),
		FrontendModelsGate: newFrontendModelsGate(slice1.Policy),
	})
	if err != nil {
		return nil, err
	}
	out.LogicalModel = logicalModule
	logicalNames.logical = logicalModule

	// Upstream request timeout is provider-owned (provider.policy): a missing
	// document or a load failure fails closed to the built-in 300 second
	// default inside UpstreamRequestTimeout. The resolver runs per Execute call,
	// so an operator change takes effect without a process restart.
	var providerModule *provider.Module
	providerRequestTimeout := func() time.Duration {
		timeout, err := providerModule.UpstreamRequestTimeout(context.Background())
		if err != nil {
			return 0
		}
		return timeout
	}
	providerModule, err = provider.New(providerapi.Deps{
		Fetch:          providerFetch{client: outboundClient},
		Policy:         &providerPolicyStore{policy: slice1.Policy},
		RequestTimeout: providerRequestTimeout,
	})
	if err != nil {
		return nil, err
	}
	out.Provider = providerModule
	// The provider outbound policy document has exactly one administrator read /
	// write surface: the upstream request timeout. The capability module is the
	// port, so no adapter is needed; the actor gate is the shared administrator
	// resolver.
	providerPolicyHandler, err := providersurface.New(providersurface.Deps{
		Policy: providerModule,
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(slice1.Identity)(r.Context(), r)
		},
	})
	if err != nil {
		return nil, err
	}
	protocolModule, err := protocol.New(protocolapi.Deps{Adapters: providerModule.Adapters()})
	if err != nil {
		return nil, err
	}
	out.Protocol = protocolModule

	// The hosted catalog is injected as an explicit URL; all other ports are
	// adapted onto existing capabilities. Missing ports fail closed so the
	// wizard never fabricates a live catalog or a successful install.
	providerCatalogModule, err := providercatalog.New(providercatalogapi.Deps{
		CatalogURL: deps.ProviderCatalogURL,
		Disabled:   deps.ProviderCatalogDisabled || strings.TrimSpace(deps.ProviderCatalogURL) == "",
		Catalog:    providerCatalogFetch{client: outboundClient},
		Upstream:   providerCatalogUpstream{client: outboundClient},
		Installer:  providerCatalogInstaller{admin: channelModule},
		Protocols:  providerCatalogProtocols{registry: protocolModule},
		Installed:  providerCatalogInstalled{directory: channelModule},
		Now:        now,
	})
	if err != nil {
		return nil, err
	}
	out.ProviderCatalog = providerCatalogModule

	generationModule, err := generation.New(generationapi.Deps{})
	if err != nil {
		return nil, err
	}
	out.Generation = generationModule

	authorizer, err := authorization.New(authorization.Deps{
		Targets: slice1.Identity, Resolver: canvasTargetResolver{canvas: slice1.Canvas}, Now: now,
	})
	if err != nil {
		return nil, err
	}
	mediaPreparer := &taskPreparer{
		logical: logicalModule, channelAdmin: channelModule, generation: generationModule,
		billing: slice1.Billing, now: now,
	}
	preparer := newCapabilityTaskPreparer(mediaPreparer)
	taskSinks := deps.TaskSinks
	if taskSinks == nil {
		taskSinks = &delivery.Router{}
	}
	taskModule, err := task.New(taskapi.Deps{
		Store: taskSQL, Authorizer: authorizer, CancelAuthorizer: authorizer, Preparer: preparer,
		Billing:       &taskBillingAdapter{billing: slice1.Billing},
		RetryPreparer: taskRetryPreparerAdapter{billing: slice1.Billing, now: now},
		Wake:          taskWake{kv: deps.Slice1.KV},
		Sinks:         taskSinks,
		Policy:        &taskPolicyStore{policy: slice1.Policy},
		Recovery:      &taskRecoveryDecision{billing: slice1.Billing},
		Salvage:       &taskSalvage{assets: func() *assets.Module { return slice1.Assets }},
		UpstreamQuery: taskUpstreamQuery{channels: channelModule, provider: providerModule},
		Audit:         slice1.Audit,
		Now:           now, NewID: newID,
	})
	if err != nil {
		return nil, err
	}
	out.Task = taskModule
	out.TaskSinks = taskSinks
	facts.task = taskModule
	taskRecoveryPort.target = taskModule

	workbenchSQL, err := workbenchstore.New(workbenchstore.Deps{
		DB: handle, Now: now, NewID: newID,
	})
	if err != nil {
		return nil, err
	}
	workbenchModule, err := workbench.New(workbenchapi.Deps{
		Store:       workbenchSQL,
		Tasks:       &workbenchTasksAdapter{tasks: taskModule},
		AgentModels: workbenchAgentModelDirectory{logical: logicalModule},
		Access:      &workbenchAccessGate{identity: slice1.Identity, now: now},
		Resources:   &workbenchResourceGate{assets: slice1.Assets},
		Features:    &workbenchFeatureGate{policy: slice1.Policy},
		Audit:       auditSink, Now: now, NewID: newID,
	})
	if err != nil {
		return nil, err
	}
	out.Workbench = workbenchModule

	adminHook := func(ctx context.Context, r *http.Request) (string, error) {
		return adminActor(slice1.Identity)(ctx, r)
	}
	channelHandler, err := channelsurface.New(channelsurface.Deps{
		Directory: channelModule, Admin: channelModule, Authorize: adminHook,
	})
	if err != nil {
		return nil, err
	}
	callLogHandler, err := channelsurface.NewCallLogHandler(channelsurface.CallLogDeps{
		Reader: channelModule, Media: channelModule, Analytics: channelModule,
		RecoveryAdmin: channelModule, Authorize: adminHook,
	})
	if err != nil {
		return nil, err
	}
	logicalHandler, err := logicalsurface.New(logicalsurface.Deps{
		Directory: logicalModule, Admin: logicalModule, Groups: logicalModule, Authorize: adminHook,
		Simulator:    logicalModule,
		Defaults:     logicalModule.Defaults(),
		FrontendGate: logicalModule,
		Principal: func(r *http.Request) (string, error) {
			principal, err := resolveRequestPrincipal(slice1.Identity, r)
			if err != nil {
				return "", err
			}
			return principal.UserID, nil
		},
	})
	if err != nil {
		return nil, err
	}
	protocolHandler, err := protocolsurface.New(protocolsurface.Deps{
		Registry: protocolModule, Authorize: adminHook, Capabilities: protocolModule,
	})
	if err != nil {
		return nil, err
	}
	providerCatalogHandler, err := providercatalogsurface.New(providercatalogsurface.Deps{
		Catalog: providerCatalogModule, Authorize: adminHook,
	})
	if err != nil {
		return nil, err
	}
	workbenchHandler, err := workbenchohttp.New(workbenchohttp.Deps{
		Service: workbenchModule, Principal: workbenchPrincipalResolver(slice1.Identity),
	})
	if err != nil {
		return nil, err
	}
	taskHandler, err := taskhttp.New(taskhttp.Deps{
		Tasks: taskModule, UserID: sessionUserID(slice1.Identity),
		AdminTasks: taskModule,
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(slice1.Identity)(r.Context(), r)
		},
		Policy:   taskModule,
		Recovery: taskModule,
		Overview: taskModule,
	})
	if err != nil {
		return nil, err
	}
	out.Routes.Handle("/admin/channels", channelHandler)
	out.Routes.Handle("/admin/channels/", channelHandler)
	out.Routes.Handle("/admin/channel-models", channelHandler)
	out.Routes.Handle("/admin/channel-models/", channelHandler)
	out.Routes.Handle("/admin/price-tiers", channelHandler)
	out.Routes.Handle("/admin/price-tiers/", channelHandler)
	out.Routes.Handle("/admin/channel-health", channelHandler)
	out.Routes.Handle("/admin/api-logs", callLogHandler)
	out.Routes.Handle("/admin/api-logs/", callLogHandler)
	out.Routes.Handle("/admin/logical-models", logicalHandler)
	out.Routes.Handle("/admin/logical-models/", logicalHandler)
	out.Routes.Handle("/admin/logical-routes", logicalHandler)
	out.Routes.Handle("/admin/logical-routes/", logicalHandler)
	out.Routes.Handle("/admin/logical-price-skus", logicalHandler)
	out.Routes.Handle("/admin/logical-price-skus/", logicalHandler)
	out.Routes.Handle("/admin/user-groups", logicalHandler)
	out.Routes.Handle("/admin/user-groups/", logicalHandler)
	out.Routes.Handle("/admin/protocols", protocolHandler)
	out.Routes.Handle("/admin/protocols/", protocolHandler)
	out.Routes.Handle("/admin/provider-catalog", providerCatalogHandler)
	out.Routes.Handle("/admin/provider-catalog/", providerCatalogHandler)
	out.Routes.Handle(providersurface.AdminPolicyRoute, providerPolicyHandler)
	out.Routes.Handle(providersurface.AdminPolicyResetRoute, providerPolicyHandler)
	out.Routes.Handle("/admin/tasks", taskHandler)
	// The recovery write routes live under the /admin/tasks subtree
	// (/admin/tasks/{id}/recover, /admin/tasks/recover-batch); the same handler
	// matches them verbatim inside ServeHTTP.
	out.Routes.Handle("/admin/tasks/", taskHandler)
	// The task policy routes are exact paths served by the same handler; the
	// handler matches them verbatim inside ServeHTTP (capability/task/surface/http
	// adminPolicyPath / adminPolicyResetPath).
	out.Routes.Handle("/admin/policy", taskHandler)
	out.Routes.Handle("/admin/policy/reset", taskHandler)
	out.Routes.Handle("/api/models", logicalHandler)
	out.Routes.Handle("/api/models/", logicalHandler)
	out.Routes.Handle("/api/model-defaults", logicalHandler)
	out.Routes.Handle("/api/model-defaults/", logicalHandler)
	out.Routes.Handle("/admin/model-defaults", logicalHandler)
	out.Routes.Handle("/admin/model-defaults/", logicalHandler)
	out.Routes.Handle("/api/workbench/", workbenchHandler)
	out.Routes.Handle(taskhttp.BasePath, taskHandler)
	out.Routes.Handle(taskhttp.BasePath+"/", taskHandler)

	// policyTextInterceptor adapts the policysettings typed reader to the worker's
	// textInterceptor port. A reader failure, a disabled switch or an empty rule
	// set leaves the text unchanged (fail closed); the interceptor never touches
	// the upstream body, the recorded call log or the audit record.
	policyInterceptor := policyTextInterceptor{reader: slice1.Policy}

	workerID := deps.WorkerID
	if workerID == "" {
		workerID = "w1-worker"
	}
	lease := deps.WorkerLease
	if lease <= 0 {
		lease = 2 * time.Hour
	}
	pollInterval := deps.PollInterval
	if pollInterval < 0 {
		pollInterval = 0
	}
	pollTimeout := deps.PollTimeout
	if pollTimeout < 0 {
		pollTimeout = 0
	}
	channelLimiter := NewChannelLimiter()
	out.Worker = &WorkerRuntime{
		tasks: taskModule, provider: providerModule, protocol: protocolModule,
		channels: channelModule, generation: generationModule, assets: slice1.Assets,
		billing: slice1.Billing, outbound: outboundClient,
		now: now, workerID: workerID, lease: lease, pollInterval: pollInterval, pollTimeout: pollTimeout,
		// The execution scope is fixed by assembly, never derived from a
		// task row or a provider response. This worker class only ever sees
		// the workbench consumer queue.
		consumerKind: "workbench",
		interceptor:  policyInterceptor,
		Limiter:      channelLimiter,
		ChannelLimit: func(ctx context.Context, channelID string) (int, error) {
			ch, err := channelModule.Channel(ctx, channelID)
			if err != nil {
				return 0, err
			}
			return ch.ConcurrencyLimit, nil
		},
		Report: func(err error) {
			log.Printf("assembly: worker: %v", err)
		},
	}
	return out, nil
}

// policyInterceptionReader is the narrow typed-reader surface the interceptor
// adapter needs; the full policysettings Module satisfies it.
type policyInterceptionReader interface {
	Interception(ctx context.Context) (policy.InterceptionSetting, error)
}

// policyTextInterceptor rewrites one user-visible error/response text through
// the configured interception rules. A reader failure leaves the text in place
// (fail closed).
type policyTextInterceptor struct {
	reader policyInterceptionReader
}

// Intercept implements the worker's textInterceptor port.
func (a policyTextInterceptor) Intercept(ctx context.Context, text string) string {
	setting, err := a.reader.Interception(ctx)
	if err != nil {
		return text
	}
	return policy.ApplyInterception(setting, text)
}
