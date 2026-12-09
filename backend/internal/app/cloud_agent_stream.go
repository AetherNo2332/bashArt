package app

import (
	"errors"
	"unicode/utf8"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/text"
	"yingce/backend/internal/repository"
)

// Publish upstream deltas to the same durable, revisioned transcript used by
// Agent SSE/replay. Each flush re-reads state; never overwrite a scheduler's
// checkpoint with the snapshot from when the model request started.
func newCloudAgentStreamPublisher(s *Service, userID, taskID, kind string) *text.Publisher {
	appendDelta := func(delta string) error {
		if delta == "" {
			return nil
		}
		for attempt := 0; attempt < 3; attempt++ {
			run, err := s.repo.CloudAgentForActiveTask(userID, taskID)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			err = s.repo.MutateCloudAgent(userID, run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
				state, err := cloudAgentDecode(current)
				if err != nil {
					return err
				}
				if state.ActiveTaskID != taskID || (current.Status != "running" && current.Status != "queued") {
					return nil
				}
				persisted := delta
				if kind == "assistant_delta" {
					// Use the draft protected by this revision, including deltas
					// from another publisher or a resumed worker. A local count
					// becomes stale even when the revision retry itself succeeds.
					remaining := 32000 - len(state.ActiveTextDraft)
					if remaining <= 0 {
						return nil
					}
					if len([]byte(persisted)) > remaining {
						persisted = persisted[:remaining]
						for !utf8.ValidString(persisted) {
							persisted = persisted[:len(persisted)-1]
						}
					}
				}
				if persisted == "" {
					return nil
				}
				messageID := taskID
				if kind == "reasoning_delta" {
					messageID += ":reasoning"
				}
				state.event(run.ID, kind, map[string]any{"messageId": messageID, "text": persisted})
				if kind == "assistant_delta" {
					state.ActiveTextDraft += persisted
				}
				return cloudAgentSave(current, &state)
			})
			if errors.Is(err, repository.ErrCreationConflict) {
				continue
			}
			return err
		}
		return repository.ErrCreationConflict
	}
	return text.NewPublisher(text.PublisherOptions{Append: appendDelta, Warn: func(err error) {
		_ = s.ProjectLog(userID, taskID, "warn", "文本流持久化已降级", err.Error())
	}})
}
