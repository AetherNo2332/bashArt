package canvasruntime

func canvasCommandFieldWasDelivered(entry canvasCommandNode, key, output string) bool {
	value, ok := canvasCommandFieldValue(entry, key)
	return ok && canvasCommandValueText(value) == output && canvasCommandDeliveredStoredField(entry, key, value)
}

func canvasCommandPatchRead(entry canvasCommandNode, key, path string) (any, bool) {
	switch key {
	case "modelInfo", "model":
		return canvasCommandReadDotted(entry.Node, path)
	}
	// Structured field files share the safe editable projection. Raw legacy
	// objects may also contain service-owned or private values.
	values, _ := entry.Descriptor.EditableValues(entry.Node, 0)
	value, exists := values[key]
	return value, exists
}

// A complete field file may still contain a sanitized projection. Only an
// unchanged stored value, or the explicit signed model-selection contract,
// authorizes a subsequent replacement of that stored field.
func canvasCommandDeliveredStoredField(entry canvasCommandNode, key string, delivered any) bool {
	if key == "model" && entry.ReadNode != nil {
		meta, _ := entry.ReadNode["metadata"].(map[string]any)
		return cloudAgentDeliveredModelSelection(map[string]any{"modelInfo": meta["modelInfo"]})
	}
	if key == "generationSettings" {
		return cloudAgentDeliveredGenerationSettings(entry.Node, delivered)
	}
	if entry.Projection != nil {
		switch key {
		case "params":
			value, err := entry.Projection.paramRead(entry.Node)
			return err == nil && creationHash(value) == creationHash(delivered)
		case "size":
			value, ok := entry.Projection.aspectRatioRead(entry.Node)
			if ok {
				return value == delivered
			}
			stored, valid := canvasNodeStoredSize(entry.Node)
			return valid && delivered == "" && (stored == "" || stored == "auto")
		}
	}
	field, declared := cloudAgentReadSetSurfaceFields(entry.Descriptor)[key]
	if !declared {
		return false
	}
	field.Read = nil
	stored, exists := field.Value(entry.Node)
	return exists && creationHash(stored) == creationHash(delivered)
}

// Model identity is retained by normalizeCloudAgentNodeModelPatch, so a full
// generationSettings read may omit that one service-owned selection. No other
// sanitized or truncated property grants a replacement read.
func cloudAgentDeliveredGenerationSettings(node map[string]any, delivered any) bool {
	metadata, _ := node["metadata"].(map[string]any)
	stored, ok := metadata["generationSettings"].(map[string]any)
	if !ok {
		return false
	}
	visible := make(map[string]any, len(stored))
	for key, value := range stored {
		if key != "modelSelection" {
			visible[key] = value
		}
	}
	return creationHash(visible) == creationHash(delivered)
}
