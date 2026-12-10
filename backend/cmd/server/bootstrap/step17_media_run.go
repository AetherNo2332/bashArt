package bootstrap

import (
	"context"
	"errors"
	"sync"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// The root supplies checkpoint callbacks; all other capabilities bind to the
// exact MutateCloudAgent transaction, retaining its notifier and quota hooks.
type step17MediaRunHooks struct {
	Snapshot func(*model.CloudAgentExecution) (mediaflow.Run, error)
	Bind     func(*repository.Repository, *model.CloudAgentExecution) (mediaflow.Transaction, error)
}
type step17MediaRunStore struct {
	repo    *repository.Repository
	storage sync.Locker
	hooks   step17MediaRunHooks
}

func newStep17MediaRunStore(repo *repository.Repository, storage sync.Locker, hooks step17MediaRunHooks) (*step17MediaRunStore, error) {
	if repo == nil || step17MediaNil(storage) || hooks.Snapshot == nil || hooks.Bind == nil {
		return nil, mediaflow.ErrUnavailable
	}
	return &step17MediaRunStore{repo: repo, storage: storage, hooks: hooks}, nil
}
func (s *step17MediaRunStore) ReadRun(userID, runID string) (mediaflow.Run, error) {
	if s == nil || s.repo == nil {
		return mediaflow.Run{}, mediaflow.ErrUnavailable
	}
	run, err := s.repo.CloudAgent(userID, runID)
	if err != nil {
		return mediaflow.Run{}, step17MediaError(s.repo, err)
	}
	return s.hooks.Snapshot(run)
}
func (s *step17MediaRunStore) MutateRun(id mediaflow.Identity, mutate func(mediaflow.Transaction) error) error {
	if s == nil || s.repo == nil || mutate == nil {
		return mediaflow.ErrUnavailable
	}
	s.storage.Lock()
	defer s.storage.Unlock()
	err := s.repo.MutateCloudAgent(id.UserID, id.RunID, id.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		bound, err := s.hooks.Bind(tx, current)
		if err != nil {
			return err
		}
		if step17MediaNil(bound) {
			return mediaflow.ErrUnavailable
		}
		return mutate(bound)
	})
	if errors.Is(err, repository.ErrCreationConflict) {
		return step17Classify(mediaflow.ErrConflict, err)
	}
	return err
}

func (s *step17MediaRunStore) PendingRuns(limit int) ([]mediaflow.Identity, error) {
	if s == nil || s.repo == nil {
		return nil, mediaflow.ErrUnavailable
	}
	rows, err := s.repo.CloudAgentRunsWithPendingGenerations(limit)
	if err != nil {
		return nil, err
	}
	result := make([]mediaflow.Identity, 0, len(rows))
	for _, row := range rows {
		result = append(result, mediaflow.Identity{UserID: row.UserID, RunID: row.ID, Revision: row.Revision})
	}
	return result, nil
}

// Keep cancellation/lifetime registration with the same process-owned registry.
type step17MediaRunner struct {
	start func(string, string, func(context.Context) error) error
}

func (r *step17MediaRunner) Start(userID, runID string, run func(context.Context) error) error {
	if r == nil || r.start == nil || run == nil {
		return mediaflow.ErrUnavailable
	}
	return r.start(userID, runID, run)
}

// The foundation callback receives one current row; it applies compared fields,
// receipts and journal effects before encoding that row in the same transaction.
type step17MediaCheckpointCommit func(*model.CloudAgentExecution, mediaflow.Commit) error

var _ mediaflow.RunStore = (*step17MediaRunStore)(nil)
