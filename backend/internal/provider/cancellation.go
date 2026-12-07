package provider

import "yingce/backend/internal/generation"

// CancellationAction 是上游取消对账后的计费动作。
type CancellationAction int

const (
	// CancellationWait 表示上游仍在处理，继续按退避查询。
	CancellationWait CancellationAction = iota
	// CancellationRefund 表示上游已取消或已失败，应退回积分。
	CancellationRefund
	// CancellationSettle 表示上游在取消确认前已完成，应按完成结算。
	CancellationSettle
)

// CancellationActionFor 把上游取消状态映射为唯一的计费动作；未知状态保持等待。
func CancellationActionFor(outcome generation.CancellationOutcome) CancellationAction {
	switch outcome {
	case generation.CancellationConfirmed, generation.CancellationFailed:
		return CancellationRefund
	case generation.CancellationSucceeded:
		return CancellationSettle
	default:
		return CancellationWait
	}
}
