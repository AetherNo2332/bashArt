package assembly

import (
	"context"
	"fmt"
	"sort"
	"strings"

	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
)

// platformLogicalModelCatalog is the read-only logical-model directory the
// cross-domain adapters use when a domain leaves model selection to assembly.
type platformLogicalModelCatalog interface {
	Models(ctx context.Context, includeArchived bool) ([]logicalmodelapi.LogicalModel, error)
}

// platformChooseModel resolves an explicitly configured model or selects the
// first enabled logical model serving capability in the deterministic market
// order. It never fabricates a model: no enabled candidate is an error.
func platformChooseModel(ctx context.Context, catalog platformLogicalModelCatalog, preferred, capability string) (string, error) {
	if model := strings.TrimSpace(preferred); model != "" {
		return model, nil
	}
	if catalog == nil {
		return "", fmt.Errorf("logical model directory is not wired")
	}
	models, err := catalog.Models(ctx, false)
	if err != nil {
		return "", fmt.Errorf("logical model directory: %w", err)
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	candidates := make([]logicalmodelapi.LogicalModel, 0, len(models))
	for _, model := range models {
		if model.Enabled && strings.EqualFold(strings.TrimSpace(model.Capability), capability) && strings.TrimSpace(model.ID) != "" {
			candidates = append(candidates, model)
		}
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("no enabled logical model serves capability %q", capability)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].SortOrder != candidates[j].SortOrder {
			return candidates[i].SortOrder < candidates[j].SortOrder
		}
		if candidates[i].Code != candidates[j].Code {
			return candidates[i].Code < candidates[j].Code
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates[0].ID, nil
}
