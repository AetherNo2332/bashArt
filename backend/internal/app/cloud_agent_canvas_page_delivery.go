package app

// Delivery accounting records exactly what the edit view exposed, independently
// of assembling and paginating the surrounding canvas page.
func (page *cloudAgentCanvasPage) recordEditableDelivery(item, editable, storedNode map[string]any, descriptor cloudAgentNodeCapability, id string) {
	values, _ := editable["fields"].(map[string]any)
	truncated, _ := editable["truncatedFields"].(map[string]bool)
	whole := len(truncated) == 0
	absent := []string{}
	for key, field := range cloudAgentReadSetSurfaceFields(descriptor) {
		field.Read = nil
		original, exists := field.Value(storedNode)
		if !truncated[key] && page.deliveredSemanticField(item, storedNode, descriptor, key, values[key]) {
			page.deliveredFields[id] = append(page.deliveredFields[id], key)
			continue
		}
		// A semantic field's legacy mirror may be absent while its canonical
		// value is hidden. Do not reinterpret that as delivered absence.
		if key == "size" || key == "params" || key == "model" {
			whole = false
			continue
		}
		if !exists || original == nil {
			absent = append(absent, key)
			page.deliveredFields[id] = append(page.deliveredFields[id], key)
			continue
		}
		delivered, visible := values[key]
		if visible && !truncated[key] && creationHash(original) == creationHash(delivered) {
			page.deliveredFields[id] = append(page.deliveredFields[id], key)
		} else {
			whole = false
		}
	}
	if len(absent) > 0 {
		editable["absentFields"] = absent
	}
	page.deliveredWhole[id] = whole && cloudAgentDeliveredNodeCoverage(storedNode, page.deliveredFields[id])
}

func (page *cloudAgentCanvasPage) deliveredSemanticField(item, node map[string]any, descriptor cloudAgentNodeCapability, key string, value any) bool {
	switch key {
	case "model":
		return cloudAgentDeliveredModelSelection(item)
	case "generationSpec":
		return cloudAgentDeliveredGenerationSpec(node, value)
	case "size", "params":
		if page.read.models != nil {
			entry := canvasCommandNode{Node: node, Descriptor: descriptor, Projection: newCanvasNodeFieldProjection(page.repo, page.userID, page.read.models.service)}
			return canvasCommandDeliveredStoredField(entry, key, value)
		}
	}
	return false
}

func (page *cloudAgentCanvasPage) projectSemanticFields(editable, storedNode, readNode map[string]any, descriptor cloudAgentNodeCapability) {
	if page.read.models == nil {
		return
	}
	values, _ := editable["fields"].(map[string]any)
	truncated, _ := editable["truncatedFields"].(map[string]bool)
	projection := newCanvasNodeFieldProjection(page.repo, page.userID, page.read.models.service)
	entry := canvasCommandNode{Node: storedNode, readNode: readNode, Descriptor: descriptor, Projection: projection}
	for _, key := range []string{"size", "params"} {
		if _, declared := descriptor.Fields[key]; !declared {
			continue
		}
		if value, ok := canvasCommandFieldValue(entry, key); ok {
			values[key] = value
			delete(truncated, key)
		}
	}
}
