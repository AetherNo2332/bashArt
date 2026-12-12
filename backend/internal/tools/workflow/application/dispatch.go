package application

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/generation"
)

// HydrateInput is the caller-owned media hydration step. Workflow keeps the
// dispatch order and validation; media preparation stays behind this callback.
type HydrateInput func(userID string, input *generation.Input) error

// DispatchTask is the single workflow task dispatch: plugin enablement, prompt
// length, provider config validation, media hydration for new provider requests,
// execution, and map result decoding. A resumed provider request is polled with
// the config it already submitted and is never re-hydrated.
func (s *Runtime) DispatchTask(ctx context.Context, userID string, input generation.Input, hydrate HydrateInput) (map[string]interface{}, error) {
	if err := s.RequireWorkflowPluginForInterface(input.Config.InterfaceType); err != nil {
		return nil, err
	}
	if err := generation.ValidateWorkflowProviderPromptLength(input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input.Config)
	if err != nil {
		return nil, err
	}
	if err := ValidateWorkflowProviderConfigRaw(input.Mode, raw); err != nil {
		return nil, err
	}
	// 工作流参数由工作流字段定义校验，普通模型能力配置不能覆盖它们。
	if generation.ExecutionProviderRequestID(ctx) == "" {
		if hydrate == nil {
			return nil, ErrUnavailable
		}
		if err := hydrate(userID, &input); err != nil {
			return nil, err
		}
	}
	rawResult, err := s.Run(ctx, input)
	if err != nil {
		return nil, err
	}
	var result map[string]interface{}
	if err := decodeJSON(rawResult, &result); err != nil {
		return nil, err
	}
	return result, nil
}
