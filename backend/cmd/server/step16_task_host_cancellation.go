package main

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type step16CancellationStore struct{ *repository.Repository }

func (s step16CancellationStore) CancellationConflict(err error) bool {
	return errors.Is(err, repository.ErrTaskProviderCancellationConflict)
}

type step16TaskCancellationOptions struct {
	Repository *repository.Repository
	Service    *service.Service
	Runtime    *taskapp.Runtime
	Generation func() *step16GenerationRuntime
}

func configureStep16TaskCancellation(o step16TaskCancellationOptions) error {
	if o.Repository == nil || o.Service == nil || o.Runtime == nil || o.Generation == nil || o.Generation() == nil {
		return taskapp.ErrUnavailable
	}
	s := o.Service
	return o.Runtime.ConfigureCancellation(step16CancellationStore{o.Repository}, s.TaskBillingRuntime(), taskapp.CancellationEffects{
		RunLoop: s.WorkerRuntime().GoLoop, WorkerID: s.ResourceWorkerID(),
		Hydrate: func(t *model.Task) { taskmod.HydrateProviderRequestID(o.Repository, t) },
		Input: func(t *model.Task) (json.RawMessage, string, error) {
			return step16CancellationInput(s, o.Generation, t)
		},
		Context: func(ctx context.Context, t model.Task, kind string) context.Context {
			return generation.WithExecutionRequestKind(o.Generation().WithTask(ctx, t), kind)
		},
		Supports: func(id string) bool { return o.Generation().Engine().SupportsCancellation(context.Background(), id) },
		Cancel: func(ctx context.Context, raw json.RawMessage, id string) error {
			var input generation.Input
			if err := decodeStep16TaskWire(raw, &input); err != nil {
				return err
			}
			return o.Generation().Engine().CancelProviderTask(ctx, input, id)
		},
		Query: func(ctx context.Context, raw json.RawMessage, id string) (generation.CancellationOutcome, string, error) {
			var input generation.Input
			if err := decodeStep16TaskWire(raw, &input); err != nil {
				return "", "", err
			}
			return o.Generation().Engine().QueryProviderCancellation(ctx, input, id)
		},
	})
}
func step16CancellationInput(s *service.Service, get func() *step16GenerationRuntime, t *model.Task) (json.RawMessage, string, error) {
	if s == nil || t == nil || get == nil || get() == nil {
		return nil, "", taskapp.ErrUnavailable
	}
	decrypted, err := s.DecryptTaskInputJSON(t.InputJSON)
	if err != nil {
		return nil, "", err
	}
	var input generation.Input
	if err := decodeStep16TaskWire(json.RawMessage(decrypted), &input); err != nil {
		return nil, "", err
	}
	input.Config, err = get().ResolveConfig(input.Config)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(input)
	return raw, input.Config.InterfaceType, err
}
