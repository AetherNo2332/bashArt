package tool

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"
)

// 本地 JSON Schema 预检：在业务工具执行之前，按本轮实际下发给模型的 schema
// 校验参数。这里只实现 Agent 工具 schema 真正用到的关键字；未识别的关键字
// 一律忽略（宁可漏判，不制造假失败）。业务校验（节点是否存在、快照是否过期、
// 额度与权限）仍由各工具自己负责——预检不读库、不碰画布、只做纯函数判断。

const maxSchemaDepth = 8

// FieldError 是字段级参数错误。调用方按 Field/Issue 生成自己的机器可读错误，
// 本包不依赖 app 的错误类型。
type FieldError struct {
	Field   string
	Issue   string
	Message string
}

func (e *FieldError) Error() string { return e.Message }

func fieldError(field, issue, message string) error {
	return &FieldError{Field: field, Issue: issue, Message: message}
}

// ValidateArgumentObject 只检查一次调用是否携带 JSON 对象。空字符串不是可执行
// 参数；Pi 可以把畸形输出运到这里记录拒绝。
func ValidateArgumentObject(raw string) error {
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return fieldError("arguments", "invalid_json", "工具参数必须是合法的 JSON 对象；本次调用未执行，请修正后重新提交")
	}
	if _, ok := value.(map[string]any); !ok {
		return fieldError("arguments", "type_mismatch", "工具参数必须是 JSON 对象，不能是数组、字符串或 null")
	}
	return nil
}

// ValidateArguments 校验一次工具调用的参数。schema 以 JSON 原始字节传入，
// 避免在 Agent 作用域导出未类型化 map 协议。
func ValidateArguments(schema json.RawMessage, raw string) error {
	parameters, ok := decodeSchema(schema)
	if !ok {
		return fieldError("arguments", "schema_error", "工具参数 schema 无效；本次调用未执行，请按本轮工具契约重新提交")
	}
	if parameters == nil {
		return nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		trimmed = "{}"
	}
	var args any
	if err := json.Unmarshal([]byte(trimmed), &args); err != nil {
		return fieldError("arguments", "invalid_json", "工具参数必须是合法的 JSON 对象；本次调用未执行，请按本轮工具契约重新提交")
	}
	object, ok := args.(map[string]any)
	if !ok {
		return fieldError("arguments", "type_mismatch", "工具参数必须是 JSON 对象，不能是数组、字符串或 null")
	}
	return validateSchemaValue("", parameters, object, 0)
}

// ValidateValue 按 schema 校验一个值；field 是给人看的路径（如 ops[0].patch）。
func ValidateValue(field string, schema json.RawMessage, value any, depth int) error {
	parameters, ok := decodeSchema(schema)
	if !ok {
		return fieldError(field, "schema_error", "工具参数 schema 无效；本次调用未执行")
	}
	return validateSchemaValue(field, parameters, value, depth)
}

func decodeSchema(raw json.RawMessage) (map[string]any, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, true
	}
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, false
	}
	return schema, true
}

func validateSchemaValue(field string, schema map[string]any, value any, depth int) error {
	if schema == nil || depth > maxSchemaDepth {
		return nil
	}
	path := field
	if path == "" {
		path = "arguments"
	}
	if types := schemaStrings(schema["type"]); len(types) > 0 {
		// A nullable type is still typed. Check each alternative with all the
		// original constraints, without mutating the advertised schema.
		var firstError error
		for _, kind := range types {
			branch := make(map[string]any, len(schema))
			for key, item := range schema {
				branch[key] = item
			}
			branch["type"] = kind
			if err := validateSchemaValue(field, branch, value, depth); err == nil {
				return nil
			} else if firstError == nil {
				firstError = err
			}
		}
		return firstError
	}
	var err error
	if expected, ok := schema["type"].(string); ok && expected != "" {
		err = validateSchemaTyped(path, expected, schema, value, depth)
	} else {
		err = validateSchemaUntyped(path, schema, value, depth)
	}
	if err != nil {
		return err
	}
	if err := validateSchemaEnum(path, schema, value); err != nil {
		return err
	}
	if excluded, ok := schema["not"].(map[string]any); ok && validateSchemaValue(path, excluded, value, depth+1) == nil {
		return fieldError(path, "invalid_value", "当前操作不允许参数 "+path+"；请省略该字段")
	}
	return validateSchemaOneOf(path, schema, value, depth)
}

