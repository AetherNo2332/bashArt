package canvasruntime

import (
	"sort"

	"yingce/backend/internal/canvas/capability"
)

// Semantic editing belongs to each node update, before the next operation can
// change its model. Commands and operation batches share this boundary.
func normalizeCloudAgentProjectedPatch(node map[string]any, descriptor capability.Descriptor, patch map[string]any, baseParams map[string]any, models *cloudAgentNodeModels) error {
	written := map[string]bool{}
	for _, key := range []string{"model", "size", "ratio", "params"} {
		if _, exists := patch[key]; exists {
			written[key] = true
		}
	}
	if len(written) == 0 {
		return nil
	}
	projection := &canvasNodeFieldProjection{}
	if models != nil {
		projection = models.projection
	}
	normalized, err := projection.normalizeProjectedWrites(node, written, patch, baseParams)
	if err != nil {
		return cloudAgentFieldError(canvasNodeProjectedWriteErrorKey(err), "invalid_value", err.Error())
	}
	keys := make([]string, 0, len(normalized))
	for key := range normalized {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if key == "size" {
			if err := writeGenerationSetting(node, "size", normalized[key]); err != nil {
				return err
			}
			continue
		}
		if err := descriptor.ApplyPatch(node, map[string]any{key: normalized[key]}); err != nil {
			return cloudAgentFieldError(key, "invalid_value", err.Error())
		}
	}
	if written["model"] && models != nil {
		_, err := models.transition(node)
		return err
	}
	return nil
}
