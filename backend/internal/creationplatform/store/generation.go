package store

import (
	"errors"

	"gorm.io/gorm"
	cp "yingce/backend/internal/creationplatform"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Generation reads the generation inputs that remain owned by repository rows.
type Generation struct{ repo *repository.Repository }

var _ cpapp.GenerationStore = (*Generation)(nil)

func NewGeneration(repo *repository.Repository) *Generation { return &Generation{repo: repo} }

func (s *Generation) PlatformPriceSignature(task *model.Task, channelID, modelKey string) (string, error) {
	return s.repo.PlatformPriceSignature(task, channelID, modelKey)
}

func (s *Generation) TaskForUser(userID, id string) (*model.Task, error) {
	return s.repo.TaskForUser(userID, id)
}

func (s *Generation) PlatformSubmissionForTask(user, id string) (*model.PlatformSubmission, error) {
	value, err := s.repo.PlatformSubmissionForTask(user, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, cp.ErrReferenceNotFound
	}
	return value, Error(err)
}
