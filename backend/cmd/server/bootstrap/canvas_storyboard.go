package bootstrap

import (
	"context"

	canvasapp "yingce/backend/internal/canvas/application"
	canvasadapters "yingce/backend/internal/canvas/application/adapters"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/repository"
	taskapp "yingce/backend/internal/task/application"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// SubmitStoryboardInTx is the Host-facing entry point used by the cloud Agent
// storyboard path. It keeps the caller's repository as the task transaction;
// the frozen plan, price re-check and submit live in canvas/application.
func (r *canvasRuntime) SubmitStoryboardInTx(ctx context.Context, repo *repository.Repository, plan *canvasapp.StoryboardSplitPlan) (tasks.TaskHandle, error) {
	if r == nil || r.svc == nil || repo == nil || plan == nil {
		return tasks.TaskHandle{}, canvasapp.ErrUnavailable
	}
	platform := r.svc.Platform()
	if platform == nil {
		return tasks.TaskHandle{}, canvasapp.ErrUnavailable
	}
	host, ok := r.Host.(*canvasHost)
	if !ok || host == nil || host.outputs == nil {
		return tasks.TaskHandle{}, canvasapp.ErrUnavailable
	}
	output, err := canvasapp.NewOutputProcessor(host.outputs)
	if err != nil {
		return tasks.TaskHandle{}, err
	}
	return canvasadapters.SubmitStoryboardInTx(ctx, repo, plan, canvasadapters.RuntimeOptions{
		Repo:                   repo,
		Commands:               r.Commands,
		Coordinator:            platform.Coordinator,
		Preparer:               creationTasks{svc: r.svc, Runtime: func() *taskapp.Runtime { return r.svc.TaskApplication }},
		Principal:              r.svc,
		Settings:               r.svc,
		Policy:                 platform,
		PrepareStoryboardInput: r.svc.PrepareCanvasStoryboardInput,
		Output:                 output,
		Enabled:                func() bool { return r.Commands != nil },
		Wake:                   r.svc.WakeTaskDispatcher,
		CommandService:         func(tx *repository.Repository) (*commands.Service, error) { return strictCanvasCommands(tx, r.svc) },
	})
}
