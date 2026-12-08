// Package agentreceipt 是 internal/agent/receipt 的兼容门面。
//
// 回执契约实现已迁入 internal/agent/receipt；本包只保留旧导入面的类型别名、
// 常量与单 return 转发，以及必须认识 canvascommand/execute 具体类型的 canvas
// 回执适配器。新代码应直接使用 internal/agent/receipt。
package agentreceipt

import "yingce/backend/internal/agent/receipt"

// Family 是工具的语义族；族决定成功/失败回执的最小形态。
type Family = receipt.Family

const (
	// FamilyUnchanged 保留既有回执。
	FamilyUnchanged = receipt.FamilyUnchanged
	// FamilyWrite 是简单写 CRUD。
	FamilyWrite = receipt.FamilyWrite
	// FamilyCompound 是复合命令。
	FamilyCompound = receipt.FamilyCompound
)

// Projector 是把一条结果投影成模型视界的规则。
type Projector = receipt.Projector

// Registry 是全部投影规则的委托注册表。
type Registry = receipt.Registry

// NewRegistry 按顺序装配投影规则。
func NewRegistry(projectors ...Projector) *Registry {
	return receipt.NewRegistry(projectors...)
}

// DefaultRegistry 保留旧行为：在通用回执契约上装配 canvas 字段信封投影。
func DefaultRegistry() *Registry {
	return NewRegistry(NewReceiptProjector())
}

// Classify 返回工具所属回执族。
func Classify(toolName string) Family {
	return receipt.Classify(toolName)
}

// ErrorText 从回执里取已脱敏的短错误。
func ErrorText(value any) string {
	return receipt.ErrorText(value)
}

// MinimalDone 只保留"已执行"与后续必须引用的最小 ID 白名单。
func MinimalDone(value any) map[string]any {
	return writeDoneMap(receipt.MinimalDone(value))
}

// FirstErrorStep 在逐步回执里找第一条失败。
func FirstErrorStep(steps any) (int, string, bool) {
	return receipt.FirstErrorStep(steps)
}

// writeDoneMap 把通用最小回执恢复成旧包面向模型的 map 形态。
func writeDoneMap(done receipt.WriteDone) map[string]any {
	out := map[string]any{"done": true}
	for _, field := range done.Fields() {
		out[field.Key] = field.ID
	}
	if len(done.NodeIDs) > 0 {
		out["nodeIds"] = done.NodeIDs
	}
	return out
}
