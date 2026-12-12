package bootstrap

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type taskCancellationOptions struct {
	Repository *repository.Repository
	Service    *Host
	Runtime    *taskapp.Runtime
	Generation func() *generationRuntime
}

func configureTaskCancellation(o taskCancellationOptions) error {
	if o.Repository == nil || o.Service == nil || o.Runtime == nil || o.Generation == nil || o.Generation() == nil {
		return taskapp.ErrUnavailable
	}
	s := o.Service
	return o.Runtime.ConfigureCancellation(taskstore.NewProviderCancellationStore(o.Repository), s.TaskBillingRuntime(), taskapp.CancellationEffects{
		RunLoop: s.Process.Worker().GoLoop, WorkerID: s.ResourceWorkerID(),
		Hydrate: func(t *model.Task) { taskmod.HydrateProviderRequestID(o.Repository, t) },
		Input: func(t *model.Task) (json.RawMessage, string, error) {
			if o.Generation() == nil {
				return nil, "", taskapp.ErrUnavailable
			}
			return taskapp.CancellationInput(t, s.DecryptTaskInputJSON, o.Generation().ResolveConfig)
		},
		Context: func(ctx context.Context, t model.Task, kind string) context.Context {
			return generation.WithExecutionRequestKind(o.Generation().WithTask(ctx, t), kind)
		},
		Supports: func(id string) bool { return o.Generation().Engine().SupportsCancellation(context.Background(), id) },
		Cancel: func(ctx context.Context, raw json.RawMessage, id string) error {
			var input generation.Input
			if err := decodeTaskWire(raw, &input); err != nil {
				return err
			}
			return o.Generation().Engine().CancelProviderTask(ctx, input, id)
		},
		Query: func(ctx context.Context, raw json.RawMessage, id string) (generation.CancellationOutcome, string, error) {
			var input generation.Input
			if err := decodeTaskWire(raw, &input); err != nil {
				return "", "", err
			}
			return o.Generation().Engine().QueryProviderCancellation(ctx, input, id)
		},
	})
}
