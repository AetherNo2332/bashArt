package adapters

import (
	"context"
	"sync"

	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	projectstore "yingce/backend/internal/project/store"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// RuntimeOptions names the typed owners the composition root supplies to the
// project runtime. Origin defaults to the runtime's transaction repository;
// Root is the process-wide repository used only for project task logs.
type RuntimeOptions struct {
	Origin            *repository.Repository
	Tasks             TaskSummaryOwner
	TasksFunc         func() TaskSummaryOwner
	Decrypt           func(string) (string, error)
	EnsureDramaBudget DramaBudgetOwner
	DramaBudgetFunc   func() DramaBudgetOwner
	CharacterLocker   sync.Locker
	Root              *repository.Repository
	Repair            ResourceRepairOwner
	RepairFunc        func() ResourceRepairOwner
}

// NewRuntime assembles the project runtime over one repository. Project reads
// and writes stay on that repository; only LogPorts use Root.
func NewRuntime(repo *repository.Repository, options RuntimeOptions) (*projectapp.Runtime, error) {
	if repo == nil {
		return nil, projectapp.ErrUnavailable
	}
	return projectapp.NewRuntime(projectstore.New(repo), New(options.hostOptions(repo)))
}

// WriterForStore returns the per-transaction runtime factory. Each call builds
// a fresh runtime over the scoped repository and shares only the process-wide
// owners captured in options.
func WriterForStore(options RuntimeOptions) func(*repository.Repository) (*projectapp.Runtime, error) {
	return func(scoped *repository.Repository) (*projectapp.Runtime, error) {
		return NewRuntime(scoped, options)
	}
}

func (options RuntimeOptions) hostOptions(repo *repository.Repository) Options {
	// Origin is a canvas read port. The transaction repository is its default so
	// every scoped writer reads the origin in the same scope as its writes.
	origin := options.Origin
	if origin == nil {
		origin = repo
	}
	return Options{
		Origin: origin,
		Tasks: func(userID string, query projectapp.TaskQuery) ([]taskmod.Summary, error) {
			return TaskSummaries(options.taskOwner(), userID, query)
		},
		Decrypt: options.Decrypt,
		EnsureDramaBudget: func(projectID string) error {
			return EnsureDramaBudget(options.dramaBudgetOwner(), projectID)
		},
		CharacterLocker: options.CharacterLocker,
		LogPorts:        projectLogPorts(options.Root),
		Repair: func(ctx context.Context, resource *model.Resource) bool {
			return RepairResource(options.repairOwner(), ctx, resource)
		},
	}
}

// The process owners may be installed after the project runtime is built.
// These accessors resolve the provider at call time without changing the
// scoped repository or the root task-log authority.
func (options RuntimeOptions) taskOwner() TaskSummaryOwner {
	if options.TasksFunc != nil {
		return options.TasksFunc()
	}
	return options.Tasks
}

func (options RuntimeOptions) dramaBudgetOwner() DramaBudgetOwner {
	if options.DramaBudgetFunc != nil {
		return options.DramaBudgetFunc()
	}
	return options.EnsureDramaBudget
}

func (options RuntimeOptions) repairOwner() ResourceRepairOwner {
	if options.RepairFunc != nil {
		return options.RepairFunc()
	}
	return options.Repair
}

// projectLogPorts binds task logs to the process-wide root repository. Log rows
// belong to the task, so a scoped project transaction must not own them.
func projectLogPorts(root *repository.Repository) taskapp.ProjectLogPorts {
	if root == nil {
		return taskapp.ProjectLogPorts{}
	}
	return taskapp.ProjectLogPorts{
		Task:   root.Task,
		Append: func(row *model.TaskLog) error { return root.Create(row) },
	}
}
