package bootstrap

import (
	"context"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/provider"
	"yingce/backend/internal/provider/text"
)

// newStep16GenerationTextRunner installs transport on the existing Runner. The
// getter is deliberately late: no callback executes while assembling instances.
// hooks carries the original Agent strict-tool and stop-reason functions.
func newStep16GenerationTextRunner(get func() *step16GenerationRuntime, hooks text.Host, cached func(context.Context, generation.Input, protocol.RequestSpec) ([]byte, error)) *text.Runner {
	host := hooks
	host.PostJSON = func(ctx context.Context, config generation.Config, path string, body interface{}, target interface{}) error {
		if get == nil || get() == nil {
			return generation.ErrExecutionUnavailable
		}
		return postJSON(ctx, config, path, body, target)
	}
	host.PostStream = func(ctx context.Context, config generation.Config, path string, body interface{}, consume func(string, []byte)) ([]byte, string, error) {
		if get == nil || get() == nil {
			return nil, "", generation.ErrExecutionUnavailable
		}
		return postStreamingBinary(ctx, config, path, body, consume)
	}
	host.ImageInputURL = provider.OpenAIImageInputURL
	host.VideoInputURL = provider.OpenAIVideoInputURL
	host.ResponsePayloads = analytics.ProviderResponsePayloads
	host.ExecuteCachedAgent = cached
	host.ExecuteProtocol = func(ctx context.Context, config generation.Config, spec protocol.RequestSpec) ([]byte, error) {
		if get == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		runtime := get()
		if runtime == nil || runtime.engine == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return runtime.engine.ExecuteProtocolRequest(ctx, config, spec)
	}
	host.ExecuteStream = func(ctx context.Context, config generation.Config, spec protocol.RequestSpec, consume func(string, []byte)) ([]byte, string, error) {
		if get == nil {
			return nil, "", generation.ErrExecutionUnavailable
		}
		runtime := get()
		if runtime == nil || runtime.engine == nil {
			return nil, "", generation.ErrExecutionUnavailable
		}
		return runtime.engine.ExecuteProtocolBinaryRequestWithConsumer(ctx, config, spec, consume)
	}
	host.DeclarativeTask = func(ctx context.Context, input generation.Input) (map[string]any, error) {
		if get == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		runtime := get()
		if runtime == nil || runtime.engine == nil {
			return nil, generation.ErrExecutionUnavailable
		}
		return runtime.engine.RunDeclarative(ctx, input)
	}
	return &text.Runner{Host: host}
}
