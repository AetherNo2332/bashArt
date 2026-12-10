package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"

	"yingce/backend/internal/model"
)

// NormalizedCharacterDefinition 把角色设定规范化为稳定 JSON；空输入得到空对象。
func NormalizedCharacterDefinition(value map[string]any) (json.RawMessage, error) {
	if value == nil {
		value = map[string]any{}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, errors.New("角色设定格式无效")
	}
	return encoded, nil
}

// CharacterAssetPayload 生成角色素材的主版本负载：分类、状态与版本指针由服务端决定。
func CharacterAssetPayload(assetID string, versionID string, name string, definition json.RawMessage, createdAt time.Time, updatedAt time.Time) (string, error) {
	var value map[string]any
	decoder := json.NewDecoder(bytes.NewReader(definition))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err != nil {
			return "", err
		}
		return "", errors.New("unexpected trailing JSON value")
	}
	payload, err := json.Marshal(map[string]any{
		"id": assetID, "kind": "entity", "category": model.AssetCategoryCharacter, "status": model.AssetVersionStatusConfirmed,
		"primaryVersionId": versionID, "title": name, "coverUrl": "", "tags": []string{}, "data": map[string]any{"definition": value},
		"createdAt": createdAt.Format(time.RFC3339Nano), "updatedAt": updatedAt.Format(time.RFC3339Nano),
	})
	return string(payload), err
}

// ValidCharacterRepresentationRole 判断角色立绘用途是否受支持。
func ValidCharacterRepresentationRole(role string) bool {
	switch role {
	case "primary", "front", "side", "back", "turnaround_sheet", "expression_sheet":
		return true
	default:
		return false
	}
}
