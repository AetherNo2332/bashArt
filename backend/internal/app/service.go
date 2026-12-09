package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	recording "yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/assets"
	adminstorage "yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/assets/resource"
	loginadmin "yingce/backend/internal/auth/loginadmin"
	"yingce/backend/internal/channeladmin"
	accounts "yingce/backend/internal/channeladmin/accounts"
	auditview "yingce/backend/internal/channeladmin/auditview"
	health "yingce/backend/internal/channeladmin/health"
	"yingce/backend/internal/ecommerceagent"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	catalogapp "yingce/backend/internal/ecommercecatalog/application"
	updateadmin "yingce/backend/internal/hostupdate/admin"
	"yingce/backend/internal/logicalmodel"
	defaults "yingce/backend/internal/skills/defaults"
	"yingce/backend/internal/storage"
	systeminfo "yingce/backend/internal/systeminfo"
	taskapplication "yingce/backend/internal/task/application"
	taskruntime "yingce/backend/internal/task/runtime"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/agent/message"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/agent/scopememory"
	"yingce/backend/internal/agent/sessioncontrol"
	"yingce/backend/internal/agent/sessionconversation"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/agent/sessionpresence"
	"yingce/backend/internal/agent/sessionprincipal"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/agent/vision"
	agentwake "yingce/backend/internal/agent/wake"
	agentsearch "yingce/backend/internal/agent/websearch"
	agentworker "yingce/backend/internal/agent/worker"
	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/ark"
	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/plugincenter"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/policysettings/responseinterception"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	projectmod "yingce/backend/internal/project"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	"yingce/backend/internal/sms"
	"yingce/backend/internal/storage/settingsapp"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
	timelineapp "yingce/backend/internal/timeline/application"
	workflowapp "yingce/backend/internal/tools/workflow/application"
	"yingce/backend/internal/transcode"
)

// Domain instances are created by cmd/server before requests or workers start.
type AnnouncementSupport = announcement.Service
type FeedbackSupport = feedback.Service
type ReferralSupport = referral.Service
type BillingApplication = billing.Application
type PaymentApplication = payment.AppService
type DiagnosticService = observability.DiagnosticService
type ShortplayService = shortplay.Service
type ArkRuntime = ark.Service
type ResponseInterceptionService = responseinterception.Service

type ResourceService = resource.Service
type StorageApplication = storage.Application
type LegacyStorageMigrator = assets.LegacyStorageMigrator
type EcommerceCatalogRuntime = catalogapp.Runtime
type EcommerceCreativeApplication = ecommerceagent.CreativeApplication
type EcommerceAgentRuntime = agentapp.Runtime

type SettingsSecrets = secret.Service
type OSSSettings = settingsapp.Service
type AgentSearchSettings = websearch.Service
type AnalyticsApplication = analytics.Application

type AdminAccounts = accounts.Service
type AdminAuditView = auditview.Service
type AdminModelHealth = health.Service
type APICallRecording = recording.Service
type AdminLoginLogService = loginadmin.Service
type AdminResourceService = adminstorage.Service
type AgentDefaultSkills = defaults.Service
type AgentWorkspaceRuntime = agentworkspace.Service
type AgentSchedulerRuntime = agentscheduler.PolicyService
type AgentWakeRuntime = agentwake.Runtime
type AgentScopeMemoryRuntime = scopememory.Service
type AgentWorkerRuntime = agentworker.Service
type AgentWebSearchRuntime = agentsearch.Service
type AgentMessageRuntime = message.Service
type AgentOperationsRuntime = agentscheduler.Operations

type AdminPerformance = systeminfo.AdminService

type AdminUpdates = updateadmin.Service

