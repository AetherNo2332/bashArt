package store

import (
	"errors"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/message"
	"yingce/backend/internal/agent/porterror"
	"yingce/backend/internal/repository"
)

// ClassifyMessageError maps persistence sentinels onto the message capability
// errors used by queue admission and the session-control queue hook.
func ClassifyMessageError(err error) error {
	switch {
	case errors.Is(err, repository.ErrActiveTaskLimit):
		return porterror.Classify(message.ErrActiveTaskLimit, err)
	case errors.Is(err, repository.ErrAgentMessageQuestionPending):
		return porterror.Classify(message.ErrAgentMessageQuestionPending, err)
	case errors.Is(err, repository.ErrAgentMessageQueueFull):
		return porterror.Classify(message.ErrAgentMessageQueueFull, err)
	case errors.Is(err, repository.ErrAgentMessageStorageLimit):
		return porterror.Classify(message.ErrAgentMessageStorageLimit, err)
	case errors.Is(err, repository.ErrCloudAgentStaleParent):
		return porterror.Classify(message.ErrCloudAgentStaleParent, err)
	case errors.Is(err, repository.ErrCreationConflict):
		return porterror.Classify(message.ErrCreationConflict, err)
	case errors.Is(err, repository.ErrInsufficientCredits):
		return porterror.Classify(message.ErrInsufficientCredits, err)
	case errors.Is(err, repository.ErrLogicalModelUnavailable):
		return porterror.Classify(message.ErrLogicalModelUnavailable, err)
	case errors.Is(err, gorm.ErrRecordNotFound):
		return porterror.Classify(message.ErrNotFound, err)
	}
	return err
}
