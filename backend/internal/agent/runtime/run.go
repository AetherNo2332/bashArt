package runtime

import "strings"

const (
	// ContractVersionFirstStep 是"运行已创建、首个模型步尚未执行"阶段的合同版本。
	ContractVersionFirstStep = 2
	// PhaseAwaitingFirstStep 是版本 2 运行在 new run 之后、首个模型步之前的唯一合法阶段。
	PhaseAwaitingFirstStep = "awaiting_first_step"
)

// RunStatus 是持久化运行状态的纯字符串集合；具体列值由 model 层拥有，
// 这里只提供调度与展示共用的判据。
const (
	StatusCompleted = "completed"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
	StatusRejected  = "rejected"
)

// FirstStepContract 是首个模型步之前的不可变合同字段。
//
// 只有这个阶段允许 TaskIDs 为空，也只有它必须带占位任务：占位任务承载本轮报价预留，
// worker 永不领取，但它的身份让检查点、计费与恢复都能定位本轮。
type FirstStepContract struct {
	ContractVersion   int
	Phase             string
	PlaceholderTaskID string
}

// NewFirstStepContract 为给定占位任务生成首步合同。
func NewFirstStepContract(placeholderTaskID string) FirstStepContract {
	return FirstStepContract{
		ContractVersion:   ContractVersionFirstStep,
		Phase:             PhaseAwaitingFirstStep,
		PlaceholderTaskID: strings.TrimSpace(placeholderTaskID),
	}
}

// Valid 要求版本、阶段与占位任务都成立；空占位任务必须被拒绝，不能让运行在没有
// 报价预留身份的情况下进入首步。
func (c FirstStepContract) Valid() bool {
	return c.ContractVersion == ContractVersionFirstStep &&
		c.Phase == PhaseAwaitingFirstStep &&
		c.PlaceholderTaskID != ""
}

// TerminalStatus 判断运行是否已进入不可再调度的终态。
func TerminalStatus(status string) bool {
	switch status {
	case StatusCompleted, StatusFailed, StatusCancelled, StatusRejected:
		return true
	default:
		return false
	}
}
