package taskruntime

import (
	"yingce/backend/internal/generation"
)

// GenerationBilling adapts the task billing coordinator to the generation
// billing port. Empty provider request IDs preserve the existing task-level
// settlement contract and the coordinator keeps ordering.
type GenerationBilling struct {
	Coordinator *BillingCoordinator
}

func (b GenerationBilling) MarkBillingUncertain(taskID, reason string) error {
	if b.Coordinator == nil {
		return generation.ErrExecutionUnavailable
	}
	return b.Coordinator.MarkBillingUncertain(taskID, reason)
}

func (b GenerationBilling) Settle(taskID string) error {
	if b.Coordinator == nil {
		return generation.ErrExecutionUnavailable
	}
	return b.Coordinator.SettleBilling(taskID, "")
}

func (b GenerationBilling) Refund(taskID, reason string) error {
	if b.Coordinator == nil {
		return generation.ErrExecutionUnavailable
	}
	return b.Coordinator.RefundBilling(taskID, reason)
}

func (b GenerationBilling) RestoreRefunded(taskID, reason string) error {
	if b.Coordinator == nil {
		return generation.ErrExecutionUnavailable
	}
	return b.Coordinator.RestoreRefundedBilling(taskID, reason)
}

var _ generation.BillingHooks = GenerationBilling{}
