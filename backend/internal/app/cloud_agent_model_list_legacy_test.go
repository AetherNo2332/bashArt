package app

import (
	"encoding/json"
	"testing"
	"yingce/backend/internal/analytics"
)

// 测试专用的旧目录形状适配器：既有用例断言的是 v1 目录项字段（selection/options/
// priceTiers），生产路径已切到 cloudAgentModelQuery 的紧凑合同。此文件只在测试构建里
// 编译，不构成模型可见的兼容层。

func (s *Service) cloudAgentModelList(userID string, intent *ModelRequestIntent) (any, error) {
	access, err := s.ModelUserAccess(userID)
	if err != nil {
		return nil, err
	}
	catalog, err := s.ModelCatalog(access, intent)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, raw := range catalog.Models {
		var m PublicLogicalModel
		if err := decodeModelHostJSON(raw, &m); err != nil {
			return nil, err
		}
		if m.Available && cloudAgentGenerationModeSupported(analytics.NormalizeCapability(m.Capability)) {
			if !cloudAgentVideoCatalogMatches(intent, m.CapabilitySpec.Operations, "") {
				continue
			}
			item := map[string]any{
				"name": m.Name, "capability": m.Capability,
				"selection":  map[string]any{"logicalModelId": m.ID},
				"priceLabel": m.PriceLabel, "priceTiers": m.PriceTiers, "options": m.CapabilitySpec,
				"profiles": m.CapabilityProfiles, "defaults": m.DefaultOptions,
			}
			items = append(items, s.legacySelectionItem(userID, item, cloudAgentSelection{LogicalModelID: m.ID}))
		}
	}
	for _, channel := range catalog.Channels {
		for _, m := range channel.Models {
			if !m.Available || !cloudAgentGenerationModeSupported(analytics.NormalizeCapability(m.Capability)) {
				continue
			}
			if intent != nil && intent.Capability == "video" {
				video, _ := m.CapabilityConfig["video"].(map[string]any)
				if !cloudAgentVideoCatalogMatches(intent, stringSlice(video["operations"]), stringValue(video["defaultOperation"])) {
					continue
				}
			}
			item := map[string]any{
				"name": m.DisplayName, "capability": m.Capability,
				"selection":  map[string]any{"channelId": channel.ID, "channelModelKey": m.ModelKey},
				"priceLabel": m.PriceLabel, "priceTiers": m.PriceTiers, "options": m.CapabilityConfig, "defaults": m.DefaultOptions,
			}
			items = append(items, s.legacySelectionItem(userID, item, cloudAgentSelection{ChannelModelID: m.ID}))
		}
	}
	return map[string]any{"source": catalog.Source, "models": items, "intent": intent}, nil
}

func (s *Service) legacySelectionItem(userID string, item map[string]any, selection cloudAgentSelection) map[string]any {
	if token, err := s.issueCloudAgentSelectionID(userID, selection); err == nil && token != "" {
		item["selectionId"] = token
	}
	return item
}

func (s *Service) cloudAgentModelIntentFromDocument(userID, projectID, arguments string, doc map[string]any) (*ModelRequestIntent, error) {
	var a cloudAgentModelIntentArgs
	if err := json.Unmarshal([]byte(arguments), &a); err != nil {
		return nil, BadAuthRequest("模型查询参数无效")
	}
	return s.cloudAgentModelIntentFromDocumentWithArgs(userID, projectID, arguments, a, doc)
}

func cloudAgentGroupStoryboardModels(rowIDs []string, resolve func(string) (*ModelRequestIntent, error), list func(*ModelRequestIntent) (any, error)) (map[string]any, error) {
	if len(rowIDs) < 1 || len(rowIDs) > 100 {
		return nil, BadAuthRequest("请选择1到100个分镜行")
	}
	seen := map[string]bool{}
	for _, id := range rowIDs {
		if id == "" || seen[id] {
			return nil, BadAuthRequest("分镜行 ID 不能为空或重复")
		}
		seen[id] = true
	}
	groups := []map[string]any{}
	indexes := map[string]int{}
	rows := []any{}
	for _, id := range rowIDs {
		intent, err := resolve(id)
		if err != nil {
			rows = append(rows, map[string]any{"rowId": id, "issue": cloudAgentSafeToolError(err)})
			continue
		}
		key, err := json.Marshal(intent)
		if err != nil {
			return nil, err
		}
		index, exists := indexes[string(key)]
		if !exists {
			models, err := list(intent)
			if err != nil {
				return nil, err
			}
			index = len(groups)
			indexes[string(key)] = index
			groups = append(groups, map[string]any{"group": index + 1, "catalog": models, "rowIds": []string{}})
		}
		groups[index]["rowIds"] = append(groups[index]["rowIds"].([]string), id)
		rows = append(rows, map[string]any{"rowId": id, "group": index + 1})
	}
	return map[string]any{"groups": groups, "rows": rows, "totalRows": len(rowIDs)}, nil
}

func agentSelectionRecordID(t *testing.T, s *Service, channelID, modelKey string) string {
	t.Helper()
	record, err := s.repo.ChannelModelByKey(channelID, modelKey)
	if err != nil || record == nil {
		t.Fatalf("selection fixture record missing: %s/%s: %v", channelID, modelKey, err)
	}
	return record.ID
}
