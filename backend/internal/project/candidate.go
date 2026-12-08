package project

import (
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/model"
)

// CandidateIdentityKeys 汇总项目已有资产与候选的规范化身份键，用于候选去重。
// 键包含分类，避免同一名称在角色、场景、道具之间互相压制。
func CandidateIdentityKeys(candidates []model.ProjectAssetCandidate, assets []model.Asset) map[string]struct{} {
	known := make(map[string]struct{}, len(candidates)+len(assets))
	for _, candidate := range candidates {
		keys := []string{candidate.NameKey}
		if strings.TrimSpace(candidate.DetailsJSON) != "" {
			var details map[string]any
			if json.Unmarshal([]byte(candidate.DetailsJSON), &details) == nil {
				keys = append(keys, candidateAliases(details)...)
			}
		}
		AddCandidateIdentityKeys(known, candidate.Category, keys)
	}
	for _, asset := range assets {
		keys := []string{model.AssetCandidateNameKey(asset.Title)}
		if asset.Category == model.AssetCategoryCharacter {
			keys = append(keys, characterAssetAliasKeys(asset.PayloadJSON)...)
		}
		AddCandidateIdentityKeys(known, asset.Category, keys)
	}
	return known
}

// CandidateInputIdentityKeys 返回一条候选输入可命中的名称与别名键。
func CandidateInputIdentityKeys(name string, details map[string]any) []string {
	return append([]string{model.AssetCandidateNameKey(name)}, candidateAliases(details)...)
}

// CandidateIdentityExists 判断任一身份键是否已存在于已知集合。
func CandidateIdentityExists(known map[string]struct{}, category model.AssetCategory, keys []string) bool {
	for _, key := range keys {
		if _, exists := known[string(category)+":"+key]; exists {
			return true
		}
	}
	return false
}

// AddCandidateIdentityKeys 把已创建候选的身份键加入集合，供同批输入去重。
func AddCandidateIdentityKeys(known map[string]struct{}, category model.AssetCategory, keys []string) {
	for _, key := range keys {
		if key != "" {
			known[string(category)+":"+key] = struct{}{}
		}
	}
}

// CharacterCandidateDetailsValid 校验角色候选的定位、描述与声音设定是否足够建档。
func CharacterCandidateDetailsValid(details map[string]any) bool {
	text := func(key string) string {
		value, _ := details[key].(string)
		return strings.TrimSpace(value)
	}
	descriptiveCount := 0
	for _, key := range []string{"appearance", "clothing", "physique", "personality", "consistencyPrompt", "multiViewPrompt"} {
		if text(key) != "" {
			descriptiveCount++
		}
	}
	return text("role") != "" && descriptiveCount >= 3 &&
		text("voiceLanguage") != "" && text("voiceAge") != "" && text("voiceTimbre") != ""
}

func candidateAliases(details map[string]any) []string {
	if details == nil {
		return nil
	}
	values, ok := details["aliases"].([]any)
	if !ok {
		if stringsValue, stringsOK := details["aliases"].([]string); stringsOK {
			values = make([]any, len(stringsValue))
			for index, value := range stringsValue {
				values[index] = value
			}
		}
	}
	keys := make([]string, 0, len(values))
	for _, value := range values {
		if key := model.AssetCandidateNameKey(fmt.Sprint(value)); key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

func characterAssetAliasKeys(payloadJSON string) []string {
	var payload struct {
		Data struct {
			Definition map[string]any `json:"definition"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(payloadJSON), &payload) != nil {
		return nil
	}
	return candidateAliases(payload.Data.Definition)
}
