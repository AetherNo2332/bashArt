package runtime

import (
	"errors"
	"strings"
)

const HoldingOperation = "cloud_agent_holding"

var ErrHoldingMissing = errors.New("Agent runtime first-step holding task is missing")
var ErrHoldingIdentity = errors.New("Agent runtime first-step holding task does not belong to this run")
var ErrHoldingPort = errors.New("Agent holding task port unavailable")

type holdingMissingError struct{ cause error }

func (e holdingMissingError) Error() string   { return ErrHoldingMissing.Error() }
func (e holdingMissingError) Unwrap() []error { return []error{ErrHoldingMissing, e.cause} }

type HoldingTaskIdentity struct{ ID, Operation string }
type HoldingTaskPorts struct {
	Read    func(string) (HoldingTaskIdentity, error)
	Missing func(error) bool
}

func RequireHoldingTask(runID, placeholderID string, p HoldingTaskPorts) error {
	if strings.TrimSpace(placeholderID) == "" {
		return ErrHoldingMissing
	}
	if p.Read == nil || p.Missing == nil {
		return ErrHoldingPort
	}
	task, err := p.Read(placeholderID)
	if err != nil {
		if p.Missing(err) {
			return holdingMissingError{cause: err}
		}
		return err
	}
	if task.ID != runID || task.Operation != HoldingOperation {
		return ErrHoldingIdentity
	}
	return nil
}

// The host supplies sentinel identities, including wrapped causes; the owner
// owns the priority and user-facing classification without repository imports.
type AdmissionCauses struct{ ActiveTaskLimit, InsufficientCredits, LogicalModelUnavailable error }

func FirstStepAdmissionMessage(cause error, identities AdmissionCauses, safe func(error) string) string {
	switch {
	case identities.ActiveTaskLimit != nil && errors.Is(cause, identities.ActiveTaskLimit):
		return "同时排队或运行的任务太多，请等待已有任务完成"
	case identities.InsufficientCredits != nil && errors.Is(cause, identities.InsufficientCredits):
		return "积分不足，请先使用兑换码充值"
	case identities.LogicalModelUnavailable != nil && errors.Is(cause, identities.LogicalModelUnavailable):
		return "所选模型已停用、归档或配置已更新，请重新选择"
	}
	if safe == nil {
		return "Agent 执行中断，请重新发送消息"
	}
	return safe(cause)
}
