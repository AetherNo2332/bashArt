package storyboard

// Asset use priorities. Higher priority material is presented first when a row
// carries more than one binding.
var assetPriorities = map[string]int{
	"character":   100,
	"environment": 90,
	"wardrobe":    80,
	"prop":        80,
	"weapon":      80,
	"style":       60,
	"motion":      70,
	"audio":       70,
}

// AssetPriority returns the presentation priority of a declared asset role.
// Unknown roles return zero so callers can reject them.
func AssetPriority(role string) int { return assetPriorities[role] }

// AssetRole derives the row binding role of a connected canvas node. Nodes that
// are not assets return an empty role and must not be bound.
func AssetRole(linked map[string]any) string {
	meta, _ := linked["metadata"].(map[string]any)
	switch {
	case meta["workflowKind"] == "character" || meta["assetCategory"] == "character":
		return "character"
	case text(linked["type"]) == "audio":
		return "audio"
	case text(linked["type"]) == "video":
		return "motion"
	case meta["assetCategory"] == "environment" || meta["assetCategory"] == "prop":
		return text(meta["assetCategory"])
	case text(linked["type"]) == "image" || text(linked["type"]) == "drawing":
		return "style"
	}
	return ""
}

// BindAsset adds the linked node as a row asset binding with the role and
// priority derived from its kind. Existing bindings are kept and duplicates are
// ignored. It reports whether a binding was added.
func BindAsset(row, linked map[string]any) bool {
	linkedID := text(linked["id"])
	role := AssetRole(linked)
	if role == "" {
		return false
	}
	bindings := mapsOf(row["assetBindings"])
	for _, binding := range bindings {
		if text(binding["nodeId"]) == linkedID {
			return false
		}
	}
	bindings = append(bindings, map[string]any{"nodeId": linkedID, "role": role, "priority": AssetPriority(role)})
	row["assetBindings"] = mapsAsAny(bindings)
	return true
}

// AddContextReference adds a shared context input to the storyboard node once.
func AddContextReference(board map[string]any, linkedID string) {
	if linkedID == "" {
		return
	}
	refs := stringList(board["referenceNodeIds"])
	for _, id := range refs {
		if id == linkedID {
			return
		}
	}
	board["referenceNodeIds"] = append(refs, linkedID)
}

func stringList(value any) []string {
	result := []string{}
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			if text(item) != "" {
				result = append(result, text(item))
			}
		}
	case []string:
		result = append(result, items...)
	}
	return result
}