func validateSchemaTyped(path, expected string, schema map[string]any, value any, depth int) error {
	switch expected {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			return schemaStructuredTypeError(path, "对象", value)
		}
		return validateSchemaObject(path, schema, object, depth)
	case "array":
		items, ok := value.([]any)
		if !ok {
			return schemaStructuredTypeError(path, "数组", value)
		}
		return validateSchemaArray(path, schema, items, depth)
	case "string":
		text, ok := value.(string)
		if !ok {
			return schemaTypeError(path, "字符串")
		}
		return validateSchemaString(path, schema, text)
	case "integer":
		number, ok := schemaNumber(value)
		if !ok || number != float64(int64(number)) {
			return schemaTypeError(path, "整数")
		}
		return validateSchemaNumberBounds(path, schema, number)
	case "number":
		number, ok := schemaNumber(value)
		if !ok {
			return schemaTypeError(path, "数字")
		}
		return validateSchemaNumberBounds(path, schema, number)
	case "boolean":
		if _, ok := value.(bool); !ok {
			return schemaTypeError(path, "布尔值")
		}
	case "null":
		if value != nil {
			return schemaTypeError(path, "null")
		}
	}
	return nil
}

func validateSchemaUntyped(path string, schema map[string]any, value any, depth int) error {
	if text, ok := value.(string); ok {
		return validateSchemaString(path, schema, text)
	}
	if number, ok := schemaNumber(value); ok {
		return validateSchemaNumberBounds(path, schema, number)
	}
	// 没有声明 type 的分支（oneOf 的子 schema）也要能递归检查嵌套结构。
	if object, ok := value.(map[string]any); ok {
		return validateSchemaObject(path, schema, object, depth)
	}
	return nil
}

