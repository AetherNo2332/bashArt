package assembly

import (
	"context"
	"errors"
	"strings"

	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
)

// modelCatalogLookup is the narrow read surface the default-model validator
// needs. logicalmodel/store.S satisfies it directly.
type modelCatalogLookup interface {
	Model(ctx context.Context, id string) (logicalmodelapi.LogicalModel, error)
}

// logicalModelDefaultValidator adapts the logicalmodel catalog to the
// ValidateModel port: a default may only point at an enabled, non-archived
// logical model whose capability matches the key.
//
// It reads through the store rather than the Module on purpose. The store is
// constructed before the Module, while Module.New itself takes ValidateModel;
// reading through the store breaks that constructor cycle without a deferred
// pointer or a post-construction injection.
func logicalModelDefaultValidator(store modelCatalogLookup) func(context.Context, string, string) (bool, error) {
	return func(ctx context.Context, modelID, capability string) (bool, error) {
		model, err := store.Model(ctx, modelID)
		if err != nil {
			if errors.Is(err, logicalmodelapi.ErrNotFound) {
				return false, nil
			}
			return false, err
		}
		return model.Enabled && model.ArchivedAt.IsZero() && strings.EqualFold(model.Capability, capability), nil
	}
}
