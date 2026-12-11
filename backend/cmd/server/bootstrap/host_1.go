package bootstrap

import (
	"context"

	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/watchdog"

	taskruntime "yingce/backend/internal/task/runtime"

	"yingce/backend/internal/authz/taskprincipal"

	"yingce/backend/internal/agentmemory/document"

	"yingce/backend/internal/canvas"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"

	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	cp "yingce/backend/internal/creationplatform"

	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"

	"yingce/backend/internal/observability"

	"yingce/backend/internal/platform"

	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/provider/text"

	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"

	taskmod "yingce/backend/internal/task"

	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

func (s *Host) TaskPrincipal(userID string) (identity.Principal, error) {
	if s == nil || s.repo == nil {
		return taskprincipal.Resolve(nil, userID)
	}
	return taskprincipal.Resolve(s.repo.User, userID)
}

func (s *Host) memoryDocuments() *document.Service {
	if s.memoryDoc == nil {
		s.memoryDoc = document.New(s.repo)
	}
	return s.memoryDoc
}

func newService(repo *repository.Repository, dataDir string) *Host {
	if repo == nil {
		return &Host{dataDir: dataDir, runtimeErr: errors.New("bootstrap repository required")}
	}
	coordinator, err := platform.NewCoordinator(repo.Dialect())
	canvasRealtime := canvas.NewRealtimeHub(coordinator.Redis())
	repo = repo.WithCanvasChangeNotifier(func(change repository.CanvasChange) {
		canvasRealtime.PublishCanvasChange(change)
	})
	service := &Host{repo: repo, dataDir: dataDir, storageReservations: storage.NewReservationState(), process: platform.NewProcess(), memoryDoc: document.New(repo), taskDispatcherWake: make(chan struct{}, 1), coordinator: coordinator, runtimeErr: err, workerID: kernel.NewID(), observability: observability.NewAggregator(4096), observabilityExporter: observability.NewConfiguredExporter()}
	service.platform = platform.New(service.repo, coordinator, platformHost{svc: service})
	service.repo.SetStructuredWriteQuota(func(_ *repository.Repository, _, _ string, _, _ int64) error { return canvasapp.ErrUnavailable })
	service.taskBillingCoordinator = taskruntime.NewBillingCoordinator(service.repo)
	service.mediaBatches = mediaflow.NewBatchCoordinator(mediaflow.BatchCoordinatorDeps{
		Load: service.repo.CloudAgent,
		Terminate: func(run *model.CloudAgentExecution, message string) error {
			return service.terminateCloudAgent(run, message)
		},
	})
	service.canvasRealtime = canvasRealtime
	configureHostFoundation(service, service.repo)
	return service
}

func (s *Host) taskBilling() *taskruntime.BillingCoordinator {
	if s.taskBillingCoordinator != nil {
		return s.taskBillingCoordinator
	}
	// 部分单元测试直接构造 Host 字面量；延迟创建保持这些测试和内部工具兼容。
	return taskruntime.NewBillingCoordinator(s.repo)
}

func (s *Host) StartWorker() {
	ctx, started := s.processRuntime().Start()
	if !started {
		return
	}
	if err := s.AgentOperationsRuntime.Start(); err != nil {
		slog.Error("agent tools start failed", "error", err)
	}
	if err := s.AgentMessageRuntime.Start(); err != nil {
		slog.Error("agent messages start failed", "error", err)
	}
	sweeper := s.workerRecoverySweeper()
	if err := watchdog.Start(s.WorkerRuntime(), watchdog.Binding{Retired: s.retiredSubagentStore().Sweep, Recoveries: sweeper.SweepRecoveries, Stalled: sweeper.SweepStalled, Unclaimed: sweeper.SweepUnclaimed, Generations: s.SettlePendingCloudAgentGenerations, Cleanups: s.DrainPendingPiAgentCleanups}); err != nil {
		slog.Error("agent watchdog start failed", "error", err)
	}
	_ = ctx
}

func (s *Host) RecordObservability(event observability.Event) {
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

func (s *Host) BeginDrain() { s.processRuntime().BeginDrain() }

func (s *Host) StopWorker(ctx context.Context) error {
	err := s.processRuntime().Stop(ctx)
	if s.observabilityExporter != nil {
		s.observabilityExporter.CloseContext(ctx)
	}
	return err
}

func (s *Host) IsDraining() bool { return s.processRuntime().IsDraining() }

func (s *Host) ActiveWorkerTasks() int64 { return s.processRuntime().ActiveTaskCount() }

func (s *Host) processRuntime() *platform.Process {
	if s == nil {
		return platform.NewProcess()
	}
	s.platformMu.Lock()
	defer s.platformMu.Unlock()
	if s.process == nil {
		s.process = platform.NewProcess()
	}
	return s.process
}

func (s *Host) backgroundWorkers() *platform.Worker {
	return s.processRuntime().Worker()
}

func (s *Host) runWorkerLoop(fn func(context.Context)) bool {
	return s.processRuntime().GoLoop(fn)
}

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func (s *Host) SetCanvasRuntime(cmds *commands.Service, ts *tasks.Service, sink *canvasadapter.ResultSink, router *taskmod.SinkRouter, domain *canvas.Service, host canvas.Host, hub *canvas.RealtimeHub) error {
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
	return nil
}

func (s *Host) CreationPlatform() cp.Platform {
	if s == nil {
		return nil
	}
	return s.CreationPlatformRuntime
}

func (s *Host) AgentTextHooks() text.Host {
	return text.Host{ApplyStrictTools: applyAgentStrictTools, StripStrictTools: stripAgentStrictTools,
		StrictToolsCompatibilityError: isAgentStrictToolsCompatibilityError, RememberStrictToolsRejected: cloudAgentRememberStrictToolsRejected,
		StopReasons: text.StopReasonHooks{ApplyStopReason: runops.ApplyStopReason, ApplyStopFacts: runops.ApplyStopFacts,
			ResponsesStopReason: runops.ResponsesStopReason, ResponsesStatusFailed: agentruntime.CloudAgentResponsesStatusFailed}}
}

func (s *Host) Canvas() *canvas.Service {
	if s == nil {
		return nil
	}
	return s.canvas
}

func (s *Host) CanvasRealtimeHub() *canvas.RealtimeHub {
	if s == nil {
		return nil
	}
	return s.canvasRealtime
}

func (s *Host) GrantTaskTarget(ctx context.Context, p identity.Principal, target taskmod.TargetRef) (identity.Grant, error) {
	if s == nil || s.taskControl == nil {
		return identity.Grant{}, errTaskControlUnavailable
	}
	return s.taskControl.GrantForTarget(ctx, p, target)
}

func firstService[T any](services ...T) T {
	if len(services) > 0 {
		return services[0]
	}
	var zero T
	return zero
}

func nilReadPort(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	}
	return false
}
