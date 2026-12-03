package references

// 4AI 收敛版引用字段派生：从 capability 声明的 Reference 标记 + Kind 取字段名，
// 不引入 shortplay 的 Family 维度（那是另一套字段分类，v3 裁决下不重放）。
import (
	"yingce/backend/internal/canvas/capability"
)

// ArrayFields 返回值形态是字符串数组的引用字段名（去重，保持声明顺序）。
func ArrayFields(reg *capability.Registry) []string {
	return referenceFieldsByKind(reg, capability.KindStrings)
}

// ScalarFields 返回值形态是单值字符串的引用字段名（去重，保持声明顺序）。
func ScalarFields(reg *capability.Registry) []string {
	return referenceFieldsByKind(reg, capability.KindString)
}

func referenceFieldsByKind(reg *capability.Registry, kind string) []string {
	if reg == nil {
		reg = capability.BuiltinRegistry()
	}
	seen := make(map[string]bool, 4)
	fields := make([]string, 0, 4)
	for _, descriptor := range reg.List() {
		for _, key := range descriptor.Fields.Ordered() {
			field := descriptor.Fields[key]
			if !field.Reference || field.Kind != kind || seen[key] {
				continue
			}
			seen[key] = true
			fields = append(fields, key)
		}
	}
	return fields
}
