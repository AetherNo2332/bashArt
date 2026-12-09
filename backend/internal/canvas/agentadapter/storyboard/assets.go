package storyboard

import (
	"encoding/json"
	"reflect"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/references"
)

func AssetAction(action string) bool {
	switch action {
	case "set_assets", "add_assets", "remove_assets", "upsert_assets":
		return true
	}
	return false
}

func SharedAction(action string) bool {
	switch action {
	case "set_references", "add_references", "remove_references":
		return true
	}
	return false
}

func LegacyAssetNode(doc, character map[string]any) string {
	if id := kernel.StringValue(character["characterImageNodeId"]); id != "" {
		return id
	}
	assetID := kernel.StringValue(character["characterAssetId"])
	if assetID == "" {
		return ""
	}
	id := ""
	for _, node := range mapsOf(doc["nodes"]) {
		if kernel.StringValue(nodeMetadata(node)["characterAssetId"]) == assetID {
			if id != "" {
				return ""
			}
			id = kernel.StringValue(node["id"])
		}
	}
	return id
}

func (a *Adapter) AssetDelta(doc, row map[string]any, requested []map[string]any, action string) error {
	bindings := append([]map[string]any{}, mapsOf(row["assetBindings"])...)
	characters := append([]map[string]any{}, mapsOf(row["characters"])...)
	for _, asset := range requested {
		id, role := kernel.StringValue(asset["nodeId"]), kernel.StringValue(asset["role"])
		// Binding maps use nodeId rather than the row id consumed by nodeIndex.
		index := BindingIndex(bindings, id)
		updatedBindings, updatedCharacters, err := a.ApplyAssetAction(doc, bindings, characters, asset, action, id, role, index)
		if err != nil {
			return err
		}
		bindings, characters = updatedBindings, updatedCharacters
	}
	row["assetBindings"], row["characters"] = MapsAsAny(bindings), MapsAsAny(characters)
	if err := capability.ValidateEditableFields(capability.StoryboardRowFields(), map[string]any{"assetBindings": row["assetBindings"]}); err != nil {
		return kernel.BadAuthRequest(err.Error())
	}
	return ValidateReferences(doc, row)
}

// BindingIndex 按 nodeId 定位已有绑定；不存在返回 -1。
func BindingIndex(bindings []map[string]any, id string) int {
	for i, old := range bindings {
		if kernel.StringValue(old["nodeId"]) == id {
			return i
		}
	}
	return -1
}

// ApplyAssetAction 对单个资产请求应用 add/upsert/remove 语义：
// add 遇到其他用途冲突报错，命中旧版角色节点时跳过重复绑定；upsert/remove 角色资产
// 会连带清掉旧版角色引用。
func (a *Adapter) ApplyAssetAction(doc map[string]any, bindings, characters []map[string]any, asset map[string]any, action, id, role string, index int) ([]map[string]any, []map[string]any, error) {
	switch action {
	case "add_assets":
		if index >= 0 {
			if kernel.StringValue(bindings[index]["role"]) != role {
				return bindings, characters, a.host.FieldError("assets", "asset_role_conflict", "资产已有其他用途；修改用途请使用 upsert_assets")
			}
			return bindings, characters, nil
		}
		legacy := false
		for _, c := range characters {
			legacy = legacy || (role == "character" && LegacyAssetNode(doc, c) == id)
		}
		if !legacy {
			bindings = append(bindings, asset)
		}
	case "upsert_assets":
		if index >= 0 {
			bindings[index] = asset
		} else {
			bindings = append(bindings, asset)
		}
	case "remove_assets":
		if index >= 0 && kernel.StringValue(bindings[index]["role"]) == role {
			bindings = append(bindings[:index], bindings[index+1:]...)
		}
	}
	if action == "upsert_assets" || (action == "remove_assets" && role == "character") {
		characters = PruneLegacyCharacters(doc, characters, id)
	}
	return bindings, characters, nil
}

// PruneLegacyCharacters 移除指向该资产的旧版角色引用。
func PruneLegacyCharacters(doc map[string]any, characters []map[string]any, id string) []map[string]any {
	kept := []map[string]any{}
	for _, c := range characters {
		if LegacyAssetNode(doc, c) != id {
			kept = append(kept, c)
		}
	}
	return kept
}

func DeclaredAssets(doc, row map[string]any) []map[string]any {
	assets := []map[string]any{}
	seen := map[string]bool{}
	add := func(id, role string) {
		key := id + ":" + role
		if id != "" && !seen[key] {
			assets = append(assets, map[string]any{"nodeId": id, "role": role})
			seen[key] = true
		}
	}
	for _, a := range mapsOf(row["assetBindings"]) {
		add(kernel.StringValue(a["nodeId"]), kernel.StringValue(a["role"]))
	}
	for _, c := range mapsOf(row["characters"]) {
		add(LegacyAssetNode(doc, c), "character")
	}
	return assets
}

func (a *Adapter) AssetChanges(beforeDoc, doc map[string]any, nodeID string, beforeRows, rows []map[string]any, shared []string) ([]any, error) {
	changes := []any{}
	detailBudget := 8 << 10
	for _, row := range rows {
		id := kernel.StringValue(row["id"])
		i := nodeIndex(beforeRows, id)
		if i < 0 {
			continue
		}
		old := beforeRows[i]
		if reflect.DeepEqual(old["assetBindings"], row["assetBindings"]) && reflect.DeepEqual(old["characters"], row["characters"]) {
			continue
		}
		before, after := DeclaredAssets(beforeDoc, old), DeclaredAssets(doc, row)
		added, removed, retained := []any{}, []any{}, []any{}
		contains := func(all []map[string]any, target map[string]any) bool {
			for _, a := range all {
				if reflect.DeepEqual(a, target) {
					return true
				}
			}
			return false
		}
		for _, a := range before {
			if contains(after, a) {
				retained = append(retained, a)
			} else {
				removed = append(removed, a)
			}
		}
		for _, a := range after {
			if !contains(before, a) {
				added = append(added, a)
			}
		}
		resolved, err := references.Resolve(doc, references.Scope{Kind: "storyboard-row", NodeID: nodeID, RowID: id}, capability.BuiltinRegistry())
		if err != nil {
			return nil, a.ReferenceError(err)
		}
		detail := map[string]any{"scope": "row", "rowId": id, "addedCount": len(added), "removedCount": len(removed), "retainedCount": len(retained), "sharedCount": len(shared), "effectiveInputCount": len(resolved.Bindings)}
		full := map[string]any{}
		for key, value := range detail {
			full[key] = value
		}
		full["added"], full["removed"], full["retained"], full["sharedNodeIds"], full["effectiveBindings"] = added, removed, retained, shared, resolved.Bindings
		raw, err := json.Marshal(full)
		if err != nil {
			return nil, err
		}
		if len(raw) <= detailBudget {
			changes = append(changes, full)
			detailBudget -= len(raw)
		} else {
			detail["detailsOmitted"] = true
			changes = append(changes, detail)
		}
	}
	return changes, nil
}
