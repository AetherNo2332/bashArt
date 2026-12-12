package text

import (
	"context"
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// PromptPreparation implements generation prompt preparation. Prompt templates
// and tool mentions stay owned by their repositories; the composition root
// injects those reads as typed callbacks.
type PromptPreparation struct {
	Compile         func(userID, operation string, values map[string]string) (string, error)
	ResolveMentions func(userID, mode, prompt string) (string, error)
}

func (p PromptPreparation) PreparePrompt(userID string, input *generation.Input) (string, error) {
	if input == nil {
		return "", generation.ErrExecutionUnavailable
	}
	operation := generation.MetadataString(input.Metadata, "promptTemplateOperation")
	if input.Mode != "video" && operation != "" {
		if p.Compile == nil {
			return "", generation.ErrExecutionUnavailable
		}
		compiled, err := p.Compile(userID, operation, generation.MetadataStringValues(input.Metadata["promptTemplateVariables"]))
		if err != nil {
			return "", fmt.Errorf("编译用户提示词失败：%w", err)
		}
		input.Prompt = compiled
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return operation, nil
	}
	if p.ResolveMentions == nil {
		return "", generation.ErrExecutionUnavailable
	}
	resolved, err := p.ResolveMentions(userID, input.Mode, input.Prompt)
	if err != nil {
		return "", err
	}
	input.Prompt = resolved
	return operation, nil
}

// Streaming implements generation text streaming through the existing
// ConfigureGenerationStreaming owner. The composition root supplies the
// persistence ports behind this callback.
type Streaming struct {
	Configure func(ctx context.Context, taskType string, userID string, input *generation.Input) (func(), error)
}

func (s Streaming) ConfigureTextStreaming(ctx context.Context, taskType string, userID string, input *generation.Input) (func(), error) {
	if input == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	if s.Configure == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	return s.Configure(ctx, taskType, userID, input)
}

// LateProtocol resolves the text runner on invocation so the engine and runner
// can be constructed in the same cycle without a bootstrap intermediate type.
type LateProtocol struct {
	Get func() *Runner
}

func (p LateProtocol) ExecuteProtocolTextCreate(ctx context.Context, input generation.Input, spec protocol.RequestSpec) ([]byte, *protocol.Result, error) {
	runner := p.Get()
	if runner == nil {
		return nil, nil, generation.ErrExecutionUnavailable
	}
	return runner.ExecuteProtocolCreateRequest(ctx, input, spec)
}

// ResultPostProcessor implements generation text result post-processing. The
// workbench normalization and protected prompt-template contract stay
// caller-injected so this capability package does not import persistence or
// product owners.
type ResultPostProcessor struct {
	Workbench func(userID string, input generation.Input, result map[string]interface{}) error
	Validate  func(operation string, result map[string]interface{}) error
}

func (p ResultPostProcessor) PostProcessTextResult(userID string, input generation.Input, promptTemplateOperation string, result map[string]interface{}) error {
	if p.Workbench != nil {
		if err := p.Workbench(userID, input, result); err != nil {
			return err
		}
	}
	if promptTemplateOperation != "" {
		if p.Validate == nil {
			return generation.ErrExecutionUnavailable
		}
		return p.Validate(promptTemplateOperation, result)
	}
	return nil
}

var (
	_ generation.PromptPreparer          = PromptPreparation{}
	_ generation.TextStreamingConfigurer = Streaming{}
	_ generation.ProtocolTextExecutor    = LateProtocol{}
	_ generation.TextResultPostProcessor = ResultPostProcessor{}
)
