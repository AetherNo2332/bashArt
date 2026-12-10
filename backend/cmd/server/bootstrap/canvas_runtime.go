package bootstrap

import (
	"context"
	"log"
	"time"
	"yingce/backend/internal/canvas"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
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
	Submitter  *canvasSubmitter
	Options    tasks.ServiceOptions
	svc        *Host
	repo       *repository.Repository
}

func newCanvasRuntime(repo *repository.Repository, svc *Host, hub *canvas.RealtimeHub) (*canvasRuntime, error) {
	if repo == nil || svc == nil || hub == nil || svc.Platform() == nil || svc.WorkerRuntime() == nil {
		return nil, canvasapp.ErrUnavailable
	}
	cs, e := strictCanvasCommands(repo, svc)
	if e != nil {
		return nil, e
	}
	output, e := canvasapp.NewOutputProcessor(resourceOutputAdapter{svc: svc})
	if e != nil {
		return nil, e
	}
	r := &canvasRuntime{Commands: cs, Hub: hub, svc: svc, repo: repo}
	r.Submitter = &canvasSubmitter{svc: svc, repo: repo, enabled: func() bool { return r.Commands != nil }}
	r.Options = canvasTaskOptions(svc, output)
	r.Tasks = tasks.NewService(repo, cs, r.Submitter, r.Options)
	r.Sink, e = canvasadapter.NewResultSink(canvasadapter.SinkOptions{Repository: repo, Materializer: r.Tasks})
	if e != nil {
		return nil, e
	}
	r.Router = taskmod.NewSinkRouter()
	if e = r.Sink.Register(r.Router); e != nil {
		return nil, e
	}
	r.Host = canvasHost{svc: svc, repo: repo, commands: cs}
	r.Domain = canvas.New(repo, r.Host)
	r.Storyboard, e = canvasapp.NewStoryboardApplication(storyboardHost{repo, svc, r})
	if e != nil {
		return nil, e
	}
	return r, nil
}

func (r *canvasRuntime) StartWorkers() {
	if r == nil || r.svc == nil || r.Tasks == nil {
		return
	}
	r.svc.WorkerRuntime().GoLoop(func(ctx context.Context) {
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
	r.svc.WorkerRuntime().GoLoop(func(ctx context.Context) {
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
