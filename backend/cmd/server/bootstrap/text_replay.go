package bootstrap

import (
	"yingce/backend/internal/repository"
	"yingce/backend/internal/repository/taskstore"
	replay "yingce/backend/internal/task/application"
)

// textReplayError is still constructed by the Gemini cache store; the text
// replay mapping now lives in taskstore. Remove this wrapper when that adapter
// moves to taskstore.WrapError.
type textReplayError struct{ cause, semantic error }

func (e textReplayError) Error() string        { return e.cause.Error() }
func (e textReplayError) Unwrap() error        { return e.cause }
func (e textReplayError) Is(target error) bool { return target == e.semantic }

func newTextReplay(repo *repository.Repository, effects replay.ReplayEffects) (*replay.ReplayService, error) {
	if repo == nil {
		return nil, replay.ErrReplayUnavailable
	}
	return replay.NewReplayService(replay.ReplayDependencies{Store: taskstore.NewTextReplayStore(repo), Cache: taskstore.NewTextReplayCache(), Effects: effects})
}
