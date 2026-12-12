package bootstrap

import (
	cp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/drama"
	dramastore "yingce/backend/internal/drama/store"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

type dramaOptions struct {
	Service     *Host
	Repository  *repository.Repository
	Coordinator *platform.Coordinator
	Generation  *cp.GenerationRuntime
	Skills      *skills.Service
	Jobs        dramaJobsOptions
}

func newDramaRuntime(o dramaOptions) (*drama.Runtime, error) {
	if o.Service == nil || o.Repository == nil || o.Coordinator == nil || o.Generation == nil || o.Skills == nil || o.Service.ModelRuntime == nil || o.Service.ProjectRuntime == nil {
		return nil, drama.ErrRuntimeUnavailable
	}
	store := dramastore.New(o.Repository)
	worker := drama.NewWorkerAdapter(drama.WorkerOptions{Lifecycle: o.Service.Process.Worker(), Dispatch: o.Service.WakeTaskDispatcher})
	o.Jobs.Service, o.Jobs.Repository, o.Jobs.Worker, o.Jobs.Coordinator = o.Service, o.Repository, worker, o.Coordinator
	jobs, err := newDramaJobsHost(o.Jobs)
	if err != nil {
		return nil, err
	}
	return drama.NewRuntime(drama.Dependencies{
		Store: store, Coordinator: o.Coordinator, Worker: worker,
		Models:        &dramaModels{svc: o.Service, repo: o.Repository, skills: o.Skills},
		DeleteProject: o.Service.ProjectRuntime.DeleteProject, Jobs: jobs.Ports(),
		PlatformTasks: drama.NewPlatformTaskAdapter(drama.PlatformTaskOptions{Settled: o.Repository.PlatformSettledSubmissionCount, Submissions: o.Generation, MapError: dramastore.Error}),
	})
}
