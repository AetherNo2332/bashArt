// Package internal holds the pure model-default invariant: scope key encoding,
// the user -> system -> unset resolution priority and the write validation
// order with revision calculation. It has no IO of its own: persistence and
// the model predicate arrive through injected ports.
package internal

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/tx"
)

// Store is the narrow persistence port of the defaultmodels invariant. It is
// declared locally so this package never names a port from api/deps.go.
type Store interface {
	Default(ctx context.Context, scope, scopeID, capability string) (api.ModelDefault, error)
	Defaults(ctx context.Context, scope, scopeID string) ([]api.ModelDefault, error)
	SaveDefault(ctx context.Context, row api.ModelDefault, expectedRevision int64, then func(tx.Tx) error) (api.ModelDefault, error)
}

// Audit is the transaction-aware audit seam. The store invokes it inside the
// value-write transaction; a non-nil error rolls the value write back. It is
// optional: a nil Audit means no audit is appended in this construction.
type Audit func(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error

// Deps is the internal constructor input. ValidateModel is required and fails
// closed at construction: a default can never be written against a model the
// injected catalog predicate rejects.
type Deps struct {
	Store         Store
	ValidateModel func(ctx context.Context, modelID, capability string) (bool, error)
	Audit         Audit
	Now           func() time.Time
}

// T is the defaultmodels invariant.
type T struct {
	store         Store
	validateModel func(ctx context.Context, modelID, capability string) (bool, error)
	audit         Audit
	now           func() time.Time
}

// New validates the ports. Store, ValidateModel and Now are required.
func New(deps Deps) (*T, error) {
	if deps.Store == nil || deps.ValidateModel == nil || deps.Now == nil {
		return nil, errors.New("logicalmodel/defaultmodels: Store, ValidateModel and Now are required")
	}
	return &T{store: deps.Store, validateModel: deps.ValidateModel, audit: deps.Audit, now: deps.Now}, nil
}

// validCapability is the single validation function over the api capability
// constants; no other copy of the allowed set exists in this package.
func validCapability(capability string) bool {
	switch capability {
	case api.CapabilityText, api.CapabilityImage, api.CapabilityVideo, api.CapabilityAudio:
		return true
	default:
		return false
	}
}

// normaliseScope validates a scope and encodes its scope_id. A system row has
// an empty scope_id; a user row is keyed by the user id.
func normaliseScope(scope, scopeID string) (string, string, error) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	switch scope {
	case api.ScopeSystem:
		return api.ScopeSystem, "", nil
	case api.ScopeUser:
		scopeID = strings.TrimSpace(scopeID)
		if scopeID == "" {
			return "", "", fmt.Errorf("%w: user scope_id is required", api.ErrInvalid)
		}
		return api.ScopeUser, scopeID, nil
	default:
		return "", "", fmt.Errorf("%w: scope must be system or user", api.ErrInvalid)
	}
}

