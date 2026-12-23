// axis: canvas.node.output | root: Output

// Output 是 runtime.outputs[] 的一个元素快照（id + assetId + version + 可选参数快照）；
// parseOutputs 是它的严格解析：数组、已知键、必填非空、version 为正、id 不重复。
//
// 这条轴与"字段声明"分开：产出值由 program 面回写，不是用户可编辑的设置；
// 它的失败语义是"这条产出值不合法"，与声明表整体不合法是两回事。
//
// 运行域字段的扁平 key（outputs / currentOutputId / status / progress / error / lastTaskId）
// 也归本轴：它们是运行域产出事实的入口名，声明表按这些 key 落字段，写核与回写按这些 key 读写。
package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// 运行域字段的扁平暴露 key。它们是声明表里的字段名（写核校验与回写组装都从声明派生路径）。
//
// 运行域字段的 key 全部在这里（field.go 只声明字段本身）：消费方按符号取值，
// 不在别处手写 "status" / "lastTaskId" 这类字面量——字面量散落就是第二份清单。
const (
	// KeyOutputs 是产出列表字段（runtime.outputs，D-CANVAS-07 已定形，见 Output）。
	KeyOutputs = "outputs"
	// KeyCurrentOutputID 是当前产出指针字段（runtime.currentOutputId），改指向走 CAS。
	KeyCurrentOutputID = "currentOutputId"
	// KeyStatus 是运行状态字段（runtime.status）：任务终态事实（succeeded / failed / canceled…）。
	KeyStatus = "status"
	// KeyProgress 是运行进度字段（runtime.progress）。
	KeyProgress = "progress"
	// KeyError 是运行错误字段（runtime.error）：失败 / 取消的原因文本。
	KeyError = "error"
	// KeyLastTaskID 是最近一次回写的任务 id 字段（runtime.lastTaskId）。
	KeyLastTaskID = "lastTaskId"
)

// Output 是运行域 outputs[] 的一个元素（D-CANVAS-07 定形）：产出事实的最小快照。
// 只存 assetId + version + 可选参数快照；URL 不猜、不自拼，缺省由 assets 按资产解析。
type Output struct {
	// ID 是产出条目标识，currentOutputId 指向它（节点内唯一）。
	ID string `json:"id"`
	// AssetID 是账号资产 id（非空）。
	AssetID string `json:"assetId"`
	// Version 是钉住的资产版本（正数）。
	Version int `json:"version"`
	// URL 是可选的可读地址（缺省空，由 assets 解析）。
	URL string `json:"url,omitempty"`
	// Kind 是媒体类别（image / video / audio / text 等）。
	Kind string `json:"kind,omitempty"`
	// TaskID 是产生该产出的任务 id（审计 / 幂等）。
	TaskID string `json:"taskId,omitempty"`
	// CreatedAt 是产出登记时间（UTC RFC3339，可空）。
	CreatedAt string `json:"createdAt,omitempty"`
	// Params 是产出时的参数快照（任意合法 JSON，可空）。
	Params json.RawMessage `json:"params,omitempty"`
}

// parseOutputs 严格解析 outputs[] 字段值：必须是数组，元素是只含已声明键的对象，
// id / assetId 非空、version 为正、id 不重复。返回的切片保持输入顺序。
func parseOutputs(raw json.RawMessage) ([]Output, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("outputs: 缺少值")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var items []map[string]json.RawMessage
	if err := dec.Decode(&items); err != nil {
		return nil, fmt.Errorf("outputs: 必须是数组: %w", err)
	}
	if items == nil {
		// "null" 解码成 nil 切片：不接受 null（删除字段走 unset，空列表写 []）。
		return nil, fmt.Errorf("outputs: 不接受 null")
	}
	out := make([]Output, 0, len(items))
	seenID := make(map[string]struct{}, len(items))
	for i, item := range items {
		var o Output
		for key, value := range item {
			switch key {
			case "id":
				if err := json.Unmarshal(value, &o.ID); err != nil {
					return nil, fmt.Errorf("outputs[%d].id 必须是字符串", i)
				}
			case "assetId":
				if err := json.Unmarshal(value, &o.AssetID); err != nil {
					return nil, fmt.Errorf("outputs[%d].assetId 必须是字符串", i)
				}
			case "version":
				if err := json.Unmarshal(value, &o.Version); err != nil {
					return nil, fmt.Errorf("outputs[%d].version 必须是数字", i)
				}
			case "url":
				if err := json.Unmarshal(value, &o.URL); err != nil {
					return nil, fmt.Errorf("outputs[%d].url 必须是字符串", i)
				}
			case "kind":
				if err := json.Unmarshal(value, &o.Kind); err != nil {
					return nil, fmt.Errorf("outputs[%d].kind 必须是字符串", i)
				}
			case "taskId":
				if err := json.Unmarshal(value, &o.TaskID); err != nil {
					return nil, fmt.Errorf("outputs[%d].taskId 必须是字符串", i)
				}
			case "createdAt":
				if err := json.Unmarshal(value, &o.CreatedAt); err != nil {
					return nil, fmt.Errorf("outputs[%d].createdAt 必须是字符串", i)
				}
			case "params":
				if !json.Valid(value) || string(bytes.TrimSpace(value)) == "null" {
					return nil, fmt.Errorf("outputs[%d].params 必须是合法且非 null 的 JSON", i)
				}
				o.Params = append(json.RawMessage(nil), value...)
			default:
				return nil, fmt.Errorf("outputs[%d] 含未知字段 %q", i, key)
			}
		}
		if strings.TrimSpace(o.ID) == "" {
			return nil, fmt.Errorf("outputs[%d].id 不能为空", i)
		}
		if strings.TrimSpace(o.AssetID) == "" {
			return nil, fmt.Errorf("outputs[%d].assetId 不能为空", i)
		}
		if o.Version <= 0 {
			return nil, fmt.Errorf("outputs[%d].version 必须为正整数", i)
		}
		if _, dup := seenID[o.ID]; dup {
			return nil, fmt.Errorf("outputs[%d].id %q 重复", i, o.ID)
		}
		seenID[o.ID] = struct{}{}
		out = append(out, o)
	}
	return out, nil
}
