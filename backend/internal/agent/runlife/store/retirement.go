package store

import (
	"context"

	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/model"
)

// Retirement adapts the composition root's persistence callbacks to the
// runlife retirement port without keeping a Host or repository field itself.
type Retirement struct {
	Candidates   func(after string, limit int) ([]runlife.RetiredCandidate[*model.CloudAgentExecution], error)
	Mutate       func(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error
	Append       func(run *model.CloudAgentExecution) error
	ConflictFunc func(error) bool
}

var _ runlife.RetirementStore = Retirement{}

func (r Retirement) RetiredCandidates(after string, limit int) ([]runlife.RetiredCandidate[*model.CloudAgentExecution], error) {
	if r.Candidates == nil {
		return nil, runlife.ErrUnavailable
	}
	return r.Candidates(after, limit)
}

func (r Retirement) MutateRetired(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	if r.Mutate == nil {
		return runlife.ErrUnavailable
	}
	return r.Mutate(userID, runID, revision, mutate)
}

func (r Retirement) AppendRetiredEvent(run *model.CloudAgentExecution) error {
	if r.Append == nil {
		return runlife.ErrUnavailable
	}
	return r.Append(run)
}

func (r Retirement) Conflict(err error) bool { return r.ConflictFunc != nil && r.ConflictFunc(err) }

func (r Retirement) Sweep(ctx context.Context) (int, error) { return runlife.SweepRetiredRuns(ctx, r) }
