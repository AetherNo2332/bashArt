package application

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"yingce/backend/internal/generation"
)

func managementAutomaticInputSource(fieldName string, fieldType string) string {
	if strings.Contains(normalizeManagementFieldName(fieldName), "mask") {
		return "mask"
	}
	switch strings.ToUpper(strings.TrimSpace(fieldType)) {
	case "IMAGE":
		return "referenceImage"
	case "VIDEO":
		return "referenceVideo"
	case "AUDIO":
		return "referenceAudio"
	default:
		return ""
	}
}

func managementNodeIDLess(left string, right string) bool {
	leftNumber, leftErr := strconv.ParseInt(strings.TrimSpace(left), 10, 64)
	rightNumber, rightErr := strconv.ParseInt(strings.TrimSpace(right), 10, 64)
	if leftErr == nil && rightErr == nil {
		return leftNumber < rightNumber
	}
	return left < right
}

func managementIntValue(value any, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(value)))
	if err != nil {
		return fallback
	}
	return parsed
}

func workflowDynamicSource(name string, fieldType string) string {
	return generation.WorkflowDynamicSource(name, fieldType)
}

func workflowDynamicSourceForMode(name string, fieldType string, mode string) string {
	return generation.WorkflowDynamicSourceForMode(name, fieldType, mode)
}

func workflowNamedDynamicSource(name string, mode string) string {
	return generation.WorkflowNamedDynamicSource(name, mode)
}

func normalizeManagementFieldName(value string) string {
	return generation.NormalizeFieldName(value)
}

func workflowDimensionNameSource(key string) string {
	return generation.WorkflowDimensionNameSource(key)
}

func isManagementSeedField(value string) bool {
	key := normalizeManagementFieldName(value)
	return key == "seed" || strings.HasSuffix(key, "seed") || strings.Contains(key, "noiseseed")
}

func managementFieldType(name string, value any) string {
	return managementWorkflowFieldType(name, value, "")
}

func managementWorkflowFieldType(name string, value any, classType string) string {
	key := normalizeManagementFieldName(name)
	classKey := normalizeManagementFieldName(classType)
	if strings.Contains(key, "mask") {
		return "IMAGE"
	}
	if strings.Contains(classKey, "loadimage") && (key == "file" || key == "path") {
		return "IMAGE"
	}
	if strings.Contains(classKey, "loadvideo") && (key == "file" || key == "path") {
		return "VIDEO"
	}
	if strings.Contains(classKey, "loadaudio") && (key == "file" || key == "path") {
		return "AUDIO"
	}
	if source := workflowNamedDynamicSource(name, ""); source != "" && source != "mask" {
		return managementScalarFieldType(value)
	}
	switch value.(type) {
	case bool:
		return "BOOLEAN"
	case json.Number, float64, int, int64:
		return "NUMBER"
	}
	if managementMediaFieldName(key, "image") {
		return "IMAGE"
	}
	if managementMediaFieldName(key, "video") {
		return "VIDEO"
	}
	if managementMediaFieldName(key, "audio") {
		return "AUDIO"
	}
	// RunningHub 的部分自定义节点不会把素材字段命名为 image/video/audio，
	// 但默认值仍是带扩展名的输入文件；与参考项目一致，使用文件类型补充识别。
	if mediaType := managementMediaValueType(value); mediaType != "" {
		return mediaType
	}
	return "TEXT"
}

func managementMediaValueType(value any) string {
	switch items := value.(type) {
	case []any:
		if len(items) == 0 {
			return ""
		}
		value = items[0]
	case []string:
		if len(items) == 0 {
			return ""
		}
		value = items[0]
	}
	text := strings.ToLower(strings.TrimSpace(stringValue(value)))
	if text == "" {
		return ""
	}
	if index := strings.IndexAny(text, "?#"); index >= 0 {
		text = text[:index]
	}
	for _, suffix := range []string{".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp", ".avif"} {
		if strings.HasSuffix(text, suffix) {
			return "IMAGE"
		}
	}
	for _, suffix := range []string{".mp4", ".webm", ".mov", ".m4v", ".mkv"} {
		if strings.HasSuffix(text, suffix) {
			return "VIDEO"
		}
	}
	for _, suffix := range []string{".mp3", ".wav", ".ogg", ".m4a", ".flac", ".aac"} {
		if strings.HasSuffix(text, suffix) {
			return "AUDIO"
		}
	}
	return ""
}

func managementScalarFieldType(value any) string {
	switch value.(type) {
	case bool:
		return "BOOLEAN"
	case json.Number, float32, float64, int, int32, int64:
		return "NUMBER"
	default:
		return "TEXT"
	}
}

func managementMediaFieldName(key string, mediaType string) bool {
	if key == mediaType {
		return true
	}
	prefixes := []string{"input", "reference", "ref", "source", "init", "start", "end", "first", "last", "control", "controlnet", "style", "subject"}
	for _, prefix := range prefixes {
		if key == prefix+mediaType {
			return true
		}
	}
	for _, suffix := range []string{"file", "path", "filename", "upload"} {
		if key == mediaType+suffix {
			return true
		}
	}
	if mediaType == "image" {
		return key == "firstframe" || key == "lastframe" || key == "startframe" || key == "endframe"
	}
	return false
}
