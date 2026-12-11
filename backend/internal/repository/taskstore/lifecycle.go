package taskstore

import (
	"context"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

// Lifecycle adapts task read and write commands to the application lifecycle
// port. Retry and cancel hosts stay explicit composition adapters so this type
// owns only persistence-facing orchestration.
type Lifecycle struct {
	repo   *repository.Repository
	retry  taskmod.RetryHost
	cancel taskmod.CancelHost
}

var _ taskapp.LifecyclePort = Lifecycle{}

// NewLifecycle returns the lifecycle port over repo and the supplied command
// hosts. All three are required; a missing host keeps retry/cancel closed.
func NewLifecycle(repo *repository.Repository, retry taskmod.RetryHost, cancel taskmod.CancelHost) (Lifecycle, error) {
	if repo == nil || retry == nil || cancel == nil {
		return Lifecycle{}, taskapp.ErrUnavailable
	}
	return Lifecycle{repo: repo, retry: retry, cancel: cancel}, nil
}

func (l Lifecycle) Retry(user, id string) (*model.Task, error) {
	return taskmod.NewRetryer(l.repo, l.retry).Retry(user, id)
}

func (l Lifecycle) Cancel(ctx context.Context, user, id string, intent model.TaskCancellationIntent) (*model.Task, error) {
	return taskmod.NewCanceller(l.repo, l.cancel).Cancel(ctx, user, id, intent)
}

func (l Lifecycle) Query(ctx context.Context, user, id string) (*model.Task, error) {
	return taskmod.New(l.repo).Query(ctx, user, id)
}

func (l Lifecycle) List(ctx context.Context, user string, o taskapp.TaskListOptions) ([]taskmod.Summary, error) {
	page, err := taskmod.New(l.repo).List(ctx, user, taskmod.ListFilter{Limit: o.Limit, ProjectID: o.ProjectID, ActiveOnly: o.ActiveOnly, WorkbenchKind: o.WorkbenchKind})
	if err != nil {
		return nil, err
	}
	return taskmod.SummariesWithBilling(page.Tasks, page.Orders), nil
}

func (l Lifecycle) TaskLogs(user, id string) ([]model.TaskLog, error) {
	return l.repo.TaskLogs(user, id)
}

func (l Lifecycle) HydrateProviderRequestID(t *model.Task) {
	taskmod.HydrateProviderRequestID(l.repo, t)
}
