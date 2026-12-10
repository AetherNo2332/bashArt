package bootstrap

import (
	"context"
	cp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/drama"
	dramastore "yingce/backend/internal/drama/store"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type step15DramaOptions struct {
	Service     *Host
	Repository  *repository.Repository
	Coordinator *platform.Coordinator
	Generation  *cp.GenerationRuntime
	Skills      *skills.Service
	Jobs        dramaJobsOptions
}

func newStep15DramaRuntime(o step15DramaOptions) (*drama.Runtime, error) {
	if o.Service == nil || o.Repository == nil || o.Coordinator == nil || o.Generation == nil || o.Skills == nil || o.Service.ModelRuntime == nil || o.Service.ProjectRuntime == nil {
		return nil, drama.ErrRuntimeUnavailable
	}
	worker := &dramaWorker{worker: o.Service.WorkerRuntime(), wake: make(chan struct{}, 1), dispatch: o.Service.WakeTaskDispatcher}
	o.Jobs.Service, o.Jobs.Repository, o.Jobs.Worker, o.Jobs.Coordinator = o.Service, o.Repository, worker, o.Coordinator
	jobs, err := newDramaJobsHost(o.Jobs)
	if err != nil {
		return nil, err
	}
	return composeDramaRuntime(drama.Dependencies{
		Store: dramastore.New(o.Repository), Coordinator: o.Coordinator, Worker: worker,
		Models:        &dramaModels{svc: o.Service, repo: o.Repository, skills: o.Skills},
		DeleteProject: o.Service.ProjectRuntime.DeleteProject, Jobs: jobs.Ports(),
		PlatformTasks: &dramaPlatform{repo: o.Repository, generation: o.Generation},
	})
}

type dramaWorker struct {
	worker   *platform.Worker
	wake     chan struct{}
	dispatch func()
}

var _ drama.WorkerPort = (*dramaWorker)(nil)

func composeDramaRuntime(deps drama.Dependencies) (*drama.Runtime, error) {
	return drama.NewRuntime(deps)
}

func (w *dramaWorker) RunLoop(fn func(context.Context)) bool { return w.worker.GoLoop(fn) }
func (w *dramaWorker) RunTask(fn func()) bool                { return w.worker.GoTask(fn) }
func (w *dramaWorker) IsDraining() bool                      { return w.worker.IsDraining() }
func (w *dramaWorker) WakeScheduler() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}
func (w *dramaWorker) SchedulerWake() <-chan struct{} { return w.wake }
func (w *dramaWorker) WakeDispatcher()                { w.dispatch() }

type dramaPlatform struct {
	repo       *repository.Repository
	generation *cp.GenerationRuntime
}

var _ drama.PlatformTaskPort = (*dramaPlatform)(nil)

func (p *dramaPlatform) SubmitPlatformTask(userID string, job *model.DramaJob, request drama.TaskRequest) (*model.Task, bool, error) {
	if p == nil || p.repo == nil || p.generation == nil {
		return nil, false, drama.ErrRuntimeUnavailable
	}
	business, key := drama.PlatformJobIdentity(request.ProjectID, nil, 0)
	if job != nil {
		settled, err := p.repo.PlatformSettledSubmissionCount(userID, "drama", job.ID+":")
		if err != nil {
			return nil, false, err
		}
		business, key = drama.PlatformJobIdentity(request.ProjectID, job, settled)
	}
	row, replayed, err := p.generation.SubmitResolved(cp.ResolvedSubmission{UserID: userID, Business: business, Key: key, DramaJob: job,
		Request: cp.TaskRequest{ProjectID: request.ProjectID, Type: request.Type, Operation: request.Operation, Prompt: request.Prompt, LogicalModelID: request.LogicalModelID, Model: request.Model, Input: request.Input},
	})
	return row, replayed, dramastore.Error(err)
}