type ChannelRuntime = channeladmin.Runtime
type ModelRuntime = logicalmodel.Runtime
type AppearanceRuntime = appearance.Service
type DrawingRuntime = appearance.DrawingService
type PlaybackRuntime = transcode.PlaybackService
type VideoProcessingRuntime = videoprocessing.Service
type MediaBillingRuntime = billing.MediaEstimator
type ProjectRuntime = projectapplication.Runtime
type DramaApplication = drama.Runtime
type CreationApplication = cpapp.Application
type CanvasStoryboard = canvasapp.StoryboardApplication
type CreationCatalog = cpapp.ModelCatalogPort
type GroupService = modelaccess.GroupService
type TextReplayApplication = taskapplication.ReplayService
type TextReplayResult = taskapplication.TextReplayResult
type PluginApplication = pluginapp.Service
type LibraryApplication = libraryapp.Service
type ProviderCatalogApplication = channeladmin.CatalogService
type AuthApplication = auth.Service
type TaskApplication = taskapplication.Runtime
type TaskMediaRuntime = taskapplication.MediaRuntime
type TimelineApplication = timelineapp.Service
type WorkflowApplication = workflowapp.Runtime
type ProxyPolicy = provider.ProxyPolicy
type GenerationExecutionPort interface {
	Engine() *generation.Engine
	ResolveConfig(generation.Config) (generation.Config, error)
	WithTask(context.Context, model.Task) context.Context
	RunMode(context.Context, generation.Input) (json.RawMessage, error)
	Hydrate(string, *generation.Input, generation.MediaHydrationPolicy) error
}
type ModelAccessPort interface {
	ModelUserAccess(string) (*logicalmodel.Access, error)
	ModelSystemAccess() (*logicalmodel.Access, error)
}

type taskControlGrantor interface {
	GrantForTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
}

var errTaskControlUnavailable = errors.New("canvas task control: grantor is not configured")

