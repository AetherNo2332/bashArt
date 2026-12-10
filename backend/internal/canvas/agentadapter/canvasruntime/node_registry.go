package canvasruntime

import "yingce/backend/internal/canvas/capability"

type cloudAgentNodeCapability = capability.Descriptor

var canvasCapabilityRegistry = capability.BuiltinRegistry()

func cloudAgentNodeCapabilityForType(nodeType string) (cloudAgentNodeCapability, bool) {
	return canvasCapabilityRegistry.Resolve(nodeType)
}

func cloudAgentNodeCapabilityForNode(node map[string]any) (cloudAgentNodeCapability, bool) {
	meta, _ := node["metadata"].(map[string]any)
	return canvasCapabilityRegistry.ResolveNode(stringValue(node["type"]), stringValue(meta["workflowKind"]))
}

func cloudAgentNodeTypeNames() []string { return canvasCapabilityRegistry.Types() }

func cloudAgentNodeCapabilityForGenerationMode(mode string) (cloudAgentNodeCapability, bool) {
	return canvasCapabilityRegistry.ResolveGenerationMode(mode)
}

func cloudAgentEditableNodeProjection(node map[string]any, descriptor cloudAgentNodeCapability, textLimit int) map[string]any {
	values, truncated := descriptor.EditableValues(node, textLimit)
	result := map[string]any{"fields": values}
	if len(truncated) > 0 {
		result["truncatedFields"] = truncated
	}
	return result
}

func cloudAgentGenerationModeNames() []string {
	modes := make([]string, 0)
	for _, mode := range canvasCapabilityRegistry.GenerationModeNames() {
		if cloudAgentGenerationModeSupported(mode) {
			modes = append(modes, mode)
		}
	}
	return modes
}

var cloudAgentGenerationAdapters = map[string]struct{}{
	"image": {}, "video": {}, "audio": {},
}

func cloudAgentGenerationModeSupported(mode string) bool {
	_, implemented := cloudAgentGenerationAdapters[mode]
	return implemented && canvasCapabilityRegistry.SupportsGenerationMode(mode)
}
