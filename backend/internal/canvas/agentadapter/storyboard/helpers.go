package storyboard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// stringValue retains the app tool contract for persisted legacy values.
func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func mapsOf(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, v := range items {
			if m, ok := v.(map[string]any); ok {
				result = append(result, m)
			}
		}
	case []map[string]any:
		result = items
	}
	return result
}

func validateID(value, label string, maxRunes int) error {
	if value == "" || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return kernel.BadAuthRequest(label + "不能为空、不能包含首尾空白或无效字符")
	}
	if utf8.RuneCountInString(value) > maxRunes {
		return kernel.BadAuthRequest(fmt.Sprintf("%s不能超过 %d 个字符", label, maxRunes))
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return kernel.BadAuthRequest(label + "不能包含控制字符")
		}
	}
	return nil
}

func nodeMetadata(node map[string]any) map[string]any {
	meta, _ := node["metadata"].(map[string]any)
	if meta == nil {
		meta = map[string]any{}
		node["metadata"] = meta
	}
	return meta
}

func stringIDs(value any) []string {
	result := []string{}
	switch values := value.(type) {
	case []string:
		return values
	case []any:
		for _, v := range values {
			if s, ok := v.(string); ok {
				result = append(result, s)
			}
		}
	}
	return result
}

func characterNode(node map[string]any) bool {
	meta, _ := node["metadata"].(map[string]any)
	return stringValue(node["type"]) == "text" && stringValue(meta["workflowKind"]) == "character"
}

func nodeUsageStatus(node map[string]any) string {
	metadata, _ := node["metadata"].(map[string]any)
	if metadata["usageStatus"] == "archived" {
		return "archived"
	}
	return "active"
}

func safeNumber(value any) (any, bool) {
	switch number := value.(type) {
	case float64, float32, int, int64:
		return number, true
	default:
		return nil, false
	}
}

func deterministicID(userID, key string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + key))
	return "ag" + hex.EncodeToString(sum[:16])
}

func hashValue(value any) string {
	b, _ := json.Marshal(value)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func documentMap(raw string) (map[string]any, error) {
	var doc map[string]any
	err := json.Unmarshal([]byte(raw), &doc)
	if doc == nil && err == nil {
		return nil, kernel.BadAuthRequest("画布文档格式无效")
	}
	return doc, err
}

func documentWithJSON(repo *repository.Repository, userID, canvasID string) (*model.CanvasProject, map[string]any, string, error) {
	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, nil, "", err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, nil, "", err
	}
	return canvas, doc, string(raw), nil
}

func forbiddenFields(names ...string) map[string]any {
	p := map[string]any{}
	for _, name := range names {
		p[name] = map[string]any{"not": map[string]any{}}
	}
	return p
}

func EditWritesReferences(args EditArgs) bool {
	if SharedAction(args.Action) || AssetAction(args.Action) {
		return true
	}
	rows := append([]map[string]any{args.Patch}, args.Rows...)
	rows = append(rows, args.NewRows...)
	for _, update := range args.Updates {
		rows = append(rows, update.Patch)
	}
	return rowsWriteReferences(rows)
}

func rowsWriteReferences(rows []map[string]any) bool {
	for _, row := range rows {
		if _, exists := row["assets"]; exists {
			return true
		}
		if _, exists := row["assetBindings"]; exists {
			return true
		}
		for _, character := range mapsOf(row["characters"]) {
			if stringValue(character["characterImageNodeId"]) != "" || stringValue(character["characterAssetId"]) != "" {
				return true
			}
		}
	}
	return false
}

func CreateWritesReferences(args CreateArgs) bool {
	return args.ReferenceNodeIDs != nil || args.References != nil || rowsWriteReferences(args.Rows)
}

func visibleColumns(storyboard map[string]any) []any {
	columns, _ := storyboard["visibleColumns"].([]any)
	if columns == nil {
		if values, ok := storyboard["visibleColumns"].([]string); ok {
			columns = make([]any, len(values))
			for index, value := range values {
				columns[index] = value
			}
		}
	}
	return capability.NormalizeStoryboardColumns(columns)
}

func EffectivePrompt(row map[string]any, mode string) (string, string) {
	field := "imageGenerationPrompt"
	if mode == "video" {
		field = "videoMotionPrompt"
	}
	if prompt := strings.TrimSpace(stringValue(row[field])); prompt != "" {
		return prompt, field
	}
	if prompt := strings.TrimSpace(stringValue(row["plotDescription"])); prompt != "" {
		return prompt, "plotDescription"
	}
	return "", "none"
}

func nodeIndex(nodes []map[string]any, id string) int {
	for i, node := range nodes {
		if stringValue(node["id"]) == id {
			return i
		}
	}
	return -1
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// normalizeCreateIdentity owns the create envelope before authorized document reads.
func normalizeCreateIdentity(args *CreateArgs, userID, canvasID, callID string) error {
	if args.NodeID == "" {
		args.NodeID = deterministicID(userID, "storyboard:"+canvasID+":"+callID)
	}
	if args.SnapshotHash == "" || strings.TrimSpace(args.Title) == "" {
		return kernel.BadAuthRequest("创建分镜脚本需要快照、节点ID和标题")
	}
	if err := validateID(args.NodeID, "分镜节点ID", 80); err != nil {
		return err
	}
	if utf8.RuneCountInString(args.Title) > 240 {
		return kernel.BadAuthRequest("分镜标题超出限制")
	}
	return nil
}
