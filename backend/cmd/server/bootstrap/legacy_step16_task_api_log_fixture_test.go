package bootstrap

import (
	"encoding/json"
	"strconv"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/transport"
	taskmod "yingce/backend/internal/task"
)

// Supply the same persisted metadata projection as cmd's generation runtime.
// The terminal adapter retains the real deduplication and recording path.
func step16FailedAttemptOptionsForTest(svc *Host) legacyFixtureStep16TaskTerminalOptions {
	return legacyFixtureStep16TaskTerminalOptions{Repository: svc.repo, Service: svc, Metadata: func(task model.Task) generation.ExecutionMetadata {
		metadata := generation.ExecutionMetadata{Task: &task, UserID: task.UserID, TaskID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, BillingOrderID: task.BillingOrderID, Capability: taskmod.CapabilityFromTaskType(task.Type), Operation: task.Operation, Model: task.Model, ProviderRequestID: task.ProviderRequestID}
		if task.BillingOrderID != "" {
			if order, err := svc.repo.BillingOrder(task.BillingOrderID); err == nil {
				metadata.BillingMode = order.BillingMode
			}
		}
		var input struct {
			Mode   string            `json:"mode"`
			Config generation.Config `json:"config"`
		}
		if json.Unmarshal([]byte(task.InputJSON), &input) == nil {
			metadata.ChannelID = kernel.FirstNonEmpty(input.Config.ChannelID, transport.SystemChannelIDFromBaseURL(input.Config.BaseURL))
			metadata.Model = kernel.FirstNonEmpty(input.Config.ChannelModelKey, input.Config.Model, metadata.Model)
			metadata.VideoSeconds, _ = strconv.Atoi(input.Config.VideoSeconds)
			if normalized := analytics.NormalizeCapability(input.Mode); normalized != "" {
				metadata.Capability = normalized
			}
			if metadata.ChannelID != "" {
				if ch, err := svc.repo.SystemChannel(metadata.ChannelID); err == nil {
					metadata.ProxyURL = ch.ProxyURL
				}
			}
		}
		return metadata
	}}
}
