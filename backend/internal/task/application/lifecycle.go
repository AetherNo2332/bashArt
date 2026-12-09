package application

import (
	"context"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

type TaskListOptions struct {
	Limit         int
	ProjectID     string
	ActiveOnly    bool
	WorkbenchKind string
}
type LifecyclePort interface {
	Retry(string, string) (*model.Task, error)
	Cancel(context.Context, string, string, model.TaskCancellationIntent) (*model.Task, error)
	Query(context.Context, string, string) (*model.Task, error)
	List(context.Context, string, TaskListOptions) ([]taskmod.Summary, error)
	TaskLogs(string, string) ([]model.TaskLog, error)
	HydrateProviderRequestID(*model.Task)
}
type lifecycleRuntime struct{ port LifecyclePort }

func (r *Runtime) ConfigureLifecycle(p LifecyclePort) error {
	if r == nil || replayNil(p) {
		return ErrUnavailable
	}
	r.lifecycle = &lifecycleRuntime{p}
	return nil
}
func (r *Runtime) Task(user, id string) (*model.Task, error) {
	if r == nil || r.lifecycle == nil {
		return nil, ErrUnavailable
	}
	v, e := r.lifecycle.port.Query(context.Background(), user, id)
	if e != nil {
		return nil, e
	}
	if v == nil {
		return nil, ErrUnavailable
	}
	return publicTask(*v), nil
}
func (r *Runtime) Tasks(user string, limit int) ([]taskmod.Summary, error) {
	return r.TasksWithOptions(user, TaskListOptions{Limit: limit})
}
func (r *Runtime) TasksWithOptions(user string, o TaskListOptions) ([]taskmod.Summary, error) {
	if r == nil || r.lifecycle == nil {
		return nil, ErrUnavailable
	}
	return r.lifecycle.port.List(context.Background(), user, o)
}
func (r *Runtime) RetryTask(user, id string) (*model.Task, error) {
	if r == nil || r.lifecycle == nil {
		return nil, ErrUnavailable
	}
	v, e := r.lifecycle.port.Retry(user, id)
	if e != nil {
		return nil, ruleError(e)
	}
	if v == nil {
		return nil, ErrUnavailable
	}
	return publicTask(*v), nil
}
func (r *Runtime) CancelTask(ctx context.Context, user, id string) (*model.Task, error) {
	return r.CancelTaskWithIntent(ctx, user, id, model.TaskCancellationIntent{Source: model.TaskCancellationUserRequest, ActorID: user})
}
func (r *Runtime) CancelTaskWithIntent(ctx context.Context, user, id string, intent model.TaskCancellationIntent) (*model.Task, error) {
	if r == nil || r.lifecycle == nil {
		return nil, ErrUnavailable
	}
	v, e := r.lifecycle.port.Cancel(ctx, user, id, intent)
	if e != nil {
		return nil, ruleError(e)
	}
	if v == nil {
		return nil, ErrUnavailable
	}
	return publicTask(*v), nil
}
func (r *Runtime) TaskLogs(user, id string) ([]model.TaskLog, error) {
	if r == nil || r.lifecycle == nil {
		return nil, ErrUnavailable
	}
	return r.lifecycle.port.TaskLogs(user, id)
}
func (r *Runtime) HydrateTaskProviderRequestID(t *model.Task) {
	if r != nil && r.lifecycle != nil {
		r.lifecycle.port.HydrateProviderRequestID(t)
	}
}
