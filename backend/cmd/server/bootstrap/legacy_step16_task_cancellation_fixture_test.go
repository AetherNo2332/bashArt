package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	taskapp "yingce/backend/internal/task/application"
)

type legacyFixtureStep16CancellationStore struct{ *repository.Repository }

func (s legacyFixtureStep16CancellationStore) CancellationConflict(err error) bool {
	return errors.Is(err, repository.ErrTaskProviderCancellationConflict)
}

type legacyFixtureStep16TaskCancellationOptions struct {
	Repository *repository.Repository
	Service    *Host
	Runtime    *taskapp.Runtime
	Generation func() *step16TaskFixtureGeneration
}

func legacyFixtureConfigureStep16TaskCancellation(o legacyFixtureStep16TaskCancellationOptions) error {
	if o.Repository == nil || o.Service == nil || o.Runtime == nil || o.Generation == nil || o.Generation() == nil {
		return taskapp.ErrUnavailable
	}
	s := o.Service
	return o.Runtime.ConfigureCancellation(legacyFixtureStep16CancellationStore{o.Repository}, s.TaskBillingRuntime(), taskapp.CancellationEffects{
		RunLoop: s.Process.Worker().GoLoop, WorkerID: s.Process.Identity(),
		Hydrate: func(t *model.Task) { taskmod.HydrateProviderRequestID(o.Repository, t) },
		Input: func(t *model.Task) (json.RawMessage, string, error) {
			return legacyFixtureStep16CancellationInput(s, o.Generation, t)
		},
		Context: func(ctx context.Context, t model.Task, kind string) context.Context {
			return generation.WithExecutionRequestKind(o.Generation().WithTask(ctx, t), kind)
		},
		Supports: func(id string) bool { return o.Generation().Engine().SupportsCancellation(context.Background(), id) },
		Cancel: func(ctx context.Context, raw json.RawMessage, id string) error {
			var input generation.Input
			if err := legacyFixtureDecodeStep16TaskWire(raw, &input); err != nil {
				return err
			}
			return o.Generation().Engine().CancelProviderTask(ctx, input, id)
		},
		Query: func(ctx context.Context, raw json.RawMessage, id string) (generation.CancellationOutcome, string, error) {
			var input generation.Input
			if err := legacyFixtureDecodeStep16TaskWire(raw, &input); err != nil {
				return "", "", err
			}
			return o.Generation().Engine().QueryProviderCancellation(ctx, input, id)
		},
	})
}
func legacyFixtureStep16CancellationInput(s *Host, get func() *step16TaskFixtureGeneration, t *model.Task) (json.RawMessage, string, error) {
	if s == nil || t == nil || get == nil || get() == nil {
		return nil, "", taskapp.ErrUnavailable
	}
	decrypted, err := s.DecryptTaskInputJSON(t.InputJSON)
	if err != nil {
		return nil, "", err
	}
	var input generation.Input
	if err := legacyFixtureDecodeStep16TaskWire(json.RawMessage(decrypted), &input); err != nil {
		return nil, "", err
	}
	input.Config, err = get().ResolveConfig(input.Config)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(input)
	return raw, input.Config.InterfaceType, err
}
