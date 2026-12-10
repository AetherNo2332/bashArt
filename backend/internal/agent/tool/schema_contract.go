package tool

import (
	"encoding/json"
	"regexp"
	"strings"
)

// NamePattern 是新的工具命名合同：小写 snake_case、单下划线分段、首字符必须是
// 字母、总长不超过 MaxNameRunes。业务工具的显式业务前缀让读取与写入在名字上
// 就能分辨，不必依赖运行期白名单。
var NamePattern = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)

// MaxNameRunes 是工具名长度上限。
const MaxNameRunes = 64

// ValidName reports whether name follows the registered tool naming contract.
func ValidName(name string) bool {
	return NamePattern.MatchString(name) && len(name) <= MaxNameRunes
}

// SchemaName reads a tool schema function name; it accepts both the wrapped
// {"type":"function","function":{...}} form and a bare function object.
func SchemaName(schema json.RawMessage) string {
	name, _ := SchemaIdentity(schema)
	return name
}

// SchemaIdentity returns the tool name and the canonical JSON of its parameter
// schema. A schema that cannot be serialized is not silently treated as equal to
// a valid declaration.
func SchemaIdentity(schema json.RawMessage) (string, string) {
	var decoded map[string]any
	if err := json.Unmarshal(schema, &decoded); err != nil {
		return "", ""
	}
	function, _ := decoded["function"].(map[string]any)
	if function == nil {
		function = decoded
	}
	name, _ := function["name"].(string)
	if strings.TrimSpace(name) == "" {
		return "", ""
	}
	raw, err := json.Marshal(function["parameters"])
	if err != nil {
		return name, "invalid"
	}
	return name, string(raw)
}

// SchemaValid reports whether a registration schema is complete for name: a
// function wrapper naming the tool, a description, an object parameter schema
// and a serializable identity.
func SchemaValid(name string, schema json.RawMessage) bool {
	var decoded map[string]any
	if err := json.Unmarshal(schema, &decoded); err != nil {
		return false
	}
	function, _ := decoded["function"].(map[string]any)
	parameters, _ := function["parameters"].(map[string]any)
	_, description := function["description"].(string)
	identityName, identity := SchemaIdentity(schema)
	return decoded["type"] == "function" && function["name"] == name && description &&
		parameters["type"] == "object" && identityName == name && identity != "invalid"
}
