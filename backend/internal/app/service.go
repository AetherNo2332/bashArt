package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"time"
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
	taskruntime "yingce/backend/internal/task/runtime"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/agentmemory/document"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/canvas"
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
	"yingce/backend/internal/policysettings/responseinterception"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
	projectmod "yingce/backend/internal/project"
	projectapplication "yingce/backend/internal/project/application"
	"yingce/backend/internal/provider/videoprocessing"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	"yingce/backend/internal/sms"
	"yingce/backend/internal/storage/settingsapp"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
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

type taskControlGrantor interface {
	GrantForTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
}

var errTaskControlUnavailable = errors.New("canvas task control: grantor is not configured")

type Service struct {
	*CreationApplication
	*CanvasStoryboard
	CreationGeneration         *cpapp.GenerationRuntime
	CreationPlatformRuntime    cp.Platform
	SubmitCanvasStoryboardInTx func(context.Context, *repository.Repository, *canvasapp.StoryboardSplitPlan) (tasks.TaskHandle, error)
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
	agentDefinitions         *agentDefinitionRegistry
	generationOnce           sync.Once
	repo                     *repository.Repository
	dataDir                  string
	cancelMu                 sync.Mutex
	registrationMu           sync.Mutex
	emailCodeMu              sync.Mutex
	storageMu                sync.Mutex
	domainWorkerStarters     []func()
	workerRuntimeMu          sync.Mutex
	taskDispatcherWake       chan struct{}
	geminiCacheLockMu        sync.Mutex
	agentConflictStreak      map[string]int
	characterTaskMu          sync.Mutex
	activeCancels            map[string]context.CancelFunc
	pendingStorage           map[string]int64
	coordinator              *platform.Coordinator
	platform                 *platform.Service
	taskBillingCoordinator   *taskBillingCoordinator
	taskTerminalCoordinator  *taskTerminalCoordinator
	taskRouteExecutor        *taskRouteExecutor
	taskWorkerCoordinator    *taskWorkerCoordinator
	taskLifecycleCoordinator *taskLifecycleCoordinator
	taskWorkerDelivery       taskmod.WorkerDelivery
	// taskControl authorizes declared task targets at submission time. It is a
	// narrow port over *task.ControlService; nil keeps targeted submissions
	// fail-closed while legacy untargeted submissions keep working.
	taskControl          taskControlGrantor
	runtimeErr           error
	pluginRuntime        *pluginRuntime
	pluginRuntimeErr     error
	workerID             string
	workers              *platform.Worker
	updateManager        updateadmin.UpdateManager
	readCachesOnce       sync.Once
	concurrencyReadCache *platform.BoundedReadCache[string, platform.RuntimeTaskPolicy]
	textReplayReadCache  *platform.BoundedReadCache[textReplayCacheKey, *TextReplayResult]
	geminiCacheLocks     map[string]*geminiCacheKeyLock
	generation           *generation.Engine
	auth                 *auth.Service
	sms                  *sms.Service
	canvas               *canvas.Service
	canvasRealtime       *canvas.RealtimeHub
	// 以下为云端 Agent 运行时：独立 Node Worker（agent/）领取运行，后端负责调度、
	// 画布命令、工具操作与消息队列。
	agentSkillDefaultsMu     sync.Mutex
	agentToolWake            chan struct{}
	agentWakeOnce            sync.Once
	agentWakeMu              sync.Mutex
	agentWake                *agentWakeHub
	agentMessageWake         chan struct{}
	agentEventPurgeAt        time.Time
	agentWebSearchHTTPClient *http.Client
	canvasCommands           *commands.Service
	canvasTasks              *tasks.Service
	canvasCommandMode        bool
	canvasCommandErr         error
	canvasResultSink         *canvasadapter.ResultSink
	canvasResultSinkErr      error
	canvasResultRouter       *taskmod.SinkRouter
	observability            *observability.Aggregator
	observabilityExporter    *observability.Exporter
	mediaBatchMu             sync.Mutex
	mediaBatchWg             sync.WaitGroup
	mediaBatchWaiters        map[string]context.CancelFunc
	mediaBatchClosed         bool
	providerCatalogOnce      sync.Once
	providerCatalog          *providercatalog.Source
	userGroups               userGroupState
	memoryDoc                *document.Service
	// shortplayTaskHook 仅用于测试注入任务提交；生产路径走 CreateTask 准入 + 唤醒执行器。
	shortplayTaskMu   sync.Mutex
	shortplayTaskHook func(userID string, req CreateTaskRequest) (*model.Task, error)
}

const taskWorkerConcurrency = 3
const taskLogPayloadLimit = 4000

type (
	RuntimeResourcePolicy      = platform.RuntimeResourcePolicy
	RuntimeStoragePolicy       = platform.RuntimeStoragePolicy
	RuntimeTaskPolicy          = platform.RuntimeTaskPolicy
	RuntimeRequestPolicy       = platform.RuntimeRequestPolicy
	RuntimePolicySetting       = platform.RuntimePolicySetting
	PublicRuntimePolicySetting = platform.PublicRuntimePolicySetting
	PublicRuntimeLimits        = platform.PublicRuntimeLimits
	FeatureAvailability        = platform.FeatureAvailability
	PublicFeatureAvailability  = platform.PublicFeatureAvailability
)