func validateSchemaObject(path string, schema map[string]any, object map[string]any, depth int) error {
	for _, name := range schemaStrings(schema["required"]) {
		value, exists := object[name]
		if !exists || value == nil {
			return fieldError(schemaPath(path, name), "required", fmt.Sprintf("工具参数缺少必填字段 %s；本次调用未执行，请按字段提示补齐后重试", schemaPath(path, name)))
		}
	}
	if minimum, ok := schemaNumber(schema["minProperties"]); ok && float64(len(object)) < minimum {
		return fieldError(path, "item_count", fmt.Sprintf("工具参数 %s 至少要有一个字段", path))
	}
	properties, _ := schema["properties"].(map[string]any)
	for name, value := range object {
		child, declared := properties[name]
		if !declared {
			if additional, ok := schema["additionalProperties"].(bool); ok && !additional {
				return fieldError(schemaPath(path, name), "unknown_field", fmt.Sprintf("工具参数出现未定义字段 %s；本次调用未执行，请只使用本轮契约声明的字段", schemaPath(path, name)))
			}
			continue
		}
		childSchema, _ := child.(map[string]any)
		if err := validateSchemaValue(schemaPath(path, name), childSchema, value, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func validateSchemaArray(path string, schema map[string]any, items []any, depth int) error {
	if minimum, ok := schemaNumber(schema["minItems"]); ok && float64(len(items)) < minimum {
		return fieldError(path, "item_count", fmt.Sprintf("工具参数 %s 至少需要 %d 项", path, int(minimum)))
	}
	if maximum, ok := schemaNumber(schema["maxItems"]); ok && float64(len(items)) > maximum {
		return fieldError(path, "item_count", fmt.Sprintf("工具参数 %s 最多 %d 项，请分批提交", path, int(maximum)))
	}
	if unique, _ := schema["uniqueItems"].(bool); unique {
		for index, item := range items {
			for previous := 0; previous < index; previous++ {
				if reflect.DeepEqual(item, items[previous]) {
					return fieldError(fmt.Sprintf("%s[%d]", path, index), "duplicate_item", fmt.Sprintf("工具参数 %s 第 %d 项与第 %d 项重复，请移除重复项", path, index+1, previous+1))
				}
			}
		}
	}
	itemSchema, _ := schema["items"].(map[string]any)
	if itemSchema == nil {
		return nil
	}
	for index, item := range items {
		if err := validateSchemaValue(fmt.Sprintf("%s[%d]", path, index), itemSchema, item, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func validateSchemaString(path string, schema map[string]any, text string) error {
	count := float64(utf8.RuneCountInString(text))
	if minimum, ok := schemaNumber(schema["minLength"]); ok && count < minimum {
		return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 至少 %d 个字符", path, int(minimum)))
	}
	if maximum, ok := schemaNumber(schema["maxLength"]); ok && count > maximum {
		return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 最多 %d 个字符，请缩短后重试", path, int(maximum)))
	}
	return nil
}

func validateSchemaNumberBounds(path string, schema map[string]any, value float64) error {
	if minimum, ok := schemaNumber(schema["exclusiveMinimum"]); ok && value <= minimum {
		return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 必须大于 %s", path, formatSchemaNumber(minimum)))
	}
	if minimum, ok := schemaNumber(schema["minimum"]); ok && value < minimum {
		return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 不能小于 %s", path, formatSchemaNumber(minimum)))
	}
	if maximum, ok := schemaNumber(schema["maximum"]); ok && value > maximum {
		return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 不能大于 %s", path, formatSchemaNumber(maximum)))
	}
	return nil
}

func validateSchemaEnum(path string, schema map[string]any, value any) error {
	values, ok := schema["enum"].([]any)
	if !ok {
		switch typed := schema["enum"].(type) {
		case []string:
			for _, v := range typed {
				values = append(values, v)
			}
		case []int:
			for _, v := range typed {
				values = append(values, v)
			}
		}
		ok = len(values) > 0
	}
	if !ok || len(values) == 0 {
		if constant, declared := schema["const"]; declared {
			if !schemaEqual(constant, value) {
				return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 必须是 %v", path, constant))
			}
		}
		return nil
	}
	for _, candidate := range values {
		if schemaEqual(candidate, value) {
			return nil
		}
	}
	return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 只能是 %s 之一；本次调用未执行", path, schemaChoices(values)))
}

// 条件分支递归校验必填、常量、范围与禁用字段；匹配操作类型时保留字段级错误，
// 只差必填键的组合失败合成一条可行动的"组合清单"错误，而不是通用文案。
func validateSchemaOneOf(path string, schema map[string]any, value any, depth int) error {
	for _, keyword := range []string{"oneOf", "anyOf"} {
		branches := schemaBranchList(schema[keyword])
		if len(branches) == 0 {
			continue
		}
		object, _ := value.(map[string]any)
		matches := 0
		var selectedError, forbiddenError, otherError error
		combos := [][]string{}
		for _, branch := range branches {
			err := validateSchemaValue(path, branch, value, depth+1)
			if err == nil {
				matches++
				continue
			}
			// A matching discriminator preserves the useful field-level error.
			if schemaBranchDiscriminated(branch, object) {
				selectedError = err
				continue
			}
			missing, forbiddenField := schemaBranchFailureKeys(path, branch, object, err, depth)
			switch {
			case missing == nil && forbiddenField != "":
				if forbiddenError == nil {
					forbiddenError = err
				}
			case missing != nil && forbiddenField == "":
				// 只差必填键、没有隐藏禁用冲突的分支才有资格做"组合清单"候选。
				required := schemaStrings(branch["required"])
				if len(required) > 0 {
					combos = append(combos, required)
				}
			default:
				if otherError == nil {
					otherError = err
				}
			}
		}
		if matches == 0 || (keyword == "oneOf" && matches != 1) {
			switch {
			case selectedError != nil:
				return selectedError
			case len(combos) > 0:
				return fieldError(path, "required_union",
					fmt.Sprintf("工具参数 %s 需要满足以下组合之一：%s；组合之外已传入的字段不予受理，多余字段请移除或改用其中一个组合。本次调用未执行，请对照本轮工具契约修正后重试",
						path, schemaCombosMessage(combos)))
			case forbiddenError != nil:
				return forbiddenError
			default:
				if otherError != nil {
					return otherError
				}
				return fieldError(path, "invalid_value", fmt.Sprintf("工具参数 %s 不满足允许的组合；本次调用未执行，请按本轮契约检查字段组合", path))
			}
		}
	}
	return nil
}

// SchemaBranchDiscriminated reports whether a branch failed on its
// type/mode/action discriminator.
func SchemaBranchDiscriminated(branch, object json.RawMessage) bool {
	var branchValue, objectValue map[string]any
	_ = json.Unmarshal(branch, &branchValue)
	_ = json.Unmarshal(object, &objectValue)
	return schemaBranchDiscriminated(branchValue, objectValue)
}

func schemaBranchList(raw any) []map[string]any {
	if branches, ok := raw.([]map[string]any); ok && len(branches) > 0 {
		return branches
	}
	generic, ok := raw.([]any)
	if !ok {
		return nil
	}
	branches := []map[string]any{}
	for _, item := range generic {
		if branch, ok := item.(map[string]any); ok {
			branches = append(branches, branch)
		}
	}
	return branches
}

func schemaBranchDiscriminated(branch, object map[string]any) bool {
	if object == nil {
		return false
	}
	properties, _ := branch["properties"].(map[string]any)
	for _, key := range []string{"type", "mode", "action"} {
		if property, ok := properties[key].(map[string]any); ok {
			if constant, exists := property["const"]; exists && schemaEqual(constant, object[key]) {
				return true
			}
		}
	}
	return false
}

// schemaBranchFailureKeys 找出分支失败的原因键：要么缺了分支 required 声明的键
// （且报错正是这些键的 required 错误），要么传了被该分支 not 禁止的字段。
func schemaBranchFailureKeys(path string, branch, object map[string]any, err error, depth int) (missing []string, forbiddenField string) {
	if object == nil {
		return nil, ""
	}
	for _, key := range schemaStrings(branch["required"]) {
		item, exists := object[key]
		if !exists || item == nil {
			missing = append(missing, key)
		}
	}
	hitsForbiddenProperty := func() string {
		properties, ok := branch["properties"].(map[string]any)
		if !ok {
			return ""
		}
		for name, child := range properties {
			property, _ := child.(map[string]any)
			notSchema, _ := property["not"].(map[string]any)
			if notSchema == nil {
				continue
			}
			item, exists := object[name]
			if !exists || item == nil {
				continue
			}
			if validateSchemaValue(schemaPath(path, name), notSchema, item, depth+1) == nil {
				return name
			}
		}
		return ""
	}
	if len(missing) > 0 {
		var fieldErr *FieldError
		if !errors.As(err, &fieldErr) || fieldErr.Issue != "required" || fieldErr.Field != schemaPath(path, missing[0]) {
			return nil, ""
		}
		if hitsForbiddenProperty() != "" {
			// 分支既缺字段又踩了禁用键：不做组合候选，由其他分支或通用文案裁决。
			return nil, ""
		}
		return missing, ""
	}
	return nil, hitsForbiddenProperty()
}

func schemaCombosMessage(set [][]string) string {
	comboLabels := make([]string, 0, len(set))
	for _, keys := range set {
		if len(keys) == 0 {
			continue
		}
		comboLabels = append(comboLabels, strings.Join(keys, "+"))
	}
	return strings.Join(comboLabels, "／")
}

func schemaTypeError(path, expected string) error {
	return fieldError(path, "type_mismatch", fmt.Sprintf("工具参数 %s 必须是%s；本次调用未执行，请按字段提示修正后重试", path, expected))
}

// 模型常把对象或数组先序列化成字符串再传，手写的 JSON 还常有括号没配对、全角逗号或被截断。
// 只回"必须是对象"时它会照原样再交一次，所以点明传成了字符串；字符串像 JSON 却解析不了时给出出错位置。
// 不回显字符串内容：参数里可能有从图片读到的文字。
func schemaStructuredTypeError(path, expected string, value any) error {
	text, ok := value.(string)
	if !ok {
		return schemaTypeError(path, expected)
	}
	message := fmt.Sprintf("工具参数 %s 必须直接传 JSON %s，本次传成了字符串；本次调用未执行", path, expected)
	var syntax *json.SyntaxError
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(text), new(any)); errors.As(err, &syntax) {
			position := utf8.RuneCountInString(text[:min(int(syntax.Offset), len(text))])
			message += fmt.Sprintf("。这个字符串本身也不是合法 JSON，第 %d 个字符附近出错，常见原因是括号没有配对、用了全角逗号或内容被截断", position)
		}
	}
	return fieldError(path, "type_mismatch", message+fmt.Sprintf("。请把它改成结构化的%s直接放进参数后重试", expected))
}

// SchemaPath joins a parent field and a child name for diagnostics.
func SchemaPath(parent, name string) string { return schemaPath(parent, name) }

// SchemaStrings reads a string list that may arrive as []string or []any.
func SchemaStrings(value any) []string { return schemaStrings(value) }

// SchemaNumber reads a JSON number from the common Go representations.
func SchemaNumber(value any) (float64, bool) { return schemaNumber(value) }

func schemaPath(parent, name string) string {
	if parent == "" || parent == "arguments" {
		return name
	}
	return parent + "." + name
}

func schemaStrings(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		names := make([]string, 0, len(typed))
		for _, item := range typed {
			if name, ok := item.(string); ok {
				names = append(names, name)
			}
		}
		return names
	default:
		return nil
	}
}

func schemaNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	default:
		return 0, false
	}
}

func formatSchemaNumber(value float64) string {
	if value == float64(int64(value)) {
		return fmt.Sprintf("%d", int64(value))
	}
	return fmt.Sprintf("%g", value)
}

func schemaChoices(values []any) string {
	choices := make([]string, 0, len(values))
	for _, value := range values {
		choices = append(choices, fmt.Sprintf("%v", value))
	}
	return strings.Join(choices, " / ")
}

// schemaEqual 比较 schema 常量与实参；数字按数值比较，避免 1 与 1.0 被判成不同。
func schemaEqual(expected, actual any) bool {
	if left, ok := schemaNumber(expected); ok {
		if right, ok := schemaNumber(actual); ok {
			return left == right
		}
		return false
	}
	return fmt.Sprintf("%v", expected) == fmt.Sprintf("%v", actual)
}
