// 工作流字段解析：把管理端保存的字段映射（历史写法不统一）解码为
// generation.WorkflowField，并按生成模式归一化动态来源。
//
// 这里只做纯规则：不读写存储、不访问上游。

package workflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

// DecodeWorkflowFields 解码管理端字段映射；编码或解析失败返回可展示错误。
func DecodeWorkflowFields(raw []map[string]any) ([]generation.WorkflowField, error) {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("工作流字段映射编码失败：%w", err)
	}
	var fields []generation.WorkflowField
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return nil, fmt.Errorf("工作流字段映射解析失败：%w", err)
	}
	return fields, nil
}

// WorkflowFieldsForMode 归一化字段来源：显式来源优先，缺失时按字段名推断，
// 并修复历史误判（尺寸字段被当成参考素材等）。
func WorkflowFieldsForMode(fields []generation.WorkflowField, mode string) []generation.WorkflowField {
	if len(fields) == 0 {
		return fields
	}
	normalized := make([]generation.WorkflowField, len(fields))
	copy(normalized, fields)
	for index := range normalized {
		normalizeWorkflowField(&normalized[index], mode)
	}
	return normalized
}

func normalizeWorkflowField(field *generation.WorkflowField, mode string) {
	if canonical := generation.WorkflowNamedDynamicSource(field.Source, mode); canonical != "" {
		field.Source = canonical
	}
	inferred := generation.WorkflowDynamicSourceForMode(field.FieldName, field.FieldType, mode)
	if strings.TrimSpace(field.Source) == "" && !field.SourceConfigured() && !field.BindPrompt {
		field.Source = inferred
		if inferred != "" {
			field.SourceAutomatic = kernel.Ptr(true)
		}
		return
	}
	if shouldRepairLegacyWorkflowSource(field.FieldName, field.Source, inferred, mode) {
		field.Source = inferred
	}
}

// shouldRepairLegacyWorkflowSource 识别历史映射把尺寸/画质误绑到参考素材的问题；
// 只在推断来源与保存来源冲突且字段语义明确时修复。
func shouldRepairLegacyWorkflowSource(fieldName string, source string, inferred string, mode string) bool {
	sourceKey := generation.NormalizeFieldName(source)
	inferredKey := generation.NormalizeFieldName(inferred)
	if sourceKey == "" || inferredKey == "" || sourceKey == inferredKey {
		return false
	}
	fieldKey := generation.NormalizeFieldName(fieldName)
	wasMistakenForMedia := sourceKey == "referenceimage" || sourceKey == "referencevideo" || sourceKey == "referenceaudio"
	if wasMistakenForMedia && (generation.WorkflowDimensionNameSource(fieldKey) != "" || inferredKey == "aspectratio" || inferredKey == "vquality") {
		return true
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	return (fieldKey == "resolution" && (mode == "video" && sourceKey == "size" || mode == "image" && sourceKey == "vquality")) || (fieldKey == "quality" && sourceKey == "vquality")
}

// ValidateWorkflowMediaInputs 校验画布传入的参考素材数量不超过工作流槽位，
// 并拒绝没有映射目标的蒙版。fail-closed：槽位不足或来源不明都报错。
func ValidateWorkflowMediaInputs(fields []generation.WorkflowField, input generation.Input) error {
	capacities := map[string]int{"referenceimage": 0, "referencevideo": 0, "referenceaudio": 0}
	hasMaskMapping := false
	for _, field := range fields {
		if field.Enabled != nil && !*field.Enabled {
			continue
		}
		source := normalizeWorkflowSourceKey(NormalizeWorkflowFieldSource(field))
		if source == "mask" {
			hasMaskMapping = true
			continue
		}
		key := workflowMediaCapacityKey(source)
		if key == "" {
			continue
		}
		index := field.SourceIndex
		if field.ImageOrder > 0 {
			index = field.ImageOrder - 1
		}
		if index < 0 {
			index = 0
		}
		if index+1 > capacities[key] {
			capacities[key] = index + 1
		}
	}
	checks := []struct {
		label    string
		count    int
		capacity int
	}{
		{label: "参考图片", count: len(input.ReferenceImages), capacity: capacities["referenceimage"]},
		{label: "参考视频", count: len(input.ReferenceVideos), capacity: capacities["referencevideo"]},
		{label: "参考音频", count: len(input.ReferenceAudios), capacity: capacities["referenceaudio"]},
	}
	for _, check := range checks {
		if check.count > check.capacity {
			return fmt.Errorf("工作流只配置了 %d 个%s槽位，但画布传入了 %d 个；请在工作流字段映射中补齐槽位", check.capacity, check.label, check.count)
		}
	}
	if input.Mask != nil && !hasMaskMapping {
		return errors.New("画布传入了蒙版，但工作流没有配置蒙版字段映射")
	}
	return nil
}

func workflowMediaCapacityKey(source string) string {
	switch source {
	case "referenceimage", "image", "referenceimages":
		return "referenceimage"
	case "referencevideo", "video", "referencevideos":
		return "referencevideo"
	case "referenceaudio", "audio", "referenceaudios":
		return "referenceaudio"
	default:
		return ""
	}
}

// NormalizeWorkflowFieldSource 归一化字段来源：显式 source 优先，BindPrompt 视为
// prompt，其它来源只在声明来自上游时按字段类型推断。
func NormalizeWorkflowFieldSource(field generation.WorkflowField) string {
	source := strings.ToLower(strings.TrimSpace(field.Source))
	if source == "" && field.BindPrompt {
		return "prompt"
	}
	if source != "" {
		return source
	}
	if !field.SourceFromUpstream {
		return ""
	}
	fieldName := generation.NormalizeFieldName(field.FieldName)
	if fieldName == "prompt" || fieldName == "text" || fieldName == "positiveprompt" {
		return "prompt"
	}
	switch strings.ToLower(strings.TrimSpace(field.FieldType)) {
	case "image", "img", "photo", "picture":
		return "referenceimage"
	case "video", "movie":
		return "referencevideo"
	case "audio", "sound", "music", "voice":
		return "referenceaudio"
	default:
		return ""
	}
}

// normalizeWorkflowSourceKey 去掉来源写法差异（下划线、横线、大小写）。
func normalizeWorkflowSourceKey(source string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(source)), "_", ""), "-", "")
}
