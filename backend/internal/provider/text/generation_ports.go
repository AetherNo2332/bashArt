package text

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/prompts"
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

// Streaming implements generation text streaming over the existing publisher
// and persistence ports. Configure lets the composition root reuse its already
// installed Host method without a bootstrap adapter.
type Streaming struct {
	Ports     GenerationStreamingPorts
	Configure func(ctx context.Context, taskType string, userID string, input *generation.Input) (func(), error)
}

func (s Streaming) ConfigureTextStreaming(ctx context.Context, taskType string, userID string, input *generation.Input) (func(), error) {
	if input == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	if s.Configure != nil {
		return s.Configure(ctx, taskType, userID, input)
	}
	return ConfigureGenerationStreaming(ctx, taskType, userID, input, s.Ports)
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
	return runner.ExecuteProtocolTextCreate(ctx, input, spec)
}

// JSONConsumer is the provider-consumer text path used by product tasks. It
// owns registry/effects attachment so bootstrap only supplies typed getters.
type JSONConsumer struct {
	Runner   *Runner
	Registry func() *protocol.Registry
	Effects  func() generation.Effects
}

func (c JSONConsumer) Run(ctx context.Context, raw json.RawMessage) (json.RawMessage, error) {
	if c.Runner == nil {
		return nil, generation.ErrExecutionUnavailable
	}
	var input generation.Input
	if err := logicalmodel.DecodeStateJSON(raw, &input); err != nil {
		return nil, err
	}
	if c.Registry != nil {
		if registry := c.Registry(); registry != nil {
			ctx = generation.WithProtocolRegistry(ctx, registry)
		}
	}
	metadata, effects, _ := generation.ExecutionFromContext(ctx)
	if !effects.SuppressTransportEffects && c.Effects != nil {
		ctx = generation.WithExecution(ctx, metadata, c.Effects())
	}
	result, err := c.Runner.RunTextTask(ctx, input)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

// ResultPostProcessor implements generation text result post-processing. The
// workbench normalization remains a product-domain callback; protected prompt
// template contracts are validated here.
type ResultPostProcessor struct {
	Workbench func(userID string, input generation.Input, result map[string]interface{}) error
}

func (p ResultPostProcessor) PostProcessTextResult(userID string, input generation.Input, promptTemplateOperation string, result map[string]interface{}) error {
	if p.Workbench != nil {
		if err := p.Workbench(userID, input, result); err != nil {
			return err
		}
	}
	if promptTemplateOperation != "" {
		return prompts.ValidatePromptTemplateResult(promptTemplateOperation, result)
	}
	return nil
}

var (
	_ generation.PromptPreparer          = PromptPreparation{}
	_ generation.TextStreamingConfigurer = Streaming{}
	_ generation.ProtocolTextExecutor    = LateProtocol{}
	_ generation.TextResultPostProcessor = ResultPostProcessor{}
)
