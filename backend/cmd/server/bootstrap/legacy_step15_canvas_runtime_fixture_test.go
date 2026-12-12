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

type legacyFixtureStep15CanvasRuntime struct {
	Domain     *canvas.Service
	Host       canvas.Host
	Commands   *commands.Service
	Tasks      *tasks.Service
	Sink       *canvasadapter.ResultSink
	Router     *taskmod.SinkRouter
	Hub        *canvas.RealtimeHub
	Storyboard *canvasapp.StoryboardApplication
	Submitter  *legacyFixtureStep15CanvasSubmitter
	Options    tasks.ServiceOptions
	svc        *Host
	repo       *repository.Repository
}

func legacyFixtureNewStep15CanvasRuntime(repo *repository.Repository, svc *Host, hub *canvas.RealtimeHub) (*legacyFixtureStep15CanvasRuntime, error) {
	if repo == nil || svc == nil || hub == nil || svc.Platform() == nil || svc.Process.Worker() == nil {
		return nil, canvasapp.ErrUnavailable
	}
	cs, e := legacyFixtureStep15StrictCanvasCommands(repo, svc)
	if e != nil {
		return nil, e
	}
	output, e := canvasapp.NewOutputProcessor(legacyFixtureResourceOutputAdapter{svc: svc})
	if e != nil {
		return nil, e
	}
	r := &legacyFixtureStep15CanvasRuntime{Commands: cs, Hub: hub, svc: svc, repo: repo}
	r.Submitter = &legacyFixtureStep15CanvasSubmitter{svc: svc, repo: repo, enabled: func() bool { return r.Commands != nil }}
	r.Options = legacyFixtureStep15CanvasTaskOptions(svc, output)
	r.Tasks = tasks.NewService(repo, cs, r.Submitter, r.Options)
	r.Sink, e = canvasadapter.NewResultSink(canvasadapter.SinkOptions{Repository: repo, Materializer: r.Tasks})
	if e != nil {
		return nil, e
	}
	r.Router = taskmod.NewSinkRouter()
	if e = r.Sink.Register(r.Router); e != nil {
		return nil, e
	}
	r.Host = legacyFixtureStep15CanvasHost{svc: svc, repo: repo, commands: cs}
	r.Domain = canvas.New(repo, r.Host)
	r.Storyboard, e = canvasapp.NewStoryboardApplication(legacyFixtureStep15StoryboardHost{repo, svc, r})
	if e != nil {
		return nil, e
	}
	return r, nil
}

func (r *legacyFixtureStep15CanvasRuntime) StartWorkers() {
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
func (r *legacyFixtureStep15CanvasRuntime) CleanupCanvasMutationReceipts(ctx context.Context) (int64, error) {
	if r == nil || r.repo == nil {
		return 0, canvasapp.ErrUnavailable
	}
	return r.repo.WithContext(ctx).DeleteCanvasMutationReceiptsBefore(time.Now().Add(-7*24*time.Hour), 1000)
}
