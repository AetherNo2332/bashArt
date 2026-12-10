package bootstrap

import (
	"context"
	"encoding/json"
	"errors"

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

	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	"yingce/backend/internal/sms"
	"yingce/backend/internal/storage/settingsapp"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
	"yingce/backend/internal/taskcenter"
	timelineapp "yingce/backend/internal/timeline/application"
	workflowapp "yingce/backend/internal/tools/workflow/application"
	"yingce/backend/internal/transcode"
)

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

type Host struct {
	prepared   bool
	TaskCenter *taskcenter.Service
	*CreationApplication
	CreationCatalog
	*CanvasStoryboard
	AgentCanvasDocuments            *canvasapp.AgentDocumentApplication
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
	taskControl      taskControlGrantor
	runtimeErr       error
	pluginRuntime    *plugincenter.Runtime
	pluginRuntimeErr error
	workerID         string
	MediaIngestor    *assets.MediaIngestor
	workers          *platform.Worker
	updateManager    updateadmin.UpdateManager
	sms              *sms.Service
	canvas           *canvas.Service
	canvasRealtime   *canvas.RealtimeHub
	// 以下为云端 Agent 运行时：独立 Node Worker（agent/）领取运行，后端负责调度、
	// 画布命令、工具操作与消息队列。
	agentSkillDefaultsMu  sync.Mutex
	canvasCommands        *commands.Service
	canvasTasks           *tasks.Service
	canvasResultSink      *canvasadapter.ResultSink
	canvasResultRouter    *taskmod.SinkRouter
	observability         *observability.Aggregator
	observabilityExporter *observability.Exporter
	mediaBatchMu          sync.Mutex
	mediaBatchWg          sync.WaitGroup
	mediaBatchWaiters     map[string]context.CancelFunc
	mediaBatchClosed      bool
	memoryDoc             *document.Service
}

const taskLogPayloadLimit = 4000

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
	// callerHoldsStorageMu 只给已经持有 Host.storageMu 的内部调用设置。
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

func (s *Host) CreateTask(userID string, req CreateTaskRequest) (*model.Task, error) {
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

func New(repo *repository.Repository, dataDir string) *Host {
	return newService(repo, dataDir)
}

func (s *Host) SetTaskControl(g taskControlGrantor) { s.taskControl = g }

var (
	errTaskPrincipalUnavailable = identity.ErrTaskPrincipalUnavailable
	errTaskPrincipalAccount     = identity.ErrTaskPrincipalAccount
	ErrTaskPrincipalUnavailable = errTaskPrincipalUnavailable
	ErrTaskPrincipalAccount     = errTaskPrincipalAccount
)
