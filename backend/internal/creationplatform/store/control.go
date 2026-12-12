package store

import (
	"context"

	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
)

// TaskActions is the narrow task-action surface the platform may invoke.
// Implementations remain responsible for final state checks and permissions.
type TaskActions interface {
	CancelTask(context.Context, string, string) (*model.Task, error)
	RetryTask(string, string) (*model.Task, error)
	RecoverTaskMedia(string, string) (*model.Task, error)
	WakeTaskDispatcher()
}

// Control forwards platform actions to the existing task control entry points.
type Control struct{ actions TaskActions }

var _ cp.TaskControl = (*Control)(nil)

func NewControl(actions TaskActions) (*Control, error) {
	if actions == nil {
		return nil, cpapp.ErrApplicationUnavailable
	}
	return &Control{actions: actions}, nil
}

func (a *Control) Cancel(ctx context.Context, userID, taskID string) error {
	_, err := a.actions.CancelTask(ctx, userID, taskID)
	return cpapp.PlatformActionError(err)
}

func (a *Control) Retry(_ context.Context, userID, taskID string) error {
	_, err := a.actions.RetryTask(userID, taskID)
	return cpapp.PlatformActionError(err)
}

func (a *Control) RecoverMedia(_ context.Context, userID, taskID string) error {
	_, err := a.actions.RecoverTaskMedia(userID, taskID)
	return cpapp.PlatformActionError(err)
}

func (a *Control) WakeDispatcher() { a.actions.WakeTaskDispatcher() }
