package agentadapter

import (
	"errors"
	"strings"
)

// ErrProjectionInvalid 表示投影身份不完整；这类事件不能落库，否则重放无法去重。
var ErrProjectionInvalid = errors.New("画布 Agent 投影：缺少画布、调用或稳定 op 身份")

// Key 是投影幂等键：同一画布内 CallID + OpID 稳定，重放必须命中同一键。
// 不把 Revision 放进去：修订是执行结果，不是操作身份。
func (p CommandProjection) Key() string {
	return strings.Join([]string{p.CanvasID, p.CallID, p.OpID}, "\x00")
}

// Validate 检查投影身份是否完整；RunID / Operation / NodeID 允许为空，
// 但画布、调用与稳定 op 三者缺一不可。
func (p CommandProjection) Validate() error {
	if strings.TrimSpace(p.CanvasID) == "" || strings.TrimSpace(p.CallID) == "" || strings.TrimSpace(p.OpID) == "" {
		return ErrProjectionInvalid
	}
	return nil
}

// UniqueProjections 按 Key 稳定去重，只保留第一次出现：调用方拿到的列表对同一
// 操作至多一项，重放和批内重复不会产生第二条投影。
func UniqueProjections(values []CommandProjection) []CommandProjection {
	seen := make(map[string]bool, len(values))
	out := make([]CommandProjection, 0, len(values))
	for _, value := range values {
		key := value.Key()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, value)
	}
	return out
}
