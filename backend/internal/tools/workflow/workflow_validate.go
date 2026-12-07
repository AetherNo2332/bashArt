// 工作流字段取值的严格校验。
//
// 上游 nodeInfoList 只接受字符串，服务端必须在提交前把类型、范围、步长和枚举
// 全部校验一遍，不能依赖前端控件或上游拒绝。

package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
)

// ValidateRunningHubWorkflowFieldValue 校验单个字段取值；返回错误即拒绝提交。
func ValidateRunningHubWorkflowFieldValue(field generation.WorkflowField, value interface{}) error {
	fieldID := workflowFieldIdentifier(field)
	fieldType := strings.ToUpper(strings.TrimSpace(field.FieldType))
	if isWorkflowNumericType(fieldType) {
		if err := validateWorkflowNumericField(fieldID, field, value); err != nil {
			return err
		}
	}
	if isWorkflowBooleanType(fieldType) {
		if err := validateWorkflowBooleanField(fieldID, value); err != nil {
			return err
		}
	}
	return validateWorkflowOptionField(fieldID, field, value)
}

func workflowFieldIdentifier(field generation.WorkflowField) string {
	return firstNonEmptyWorkflowString(strings.TrimSpace(field.ID), strings.TrimSpace(field.NodeID)+"."+strings.TrimSpace(field.FieldName))
}

func isWorkflowNumericType(fieldType string) bool {
	switch fieldType {
	case "NUMBER", "FLOAT", "INTEGER", "INT", "SLIDER":
		return true
	default:
		return false
	}
}

func isWorkflowBooleanType(fieldType string) bool {
	return fieldType == "BOOLEAN" || fieldType == "BOOL"
}

func validateWorkflowNumericField(fieldID string, field generation.WorkflowField, value interface{}) error {
	numeric, ok := workflowNumericBound(value)
	if !ok {
		return fmt.Errorf("工作流字段 %s 不是有效数字", fieldID)
	}
	minValue, hasMin := workflowNumericBound(field.Min)
	maxValue, hasMax := workflowNumericBound(field.Max)
	stepValue, hasStep := workflowNumericBound(field.Step)
	if hasMin && hasMax && minValue > maxValue {
		return fmt.Errorf("工作流字段 %s 的最小值不能大于最大值", fieldID)
	}
	if hasStep && stepValue <= 0 {
		return fmt.Errorf("工作流字段 %s 的步长必须大于 0", fieldID)
	}
	if (hasMin && numeric < minValue) || (hasMax && numeric > maxValue) {
		return fmt.Errorf("工作流字段 %s 的值超出允许范围", fieldID)
	}
	if hasStep && !workflowValueAlignsToStep(numeric, minValue, hasMin, stepValue) {
		return fmt.Errorf("工作流字段 %s 的值不符合步长", fieldID)
	}
	return nil
}

func workflowValueAlignsToStep(value float64, minValue float64, hasMin bool, step float64) bool {
	start := float64(0)
	if hasMin {
		start = minValue
	}
	steps := (value - start) / step
	return math.Abs(steps-math.Round(steps)) <= 1e-7
}

func validateWorkflowBooleanField(fieldID string, value interface{}) error {
	switch item := value.(type) {
	case bool:
		return nil
	case string:
		normalized := strings.ToLower(strings.TrimSpace(item))
		if normalized == "true" || normalized == "false" {
			return nil
		}
	}
	return fmt.Errorf("工作流字段 %s 不是有效开关值", fieldID)
}

func validateWorkflowOptionField(fieldID string, field generation.WorkflowField, value interface{}) error {
	options := workflowFieldAllowedOptions(field)
	if len(options) == 0 {
		return nil
	}
	encoded := strings.TrimSpace(workflowScalarString(value))
	matched := false
	hasScalarOption := false
	for _, option := range options {
		if workflowOptionIsRange(option) {
			continue
		}
		candidate := strings.TrimSpace(workflowOptionString(option))
		if candidate == "" || candidate == "<nil>" {
			continue
		}
		hasScalarOption = true
		if candidate == encoded {
			matched = true
			break
		}
	}
	if hasScalarOption && !matched {
		return fmt.Errorf("工作流字段 %s 的值不在允许选项中", fieldID)
	}
	return nil
}

func workflowOptionIsRange(value interface{}) bool {
	object, ok := value.(map[string]interface{})
	if !ok {
		return false
	}
	for _, key := range []string{"min", "max", "step", "minValue", "maxValue", "stepValue"} {
		if _, exists := object[key]; exists {
			return true
		}
	}
	if nested, ok := object["range"].(map[string]interface{}); ok {
		return workflowOptionIsRange(nested)
	}
	return false
}

// workflowFieldAllowedOptions 返回字段真实可选的枚举；RunningHub 的
// ResolutionSelector 不在工作流 JSON 里暴露 object_info，枚举属于节点协议。
func workflowFieldAllowedOptions(field generation.WorkflowField) []interface{} {
	classType := workflowNormalizedToken(field.ClassType)
	fieldName := workflowNormalizedToken(field.FieldName)
	if classType == "resolutionselector" && fieldName == "aspectratio" {
		return []interface{}{
			"1:1 (Square)",
			"2:3 (Portrait Photo)",
			"3:2 (Photo)",
			"3:4 (Portrait Standard)",
			"4:3 (Standard)",
			"9:16 (Portrait Widescreen)",
			"16:9 (Widescreen)",
			"21:9 (Ultrawide)",
		}
	}
	return field.Options
}

func workflowScalarString(value interface{}) string {
	switch item := value.(type) {
	case string:
		return item
	case nil:
		return ""
	default:
		encoded, err := json.Marshal(item)
		if err == nil {
			return string(encoded)
		}
		return fmt.Sprint(item)
	}
}

func workflowOptionString(value interface{}) string {
	if object, ok := value.(map[string]interface{}); ok {
		for _, key := range []string{"value", "id", "key", "label", "name"} {
			if candidate := strings.TrimSpace(fmt.Sprint(object[key])); candidate != "" && candidate != "<nil>" {
				return candidate
			}
		}
	}
	return fmt.Sprint(value)
}

func workflowNumericBound(value interface{}) (float64, bool) {
	parsed, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(value)), 64)
	return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
}

func firstNonEmptyWorkflowString(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func workflowNormalizedToken(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "_", ""), "-", "")
}
