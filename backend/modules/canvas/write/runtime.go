package write

// 本文件拥有运行域两个特殊字段（outputs / currentOutputId）的写核规则：
//   - outputs[] 严格按 node.ParseOutputs 校验（D-CANVAS-07 定形：id + assetId + version + 参数快照）；
//   - currentOutputId 必须指向写后 outputs[] 里的条目；
//   - currentOutputId "改指向"（已有非空旧值且新值不同）要求 BaseVersion 等于旧字段行版本（CAS）。
//     CAS 不一致时不拒绝整条命令：该指针写入被跳过并回报 ConflictPointerCAS，同命令里的
//     outputs 追加仍照常生效（"追加永远允许；改指向要带 BaseVersion，不一致只追加、不改指向"）。
//
// 这里不 import 任何兄弟业务子包：节点类型声明、字段路径与 outputs schema 都来自 node。

import (
	"encoding/json"
	"strings"

	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/node"
)

// runtimeFieldPaths 返回某节点类型 outputs / currentOutputId 的存储路径（未声明返回空串）。
func runtimeFieldPaths(nodeType string) (outputsPath, pointerPath string) {
	if f, ok := node.FieldOf(nodeType, node.KeyOutputs); ok {
		outputsPath = f.Path
	}
	if f, ok := node.FieldOf(nodeType, node.KeyCurrentOutputID); ok {
		pointerPath = f.Path
	}
	return outputsPath, pointerPath
}

// stringValue 严格解析 JSON 字符串值。
func stringValue(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

// checkOutputsValue 校验要写入的 outputs[] 值。
func checkOutputsValue(raw json.RawMessage) error {
	if _, err := node.ParseOutputs(raw); err != nil {
		return invalid("%s", err.Error()).WithSubcode(api.SubcodeInvalidReference)
	}
	return nil
}

// checkPointerTarget 校验要写入的 currentOutputId 指向写后 outputs[] 的某个条目。
// rawOutputs/hasOutputs 是写后 outputs[] 的原值；rawPointer 是要写入的指针值。
func checkPointerTarget(rawOutputs json.RawMessage, hasOutputs bool, rawPointer json.RawMessage) error {
	ptr, ok := stringValue(rawPointer)
	if !ok || strings.TrimSpace(ptr) == "" {
		return invalid("currentOutputId 必须是非空字符串")
	}
	if !hasOutputs {
		return invalid("currentOutputId 指向 %q，但节点没有 outputs[]", ptr)
	}
	outputs, err := node.ParseOutputs(rawOutputs)
	if err != nil {
		return invalid("outputs[] 不合形: %s", err.Error())
	}
	for _, o := range outputs {
		if o.ID == ptr {
			return nil
		}
	}
	return invalid("currentOutputId 指向 %q，但不在 outputs[] 中", ptr)
}

// pointerNeedsCAS 报告一次对 currentOutputId 的字段写入是否属于"改指向"：
// 旧值存在且非空、新写入（set）的值非空且与旧值不同。unset 不算改指向。
func pointerNeedsCAS(existingRaw json.RawMessage, hasExisting bool, unset bool, newRaw json.RawMessage) bool {
	if unset || !hasExisting {
		return false
	}
	oldPtr, ok := stringValue(existingRaw)
	if !ok || strings.TrimSpace(oldPtr) == "" {
		return false
	}
	newPtr, ok := stringValue(newRaw)
	if !ok || strings.TrimSpace(newPtr) == "" {
		return false
	}
	return newPtr != oldPtr
}

// casAllows 判定指针改指向是否带对了基线：BaseVersion 必须等于旧 currentOutputId 字段行版本。
func casAllows(baseVersion, existingVersion int64) bool {
	return baseVersion > 0 && baseVersion == existingVersion
}
