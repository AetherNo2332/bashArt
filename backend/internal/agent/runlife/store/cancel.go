package store

import (
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/agent/runlife"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// CancelLoader resolves the control-plane row, falling back to a legacy root
// task before ensuring its durable execution row exists.
type CancelLoader struct {
	Repo      *repository.Repository
	Operation string
	Ensure    func(userID, id string) error
}

func (l CancelLoader) Load(userID, id string) (*model.CloudAgentExecution, error) {
	if l.Repo == nil {
		return nil, runlife.ErrUnavailable
	}
	run, err := l.Repo.CloudAgent(userID, id)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return run, err
	}
	task, taskErr := l.Repo.TaskForUser(userID, id)
	if errors.Is(taskErr, gorm.ErrRecordNotFound) {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	if taskErr != nil {
		return nil, taskErr
	}
	if task.Operation != l.Operation {
		return nil, kernel.NotFound("Agent 运行不存在")
	}
	if l.Ensure == nil {
		return nil, runlife.ErrUnavailable
	}
	if err := l.Ensure(userID, id); err != nil {
		return nil, err
	}
	return l.Repo.CloudAgent(userID, id)
}

// CancelPersist binds cancellation to one row CAS. Decode happens before the
// transaction exactly like the legacy path, so a damaged checkpoint still
// commits the terminal row and cleanup flag without a cancellation event.
type CancelPersist[T any] struct {
	Repo     *repository.Repository
	UserID   string
	RunID    string
	Run      *model.CloudAgentExecution
	Decode   func(*model.CloudAgentExecution) (T, error)
	Apply    func(*model.CloudAgentExecution, *T)
	Event    func(*model.CloudAgentExecution, *T) error
	Log      func(string, ...any)
	Conflict func(error) bool
}

func PersistCancellation[T any](p CancelPersist[T]) error {
	if p.Repo == nil || p.Run == nil || p.Decode == nil || p.Apply == nil || p.Event == nil || p.Log == nil || p.Conflict == nil {
		return runlife.ErrUnavailable
	}
	state, decodeErr := p.Decode(p.Run)
	return runlife.PersistCancellation(func() error {
		return p.Repo.MutateCloudAgent(p.UserID, p.RunID, p.Run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
			firstCancellation := current.Status != "cancelled"
			current.Status = "cancelled"
			current.CleanupPending = true
			if decodeErr != nil {
				p.Log("[cloud-agent] cancellation event unavailable for run %s: invalid transcript", p.RunID)
				return nil
			}
			p.Apply(current, &state)
			if !firstCancellation {
				return nil
			}
			if err := p.Event(current, &state); err != nil {
				p.Log("[cloud-agent] cancellation event unavailable for run %s: checkpoint rejected", p.RunID)
			}
			return nil
		})
	}, func() (*model.CloudAgentExecution, error) { return p.Repo.CloudAgent(p.UserID, p.RunID) }, func(current *model.CloudAgentExecution) bool { return current.Status == "cancelled" }, p.Conflict)
}
