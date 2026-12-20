package provider

import (
	"context"

	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/audio"
	"bashart/backend/capability/provider/image"
	"bashart/backend/capability/provider/text"
	"bashart/backend/capability/provider/transport"
	"bashart/backend/capability/provider/video"
)

// Module owns the explicit built-in adapter table and the neutral executing
// transport. There is no implicit text fallback chain and no package singleton.
type Module struct {
	adapters  []protocolapi.Adapter
	transport *transport.T
}

// New is the only constructor of capability/provider.
func New(deps api.Deps) (*Module, error) {
	exec, err := transport.New(transport.Deps{Fetch: deps.Fetch, Timeout: deps.RequestTimeout})
	if err != nil {
		return nil, err
	}
	var adapters []protocolapi.Adapter
	for _, kind := range []string{"chat-completion", "openai-response", "claude-api"} {
		adapter, err := text.New(text.Deps{Kind: kind})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, adapter)
	}
	for _, kind := range []string{"openai", "gemini", "ark", "grok", "jimeng"} {
		adapter, err := image.New(image.Deps{Kind: kind})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, adapter)
	}
	for _, kind := range []string{"ark", "veo", "minimax", "newapi"} {
		adapter, err := video.New(video.Deps{Kind: kind})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, adapter)
	}
	for _, kind := range []string{"openai", "async", "doubao-tts"} {
		adapter, err := audio.New(audio.Deps{Kind: kind})
		if err != nil {
			return nil, err
		}
		adapters = append(adapters, adapter)
	}
	return &Module{adapters: adapters, transport: exec}, nil
}

// Adapters returns a fresh slice of the explicit built-in adapter table.
func (m *Module) Adapters() []protocolapi.Adapter {
	return append([]protocolapi.Adapter(nil), m.adapters...)
}

// Execute runs one RequestSpec through the injected Fetch transport.
func (m *Module) Execute(ctx context.Context, request api.ExecuteRequest) (api.ExecuteResult, error) {
	return m.transport.Execute(ctx, request)
}

// ExecuteProtocol translates protocol.RequestSpec to the neutral transport
// request shape and executes it. Assembly and tests use this entry point.
func (m *Module) ExecuteProtocol(ctx context.Context, baseURL string, spec protocolapi.RequestSpec, extraHeaders map[string]string) (api.ExecuteResult, error) {
	return m.transport.Execute(ctx, protocolExecuteRequest(baseURL, spec, extraHeaders))
}

// protocolExecuteRequest translates protocol.RequestSpec into capability/provider's
// mirrored contract types. The mirror cannot be a type alias: G2 forbids a
// capability api/ package from importing another capability's api/ package, so
// every RequestSpec, RequestFilePart and MediaReference field is copied here.
// TestExecuteProtocolPreservesEveryRequestSpecField locks this translation
// against field drift in both contracts.
func protocolExecuteRequest(baseURL string, spec protocolapi.RequestSpec, extraHeaders map[string]string) api.ExecuteRequest {
	return api.ExecuteRequest{
		BaseURL: baseURL,
		Spec: api.RequestSpec{
			Method:      spec.Method,
			Path:        spec.Path,
			OriginPath:  spec.OriginPath,
			ContentType: spec.ContentType,
			Headers:     spec.Headers,
			Query:       spec.Query,
			Body:        spec.Body,
			Files:       protocolRequestFiles(spec.Files),
		},
		ExtraHeaders: extraHeaders,
	}
}

// protocolRequestFiles preserves every RequestFilePart and MediaReference field.
func protocolRequestFiles(files []protocolapi.RequestFilePart) []api.RequestFilePart {
	if files == nil {
		return nil
	}
	out := make([]api.RequestFilePart, len(files))
	for i, file := range files {
		out[i] = api.RequestFilePart{
			Name:     file.Name,
			Filename: file.Filename,
			MIMEType: file.MIMEType,
			Reference: api.MediaReference{
				ID:       file.Reference.ID,
				URL:      file.Reference.URL,
				DataURL:  file.Reference.DataURL,
				Kind:     file.Reference.Kind,
				Role:     file.Reference.Role,
				MIMEType: file.Reference.MIMEType,
				Name:     file.Reference.Name,
				Order:    file.Reference.Order,
				Weight:   file.Reference.Weight,
				Metadata: file.Reference.Metadata,
			},
		}
	}
	return out
}

var _ api.Executor = (*Module)(nil)
