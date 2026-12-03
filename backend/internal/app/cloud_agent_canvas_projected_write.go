package app

import "yingce/backend/internal/canvas/capability"

// Semantic editing belongs to each node update, before the next operation can
// change its model. Commands and operation batches share this boundary.
func normalizeCloudAgentProjectedPatch(node map[string]any, descriptor capability.Descriptor, patch map[string]any, baseParams map[string]any, models *cloudAgentNodeModels) error {
	written := map[string]bool{}
	for _, key := range []string{"model", "size", "params"} {
		if _, exists := patch[key]; exists {
			written[key] = true
		}
	}
	if len(written) == 0 {
		return nil
	}
	projection := &canvasNodeFieldProjection{}
	if models != nil {
		projection = newCanvasNodeFieldProjection(models.repo, models.userID, models.service)
	}
	normalized, err := projection.normalizeProjectedWrites(node, written, patch, baseParams)
	if err != nil {
		return cloudAgentFieldError(canvasNodeProjectedWriteErrorKey(err), "invalid_value", err.Error())
	}
	if len(normalized) > 0 {
		if err := descriptor.ApplyPatch(node, normalized); err != nil {
			return cloudAgentFieldError(sortedCanvasPatchKeys(normalized)[0], "invalid_value", err.Error())
		}
	}
	if written["model"] && models != nil {
		_, err := transitionCanvasNodeGenerationSpec(models.repo, models.userID, node)
		return err
	}
	return nil
}
