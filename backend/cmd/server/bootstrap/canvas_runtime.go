package bootstrap

import (
	"context"
	"log"
	"time"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	canvasadapters "yingce/backend/internal/canvas/application/adapters"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

type canvasRuntime struct {
	Domain     *canvas.Service
	Host       canvas.Host
	Commands   *commands.Service
	Tasks      *tasks.Service
	Sink       *canvasadapter.ResultSink
	Router     *taskmod.SinkRouter
	Hub        *canvas.RealtimeHub
	Storyboard *canvasapp.StoryboardApplication
	svc        *Host
	repo       *repository.Repository
}

func newCanvasRuntime(repo *repository.Repository, svc *Host, hub *canvas.RealtimeHub) (*canvasRuntime, error) {
	if repo == nil || svc == nil || hub == nil || svc.Platform() == nil || svc.Process.Worker() == nil {
		return nil, canvasapp.ErrUnavailable
	}
	cs, e := strictCanvasCommands(repo, svc)
	if e != nil {
		return nil, e
	}
	host := &canvasHost{
		secrets:       svc.SettingsSecrets,
		storageLocker: svc.ResourceStorageLocker(),
		quotaPolicy: func() (canvasQuotaValidators, error) {
			policy, err := svc.Platform().RuntimePolicy()
			if err != nil {
				return canvasQuotaValidators{}, err
			}
			return canvasQuotaValidators{
				Structured: func(usage repository.UserStorageUsage, kind string, creating bool, deltaBytes int64) error {
					return taskmod.ValidateStructuredQuota(usage, kind, creating, deltaBytes, policy.Resource)
				},
				Replacement: func(usage repository.UserStorageUsage, kind string, count int, bytes int64) error {
					return taskmod.ValidateStructuredReplacementQuota(usage, kind, count, bytes, policy.Resource)
				},
			}, nil
		},
		analytics: svc.AnalyticsApplication,
		commands:  cs,
		repo:      repo,
		outputs:   &resourceOutputAdapter{},
	}
	output, e := canvasapp.NewOutputProcessor(host.outputs)
	if e != nil {
		return nil, e
	}
	r := &canvasRuntime{Commands: cs, Hub: hub, svc: svc, repo: repo}
	application, e := canvasadapters.NewRuntime(canvasadapters.RuntimeOptions{
		Repo:                   repo,
		Commands:               cs,
		Coordinator:            svc.Platform().Coordinator,
		Preparer:               creationTasks{svc: svc, Runtime: func() *taskapp.Runtime { return svc.TaskApplication }},
		Principal:              svc,
		Settings:               svc,
		Policy:                 svc.Platform(),
		PrepareStoryboardInput: svc.PrepareCanvasStoryboardInput,
		Output:                 output,
		Enabled:                func() bool { return r.Commands != nil },
		Wake:                   svc.WakeTaskDispatcher,
		CommandService:         func(tx *repository.Repository) (*commands.Service, error) { return strictCanvasCommands(tx, svc) },
	})
	if e != nil {
		return nil, e
	}
	r.Tasks = tasks.NewService(repo, cs, application.TaskSubmitter, application.TaskOptions)
	r.Sink, e = canvasadapter.NewResultSink(canvasadapter.SinkOptions{Repository: repo, Materializer: r.Tasks})
	if e != nil {
		return nil, e
	}
	r.Router = taskmod.NewSinkRouter()
	if e = r.Sink.Register(r.Router); e != nil {
		return nil, e
	}
	r.Host = host
	r.Domain = canvas.New(repo, host)
	r.Storyboard, e = canvasapp.NewStoryboardApplicationWithOptions(application.Storyboard)
	if e != nil {
		return nil, e
	}
	return r, nil
}

// BindResourceOwners completes the canvas graph after storage assembly. Canvas
// must exist before resource because the resource delete hook calls back into
// it, so resource-backed owners are bound once composeStorageDomains returns.
func (r *canvasRuntime) BindResourceOwners(resources *resource.Service, storageApp *storage.Application) error {
	if r == nil || resources == nil || storageApp == nil {
		return canvasapp.ErrUnavailable
	}
	host, ok := r.Host.(*canvasHost)
	if !ok || host == nil || host.outputs == nil {
		return canvasapp.ErrUnavailable
	}
	host.resources = resources
	host.outputs.resources = resources
	host.outputs.storage = storageApp
	return nil
}

func (r *canvasRuntime) StartWorkers() {
	if r == nil || r.svc == nil || r.Tasks == nil {
		return
	}
	r.svc.Process.Worker().GoLoop(func(ctx context.Context) {
		_ = r.repo.RecoverCanvasMaterializationJobs()
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			_ = r.Tasks.DrainMaterializations(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	r.svc.Process.Worker().GoLoop(func(ctx context.Context) {
		cleanup := func() {
			deleted, e := r.CleanupCanvasMutationReceipts(ctx)
			if e != nil && ctx.Err() == nil {
				log.Printf("canvas mutation receipt cleanup failed: deleted=%d error=%v", deleted, e)
			}
		}
		cleanup()
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cleanup()
			}
		}
	})
}
func (r *canvasRuntime) CleanupCanvasMutationReceipts(ctx context.Context) (int64, error) {
	if r == nil || r.repo == nil {
		return 0, canvasapp.ErrUnavailable
	}
	return r.repo.WithContext(ctx).DeleteCanvasMutationReceiptsBefore(time.Now().Add(-7*24*time.Hour), 1000)
}
