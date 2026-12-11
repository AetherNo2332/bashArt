package application

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskruntime "yingce/backend/internal/task/runtime"
)

type CancellationStore interface {
	ClaimNextTaskProviderCancellation(string, time.Duration) (*model.Task, error)
	UpdateTaskProviderState(string, string, string, *time.Time) error
	ClaimTaskProviderCancellation(string, string, time.Time) error
	UpdateTaskProviderCancellation(string, model.ProviderCancelStatus, model.ProviderCancelStatus, string, *time.Time, *time.Time) error
	CancellationConflict(error) bool
}
type CancellationEffects struct {
	RunLoop  func(func(context.Context)) bool
	WorkerID string
	Hydrate  func(*model.Task)
	Input    func(*model.Task) (json.RawMessage, string, error)
	Context  func(context.Context, model.Task, string) context.Context
	Supports func(string) bool
	Cancel   func(context.Context, json.RawMessage, string) error
	Query    func(context.Context, json.RawMessage, string) (generation.CancellationOutcome, string, error)
}
type cancellationRuntime struct {
	runtime *Runtime
	store   CancellationStore
	billing taskruntime.BillingLifecycle
	effects CancellationEffects
}

func (r *Runtime) ConfigureCancellation(store CancellationStore, billing taskruntime.BillingLifecycle, e CancellationEffects) error {
	if r == nil || replayNil(store) || replayNil(billing) {
		return ErrUnavailable
	}
	for _, v := range []any{e.RunLoop, e.Hydrate, e.Input, e.Context, e.Supports, e.Cancel, e.Query} {
		if replayNil(v) {
			return ErrUnavailable
		}
	}
	r.cancellation = &cancellationRuntime{r, store, billing, e}
	return nil
}
func (r *Runtime) StartProviderCancellation(ctx context.Context) error {
	if r == nil || r.cancellation == nil {
		return ErrUnavailable
	}
	return r.cancellation.start(ctx)
}
func (r *Runtime) RequestProviderCancellation(ctx context.Context, t *model.Task) error {
	if r == nil || r.cancellation == nil {
		return ErrUnavailable
	}
	return r.cancellation.request(ctx, t)
}

// CancellationInput decrypts a task input, decodes the exact generation wire
// and resolves its provider config for provider cancellation. decrypt and
// resolve are the only composition boundaries; decode semantics stay in the
// task owner so cancellation uses the same precision and trailing-token rules
// as every other task body.
func CancellationInput(t *model.Task, decrypt func(string) (string, error), resolve func(generation.Config) (generation.Config, error)) (json.RawMessage, string, error) {
	if t == nil || decrypt == nil || resolve == nil {
		return nil, "", ErrUnavailable
	}
	decrypted, err := decrypt(t.InputJSON)
	if err != nil {
		return nil, "", err
	}
	var input generation.Input
	if err := logicalmodel.DecodeStateJSON(json.RawMessage(decrypted), &input); err != nil {
		return nil, "", err
	}
	input.Config, err = resolve(input.Config)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(input)
	return raw, input.Config.InterfaceType, err
}
