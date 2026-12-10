package runlife

import "yingce/backend/internal/kernel"

type FailureKind uint8

const (
	ExecutionFailure FailureKind = iota
	ToolAdmissionFailure
	FirstStepAdmissionFailure
)

// Cleanup is optional: tool-admission failure historically preserves the
// existing flag; execution and first-step failure must schedule cleanup.
type FailurePlan struct {
	Status, Message, FailureMessage, DropInterjections, Reason string
	Cleanup                                                    *bool
	ClearApproval, RefundHolding                               bool
}

func PlanFailure(kind FailureKind, message string) FailurePlan {
	plan := FailurePlan{Status: "failed", Message: message, FailureMessage: message}
	switch kind {
	case ToolAdmissionFailure:
		plan.ClearApproval, plan.Reason = true, "tool_admission_failed"
	case FirstStepAdmissionFailure:
		pending := true
		plan.Cleanup = &pending
		plan.FailureMessage = kernel.TruncateRunes(message, 1000)
		plan.RefundHolding, plan.Reason = true, "first_step_admission_failed"
	default:
		pending := true
		plan.Cleanup = &pending
		plan.FailureMessage = kernel.TruncateRunes(message, 1000)
		plan.DropInterjections = "本轮已结束：" + kernel.TruncateRunes(message, 120)
	}
	return plan
}

// Bound to the caller's existing CAS transaction. Refund failure prevents any
// terminal write. Apply writes only the explicit transition fields; Save is
// the unique host checkpoint codec, never a second persistence path.
type FailurePorts struct {
	RefundHolding func() error
	Apply         func(FailurePlan) error
	Save          func() error
}

func CommitFailure(plan FailurePlan, p FailurePorts) error {
	if p.Apply == nil || p.Save == nil || plan.RefundHolding && p.RefundHolding == nil {
		return ErrUnavailable
	}
	if plan.RefundHolding {
		if err := p.RefundHolding(); err != nil {
			return err
		}
	}
	if err := p.Apply(plan); err != nil {
		return err
	}
	return p.Save()
}
