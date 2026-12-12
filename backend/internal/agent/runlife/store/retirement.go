package store

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Retirement adapts repository persistence to the runlife retirement port
// without keeping a Host: candidates read the repository directly and control
// writes go through the shared ControlMutator.
type Retirement struct {
	Repo         *repository.Repository
	Control      ControlMutator
	Append       func(*model.CloudAgentExecution) error
	ConflictFunc func(error) bool
}

func NewRetirement(repo *repository.Repository, codec ControlCodec, appendEvent func(*model.CloudAgentExecution) error, conflict func(error) bool) Retirement {
	return Retirement{Repo: repo, Control: ControlMutator{Repo: repo, Codec: codec}, Append: appendEvent, ConflictFunc: conflict}
}

var _ runlife.RetirementStore = Retirement{}

// RetirementOwner adds the caller-consumed sweep entrypoint; the minimal
// runlife.RetirementStore stays free of the high-level sweep operation.
type RetirementOwner interface {
	runlife.RetirementStore
	Sweep(context.Context) (int, error)
}

var _ RetirementOwner = Retirement{}

func (r Retirement) RetiredCandidates(after string, limit int) ([]runlife.RetiredCandidate[*model.CloudAgentExecution], error) {
	if r.Repo == nil {
		return nil, runlife.ErrUnavailable
	}
	rows, err := r.Repo.RetiredSubagentCandidates(after, limit)
	if err != nil {
		return nil, err
	}
	result := make([]runlife.RetiredCandidate[*model.CloudAgentExecution], 0, len(rows))
	for index := range rows {
		row := &rows[index]
		result = append(result, runlife.RetiredCandidate[*model.CloudAgentExecution]{ID: row.ID, WaitKind: row.WaitKind, LegacyFamily: row.LegacyFamily, Checkpoint: json.RawMessage(row.StateJSON), Value: &row.CloudAgentExecution})
	}
	return result, nil
}

func (r Retirement) MutateRetired(userID, runID string, revision int64, mutate func(*model.CloudAgentExecution) error) error {
	return r.Control.MutateControl(userID, runID, revision, mutate)
}

func (r Retirement) AppendRetiredEvent(run *model.CloudAgentExecution) error {
	if r.Append == nil {
		return runlife.ErrUnavailable
	}
	return r.Append(run)
}

func (r Retirement) Conflict(err error) bool { return r.ConflictFunc != nil && r.ConflictFunc(err) }

func (r Retirement) Sweep(ctx context.Context) (int, error) { return runlife.SweepRetiredRuns(ctx, r) }