type Service struct {
	*CreationApplication
	CreationCatalog
	*CanvasStoryboard
	AgentCanvasDocuments            *canvasapp.AgentDocumentApplication
	AgentCanvasDocumentPort         canvasapp.AgentDocumentPort
	AgentCanvasDocumentPortForStore func(*repository.Repository) (canvasapp.AgentDocumentPort, error)
	AgentMedia                      *mediaflow.Runtime
	AgentMediaForStore              func(*repository.Repository) (*mediaflow.Runtime, error)
	CreateCloudAgentHoldingRun      func(*model.CloudAgentExecution, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, ...[]model.AgentConversationSkill) error
	CreationGeneration              *cpapp.GenerationRuntime
	CreationPlatformRuntime         cp.Platform
	SubmitCanvasStoryboardInTx      func(context.Context, *repository.Repository, *canvasapp.StoryboardSplitPlan) (tasks.TaskHandle, error)
	*ProjectRuntime
	*DramaApplication
	ProjectLegacy         *projectmod.Service
	ProjectWriterForStore func(*repository.Repository) (*projectapplication.Runtime, error)
	canvasHost            canvas.Host
	*AppearanceRuntime
	*DrawingRuntime
	*PlaybackRuntime
	*VideoProcessingRuntime
	*MediaBillingRuntime
	*ChannelRuntime
	*ModelRuntime
	ModelRuntimeForStore func(*repository.Repository) (*logicalmodel.Runtime, error)
	*GroupService
	ModelAccessPort
	*TextReplayApplication
	*PluginApplication
	*LibraryApplication
	*ProviderCatalogApplication
	*AuthApplication
	*TaskApplication
	TaskHookAdapter       func(repository.TaskCreateHook) taskapplication.TaskCreatedEffect
	CommitTransactionTask func(*repository.Repository, *model.Task, *model.BillingOrder, platform.RuntimePolicySetting, repository.TaskCreateHook, ...*model.PlatformSubmission) error
	*TaskMediaRuntime
	*TimelineApplication
	*WorkflowApplication
	*ProxyPolicy
	GeneratedMediaFallback *resource.GeneratedFallback
	GenerationExecution    GenerationExecutionPort
	*AdminAccounts
	*AdminAuditView
	*AdminModelHealth
	*APICallRecording
	*AdminLoginLogService
	*AdminResourceService
	*AgentDefaultSkills
	*AdminPerformance
	*AdminUpdates
	*SettingsSecrets
	*OSSSettings
	*AgentSearchSettings
	*AnalyticsApplication
	*ResourceService
	*StorageApplication
	*LegacyStorageMigrator
	*EcommerceCatalogRuntime
	*EcommerceCreativeApplication
	*EcommerceAgentRuntime
	ResourceWriterForStore   func(*repository.Repository) (*resource.Service, error)
	EcommerceTaskHookFactory func(agentapp.BindingHook) repository.TaskCreateHook
	*AnnouncementSupport
	*FeedbackSupport
	*ReferralSupport
	*BillingApplication
	*PaymentApplication
	*DiagnosticService
	*ShortplayService
	*ArkRuntime
	*ResponseInterceptionService
	agentDefinitions *agentDefinitionRegistry
	*AgentWorkspaceRuntime
	*AgentSchedulerRuntime
	*AgentWakeRuntime
	*AgentScopeMemoryRuntime
	*AgentWorkerRuntime
	*AgentWebSearchRuntime
	AgentSessionSkills              *sessionskill.Service
	AgentSessionControl             sessioncontrol.Store
	AgentSessionMemoryAdmin         sessionmemory.AdminStore
	AgentPrincipalStoreForStore     func(*repository.Repository) (sessionprincipal.Store, error)
	AgentCanvasCommandsForStore     func(*repository.Repository) (*commands.Service, error)
	AgentSessionEvents              *sessionevent.Service
	AgentSessionHistory             *sessionconversation.History
	AgentPresencePublisher          sessionpresence.Publisher
	AgentCanvasDirectorRuns         runops.PendingDirectorReader
	AgentCanvasCLI                  *runops.CLI
	AgentCanvasStateReadForStore    func(*repository.Repository, string, string, *canvasruntime.NodeModels) (runops.CanvasStatePort, error)
	AgentCanvasReadRevisionForStore func(*repository.Repository) (runops.CanvasRevisionReader, error)
	AgentBusinessReadForStore       func(*repository.Repository) (runops.BusinessReadPort, error)
	AgentMediaDraftForStore         func(*repository.Repository, mediaflow.Run, mediaflow.Call, mediaflow.WriteAdmission, canvasruntime.MutationRecorder) (mediaflow.WriteDraft, error)
	AgentStoryboard                 func(*model.CloudAgentExecution, json.RawMessage, runops.StoryboardBridge) (runops.StoryboardExecution, error)
	AgentStoryboardTasks            func(*repository.Repository) (mediaflow.StoryboardTaskHost, error)
	AgentStoryboardAdapter          *storyboardagent.Adapter
	AgentCanvasFacadeForStore       func(*repository.Repository, runops.FacadeScope, *runops.FacadeState) (runops.FacadePorts, error)
	AgentApprovalTransaction        func(runops.ApprovalRun, func(*model.CloudAgentExecution, *repository.Repository) error) error
	AgentApprovalCanvasForStore     func(*repository.Repository, canvasruntime.WritePreviewScope) (runops.ApprovalCanvas, error)
	AgentCanvasDirector             runops.DirectorOperation
	AgentCanvasDirectorForStore     func(*repository.Repository) (runops.DirectorCanvas, error)
	AgentCanvasMediaLibraryForStore func(*repository.Repository) (runops.MediaLibrary, error)
	AgentCanvasSplitModels          func(string) runops.SplitModelReader
	AgentCanvasUndo                 runops.UndoOperation
	AgentCanvasNodeHosts            func(*repository.Repository, string) (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error)
	*AgentMessageRuntime
	AgentImageRuntime *vision.ScopedRuntime
	*AgentOperationsRuntime
	repo                   *repository.Repository
	dataDir                string
	storageMu              sync.Mutex
	domainWorkerStarters   []func()
	workerRuntimeMu        sync.Mutex
	taskDispatcherWake     chan struct{}
	agentConflictStreak    map[string]int
	characterTaskMu        sync.Mutex
	pendingStorage         map[string]int64
	coordinator            *platform.Coordinator
	platform               *platform.Service
	taskBillingCoordinator *taskruntime.BillingCoordinator
	taskWorkerDelivery     taskmod.WorkerDelivery
	// taskControl authorizes declared task targets at submission time. It is a
	// narrow port over *task.ControlService; nil keeps targeted submissions
	// fail-closed while legacy untargeted submissions keep working.
	taskControl          taskControlGrantor
	runtimeErr           error
	pluginRuntime        *plugincenter.Runtime
	pluginRuntimeErr     error
	workerID             string
	MediaIngestor        *assets.MediaIngestor
	workers              *platform.Worker
	updateManager        updateadmin.UpdateManager
	readCachesOnce       sync.Once
	concurrencyReadCache *platform.BoundedReadCache[string, platform.RuntimeTaskPolicy]
	sms                  *sms.Service
	canvas               *canvas.Service
	canvasRealtime       *canvas.RealtimeHub
	// 以下为云端 Agent 运行时：独立 Node Worker（agent/）领取运行，后端负责调度、
	// 画布命令、工具操作与消息队列。
	agentSkillDefaultsMu  sync.Mutex
	canvasCommands        *commands.Service
	canvasTasks           *tasks.Service
	canvasCommandMode     bool
	canvasCommandErr      error
	canvasResultSink      *canvasadapter.ResultSink
	canvasResultRouter    *taskmod.SinkRouter
	observability         *observability.Aggregator
	observabilityExporter *observability.Exporter
	mediaBatchMu          sync.Mutex
	mediaBatchWg          sync.WaitGroup
	mediaBatchWaiters     map[string]context.CancelFunc
	mediaBatchClosed      bool
	memoryDoc             *document.Service
	// shortplayTaskHook 仅用于测试注入任务提交；生产路径走 CreateTask 准入 + 唤醒执行器。
	shortplayTaskMu   sync.Mutex
	shortplayTaskHook func(userID string, req CreateTaskRequest) (*model.Task, error)
}

