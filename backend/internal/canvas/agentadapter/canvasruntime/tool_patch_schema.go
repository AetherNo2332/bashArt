package canvasruntime

import (
	"encoding/json"
	"reflect"
	"sort"
)

// composerContent 暂留到批次 4：它是当前 agent 写草稿的唯一路径，物理合并进 prompt 前
// 不能先从协议移除。generationSettings 不再作为对象暴露；ratio/size 是扁平设定域 key。
var cloudAgentPatchCommonFields = map[string]bool{"title": true, "content": true, "prompt": true, "composerContent": true, "ratio": true}

func cloudAgentPatchSchema() map[string]any {
	properties := map[string]any{}
	variants := map[string][]map[string]any{}
	seen := map[string]bool{}
	addVariant := func(key string, property map[string]any) {
		encoded, _ := json.Marshal(property)
		if marker := key + "\x00" + string(encoded); !seen[marker] {
			seen[marker] = true
			variants[key] = append(variants[key], property)
		}
	}
	for _, descriptor := range canvasCapabilityRegistry.List() {
		if !descriptor.CanUpdate {
			continue
		}
		for key, field := range descriptor.PatchFields {
			// 设定域的代码侧路径不进入 agent patch 协议；扁平 ratio/size 由门面翻译。
			if key == "generationSettings" {
				continue
			}
			property := field.JSONSchema()
			kind := property["type"]
			if !cloudAgentPatchCommonFields[key] {
				addVariant(key, cloudAgentPatchTypeOnly(property))
				continue
			}
			// Rich native contracts are discovered per node type rather than
			// repeated in every model request. The descriptor still validates
			// the complete nested contract during preview and execution.
			if field.Kind == "object" {
				property = map[string]any{"type": kind}
			}
			if field.Kind == "array" {
				property = map[string]any{"type": kind, "maxItems": field.MaxItems, "items": map[string]any{}}
				if field.MaxItems == 0 {
					delete(property, "maxItems")
				}
			}
			if field.Resettable && (field.Kind == "object" || field.Kind == "array") {
				property["x-canvas-resettable"] = true
			}
			delete(property, "description")
			addVariant(key, property)
		}
	}
	for key, values := range variants {
		if !cloudAgentPatchCommonFields[key] {
			properties[key] = cloudAgentPatchMergeTypes(values)
			continue
		}
		if len(values) == 1 {
			properties[key] = values[0]
		} else {
			properties[key] = map[string]any{"anyOf": values}
			kind := values[0]["type"]
			same := kind != nil
			for _, value := range values {
				if !reflect.DeepEqual(value["type"], kind) {
					same = false
				}
			}
			if same {
				properties[key].(map[string]any)["type"] = kind
			}
		}
	}
	properties["model"] = cloudAgentNodeModelPatchSchema("model", nil)
	return map[string]any{"type": "object", "minProperties": 1, "properties": properties, "additionalProperties": false,
		"description": "通过 canvas_list_node_types(nodeType) 读取完整字段合同。带 x-canvas-resettable 的字段可用 null 清除，省略则保留。"}
}

func cloudAgentPatchTypeOnly(property map[string]any) map[string]any {
	types := map[string]bool{}
	var collect func(map[string]any)
	collect = func(schema map[string]any) {
		switch kind := schema["type"].(type) {
		case string:
			types[kind] = true
		case []string:
			for _, item := range kind {
				types[item] = true
			}
		case []any:
			for _, item := range kind {
				if text, ok := item.(string); ok {
					types[text] = true
				}
			}
		}
		if choices, ok := schema["anyOf"].([]any); ok {
			for _, choice := range choices {
				if nested, ok := choice.(map[string]any); ok {
					collect(nested)
				}
			}
		}
	}
	collect(property)
	return cloudAgentPatchTypedField(types)
}

func cloudAgentPatchTypedField(types map[string]bool) map[string]any {
	field := map[string]any{"type": cloudAgentSchemaTypeValue(types)}
	if types["array"] {
		field["items"] = map[string]any{}
	}
	return field
}

func cloudAgentPatchMergeTypes(values []map[string]any) map[string]any {
	types := map[string]bool{}
	for _, value := range values {
		switch kind := value["type"].(type) {
		case string:
			types[kind] = true
		default:
			for _, name := range cloudAgentSchemaStrings(kind) {
				types[name] = true
			}
		}
	}
	return cloudAgentPatchTypedField(types)
}

func cloudAgentSchemaTypeValue(types map[string]bool) any {
	names := make([]string, 0, len(types))
	for name := range types {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(names) == 1 {
		return names[0]
	}
	return names
}
