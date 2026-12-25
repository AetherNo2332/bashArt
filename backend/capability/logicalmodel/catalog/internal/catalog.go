package internal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/logicalmodel/api"
)

// Store is the internal port shape.
type Store interface {
	Model(ctx context.Context, id string) (api.LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (api.LogicalModel, error)
	ModelByLegacyID(ctx context.Context, legacyID string) (api.LogicalModel, error)
	PublishRevision(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (api.Revision, error)
}

// Deps is the internal constructor input.
type Deps struct {
	Store Store
	Now   func() time.Time
}

// T is the immutable catalog facade.
type T struct {
	store Store
	now   func() time.Time
}

// New validates the port.
func New(deps Deps) (*T, error) {
	if deps.Store == nil {
		return nil, errors.New("logicalmodel/catalog: Store is required")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &T{store: deps.Store, now: now}, nil
}

func validateObject(name string, raw json.RawMessage) error {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return fmt.Errorf("%w: %s is required", api.ErrInvalid, name)
	}
	var value map[string]any
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%w: %s: %v", api.ErrInvalid, name, err)
	}
	return nil
}

// ValidateRevision checks both JSON columns are JSON objects.
func (t *T) ValidateRevision(spec, defaults json.RawMessage) error {
	if err := validateObject("capabilitySpec", spec); err != nil {
		return err
	}
	if len(strings.TrimSpace(string(defaults))) == 0 {
		return nil
	}
	return validateObject("defaultOptions", defaults)
}

// Publish validates and appends one immutable revision.
func (t *T) Publish(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string) (api.Revision, error) {
	modelID = strings.TrimSpace(modelID)
	actor = strings.TrimSpace(actor)
	if modelID == "" || actor == "" {
		return api.Revision{}, fmt.Errorf("%w: model id and actor are required", api.ErrInvalid)
	}
	if len(defaults) == 0 {
		defaults = json.RawMessage("{}")
	}
	if err := t.ValidateRevision(spec, defaults); err != nil {
		return api.Revision{}, err
	}
	model, err := t.store.Model(ctx, modelID)
	if err != nil {
		return api.Revision{}, err
	}
	if !model.ArchivedAt.IsZero() {
		return api.Revision{}, fmt.Errorf("%w: archived model cannot publish", api.ErrConflict)
	}
	return t.store.PublishRevision(ctx, modelID, spec, defaults, actor, t.now().UTC())
}

// Resolve maps a public code or legacy id to one logical model.
func (t *T) Resolve(ctx context.Context, identifier string) (api.LogicalModel, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return api.LogicalModel{}, fmt.Errorf("%w: model identifier is required", api.ErrInvalid)
	}
	model, err := t.store.ModelByCode(ctx, identifier)
	if err == nil {
		return model, nil
	}
	if !errors.Is(err, api.ErrNotFound) {
		return api.LogicalModel{}, err
	}
	model, legacyErr := t.store.ModelByLegacyID(ctx, identifier)
	if legacyErr != nil {
		return api.LogicalModel{}, legacyErr
	}
	return model, nil
}