const taskLogPayloadLimit = 4000

// taskControlSpec is the internal, non-JSON declaration of a task's
// control-plane target and consumer. Nil means a legacy submission that must
// not write a binding; a non-nil spec requires authorization before commit.
type taskControlSpec = taskapplication.Control
type taskAdmission = taskapplication.Admission
type creationTaskPreparation = taskapplication.Preparation

type CreateTaskRequest struct {
	creationPrepare *creationTaskPreparation
	admission       *taskAdmission
	// control is only settable inside this package. It declares the real target
	// of a submission so the caller never has to infer one from ProjectID.
	control       *taskControlSpec
	workbenchKind string
	// afterTaskCreate 只给内部调用方使用：在同一条任务创建事务内绑定业务记录。
	afterTaskCreate repository.TaskCreateHook
	// callerHoldsStorageMu 只给已经持有 Service.storageMu 的内部调用设置。
	// 文件容量检查不能再锁一次，否则审批改参数会自锁。
	callerHoldsStorageMu bool
	ProjectID            string         `json:"projectId"`
	Type                 string         `json:"type"`
	Operation            string         `json:"operation"`
	Prompt               string         `json:"prompt"`
	Provider             string         `json:"provider"`
	Model                string         `json:"model"`
	LogicalModelID       string         `json:"logicalModelId"`
	RouteKind            string         `json:"routeKind,omitempty"`
	IdempotencyKey       string         `json:"idempotencyKey,omitempty"`
	ClientOperationID    string         `json:"clientOperationId,omitempty"`
	Input                map[string]any `json:"input"`
	TraceID              string         `json:"-"`
	RequestID            string         `json:"-"`
}

// Legacy Agent callers retain process-local authority separately from intent.
func (s *Service) CreateTask(userID string, req CreateTaskRequest) (*model.Task, error) {
	if s == nil || s.TaskApplication == nil {
		return nil, taskapplication.ErrUnavailable
	}
	raw, err := json.Marshal(req.Input)
	if err != nil {
		return nil, err
	}
	authority := taskapplication.SubmissionAuthority{Admission: req.admission, Preparation: req.creationPrepare, Control: req.control, WorkbenchKind: req.workbenchKind, CallerHoldsStorageMu: req.callerHoldsStorageMu}
	if req.afterTaskCreate != nil {
		if s.TaskHookAdapter == nil {
			return nil, taskapplication.ErrUnavailable
		}
		authority.AfterTaskCreate = s.TaskHookAdapter(req.afterTaskCreate)
		if authority.AfterTaskCreate == nil {
			return nil, taskapplication.ErrUnavailable
		}
	}
	return s.TaskApplication.CreateTask(userID, taskapplication.TaskIntent{ProjectID: req.ProjectID, Type: req.Type, Operation: req.Operation, Prompt: req.Prompt, Provider: req.Provider, Model: req.Model, LogicalModelID: req.LogicalModelID, RouteKind: req.RouteKind, IdempotencyKey: req.IdempotencyKey, ClientOperationID: req.ClientOperationID, Input: raw, TraceID: req.TraceID, RequestID: req.RequestID}, authority)
}