// scopeKey encodes the (scope, scope_id, capability) key, normalising both the
// scope and the capability and rejecting anything outside the declared sets.
func scopeKey(scope, scopeID, capability string) (string, string, string, error) {
	scope, scopeID, err := normaliseScope(scope, scopeID)
	if err != nil {
		return "", "", "", err
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	if !validCapability(capability) {
		return "", "", "", fmt.Errorf("%w: capability must be text, image, video or audio", api.ErrInvalid)
	}
	return scope, scopeID, capability, nil
}

// checkModel fails closed: a stored value whose logical model is absent,
// archived, disabled or of the wrong capability is an error, never a fallback.
func (t *T) checkModel(ctx context.Context, row api.ModelDefault) error {
	ok, err := t.validateModel(ctx, row.ModelID, row.Capability)
	if err != nil {
		return fmt.Errorf("logicalmodel/defaultmodels: validate model %q: %w", row.ModelID, err)
	}
	if !ok {
		return fmt.Errorf("%w: %q", api.ErrDefaultModelInvalid, row.ModelID)
	}
	return nil
}

// Resolve applies the user -> system -> unset priority. A hit is returned only
// when its model still validates; an invalid hit fails closed instead of
// falling through to the next scope.
func (t *T) Resolve(ctx context.Context, capability, userID string) (api.ModelDefault, bool, error) {
	capability = strings.ToLower(strings.TrimSpace(capability))
	if !validCapability(capability) {
		return api.ModelDefault{}, false, fmt.Errorf("%w: capability must be text, image, video or audio", api.ErrInvalid)
	}
	userID = strings.TrimSpace(userID)
	if userID != "" {
		row, err := t.store.Default(ctx, api.ScopeUser, userID, capability)
		if err == nil {
			if err := t.checkModel(ctx, row); err != nil {
				return api.ModelDefault{}, false, err
			}
			return row, true, nil
		}
		if !errors.Is(err, api.ErrDefaultNotFound) {
			return api.ModelDefault{}, false, err
		}
	}
	row, err := t.store.Default(ctx, api.ScopeSystem, "", capability)
	if err == nil {
		if err := t.checkModel(ctx, row); err != nil {
			return api.ModelDefault{}, false, err
		}
		return row, true, nil
	}
	if !errors.Is(err, api.ErrDefaultNotFound) {
		return api.ModelDefault{}, false, err
	}
	return api.ModelDefault{}, false, nil
}

// Get returns one exact row without applying the fallback priority.
func (t *T) Get(ctx context.Context, scope, scopeID, capability string) (api.ModelDefault, bool, error) {
	scope, scopeID, capability, err := scopeKey(scope, scopeID, capability)
	if err != nil {
		return api.ModelDefault{}, false, err
	}
	row, err := t.store.Default(ctx, scope, scopeID, capability)
	if errors.Is(err, api.ErrDefaultNotFound) {
		return api.ModelDefault{}, false, nil
	}
	if err != nil {
		return api.ModelDefault{}, false, err
	}
	return row, true, nil
}

// List returns every row under one scope key.
func (t *T) List(ctx context.Context, scope, scopeID string) ([]api.ModelDefault, error) {
	scope, scopeID, err := normaliseScope(scope, scopeID)
	if err != nil {
		return nil, err
	}
	return t.store.Defaults(ctx, scope, scopeID)
}

// Set validates in the fixed order actor -> key -> model -> revision before
// any write, then performs a revision-CAS write. A rejected write leaves no row
// and no audit entry. The model predicate runs before the store is reached.
func (t *T) Set(ctx context.Context, actor, scope, scopeID, capability, modelID string, expectedRevision int64) (api.ModelDefault, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return api.ModelDefault{}, fmt.Errorf("%w: actor is required", api.ErrInvalid)
	}
	scope, scopeID, capability, err := scopeKey(scope, scopeID, capability)
	if err != nil {
		return api.ModelDefault{}, err
	}
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return api.ModelDefault{}, fmt.Errorf("%w: model id is required", api.ErrInvalid)
	}
	if expectedRevision < 0 {
		return api.ModelDefault{}, fmt.Errorf("%w: expected revision must be >= 0", api.ErrInvalid)
	}
	ok, err := t.validateModel(ctx, modelID, capability)
	if err != nil {
		return api.ModelDefault{}, fmt.Errorf("logicalmodel/defaultmodels: validate model %q: %w", modelID, err)
	}
	if !ok {
		return api.ModelDefault{}, fmt.Errorf("%w: %q", api.ErrDefaultModelInvalid, modelID)
	}

	now := t.now().UTC()
	row := api.ModelDefault{
		Scope:      scope,
		ScopeID:    scopeID,
		Capability: capability,
		ModelID:    modelID,
		Revision:   expectedRevision + 1,
		UpdatedBy:  actor,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	var then func(tx.Tx) error
	if t.audit != nil {
		then = func(txn tx.Tx) error {
			return t.audit(ctx, txn, actor, "defaultmodels.set", "model_defaults", scope+"/"+scopeID+"/"+capability,
				"set default model", map[string]string{
					"scope":      scope,
					"scope_id":   scopeID,
					"capability": capability,
					"model_id":   modelID,
					"revision":   strconv.FormatInt(row.Revision, 10),
				})
		}
	}
	saved, err := t.store.SaveDefault(ctx, row, expectedRevision, then)
	if err != nil {
		return api.ModelDefault{}, err
	}
	return saved, nil
}
