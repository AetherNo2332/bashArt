package bootstrap

import (
	"context"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
)

// newGenerationTextRunner installs transport on the existing Runner. The
// getter is deliberately late: no callback executes while assembling instances.
// hooks carries the original Agent strict-tool and stop-reason functions.
func newGenerationTextRunner(get func() *generationRuntime, hooks text.Host, cached func(context.Context, generation.Input, protocol.RequestSpec) ([]byte, error)) *text.Runner {
	return text.NewRuntimeRunner(text.RuntimeRunnerOptions{
		Host: hooks,
		PostJSON: func(ctx context.Context, config generation.Config, path string, body interface{}, target interface{}) error {
			if get == nil || get() == nil {
				return generation.ErrExecutionUnavailable
			}
			return postJSON(ctx, config, path, body, target)
		},
		PostStream: func(ctx context.Context, config generation.Config, path string, body interface{}, consume func(string, []byte)) ([]byte, string, error) {
			if get == nil || get() == nil {
				return nil, "", generation.ErrExecutionUnavailable
			}
			return postStreamingBinary(ctx, config, path, body, consume)
		},
		ImageInputURL: provider.OpenAIImageInputURL,
		VideoInputURL: provider.OpenAIVideoInputURL,
		ExecuteCached: cached,
		ExecuteProtocol: func(ctx context.Context, config generation.Config, spec protocol.RequestSpec) ([]byte, error) {
			if get == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			runtime := get()
			if runtime == nil || runtime.engine == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			return runtime.engine.ExecuteProtocolRequest(ctx, config, spec)
		},
		ExecuteStream: func(ctx context.Context, config generation.Config, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
			if get == nil {
				return nil, "", generation.ErrExecutionUnavailable
			}
			runtime := get()
			if runtime == nil || runtime.engine == nil {
				return nil, "", generation.ErrExecutionUnavailable
			}
			return runtime.engine.ExecuteProtocolBinaryRequestWithConsumer(ctx, config, spec, consume)
		},
		DeclarativeTask: func(ctx context.Context, input generation.Input) (map[string]any, error) {
			if get == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			runtime := get()
			if runtime == nil || runtime.engine == nil {
				return nil, generation.ErrExecutionUnavailable
			}
			return runtime.engine.RunDeclarative(ctx, input)
		},
	})
}