func New(repo *repository.Repository, dataDir string) *Service {
	return newService(repo, dataDir)
}

// SetTaskControl wires the control-plane grantor used by targeted submissions.
// Callers pass the process-wide *task.ControlService so submissions, worker
// fences, and grants share one authority. A nil grantor fails targeted
// submissions closed; it never falls back to a local authorization decision.
func (s *Service) SetTaskControl(g taskControlGrantor) { s.taskControl = g }

var (
	errTaskPrincipalUnavailable = errors.New("task principal: repository is unavailable")
	errTaskPrincipalAccount     = errors.New("task principal: active account is required")
	ErrTaskPrincipalUnavailable = errTaskPrincipalUnavailable
	ErrTaskPrincipalAccount     = errTaskPrincipalAccount
)

// TaskPrincipal mints the server-side principal for a task owner. It is the
// single app-level entry point: disabled, unknown, or unsupported accounts fail
// closed, and callers never assemble owners or capabilities themselves.
//
// It lives here rather than in task_creation.go because that file already sits
// at the 600-line architecture limit; the function is still the single task
// identity mapping for every consumer.
func (s *Service) TaskPrincipal(userID string) (identity.Principal, error) {
	if s == nil || s.repo == nil {
		return identity.Principal{}, errTaskPrincipalUnavailable
	}
	user, err := s.repo.User(userID)
	if err != nil || user == nil {
		return identity.Principal{}, errTaskPrincipalAccount
	}
	facts, err := modelaccess.AccountFacts(user, modelaccess.DefaultCapabilities())
	if err != nil {
		return identity.Principal{}, err
	}
	return authz.NewFactory().User(facts)
}

// memoryDocuments 返回记忆文档服务；空 Service（纯登录校验测试）也只做参数校验。
func (s *Service) memoryDocuments() *document.Service {
	if s.memoryDoc == nil {
		s.memoryDoc = document.New(s.repo)
	}
	return s.memoryDoc
}

func newService(repo *repository.Repository, dataDir string) *Service {
	coordinator, err := platform.NewCoordinator(repo.Dialect())
	canvasRealtime := canvas.NewRealtimeHub(coordinator.Redis())
	repo = repo.WithCanvasChangeNotifier(func(change repository.CanvasChange) {
		canvasRealtime.PublishCanvasChange(change)
	})
	service := &Service{repo: repo, dataDir: dataDir, memoryDoc: document.New(repo), agentConflictStreak: make(map[string]int), taskDispatcherWake: make(chan struct{}, 1), coordinator: coordinator, runtimeErr: err, workerID: kernel.NewID(), observability: observability.NewAggregator(4096), observabilityExporter: observability.NewConfiguredExporter()}
	service.platform = platform.New(service.repo, coordinator, platformHost{svc: service})
	service.repo.SetStructuredWriteQuota(func(_ *repository.Repository, _, _ string, _, _ int64) error { return canvasapp.ErrUnavailable })
	service.taskBillingCoordinator = taskruntime.NewBillingCoordinator(service.repo)
	service.canvasRealtime = canvasRealtime
	return service
}

func (s *Service) taskBilling() *taskruntime.BillingCoordinator {
	if s.taskBillingCoordinator != nil {
		return s.taskBillingCoordinator
	}
	// 部分单元测试直接构造 Service 字面量；延迟创建保持这些测试和内部工具兼容。
	return taskruntime.NewBillingCoordinator(s.repo)
}

func (s *Service) StartWorker() {
	runtime := s.backgroundWorkers()
	ctx, started := runtime.Start()
	if !started {
		return
	}
	for _, start := range s.domainWorkerStarters {
		start()
	}
	s.startAgentToolOperations()
	s.startAgentMessages()
	s.startAgentWatchdog()
	_ = ctx
}

