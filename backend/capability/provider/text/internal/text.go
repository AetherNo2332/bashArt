package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	api "bashart/backend/capability/provider/api"
)

// Deps selects the built-in adapter kind.
type Deps struct {
	Kind string
}

// Adapter is one explicit text protocol adapter.
type Adapter struct {
	kind string
}

// New builds the explicit built-in adapter. Unknown kinds never fall back.
func New(deps Deps) (*Adapter, error) {
	kind := strings.ToLower(strings.TrimSpace(deps.Kind))
	switch kind {
	case "chat-completion", "openai-response", "claude-api":
		return &Adapter{kind: kind}, nil
	default:
		return nil, fmt.Errorf("%w: text kind %q", api.ErrUnsupportedKind, deps.Kind)
	}
}

// Metadata implements protocol.Adapter.
func (a *Adapter) Metadata() api.Metadata {
	return api.Metadata{ID: a.kind, Version: "1.0.0", Name: a.kind, Vendor: "builtin",
		Categories: []api.Capability{"text"}, Scopes: []api.Surface{"admin.system-channel", "canvas"},
		Enabled: true, Execution: "builtin"}
}

// Options implements the optional protocol.OptionCapability facet. These are
// display hints only; validation still happens in generation's capability
// profile matching.
func (a *Adapter) Options() map[string]map[string]any {
	return map[string]map[string]any{
		"temperature": {"min": 0.0, "max": 2.0, "step": 0.1, "default": 0.7},
		"max_tokens":  {"min": 1, "max": 131072, "step": 1, "default": 4096},
	}
}

// BuildCreate implements protocol.Adapter.
func (a *Adapter) BuildCreate(_ context.Context, c api.RequestContext) (api.RequestSpec, error) {
	r := c.Request
	if strings.TrimSpace(r.Model) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	body := map[string]any{"model": r.Model, "stream": false}
	spec := api.RequestSpec{Method: "POST", ContentType: "application/json", Headers: map[string]string{}}
	switch a.kind {
	case "chat-completion":
		spec.Path = "/v1/chat/completions"
		messages := make([]map[string]any, 0, len(r.Messages)+1)
		if strings.TrimSpace(r.Instructions) != "" {
			messages = append(messages, map[string]any{"role": "system", "content": r.Instructions})
		}
		for _, m := range r.Messages {
			messages = append(messages, map[string]any{"role": m.Role, "content": m.Content})
		}
		if len(messages) == 0 || (len(r.Messages) == 0 && strings.TrimSpace(r.Instructions) != "") {
			messages = append(messages, map[string]any{"role": "user", "content": r.Prompt})
		}
		body["messages"] = messages
	case "openai-response":
		spec.Path = "/v1/responses"
		if len(r.Messages) > 0 {
			items := make([]map[string]any, 0, len(r.Messages))
			for _, m := range r.Messages {
				items = append(items, map[string]any{"role": m.Role, "content": m.Content})
			}
			body["input"] = items
		} else {
			body["input"] = r.Prompt
		}
		if strings.TrimSpace(r.Instructions) != "" {
			body["instructions"] = r.Instructions
		}
	case "claude-api":
		spec.Path = "/v1/messages"
		spec.Headers["anthropic-version"] = "2023-06-01"
		body["max_tokens"] = 4096
		if value, ok := r.Extra["max_tokens"]; ok {
			body["max_tokens"] = value
		}
		if strings.TrimSpace(r.Instructions) != "" {
			body["system"] = r.Instructions
		}
		messages := make([]map[string]any, 0, len(r.Messages))
		for _, m := range r.Messages {
			role := strings.ToLower(strings.TrimSpace(m.Role))
			if role == "system" {
				continue
			}
			if role == "" {
				role = "user"
			}
			messages = append(messages, map[string]any{"role": role, "content": m.Content})
		}
		if len(messages) == 0 {
			messages = append(messages, map[string]any{"role": "user", "content": r.Prompt})
		}
		body["messages"] = messages
	}
	spec.Body = body
	return spec, nil
}

// ParseCreate implements protocol.Adapter.
func (a *Adapter) ParseCreate(_ context.Context, body []byte) (api.CreateResult, error) {
	result, err := a.parse(body)
	if err != nil {
		return api.CreateResult{}, err
	}
	return api.CreateResult{Status: "succeeded", Result: result}, nil
}

func (a *Adapter) parse(body []byte) (*api.Result, error) {
	var object map[string]any
	if err := json.Unmarshal(body, &object); err != nil {
		return nil, fmt.Errorf("%w: decode text response: %v", api.ErrInvalidResponse, err)
	}
	result := &api.Result{}
	switch a.kind {
	case "chat-completion":
		if choices, ok := object["choices"].([]any); ok && len(choices) > 0 {
			if first, ok := choices[0].(map[string]any); ok {
				if message, ok := first["message"].(map[string]any); ok {
					result.Text = contentText(message["content"])
				}
			}
		}
	case "openai-response":
		if text, ok := object["output_text"].(string); ok {
			result.Text = text
		}
		if output, ok := object["output"].([]any); ok {
			var builder strings.Builder
			for _, raw := range output {
				item, _ := raw.(map[string]any)
				if content, ok := item["content"].([]any); ok {
					for _, part := range content {
						if m, ok := part.(map[string]any); ok {
							if text, ok := m["text"].(string); ok {
								builder.WriteString(text)
							}
						}
					}
				}
			}
			if builder.Len() > 0 {
				result.Text = builder.String()
			}
		}
	case "claude-api":
		if content, ok := object["content"].([]any); ok {
			var builder strings.Builder
			for _, raw := range content {
				if block, ok := raw.(map[string]any); ok {
					if text, ok := block["text"].(string); ok {
						builder.WriteString(text)
					}
				}
			}
			result.Text = builder.String()
		}
	}
	if usage, ok := object["usage"].(map[string]any); ok {
		result.Usage = usage
	}
	if result.Text == "" && result.Usage == nil {
		return nil, fmt.Errorf("%w: text response had no content", api.ErrInvalidResponse)
	}
	return result, nil
}

func contentText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		var builder strings.Builder
		for _, raw := range typed {
			if part, ok := raw.(map[string]any); ok {
				if text, ok := part["text"].(string); ok {
					builder.WriteString(text)
				}
			}
		}
		return builder.String()
	default:
		return ""
	}
}

// BuildPoll implements protocol.Adapter. These three text protocols are
// synchronous; there is deliberately no implicit async fallback chain.
func (a *Adapter) BuildPoll(context.Context, api.PollContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, fmt.Errorf("%w: %s is synchronous and has no poll request", api.ErrInvalidRequest, a.kind)
}

// ParsePoll implements protocol.Adapter for callers that persist a completed
// text response; it uses the same response projection.
func (a *Adapter) ParsePoll(_ context.Context, _ api.PollContext, body []byte) (api.PollResult, error) {
	created, err := a.ParseCreate(context.Background(), body)
	if err != nil {
		return api.PollResult{}, err
	}
	return api.PollResult{Status: created.Status, Result: created.Result}, nil
}

// BuildCancel implements protocol.Adapter.
func (a *Adapter) BuildCancel(context.Context, api.PollContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, fmt.Errorf("%w: synchronous text calls cannot be cancelled", api.ErrInvalidRequest)
}
