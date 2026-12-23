// axis: canvas.write.runtime | root: none

package write

// 运行域两个特殊字段（outputs / currentOutputId）的写核规则：
//   - outputs[] 严格按 node.ParseOutputs 校验（D-CANVAS-07 定形：id + assetId + version + 参数快照）；
//   - currentOutputId 必须指向写后 outputs[] 里的条目；
//   - currentOutputId "改指向"（已有非空旧值且新值不同）要求 BaseVersion 等于旧字段行版本（CAS）。
//     CAS 不一致时不拒绝整条命令：该指针写入被跳过并回报 ConflictPointerCAS，同命令里的
//     outputs 追加仍照常生效（"追加永远允许；改指向要带 BaseVersion，不一致只追加、不改指向"）。
//
// **追加语义**（合并 + 去重 + 产出 ID 铸造）：AppendOutputs 与 OutputID 是这条轴的
// 唯一实现，调用方（writeback）只负责把任务终态折算成一批新产出再交给它们。
//
// 已知缺口（债务登记，本批不做 B2）：上面的 CAS 只覆盖**指针** currentOutputId；
// outputs[] 的写入是 LWW 整体覆盖——写核对 outputs 只校验形状、不校验基线。两个并发
// task 终态回写同一节点时，后写者按自己的快照整体覆盖 outputs[]，静默丢掉先写者的
// 产出（连 superseded 通知都不发）。修法要给契约面新增"追加"语义（api/dto.go +
// 前端生成物），属独立批次，由域负责人裁决。
//
// 这里不 import 任何兄弟业务子包：节点类型声明、字段路径与 outputs schema 都来自 node。

import (
	"encoding/json"
	"strconv"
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
//
// 它只校验**形状**，不校验基线：outputs 的写入是 LWW 整体覆盖（缺口见文件头）。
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

// outputID 是产出条目的 ID 铸造规则：out_<taskID>_<n>（n 从 1 起）。
//
// n 是产出在**任务终态资源列表**里的序号（被跳过的资源也占号），所以同一次任务的
// 产出 ID 在重放时稳定不变；节点内唯一由 node.ParseOutputs 的 id 唯一性保证。
// 对外转发见 write.go 的 OutputID（导出面只在本子包的门面文件上）。
func outputID(taskID string, n int) string {
	return "out_" + taskID + "_" + strconv.Itoa(n)
}

// appendOutputs 把一批新产出追加到既有 outputs[] 上：合并 + 去重 + 顺序保持。
//
// 去重键是产出自身的 (taskId, assetId)：既有产出优先，同一批里的重复资源只留第一条。
// 返回值 = 既有产出 ++ 本批实际新增（既有顺序在前，新增按批内顺序在后）。
//
// 纯函数：无 IO、无时钟、无端口；既有产出的形状由 node.ParseOutputs 保证，
// 新增产出的形状由写核校验（checkOutputsValue）。
// 对外转发见 write.go 的 AppendOutputs（导出面只在本子包的门面文件上）。
func appendOutputs(existing []node.Output, added []node.Output) []node.Output {
	merged := make([]node.Output, 0, len(existing)+len(added))
	merged = append(merged, existing...)
	seen := make(map[string]struct{}, len(existing)+len(added))
	for _, o := range existing {
		seen[outputKey(o)] = struct{}{}
	}
	for _, o := range added {
		key := outputKey(o)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, o)
	}
	return merged
}

// outputKey 是产出身份键：(taskId, assetId)。同一任务的同一资产只留一条产出。
func outputKey(o node.Output) string {
	return o.TaskID + "\x00" + o.AssetID
}
