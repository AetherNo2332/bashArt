package text

import (
	"context"

	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/protocol"
)

// RuntimeRunnerOptions are the composition-root transport hooks installed on a
// copy of Host. Late-bound callbacks stay caller closures so no execution state
// is captured while assembling instances.
type RuntimeRunnerOptions struct {
	Host            Host
	PostJSON        func(context.Context, generation.Config, string, interface{}, interface{}) error
	PostStream      func(context.Context, generation.Config, string, interface{}, func(string, []byte)) ([]byte, string, error)
	ImageInputURL   func(generation.Media) (string, error)
	VideoInputURL   func(generation.Media) (string, error)
	ExecuteCached   func(context.Context, generation.Input, protocol.RequestSpec) ([]byte, error)
	ExecuteProtocol func(context.Context, generation.Config, protocol.RequestSpec) ([]byte, error)
	ExecuteStream   func(context.Context, generation.Config, protocol.RequestSpec, func(string, []byte)) ([]byte, string, error)
	DeclarativeTask func(context.Context, generation.Input) (map[string]interface{}, error)
}

// NewRuntimeRunner installs the provider-wide transport and wire defaults on the
// existing hooks. Agent strict-tool and stop-reason hooks stay untouched.
func NewRuntimeRunner(opts RuntimeRunnerOptions) *Runner {
	host := opts.Host
	host.PostJSON = opts.PostJSON
	host.PostStream = opts.PostStream
	host.ImageInputURL = opts.ImageInputURL
	host.VideoInputURL = opts.VideoInputURL
	host.ResponsePayloads = analytics.ProviderResponsePayloads
	host.ExecuteCachedAgent = opts.ExecuteCached
	host.ExecuteProtocol = opts.ExecuteProtocol
	host.ExecuteStream = opts.ExecuteStream
	host.DeclarativeTask = opts.DeclarativeTask
	return &Runner{Host: host}
}
