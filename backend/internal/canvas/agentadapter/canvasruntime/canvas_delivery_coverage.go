package canvasruntime

import "strings"

// Whole-node operations require every authored value to be covered. Runtime
// resource/occupancy markers are checked again by admission and included in the
// stored fingerprint; they never become writable through a read projection.
func cloudAgentDeliveredNodeCoverage(node map[string]any, keys []string) bool {
	descriptor, known := cloudAgentNodeCapabilityForNode(node)
	if !known {
		return false
	}
	covered := map[string]bool{}
	for _, key := range keys {
		if field, ok := cloudAgentReadSetSurfaceFields(descriptor)[key]; ok {
			covered[field.Path] = true
		}
		if key == "model" {
			for _, name := range []string{"model", "channelId", "channelModelKey", "logicalModelId", "generationSettings.modelSelection"} {
				covered["metadata."+name] = true
			}
		}
	}
	for _, key := range []string{"id", "type", "position", "width", "height", "scopeId", "parentId", "createdAt", "updatedAt", "locked"} {
		covered[key] = true
	}
	for _, key := range []string{"status", "locked", "taskId", "generationTaskId", "agentDraftRunId", "storageKey", "assetId", "resourceId", "outputReference", "mimeType", "naturalWidth", "naturalHeight", "width", "height", "durationMs", "etag", "mediaVersions", "currentMediaVersionId"} {
		covered["metadata."+key] = true
	}
	// Media bytes/locators are represented by the verified output reference,
	// not by exposing storage addresses in the editable author surface.
	if descriptor.GenerationMode != "" {
		covered["metadata.content"] = true
	}
	return cloudAgentCoveredStoredObject(node, "", covered)
}

func cloudAgentCoveredStoredObject(object map[string]any, prefix string, covered map[string]bool) bool {
	for key, value := range object {
		path := strings.TrimPrefix(prefix+"."+key, ".")
		if covered[path] {
			continue
		}
		if nested, ok := value.(map[string]any); ok {
			if cloudAgentCoveredStoredObject(nested, path, covered) {
				continue
			}
		}
		return false
	}
	return true
}
