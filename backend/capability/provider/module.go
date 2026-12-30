package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	protocolapi "bashart/backend/capability/protocol/api"
	"bashart/backend/capability/provider/api"
	"bashart/backend/capability/provider/audio"
	"bashart/backend/capability/provider/image"
	"bashart/backend/capability/provider/policy"
	"bashart/backend/capability/provider/text"
	"bashart/backend/capability/provider/transport"
	"bashart/backend/capability/provider/video"
)

// Module owns the explicit built-in adapter table and the neutral executing
// transport. There is no implicit text fallback chain and no package singleton.
type Module struct {
	adapters  []protocolapi.Adapter
	transport *transport.T
	policy    *policy.T
}

// New is the only constructor of capability/provider.
func New(deps api.Deps) (*Module, error) {
	exec, err := transport.New(transport.Deps{Fetch: deps.Fetch, Timeout: deps.RequestTimeout})
	if err != nil {
		return nil, err
	}
	policySvc, err := policy.New(policy.Deps{Store: deps.Policy})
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
	return &Module{adapters: adapters, transport: exec, policy: policySvc}, nil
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

// isNormalizedQueryStatus reports whether status is one of the closed set of
// normalized async lifecycle states. An empty or unknown upstream status is an
// invalid response rather than a guessed state.
func isNormalizedQueryStatus(status api.Status) bool {
	switch status {
	case api.StatusPending, api.StatusProcessing, api.StatusSucceeded,
		api.StatusFailed, api.StatusCancelled:
		return true
	default:
		return false
	}
}

// maxQueryMessageRunes bounds the free-text message copied out of an upstream
// poll result. The message is advisory detail; an overlong value is truncated
// rather than persisted or logged.
const maxQueryMessageRunes = 1024

// QueryTask performs exactly one read-only upstream task status/result query.
// It does not poll in a loop, persist state, or write a call log. The adapter
// is resolved by metadata ID (exact match first, then its legacy aliases);
// BuildPoll produces the request spec and the neutral transport sends it once.
// A 404 maps to ErrTaskNotFound; other non-2xx responses and transport
// failures return classified errors carrying at most the HTTP status — no
// response body, URL, or credential detail is copied into the error text.
func (m *Module) QueryTask(ctx context.Context, req api.QueryTaskRequest) (api.QueryTaskResult, error) {
	protocolID := strings.TrimSpace(req.Protocol)
	if protocolID == "" {
		return api.QueryTaskResult{}, fmt.Errorf("%w: protocol is required", api.ErrInvalidRequest)
	}
	adapter, ok := m.resolveQueryAdapter(protocolID)
	if !ok {
		return api.QueryTaskResult{}, fmt.Errorf("%w: protocol %q", api.ErrUnsupportedKind, protocolID)
	}
	taskID := strings.TrimSpace(req.ProviderTaskID)
	if taskID == "" {
		return api.QueryTaskResult{}, fmt.Errorf("%w: provider task id is required", api.ErrInvalidRequest)
	}
	pollCtx := protocolapi.PollContext{
		BaseURL: req.BaseURL,
		Model:   req.Model,
		Request: protocolapi.GenerationRequest{
			Capability: protocolapi.Capability(req.Capability),
			Model:      req.Model,
			Operation:  req.Operation,
		},
		TaskID:   taskID,
		Metadata: req.Metadata,
	}
	spec, err := adapter.BuildPoll(ctx, pollCtx)
	if err != nil {
		return api.QueryTaskResult{}, err
	}
	result, err := m.ExecuteProtocol(ctx, req.BaseURL, spec, req.Headers)
	if err != nil {
		switch {
		case result.Status == http.StatusNotFound:
			return api.QueryTaskResult{}, fmt.Errorf("%w: provider task %q", api.ErrTaskNotFound, taskID)
		case errors.Is(err, api.ErrUpstreamStatus):
			return api.QueryTaskResult{}, fmt.Errorf("%w: upstream returned status %d", api.ErrUpstreamStatus, result.Status)
		default:
			return api.QueryTaskResult{}, err
		}
	}
	pollResult, err := adapter.ParsePoll(ctx, pollCtx, result.Body)
	if err != nil {
		return api.QueryTaskResult{}, err
	}
	status := api.Status(strings.ToLower(strings.TrimSpace(pollResult.Status)))
	if !isNormalizedQueryStatus(status) {
		return api.QueryTaskResult{}, fmt.Errorf("%w: upstream reported status %q", api.ErrInvalidResponse, pollResult.Status)
	}
	return api.QueryTaskResult{
		TaskID:  pollResult.TaskID,
		Status:  status,
		Stage:   pollResult.Stage,
		Message: truncateQueryMessage(pollResult.Message),
		Media:   queryTaskMedia(pollResult.Result),
	}, nil
}

// resolveQueryAdapter matches the protocol id against the explicit adapter
// table: an exact metadata ID first, then the adapter's legacy aliases. The
// display Name is never matched: it is not a stable protocol identity.
func (m *Module) resolveQueryAdapter(protocolID string) (protocolapi.Adapter, bool) {
	for _, adapter := range m.adapters {
		if adapter.Metadata().ID == protocolID {
			return adapter, true
		}
	}
	for _, adapter := range m.adapters {
		for _, alias := range adapter.Metadata().LegacyAliases {
			if strings.TrimSpace(alias) == protocolID {
				return adapter, true
			}
		}
	}
	return nil, false
}

// queryTaskMedia projects the adapter result into URL-only references.
// DataURL payloads, weights and free metadata are dropped so a large embedded
// body or incidental credential field cannot travel back to the consumer.
func queryTaskMedia(result *api.Result) []api.MediaReference {
	if result == nil {
		return nil
	}
	var out []api.MediaReference
	appendRefs := func(refs []api.MediaReference) {
		for _, ref := range refs {
			if strings.TrimSpace(ref.URL) == "" {
				continue
			}
			out = append(out, api.MediaReference{
				ID:       ref.ID,
				URL:      ref.URL,
				Kind:     ref.Kind,
				Role:     ref.Role,
				MIMEType: ref.MIMEType,
				Name:     ref.Name,
				Order:    ref.Order,
			})
		}
	}
	appendRefs(result.Images)
	appendRefs(result.Videos)
	appendRefs(result.Audios)
	return out
}

// truncateQueryMessage caps the advisory upstream message at the bounded rune
// width. A message is never a credential or a media reference.
func truncateQueryMessage(message string) string {
	runes := []rune(message)
	if len(runes) <= maxQueryMessageRunes {
		return message
	}
	return string(runes[:maxQueryMessageRunes])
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
var _ api.TaskQuerier = (*Module)(nil)
var _ api.ProviderPolicyAdmin = (*Module)(nil)

// GetProviderPolicy reads the provider outbound policy document and its
// revision. A nil policy store or a load failure answers the built-in default
// policy at revision 0.
func (m *Module) GetProviderPolicy(ctx context.Context) (api.ProviderPolicy, int64, error) {
	return m.policy.Policy(ctx)
}

// SaveProviderPolicy validates, normalizes and persists one provider outbound
// policy document under CAS, returning the new revision.
func (m *Module) SaveProviderPolicy(ctx context.Context, actorID string, policy api.ProviderPolicy, expectedRevision int64) (int64, error) {
	return m.policy.SavePolicy(ctx, actorID, policy, expectedRevision)
}

// ResetProviderPolicy restores the built-in provider outbound policy under CAS.
func (m *Module) ResetProviderPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.policy.ResetPolicy(ctx, actorID, expectedRevision)
}

// GetPolicy reads the current provider outbound policy document and its
// revision (api.ProviderPolicyAdmin).
func (m *Module) GetPolicy(ctx context.Context) (api.ProviderPolicy, int64, error) {
	return m.GetProviderPolicy(ctx)
}

// SavePolicy validates, normalizes and persists one provider outbound policy
// document under CAS (api.ProviderPolicyAdmin).
func (m *Module) SavePolicy(ctx context.Context, actorID string, policy api.ProviderPolicy, expectedRevision int64) (int64, error) {
	return m.SaveProviderPolicy(ctx, actorID, policy, expectedRevision)
}

// ResetPolicy restores the built-in provider outbound policy under CAS
// (api.ProviderPolicyAdmin).
func (m *Module) ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return m.ResetProviderPolicy(ctx, actorID, expectedRevision)
}

// UpstreamRequestTimeout resolves the effective per-upstream-request timeout
// from the provider outbound policy. A nil store, a load failure or an
// out-of-range stored value fails closed to the built-in 300 second default;
// it never panics.
func (m *Module) UpstreamRequestTimeout(ctx context.Context) (time.Duration, error) {
	if m == nil || m.policy == nil {
		return time.Duration(api.DefaultUpstreamRequestTimeoutSeconds) * time.Second, nil
	}
	timeout, err := m.policy.UpstreamRequestTimeout(ctx)
	if err != nil || timeout <= 0 {
		return time.Duration(api.DefaultUpstreamRequestTimeoutSeconds) * time.Second, nil
	}
	return timeout, nil
}
