package capability

import (
	"encoding/json"
	"fmt"
)

// Params is an Agent editing view of the existing imageParameters option.
// Persistence keeps the generation contract's JSON string representation.
func imageParamsField() Field {
	return Field{
		Path: "metadata.imageParameters", Kind: KindMap, Label: "创作参数", Order: 55,
		Writable: true, Projected: true, Description: "当前模型允许 Agent 编辑的创作参数；服务端参数由写投影保留",
		Read: func(node map[string]any) (any, bool) {
			value, ok := readPath(node, "metadata.generationSettings.options.imageParameters")
			if !ok {
				value, ok = readPath(node, "metadata.imageParameters")
			}
			if text, encoded := value.(string); encoded {
				var parameters map[string]any
				if json.Unmarshal([]byte(text), &parameters) != nil {
					return nil, false
				}
				return parameters, parameters != nil
			}
			return value, ok
		},
		Normalize: func(value any, path string) (any, error) {
			parameters, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s 必须是对象", path)
			}
			for name, item := range parameters {
				switch item.(type) {
				case string, bool, float64:
				default:
					return nil, fmt.Errorf("%s.%s 只接受文本、数字或布尔值", path, name)
				}
			}
			return parameters, nil
		},
	}
}

func imageParamsPatchField() PatchField {
	scalar := PatchField{AnyOf: []PatchField{stringField(maxAgentDocumentRunes), boundedNumber(-1e16, 1e16), {Kind: patchKindBoolean}}}
	return PatchField{Path: "metadata.imageParameters", Label: "创作参数", Order: 55, Description: "当前模型允许的创作参数", Kind: patchKindObject, MapValues: &scalar, MaxProperties: 100}
}
