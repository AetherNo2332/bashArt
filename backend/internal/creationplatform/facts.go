package creationplatform

import "time"

// TaskState 是任务执行状态在合同内的规范取值。适配层负责把持久化状态映射到这里，
// 执行、资源与费用的投影规则只依赖规范值，不再重复解释数据库枚举。
type TaskState string

const (
	TaskStateQueued    TaskState = "queued"
	TaskStateRunning   TaskState = "running"
	TaskStateSucceeded TaskState = "succeeded"
	TaskStateFailed    TaskState = "failed"
	TaskStateCancelled TaskState = "cancelled"
	TaskStateUncertain TaskState = "uncertain"
	// TaskStateUnknown 保留给未识别的状态：按进行中处理，不能当作成功或失败。
	TaskStateUnknown TaskState = "unknown"
)

// BillingOrderState 是费用订单状态在合同内的规范取值；空值表示没有订单或状态未知。
type BillingOrderState string

const (
	BillingOrderReserved  BillingOrderState = "reserved"
	BillingOrderRunning   BillingOrderState = "running"
	BillingOrderSettled   BillingOrderState = "settled"
	BillingOrderRefunded  BillingOrderState = "refunded"
	BillingOrderUncertain BillingOrderState = "uncertain"
	BillingOrderUnknown   BillingOrderState = ""
)

// SubmissionFacts 是幂等提交记录中与合同投影相关的事实；Business 已解码。
type SubmissionFacts struct {
	TaskID                string
	Fingerprint           string
	Capability            Capability
	Business              BusinessRef
	MaxChargeSet          bool
	MaxChargeMicrocredits int64
}

// BillingFacts 是费用订单的只读事实；金额为整数微积分。
type BillingFacts struct {
	State                BillingOrderState
	AmountMicrocredits   int64
	ActualMicrocredits   int64
	RefundedMicrocredits int64
}

