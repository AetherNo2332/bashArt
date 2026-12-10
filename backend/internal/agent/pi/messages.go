package pi

import (
	"encoding/json"

	"yingce/backend/internal/model"
)

// Messages selects persisted Pi messages in transcript order. Legacy transcript
// records belong to other engines and must not be replayed by the worker.
func Messages(transcript []model.CloudAgentMessageRecord) []json.RawMessage {
	messages := make([]json.RawMessage, 0)
	for _, record := range transcript {
		if record.Kind == "pi" {
			messages = append(messages, json.RawMessage(record.MessageJSON))
		}
	}
	return messages
}

// MessageTaskID ties an assistant event to its model task, falling back to the
// run when the checkpoint has no task binding.
func MessageTaskID(input MessageCheckpoint, runID string) string {
	if input.TaskID != "" {
		return input.TaskID
	}
	return runID
}
