package app

import "fmt"

func cloudAgentNodeModelPreview(items []cloudAgentApprovalPreviewItem, doc map[string]any, beforeJSON string, models *cloudAgentNodeModels) error {
	if models == nil || models.service == nil {
		return nil
	}
	before, err := creationDocument(beforeJSON)
	if err != nil {
		return err
	}
	old := map[string]map[string]any{}
	for _, node := range creationMaps(before["nodes"]) {
		old[stringValue(node["id"])] = cloudAgentNodeMetadata(node)
	}
	for _, node := range creationMaps(doc["nodes"]) {
		id := stringValue(node["id"])
		meta := cloudAgentNodeMetadata(node)
		explicit := cloudAgentNodeModelExplicitPreview(items, id)
		if !explicit && stringValue(meta["model"]) == stringValue(old[id]["model"]) && stringValue(meta["logicalModelId"]) == stringValue(old[id]["logicalModelId"]) {
			continue
		}
		d, ok := cloudAgentNodeCapabilityForNode(node)
		mode := cloudAgentNodeModelMode(node, d, nil)
		if !ok || mode == "" {
			continue
		}
		info, err := models.view(meta, mode)
		if err != nil {
			return err
		}
		detail := "清除显式模型选择，沿用现有默认规则"
		if info["status"] == "available" {
			detail = fmt.Sprintf("选择模型：%s；%s", info["displayName"], info["routeLabel"])
		} else if info["status"] != "unset" {
			detail = stringValue(info["message"])
		}
		for index := range items {
			if items[index].NodeID == id || (items[index].NodeID == "" && items[index].Operation == "edit") {
				items[index].Details = append(items[index].Details, fmt.Sprintf("%s：%s", cloudAgentApprovalNodeTitle(node, d.Label), detail))
			}
		}
	}
	return nil
}

func cloudAgentNodeModelExplicitPreview(items []cloudAgentApprovalPreviewItem, id string) bool {
	for _, item := range items {
		if item.NodeID != id {
			continue
		}
		for _, label := range item.Fields {
			if label == "model" || label == "模型" {
				return true
			}
		}
	}
	return false
}