// TaskFacts 是任务行中与合同投影相关的事实。Result 与 ErrorMessage 由适配层按
// 既有脱敏与文本提取规则准备，本包只做状态与动作判定。
type TaskFacts struct {
	TaskID                   string
	State                    TaskState
	Stage                    string
	Progress                 int
	MediaRecoveryPending     bool
	MediaStageCompleted      bool
	UpstreamSubmitted        bool
	ProviderCancelRequested  bool
	ContentModerationFailure bool
	ErrorMessage             string
	Result                   *GenerationResult
	BillingOrderID           string
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// mediaDelivering：恢复检查点在上游成功后写入，只有 media_stage=completed 才算交付完成。
func (f TaskFacts) mediaDelivering() bool {
	return f.MediaRecoveryPending && !f.MediaStageCompleted
}

// ExecutionFor 把执行状态投影为合同状态；交付中的任务执行已成功，进度由资源状态表达。
func ExecutionFor(facts TaskFacts) ExecutionState {
	switch facts.State {
	case TaskStateQueued:
		return ExecutionQueued
	case TaskStateRunning:
		if facts.mediaDelivering() {
			return ExecutionSucceeded
		}
		return ExecutionRunning
	case TaskStateSucceeded:
		return ExecutionSucceeded
	case TaskStateCancelled:
		return ExecutionCancelled
	case TaskStateUncertain:
		return ExecutionUncertain
	case TaskStateFailed:
		// 恢复检查点只在上游成功后写入：任务失败是交付失败，不是生成失败。
		if facts.mediaDelivering() {
			return ExecutionSucceeded
		}
		return ExecutionFailed
	default:
		return ExecutionRunning
	}
}

// ResourcesFor 把交付事实投影为资源状态，与执行状态分开推导。
func ResourcesFor(facts TaskFacts, execution ExecutionState) ResourceState {
	switch {
	case facts.mediaDelivering() && facts.State == TaskStateFailed:
		return ResourcesFailed
	case facts.mediaDelivering():
		return ResourcesDelivering
	case execution == ExecutionSucceeded && facts.Result != nil && len(facts.Result.Resources) > 0:
		return ResourcesReady
	}
	return ResourcesNone
}

// BillingSummaryFor 区分冻结与实收：实收只在 settled 时给出，未知不填 0。
func BillingSummaryFor(submission SubmissionFacts, order *BillingFacts) BillingSummary {
	summary := BillingSummary{Status: BillingFree}
	if submission.MaxChargeSet {
		limit := submission.MaxChargeMicrocredits
		summary.AuthorizedMaxMicrocredits = &limit
	}
	if order == nil {
		return summary
	}
	summary.ReservedMicrocredits = order.AmountMicrocredits
	summary.RefundedMicrocredits = order.RefundedMicrocredits
	switch order.State {
	case BillingOrderReserved:
		summary.Status = BillingReserved
	case BillingOrderRunning:
		summary.Status = BillingRunning
	case BillingOrderSettled:
		summary.Status = BillingSettled
		charged := order.ActualMicrocredits
		summary.ChargedMicrocredits = &charged
	case BillingOrderRefunded:
		summary.Status = BillingRefunded
	default:
		// uncertain 及未来的未知状态都按待核对处理：实收保持未知，不能填 0。
		summary.Status = BillingPendingReview
	}
	return summary
}

// ActionsFor 只列出服务端此刻会接受的操作；规则与取消、重试和媒体恢复入口一致。
func ActionsFor(facts TaskFacts, snapshot TaskSnapshot) []Action {
	actions := []Action{}
	switch facts.State {
	case TaskStateQueued, TaskStateRunning:
		if !facts.UpstreamSubmitted {
			actions = append(actions, ActionCancel)
		}
	case TaskStateFailed, TaskStateCancelled:
		switch {
		case snapshot.Resources == ResourcesFailed:
			if facts.State == TaskStateFailed && snapshot.Billing.Status != BillingRefunded {
				actions = append(actions, ActionRecoverMedia)
			}
		case snapshot.Billing.Status == BillingPendingReview,
			facts.ProviderCancelRequested,
			facts.ContentModerationFailure:
		default:
			actions = append(actions, ActionRetry)
		}
	}
	return actions
}

// SnapshotFor 把提交记录、任务事实与费用订单组合为完整快照。执行、资源与费用三者互不推导。
func SnapshotFor(submission SubmissionFacts, facts TaskFacts, order *BillingFacts, revision int64) TaskSnapshot {
	snapshot := TaskSnapshot{
		ContractVersion: ContractVersion, TaskID: facts.TaskID, Revision: revision,
		Capability: submission.Capability, Execution: ExecutionFor(facts),
		Stage: facts.Stage, Progress: facts.Progress, Billing: BillingSummaryFor(submission, order),
		Business: submission.Business, Actions: []Action{},
		CreatedAt: facts.CreatedAt, UpdatedAt: facts.UpdatedAt,
	}
	snapshot.Resources = ResourcesFor(facts, snapshot.Execution)
	if snapshot.Execution == ExecutionSucceeded {
		snapshot.Result = facts.Result
	}
	if facts.State == TaskStateFailed || facts.State == TaskStateCancelled {
		snapshot.Error = taskError(facts, snapshot)
	}
	snapshot.Actions = ActionsFor(facts, snapshot)
	return snapshot
}

// taskError 按失败类别选择稳定错误码；ErrorMessage 已由适配层脱敏。
func taskError(facts TaskFacts, snapshot TaskSnapshot) *Error {
	code := CodeInternal
	switch {
	case snapshot.Execution == ExecutionCancelled:
		code = CodeActionNotAllowed
	case snapshot.Resources == ResourcesFailed:
		code = CodeMediaDeliveryFailed
	case snapshot.Billing.Status == BillingPendingReview:
		code = CodeBillingPendingReview
	}
	err := NewError(code, facts.ErrorMessage)
	err.TaskID = facts.TaskID
	if code == CodeInternal {
		err.Retryable = false
	}
	return err
}

// EventFacts 是持久化任务事件中与合同投影相关的事实。
type EventFacts struct {
	Position             int64
	TaskID               string
	Type                 EventType
	State                TaskState
	MediaRecoveryPending bool
	MediaStageCompleted  bool
	HasResources         bool
	Billing              BillingOrderState
	OccurredAt           time.Time
}

// TaskEventFor 用与快照相同的映射把事件记录的原始状态转换为合同状态。
func TaskEventFor(facts EventFacts) TaskEvent {
	task := TaskFacts{
		State: facts.State, MediaRecoveryPending: facts.MediaRecoveryPending,
		MediaStageCompleted: facts.MediaStageCompleted,
	}
	execution := ExecutionFor(task)
	resources := ResourcesNone
	switch {
	case task.mediaDelivering() && task.State == TaskStateFailed:
		resources = ResourcesFailed
	case task.mediaDelivering():
		resources = ResourcesDelivering
	case execution == ExecutionSucceeded && facts.HasResources:
		resources = ResourcesReady
	}
	billing := BillingFree
	if facts.Billing != BillingOrderUnknown {
		billing = BillingSummaryFor(SubmissionFacts{}, &BillingFacts{State: facts.Billing}).Status
	}
	return TaskEvent{
		ID: facts.Position, TaskID: facts.TaskID, Revision: facts.Position, Type: facts.Type,
		Execution: execution, Resources: resources, Billing: billing, OccurredAt: facts.OccurredAt,
	}
}
