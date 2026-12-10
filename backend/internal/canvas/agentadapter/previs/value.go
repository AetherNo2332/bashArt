package previs

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"yingce/backend/internal/kernel"
)

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func creationMaps(value any) []map[string]any {
	result := []map[string]any{}
	switch items := value.(type) {
	case []any:
		for _, value := range items {
			if item, ok := value.(map[string]any); ok {
				result = append(result, item)
			}
		}
	case []map[string]any:
		result = items
	}
	return result
}

// SceneHash retains the scene snapshot's JSON/SHA-256 encoding. Whole-canvas
// snapshots use Host.CanvasHash and its authoritative content filtering.
func SceneHash(value any) string {
	encoded, _ := json.Marshal(value)
	hash := sha256.Sum256(encoded)
	return hex.EncodeToString(hash[:])
}

func creationConflict(message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Message: message}
}

func argumentFieldError(field, issue, message string) error {
	return fieldError(field, issue, kernel.BadAuthRequest(message))
}

func validateCloudAgentID(value, label string, maximum int) error {
	if value == "" || strings.TrimSpace(value) != value || !utf8.ValidString(value) {
		return kernel.BadAuthRequest(label + "不能为空、不能包含首尾空白或无效字符")
	}
	if utf8.RuneCountInString(value) > maximum {
		return kernel.BadAuthRequest(fmt.Sprintf("%s不能超过 %d 个字符", label, maximum))
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return kernel.BadAuthRequest(label + "不能包含控制字符")
		}
	}
	return nil
}

// safeNumber preserves the host's original numeric types in projections.
func safeNumber(value any) (any, bool) {
	switch value.(type) {
	case float64, float32, int, int64:
		return value, true
	default:
		return nil, false
	}
}
