package store

import (
	"errors"

	"gorm.io/gorm"

	"yingce/backend/internal/agent/stream"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// StreamCodec projects one host checkpoint into a stream draft and commits a
// planned delta. The codec keeps the host state shape out of this package.
type StreamCodec interface {
	Update(*model.CloudAgentExecution, func(stream.Draft) stream.Delta) error
}

// StreamStore binds the stream owner's bounded append/retry loop to the run
// repository. It holds no Host and never imports bootstrap.
type StreamStore struct {
	Repo  *repository.Repository
	Codec StreamCodec
}

var _ stream.Port = StreamStore{}

func (s StreamStore) ActiveRun(userID, taskID string) (stream.Run, error) {
	if s.Repo == nil {
		return stream.Run{}, stream.ErrUnavailable
	}
	run, err := s.Repo.CloudAgentForActiveTask(userID, taskID)
	if err != nil {
		return stream.Run{}, err
	}
	return stream.Run{UserID: run.UserID, ID: run.ID, Status: run.Status, Revision: run.Revision}, nil
}

func (s StreamStore) Update(run stream.Run, plan func(stream.Draft) stream.Delta) error {
	if s.Repo == nil || s.Codec == nil {
		return stream.ErrUnavailable
	}
	return s.Repo.MutateCloudAgent(run.UserID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return s.Codec.Update(current, plan)
	})
}

func (StreamStore) Missing(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

func (StreamStore) Conflict(err error) bool { return errors.Is(err, repository.ErrCreationConflict) }

func (StreamStore) ConflictError() error { return repository.ErrCreationConflict }
