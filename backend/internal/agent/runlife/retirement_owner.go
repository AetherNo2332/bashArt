package runlife

import (
	"context"
	"yingce/backend/internal/model"
)

// RetirementStore is the persistence port for legacy subagent retirement.
// MutateRetired keeps the host CAS revision, legacy checkpoint upgrade and
// creation-conflict semantics; AppendEvent projects through the run journal.
type RetirementStore interface {
	RetiredCandidates(after string, limit int) ([]RetiredCandidate[*model.CloudAgentExecution], error)
	MutateRetired(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error
	AppendEvent(run *model.CloudAgentExecution, kind string, payload map[string]any) error
	Conflict(error) bool
}

// StopRetiredRun preserves the legacy retirement write: terminal rows stay
// untouched, otherwise the run fails with durable cleanup and the same event.
func StopRetiredRun(store RetirementStore, run *model.CloudAgentExecution) error {
	if unavailableLifecyclePort(store) || run == nil {
		return ErrUnavailable
	}
	return store.MutateRetired(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution) error {
		if !RetireStatus(current.Status) {
			return nil
		}
		current.Status = "failed"
		current.FailureMessage = RetiredMessage
		current.CleanupPending = true
		current.NextRecoveryAt = nil
		current.RecoveryStatus = "exhausted"
		return store.AppendEvent(current, "run_failed", map[string]any{"reason": RetiredReason, "text": RetiredMessage})
	})
}

// SweepRetiredRuns keeps the legacy scan: bounded candidates, progress after
// the last candidate ID, conflicts skipped and context cancellation honored.
func SweepRetiredRuns(ctx context.Context, store RetirementStore) (int, error) {
	if unavailableLifecyclePort(store) {
		return 0, ErrUnavailable
	}
	return SweepRetired(ctx, Retirement[*model.CloudAgentExecution]{
		Candidates: store.RetiredCandidates,
		Stop:       func(run *model.CloudAgentExecution) error { return StopRetiredRun(store, run) },
		Conflict:   store.Conflict,
	})
}