const (
	FeatureShortDrama            = platform.FeatureShortDrama
	FeatureShortplay             = platform.FeatureShortplay
	FeatureTaskCenter            = platform.FeatureTaskCenter
	FeatureCredits               = platform.FeatureCredits
	FeatureCustomChannels        = platform.FeatureCustomChannels
	FeatureFrontendModels        = platform.FeatureFrontendModels
	FeaturePluginCenter          = platform.FeaturePluginCenter
	FeatureSystemPlugins         = platform.FeatureSystemPlugins
	FeatureInspirationSources    = platform.FeatureInspirationSources
	FeatureTimelineTranscription = platform.FeatureTimelineTranscription
	FeatureImageWorkbench        = platform.FeatureImageWorkbench
	FeatureVideoWorkbench        = platform.FeatureVideoWorkbench
	FeatureEcommerce             = platform.FeatureEcommerce
	FeatureEcommerceVideo        = platform.FeatureEcommerceVideo
)

const (
	TaskRouteLogicalModel  = "logical_model"
	TaskRouteSystemChannel = "system_channel"
	TaskRouteCustomChannel = "custom_channel"
	TaskRouteWorkflow      = "workflow"
)

// taskControlSpec is the internal, non-JSON declaration of a task's
// control-plane target and consumer. Nil means a legacy submission that must
// not write a binding; a non-nil spec requires authorization before commit.
type taskControlSpec struct {
	Target   taskmod.TargetRef
	Consumer taskmod.ConsumerKind
}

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

type TaskListOptions struct {
	Limit         int
	ProjectID     string
	ActiveOnly    bool
	WorkbenchKind string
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
	pluginRuntime, pluginRuntimeErr := newPluginRuntime(dataDir)
	service := &Service{repo: repo, dataDir: dataDir, memoryDoc: document.New(repo), activeCancels: make(map[string]context.CancelFunc), agentConflictStreak: make(map[string]int), taskDispatcherWake: make(chan struct{}, 1), coordinator: coordinator, runtimeErr: err, pluginRuntime: pluginRuntime, pluginRuntimeErr: pluginRuntimeErr, workerID: newID(), geminiCacheLocks: make(map[string]*geminiCacheKeyLock), observability: observability.NewAggregator(4096), observabilityExporter: observability.NewConfiguredExporter()}
	service.agentToolWake = make(chan struct{}, 1)
	service.agentMessageWake = make(chan struct{}, 1)
	service.platform = platform.New(service.repo, coordinator, platformHost{svc: service})
	service.repo.SetStructuredWriteQuota(service.structuredWriteQuota)
	service.taskBillingCoordinator = newTaskBillingCoordinator(service.repo)
	service.taskTerminalCoordinator = newTaskTerminalCoordinator(service)
	service.taskRouteExecutor = newTaskRouteExecutor(service)
	service.taskWorkerCoordinator = newTaskWorkerCoordinator(service)
	service.taskLifecycleCoordinator = newTaskLifecycleCoordinator(service)
	service.GenerationEngine()
	service.auth = auth.New(service.repo, authHost{svc: service}, nil)
	service.sms = service.newSMSDomain()
	service.auth.SetSMSDelivery(service.sms)
	service.canvasRealtime = canvasRealtime
	return service
}

func (s *Service) taskBilling() *taskBillingCoordinator {
	if s.taskBillingCoordinator != nil {
		return s.taskBillingCoordinator
	}
	// 部分单元测试直接构造 Service 字面量；延迟创建保持这些测试和内部工具兼容。
	return newTaskBillingCoordinator(s.repo)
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
	s.taskWorker().start(ctx)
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

func channelModelNames(channel model.ModelChannel) []string {
	models := []string{}
	_ = json.Unmarshal([]byte(channel.ModelsJSON), &models)
	return kernel.UniqueNonEmpty(models)
}

func shotIDs(prefix string, count int) []string {
	ids := make([]string, 0, count)
	for index := 0; index < count; index++ {
		ids = append(ids, fmt.Sprintf("%s-shot-%d", prefix, index+1))
	}
	return ids
}

func stringSlice(value any) []string {
	items, ok := value.([]interface{})
	if !ok {
		text := stringValue(value)
		if text == "" {
			return nil
		}
		return []string{text}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
			result = append(result, text)
		}
	}
	return result
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func nodeOp(id string, nodeType string, title string, x int, y int, workflowKind string, content string) map[string]any {
	return nodeOpWithMetadata(id, nodeType, title, x, y, map[string]any{"content": content, "workflowKind": workflowKind, "status": "idle"})
}

func nodeOpWithMetadata(id string, nodeType string, title string, x int, y int, metadata map[string]any) map[string]any {
	return map[string]any{
		"type":     "add_node",
		"id":       id,
		"nodeType": nodeType,
		"title":    title,
		"position": map[string]int{"x": x, "y": y},
		"metadata": metadata,
	}
}

func connectOp(from string, to string) map[string]any {
	return map[string]any{"type": "connect_nodes", "fromNodeId": from, "toNodeId": to}
}

func ptr[T any](value T) *T {
	return kernel.Ptr(value)
}

func shortTitle(value string, max int) string {
	title := strings.TrimSpace(value)
	if title == "" {
		title = "影视分镜"
	}
	if len([]rune(title)) > max {
		return string([]rune(title)[:max]) + "..."
	}
	return title
}

func defaultString(value string, fallback string) string {
	return kernel.DefaultString(value, fallback)
}

func firstNonEmpty(values ...string) string {
	return kernel.FirstNonEmpty(values...)
}

func newID() string {
	return kernel.NewID()
}

type taskBillingRepository = taskruntime.BillingRepository
type taskBillingCoordinator = taskruntime.BillingCoordinator

var newTaskBillingCoordinator = taskruntime.NewBillingCoordinator
var errTaskBillingReview = taskruntime.ErrBillingReview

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
	s.canvasCommandMode, s.canvasCommandErr, s.canvasResultSinkErr = true, nil, nil
	return nil
}

func (s *Service) CreationPlatform() cp.Platform {
	if s == nil {
		return nil
	}
	return s.CreationPlatformRuntime
}