// RecordObservability 记录 Agent 运行时的结构化观测事件（内存聚合 + 可选导出）。
func (s *Service) RecordObservability(event observability.Event) {
	if s == nil {
		return
	}
	if s.observability == nil {
		s.observability = observability.NewAggregator(4096)
	}
	s.observability.Record(event)
	if s.observabilityExporter != nil {
		_ = s.observabilityExporter.Emit(event)
	}
}

func (s *Service) BeginDrain() { s.backgroundWorkers().BeginDrain() }

func (s *Service) StopWorker(ctx context.Context) error {
	err := s.backgroundWorkers().Stop(ctx)
	if s.observabilityExporter != nil {
		s.observabilityExporter.CloseContext(ctx)
	}
	return err
}

func (s *Service) IsDraining() bool { return s.backgroundWorkers().IsDraining() }

func (s *Service) ActiveWorkerTasks() int64 { return s.backgroundWorkers().ActiveTaskCount() }

func (s *Service) backgroundWorkers() *platform.Worker {
	s.workerRuntimeMu.Lock()
	defer s.workerRuntimeMu.Unlock()
	if s.workers == nil {
		s.workers = &platform.Worker{}
	}
	return s.workers
}

func (s *Service) runWorkerLoop(fn func(context.Context)) bool {
	return s.backgroundWorkers().GoLoop(fn)
}

func (s *Service) runWorkerTask(fn func()) bool {
	return s.backgroundWorkers().GoTask(fn)
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

// SetCanvasRuntime installs the single command/task/sink bundle built by the
// composition root. All canvas consumers then share these instances.
func (s *Service) SetCanvasRuntime(cmds *commands.Service, ts *tasks.Service, sink *canvasadapter.ResultSink, router *taskmod.SinkRouter, domain *canvas.Service, host canvas.Host, hub *canvas.RealtimeHub) error {
	if s == nil || cmds == nil || ts == nil || sink == nil || router == nil || domain == nil || host == nil || hub == nil {
		return canvasapp.ErrUnavailable
	}
	value := reflect.ValueOf(host)
	if (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) && value.IsNil() {
		return canvasapp.ErrUnavailable
	}
	if s.canvasCommands != nil || s.canvasTasks != nil || s.canvasResultSink != nil || s.canvas != nil {
		return errors.New("canvas runtime already installed")
	}
	if s.canvasRealtime != nil && s.canvasRealtime != hub {
		return errors.New("canvas realtime authority differs")
	}
	s.canvasCommands, s.canvasTasks, s.canvasResultSink, s.canvasResultRouter = cmds, ts, sink, router
	s.canvas, s.canvasHost, s.canvasRealtime = domain, host, hub
	s.canvasCommandMode, s.canvasCommandErr = true, nil
	return nil
}

func (s *Service) CreationPlatform() cp.Platform {
	if s == nil {
		return nil
	}
	return s.CreationPlatformRuntime
}

// The Agent supplies only its stream/strict/stop hooks to the shared runner.
func (s *Service) AgentTextHooks() text.Host {
	return text.Host{ApplyStrictTools: applyAgentStrictTools, StripStrictTools: stripAgentStrictTools,
		StrictToolsCompatibilityError: isAgentStrictToolsCompatibilityError, RememberStrictToolsRejected: cloudAgentRememberStrictToolsRejected,
		StopReasons: text.StopReasonHooks{ApplyStopReason: cloudAgentApplyStopReason, ApplyStopFacts: cloudAgentApplyStopFacts,
			ResponsesStopReason: cloudAgentResponsesStopReason, ResponsesStatusFailed: cloudAgentResponsesStatusFailed}}
}

func (s *Service) Canvas() *canvas.Service {
	if s == nil {
		return nil
	}
	return s.canvas
}
func (s *Service) CanvasHost() canvas.Host {
	if s == nil {
		return nil
	}
	return s.canvasHost
}
func (s *Service) CanvasRealtimeHub() *canvas.RealtimeHub {
	if s == nil {
		return nil
	}
	return s.canvasRealtime
}

func (s *Service) GrantTaskTarget(ctx context.Context, p identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
	if s == nil || s.taskControl == nil {
		return identity.Grant{}, errTaskControlUnavailable
	}
	return s.taskControl.GrantForTarget(ctx, p, target)
}
