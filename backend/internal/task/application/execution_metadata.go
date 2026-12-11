package application

import (
	"encoding/json"
	"strconv"

	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider/transport"
)

// TaskExecutionMetadataSource enriches a persisted task snapshot with billing,
// channel and capability facts. Persistence lookups and task-type mapping stay
// caller-injected so this port owns no repository.
type TaskExecutionMetadataSource struct {
	BillingMode   func(orderID string) (string, error)
	SystemChannel func(id string) (*model.ModelChannel, error)
	Capability    func(taskType string) string
}

// Metadata returns the execution metadata for one task. A source without
// persistence lookups keeps the base task facts and skips the stored input, so
// an unconfigured runtime never touches storage.
func (s TaskExecutionMetadataSource) Metadata(task model.Task) generation.ExecutionMetadata {
	metadata := generation.ExecutionMetadata{Task: &task, UserID: task.UserID, TaskID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID, BillingOrderID: task.BillingOrderID, Operation: task.Operation, Model: task.Model, ProviderRequestID: task.ProviderRequestID}
	if s.Capability != nil {
		metadata.Capability = s.Capability(task.Type)
	}
	if s.BillingMode == nil || s.SystemChannel == nil {
		return metadata
	}
	// 账单模式随请求上下文传递，流式协议据此只为 Token 计费开启 usage 终态块。
	if task.BillingOrderID != "" {
		if mode, err := s.BillingMode(task.BillingOrderID); err == nil {
			metadata.BillingMode = mode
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
			if channel, err := s.SystemChannel(metadata.ChannelID); err == nil {
				metadata.ProxyURL = channel.ProxyURL
			}
		}
	}
	return metadata
}
