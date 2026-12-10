package runtime

import (
	"encoding/json"

	"yingce/backend/internal/model"
)

// UsageTaskStore is the narrow read capability usage accounting needs. The
// composition root keeps ownership checks and transaction scope.
type UsageTaskStore interface {
	TaskForUser(userID, id string) (*model.Task, error)
	APICallLogUsageForTask(userID, taskID string) (model.ApiCallLog, bool, error)
}

type taskUsagePort struct {
	store  UsageTaskStore
	userID string
}

// NewTaskUsagePort binds a store to one user without hiding the read-only
// contract from the usage owner.
func NewTaskUsagePort(store UsageTaskStore, userID string) UsagePort {
	return taskUsagePort{store: store, userID: userID}
}

func (p taskUsagePort) TaskRoute(taskID string) (string, string, bool) {
	if p.store == nil {
		return "", "", false
	}
	task, err := p.store.TaskForUser(p.userID, taskID)
	if err != nil || task == nil || task.Status != model.TaskStatusSucceeded {
		return "", "", false
	}
	var input struct {
		Config struct {
			Model     string `json:"model"`
			ChannelID string `json:"channelId"`
		} `json:"config"`
	}
	if json.Unmarshal([]byte(task.InputJSON), &input) != nil {
		return "", "", false
	}
	return input.Config.Model, input.Config.ChannelID, true
}

func (p taskUsagePort) TaskUsage(taskID string) (UsageFact, bool) {
	if p.store == nil {
		return UsageFact{}, false
	}
	log, ok, err := p.store.APICallLogUsageForTask(p.userID, taskID)
	if err != nil || !ok {
		return UsageFact{}, false
	}
	return UsageFact{Model: log.Model, ChannelID: log.ChannelID, InputTokens: log.InputTokens, CachedTokens: log.CachedTokens, OutputTokens: log.OutputTokens}, true
}
