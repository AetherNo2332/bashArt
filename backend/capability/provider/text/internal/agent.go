package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	api "bashart/backend/capability/provider/api"
	"bashart/backend/foundation/outbound"
)

const canonicalContentPrefix = "\u0001bashart/content/v1\u0001"

// canonicalPart mirrors the TS canonical envelope. Plain text stays a single
// text part. The envelope carries ordered text, pinned asset references and
// assistant tool calls; no URL or credential is ever encoded here.
type canonicalPart struct {
	Type     string         `json:"type"`
	Text     string         `json:"text,omitempty"`
	Ref      string         `json:"ref,omitempty"`
	Version  string         `json:"version,omitempty"`
	Kind     string         `json:"kind,omitempty"`
	MIMEType string         `json:"mime_type,omitempty"`
	Alt      string         `json:"alt,omitempty"`
	CallID   string         `json:"call_id,omitempty"`
	Name     string         `json:"name,omitempty"`
	Args     map[string]any `json:"args,omitempty"`
}

// ResolvedAsset is one authorized asset location supplied by the trusted
// composition root for a canonical asset part. The canonical envelope and the
// frozen model-step request carry only (ref, version, kind); the provider
// adapter never resolves ownership or versions itself, and never logs or
// persists this URL.
type ResolvedAsset struct {
	URL string
}

// AssetResolver resolves one pinned canonical asset part for the run owner.
// The composition root implements owner/version authorization (Assets Pin +
// Resource + signed URL). The text adapter only formats the returned URL for
// the selected protocol and fails closed when no resolution is available.
type AssetResolver func(ctx context.Context, ref, version, kind string) (ResolvedAsset, error)

// AssetAgentAdapter is the optional facet implemented by text adapters that
// can carry authorized asset content to a provider. BuildAgent stays the
// asset-less entry and rejects asset parts; a request with asset parts is
// refused before any upstream call when the resolver is missing.
type AssetAgentAdapter interface {
	BuildAgentWithAssets(ctx context.Context, c api.AgentRequestContext, resolve AssetResolver) (api.RequestSpec, error)
}

var _ AssetAgentAdapter = (*Adapter)(nil)

type agentRequest struct {
	System   string `json:"system"`
	Messages []struct {
		Role       string `json:"role"`
		Content    string `json:"content"`
		ToolCallID string `json:"tool_call_id"`
		Name       string `json:"name"`
	} `json:"messages"`
	Tools         []string `json:"tools"`
	ResolvedTools []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"input_schema"`
	} `json:"resolved_tools"`
	MaxOutputTokens int    `json:"max_output_tokens"`
	Reasoning       string `json:"reasoning"`
}

func decodeAgentRequest(request map[string]any) (agentRequest, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return agentRequest{}, fmt.Errorf("%w: agent request cannot be encoded", api.ErrInvalidRequest)
	}
	var out agentRequest
	if err := json.Unmarshal(body, &out); err != nil {
		return agentRequest{}, fmt.Errorf("%w: agent request is malformed", api.ErrInvalidRequest)
	}
	if len(out.Messages) == 0 {
		return agentRequest{}, fmt.Errorf("%w: agent request requires messages", api.ErrInvalidRequest)
	}
	return out, nil
}

// openAIReasoningEffort maps one canonical Pi reasoning level onto the OpenAI
// wire vocabulary for the two supported text protocols. It forwards the full
// canonical subset (minimal/low/medium/high/xhigh/max); "off"/absent omit the
// field at the call site. Anything else fails closed — never silently clamped.
func openAIReasoningEffort(kind, level string) (string, error) {
	switch level {
	case "minimal", "low", "medium", "high", "xhigh", "max":
		return level, nil
	}
	return "", fmt.Errorf("%w: reasoning level %q is not supported by the %s protocol", api.ErrInvalidRequest, level, kind)
}

// validCanonicalID mirrors the TS ID_RE: an ASCII identifier, never a URL, a
// path or a credential.
func validCanonicalID(value string) bool {
	if len(value) < 1 || len(value) > 96 {
		return false
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			continue
		}
		if i > 0 && (c == '.' || c == '_' || c == ':' || c == '-') {
			continue
		}
		return false
	}
	return true
}

func allowedAssetKind(kind string) bool {
	switch kind {
	case "image", "video", "audio", "file":
		return true
	}
	return false
}

// decodeCanonicalPart performs the same strict validation as the TS
// normalizeCanonicalPart: exact field sets, required fields and a pinned
// (ref, version, kind) triple. The adapter refuses malformed envelopes and
// never reinterprets them as plain text or drops an asset silently.
func decodeCanonicalPart(raw json.RawMessage) (canonicalPart, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return canonicalPart{}, fmt.Errorf("%w: canonical content part must be an object", api.ErrInvalidRequest)
	}
	var part canonicalPart
	if err := json.Unmarshal(raw, &part); err != nil {
		return canonicalPart{}, fmt.Errorf("%w: canonical content part is malformed", api.ErrInvalidRequest)
	}
	allowed := map[string]bool{}
	requireString := func(key string) error {
		value, ok := fields[key]
		if !ok || string(value) == "null" {
			return fmt.Errorf("%w: canonical content part %s must be a string", api.ErrInvalidRequest, key)
		}
		return nil
	}
	switch part.Type {
	case "text":
		for _, key := range []string{"type", "text"} {
			allowed[key] = true
		}
		if err := requireString("text"); err != nil {
			return canonicalPart{}, err
		}
	case "asset":
		for _, key := range []string{"type", "ref", "version", "kind", "mime_type", "alt"} {
			allowed[key] = true
		}
		if err := requireString("ref"); err != nil {
			return canonicalPart{}, err
		}
		if err := requireString("version"); err != nil {
			return canonicalPart{}, err
		}
		if err := requireString("kind"); err != nil {
			return canonicalPart{}, err
		}
		if !validCanonicalID(part.Ref) {
			return canonicalPart{}, fmt.Errorf("%w: canonical asset part ref is not a valid id", api.ErrInvalidRequest)
		}
		if strings.TrimSpace(part.Version) == "" {
			return canonicalPart{}, fmt.Errorf("%w: canonical asset part version must be a non-empty string", api.ErrInvalidRequest)
		}
		if strings.ContainsAny(part.Version, "\r\n\x00") {
			return canonicalPart{}, fmt.Errorf("%w: canonical asset part version is invalid", api.ErrInvalidRequest)
		}
		if !allowedAssetKind(part.Kind) {
			return canonicalPart{}, fmt.Errorf("%w: canonical asset part has an unsupported kind", api.ErrInvalidRequest)
		}
		if _, ok := fields["mime_type"]; ok {
			if err := requireString("mime_type"); err != nil {
				return canonicalPart{}, err
			}
			if strings.TrimSpace(part.MIMEType) == "" {
				return canonicalPart{}, fmt.Errorf("%w: canonical asset part mime_type must be a non-empty string", api.ErrInvalidRequest)
			}
		}
		if _, ok := fields["alt"]; ok {
			if err := requireString("alt"); err != nil {
				return canonicalPart{}, err
			}
			if strings.TrimSpace(part.Alt) == "" {
				return canonicalPart{}, fmt.Errorf("%w: canonical asset part alt must be a non-empty string", api.ErrInvalidRequest)
			}
		}
	case "tool_call":
		for _, key := range []string{"type", "call_id", "name", "args"} {
			allowed[key] = true
		}
		if err := requireString("call_id"); err != nil {
			return canonicalPart{}, err
		}
		if err := requireString("name"); err != nil {
			return canonicalPart{}, err
		}
		if !validCanonicalID(part.CallID) || !validCanonicalID(part.Name) {
			return canonicalPart{}, fmt.Errorf("%w: tool_call part needs valid call_id and name", api.ErrInvalidRequest)
		}
		if _, ok := fields["args"]; !ok || part.Args == nil {
			return canonicalPart{}, fmt.Errorf("%w: tool_call part needs an args object", api.ErrInvalidRequest)
		}
	default:
		return canonicalPart{}, fmt.Errorf("%w: unsupported canonical content part %q", api.ErrInvalidRequest, part.Type)
	}
	for key := range fields {
		if !allowed[key] {
			return canonicalPart{}, fmt.Errorf("%w: canonical content part has unknown field %q", api.ErrInvalidRequest, key)
		}
	}
	return part, nil
}

// decodeCanonicalContent mirrors the TS canonical envelope and validates it
// strictly. Plain text stays a single text part. The envelope carries ordered
// text, pinned asset references and assistant tool calls; no URL or credential
// is ever encoded here.
func decodeCanonicalContent(content string) ([]canonicalPart, error) {
	if !strings.HasPrefix(content, canonicalContentPrefix) {
		return []canonicalPart{{Type: "text", Text: content}}, nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal([]byte(strings.TrimPrefix(content, canonicalContentPrefix)), &envelope); err != nil ||
		envelope == nil {
		return nil, fmt.Errorf("%w: malformed canonical content envelope", api.ErrInvalidRequest)
	}
	for key := range envelope {
		if key != "parts" {
			return nil, fmt.Errorf("%w: canonical content envelope has unknown field %q", api.ErrInvalidRequest, key)
		}
	}
	rawParts, ok := envelope["parts"]
	if !ok {
		return nil, fmt.Errorf("%w: canonical content envelope has no parts", api.ErrInvalidRequest)
	}
	var partsJSON []json.RawMessage
	if err := json.Unmarshal(rawParts, &partsJSON); err != nil || len(partsJSON) == 0 {
		return nil, fmt.Errorf("%w: malformed canonical content envelope", api.ErrInvalidRequest)
	}
	parts := make([]canonicalPart, 0, len(partsJSON))
	for _, raw := range partsJSON {
		part, err := decodeCanonicalPart(raw)
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func textOfParts(parts []canonicalPart) string {
	var values []string
	for _, part := range parts {
		if part.Type == "text" && part.Text != "" {
			values = append(values, part.Text)
		}
	}
	return strings.Join(values, "\n")
}

func hasAssetPart(parts []canonicalPart) bool {
	for _, part := range parts {
		if part.Type == "asset" {
			return true
		}
	}
	return false
}

// textOnlyParts refuses non-text parts for roles or protocols that cannot carry
// them; an unsupported kind must fail explicitly, never be dropped silently.
func textOnlyParts(parts []canonicalPart, where string) (string, error) {
	for _, part := range parts {
		if part.Type != "text" {
			return "", fmt.Errorf("%w: %s cannot carry %s content", api.ErrInvalidRequest, where, part.Type)
		}
	}
	return textOfParts(parts), nil
}

// resolveAssetPart turns one validated canonical asset part into the provider
// transport URL authorized by the trusted host. The resolver error is never
// echoed and the URL never enters a prompt, error string or log line.
func resolveAssetPart(ctx context.Context, resolve AssetResolver, part canonicalPart) (string, error) {
	if resolve == nil {
		return "", fmt.Errorf("%w: asset content needs an authorized resolver before provider submission", api.ErrInvalidRequest)
	}
	resolved, err := resolve(ctx, part.Ref, part.Version, part.Kind)
	if err != nil {
		return "", fmt.Errorf("%w: asset reference is not authorized for provider transport", api.ErrInvalidRequest)
	}
	transport := strings.TrimSpace(resolved.URL)
	if transport == "" || strings.ContainsAny(transport, "\r\n\x00") {
		return "", fmt.Errorf("%w: authorized asset location is invalid", api.ErrInvalidRequest)
	}
	parsed, err := outbound.CheckURL(transport, outbound.Policy{})
	if err != nil || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: authorized asset location is invalid", api.ErrInvalidRequest)
	}
	return transport, nil
}

// resolveImageAsset enforces that the selected text protocol can express this
// asset kind before asking the host for a URL. The three built-in text
// protocols carry images only; video/audio/file assets fail explicitly.
func resolveImageAsset(ctx context.Context, resolve AssetResolver, part canonicalPart, protocol string) (string, error) {
	if part.Kind != "image" {
		return "", fmt.Errorf("%w: %s text protocol cannot carry %s asset content", api.ErrInvalidRequest, protocol, part.Kind)
	}
	return resolveAssetPart(ctx, resolve, part)
}

type toolCallOut struct {
	CallID string         `json:"call_id"`
	Name   string         `json:"name"`
	Args   map[string]any `json:"args"`
}

// BuildAgent implements the optional tool-capable text facet. The request map
// is the canonical model-step request plus resolved frozen tool schemas added
// by the agent runtime. Asset parts are refused here: only the trusted
// composition root can authorize them through BuildAgentWithAssets.
func (a *Adapter) BuildAgent(ctx context.Context, c api.AgentRequestContext) (api.RequestSpec, error) {
	return a.buildAgent(ctx, c, nil)
}

// BuildAgentWithAssets implements AssetAgentAdapter. The host supplies the
// owner-scoped asset resolver; canonical content keeps only pinned references.
func (a *Adapter) BuildAgentWithAssets(ctx context.Context, c api.AgentRequestContext, resolve AssetResolver) (api.RequestSpec, error) {
	if resolve == nil {
		return api.RequestSpec{}, fmt.Errorf("%w: asset content needs an authorized resolver before provider submission", api.ErrInvalidRequest)
	}
	return a.buildAgent(ctx, c, resolve)
}

// buildAgent implements the optional tool-capable text facet. The request map
// is the canonical model-step request plus resolved frozen tool schemas added
// by the agent runtime. The three text protocols keep their distinct wire
// shapes; none accepts provider credentials from this layer.
func (a *Adapter) buildAgent(ctx context.Context, c api.AgentRequestContext, resolve AssetResolver) (api.RequestSpec, error) {
	req, err := decodeAgentRequest(c.Request)
	if err != nil {
		return api.RequestSpec{}, err
	}
	if strings.TrimSpace(c.Model) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	spec := api.RequestSpec{Method: "POST", ContentType: "application/json", Headers: map[string]string{}}
	reasoning := strings.TrimSpace(req.Reasoning)
	switch a.kind {
	case "chat-completion":
		spec.Path = "/v1/chat/completions"
		messages := make([]map[string]any, 0, len(req.Messages)+1)
		if strings.TrimSpace(req.System) != "" {
			messages = append(messages, map[string]any{"role": "system", "content": req.System})
		}
		for _, message := range req.Messages {
			parts, err := decodeCanonicalContent(message.Content)
			if err != nil {
				return api.RequestSpec{}, err
			}
			switch message.Role {
			case "assistant":
				if hasAssetPart(parts) {
					return api.RequestSpec{}, fmt.Errorf("%w: chat-completion assistant content cannot carry asset content", api.ErrInvalidRequest)
				}
				text := textOfParts(parts)
				calls := make([]map[string]any, 0)
				for _, part := range parts {
					if part.Type != "tool_call" {
						continue
					}
					args, _ := json.Marshal(part.Args)
					calls = append(calls, map[string]any{"id": part.CallID, "type": "function",
						"function": map[string]any{"name": part.Name, "arguments": string(args)}})
				}
				msg := map[string]any{"role": "assistant"}
				if text != "" {
					msg["content"] = text
				} else {
					msg["content"] = nil
				}
				if len(calls) > 0 {
					msg["tool_calls"] = calls
				}
				messages = append(messages, msg)
			case "tool":
				text, err := textOnlyParts(parts, "chat-completion tool content")
				if err != nil {
					return api.RequestSpec{}, err
				}
				msg := map[string]any{"role": "tool", "content": text}
				if strings.TrimSpace(message.ToolCallID) != "" {
					msg["tool_call_id"] = message.ToolCallID
				}
				messages = append(messages, msg)
			case "user":
				content, err := a.chatUserContent(ctx, parts, resolve)
				if err != nil {
					return api.RequestSpec{}, err
				}
				messages = append(messages, map[string]any{"role": "user", "content": content})
			default:
				return api.RequestSpec{}, fmt.Errorf("%w: unsupported message role %q", api.ErrInvalidRequest, message.Role)
			}
		}
		body := map[string]any{"model": c.Model, "stream": false, "messages": messages}
		if req.MaxOutputTokens > 0 {
			body["max_tokens"] = req.MaxOutputTokens
		}
		if tools := chatTools(req); len(tools) > 0 {
			body["tools"] = tools
		}
		if reasoning != "" && reasoning != "off" {
			effort, err := openAIReasoningEffort(a.kind, reasoning)
			if err != nil {
				return api.RequestSpec{}, err
			}
			body["reasoning_effort"] = effort
		}
		spec.Body = body
	case "openai-response":
		spec.Path = "/v1/responses"
		items := make([]map[string]any, 0, len(req.Messages))
		for _, message := range req.Messages {
			parts, err := decodeCanonicalContent(message.Content)
			if err != nil {
				return api.RequestSpec{}, err
			}
			if message.Role == "user" && hasAssetPart(parts) {
				content, err := a.responseUserContent(ctx, parts, resolve)
				if err != nil {
					return api.RequestSpec{}, err
				}
				items = append(items, map[string]any{"role": message.Role, "content": content})
				continue
			}
			text, err := textOnlyParts(parts, "openai-response "+message.Role+" content")
			if err != nil {
				return api.RequestSpec{}, err
			}
			items = append(items, map[string]any{"role": message.Role, "content": text})
		}
		body := map[string]any{"model": c.Model, "input": items}
		if strings.TrimSpace(req.System) != "" {
			body["instructions"] = req.System
		}
		if req.MaxOutputTokens > 0 {
			body["max_output_tokens"] = req.MaxOutputTokens
		}
		tools := make([]map[string]any, 0, len(req.ResolvedTools))
		for _, tool := range req.ResolvedTools {
			if strings.TrimSpace(tool.Name) == "" {
				continue
			}
			def := map[string]any{"type": "function", "name": tool.Name}
			if strings.TrimSpace(tool.Description) != "" {
				def["description"] = tool.Description
			}
			if len(tool.InputSchema) > 0 {
				def["parameters"] = json.RawMessage(tool.InputSchema)
			}
			tools = append(tools, def)
		}
		if len(tools) > 0 {
			body["tools"] = tools
		}
		if reasoning != "" && reasoning != "off" {
			effort, err := openAIReasoningEffort(a.kind, reasoning)
			if err != nil {
				return api.RequestSpec{}, err
			}
			body["reasoning"] = map[string]any{"effort": effort}
		}
		spec.Body = body
	case "claude-api":
		// Claude extended thinking needs the thinking block and its signature
		// to round-trip through the transcript; this slice has no thinking
		// round-trip, so a reasoning level is refused rather than dropped.
		if reasoning != "" && reasoning != "off" {
			return api.RequestSpec{}, fmt.Errorf("%w: claude-api reasoning requires thinking round-trip support and is not enabled", api.ErrInvalidRequest)
		}
		spec.Path = "/v1/messages"
		spec.Headers["anthropic-version"] = "2023-06-01"
		body := map[string]any{"model": c.Model, "max_tokens": 4096}
		if req.MaxOutputTokens > 0 {
			body["max_tokens"] = req.MaxOutputTokens
		}
		if strings.TrimSpace(req.System) != "" {
			body["system"] = req.System
		}
		messages := make([]map[string]any, 0, len(req.Messages))
		for _, message := range req.Messages {
			parts, err := decodeCanonicalContent(message.Content)
			if err != nil {
				return api.RequestSpec{}, err
			}
			switch message.Role {
			case "assistant":
				blocks := make([]map[string]any, 0, len(parts))
				for _, part := range parts {
					switch part.Type {
					case "text":
						if part.Text != "" {
							blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
						}
					case "asset":
						return api.RequestSpec{}, fmt.Errorf("%w: claude-api assistant content cannot carry asset content", api.ErrInvalidRequest)
					case "tool_call":
						blocks = append(blocks, map[string]any{"type": "tool_use", "id": part.CallID,
							"name": part.Name, "input": part.Args})
					}
				}
				messages = append(messages, map[string]any{"role": "assistant", "content": blocks})
			case "tool":
				text, err := textOnlyParts(parts, "claude-api tool content")
				if err != nil {
					return api.RequestSpec{}, err
				}
				block := map[string]any{"type": "tool_result", "tool_use_id": message.ToolCallID,
					"content": text}
				messages = append(messages, map[string]any{"role": "user", "content": []map[string]any{block}})
			case "user":
				content, err := a.claudeUserContent(ctx, parts, resolve)
				if err != nil {
					return api.RequestSpec{}, err
				}
				messages = append(messages, map[string]any{"role": "user", "content": content})
			default:
				return api.RequestSpec{}, fmt.Errorf("%w: unsupported message role %q", api.ErrInvalidRequest, message.Role)
			}
		}
		body["messages"] = messages
		if tools := claudeTools(req); len(tools) > 0 {
			body["tools"] = tools
		}
		spec.Body = body
	default:
		return api.RequestSpec{}, fmt.Errorf("%w: text kind %q has no agent facet", api.ErrInvalidRequest, a.kind)
	}
	return spec, nil
}

// chatUserContent keeps a text-only user message as a plain string and uses
// the OpenAI chat-completion content-parts array only when an image is present.
// The signed URL appears only in image_url, never in a text part.
func (a *Adapter) chatUserContent(ctx context.Context, parts []canonicalPart, resolve AssetResolver) (any, error) {
	if !hasAssetPart(parts) {
		return textOnlyParts(parts, "chat-completion user content")
	}
	blocks := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
			}
		case "asset":
			transport, err := resolveImageAsset(ctx, resolve, part, "chat-completion")
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, map[string]any{"type": "image_url", "image_url": map[string]any{"url": transport}})
		case "tool_call":
			return nil, fmt.Errorf("%w: user content cannot carry tool calls", api.ErrInvalidRequest)
		}
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("%w: user message has no provider content", api.ErrInvalidRequest)
	}
	return blocks, nil
}

// responseUserContent uses the Responses API input parts: input_text for text
// and input_image with the authorized URL for images (images only).
func (a *Adapter) responseUserContent(ctx context.Context, parts []canonicalPart, resolve AssetResolver) ([]map[string]any, error) {
	blocks := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "input_text", "text": part.Text})
			}
		case "asset":
			transport, err := resolveImageAsset(ctx, resolve, part, "openai-response")
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, map[string]any{"type": "input_image", "image_url": transport})
		case "tool_call":
			return nil, fmt.Errorf("%w: user content cannot carry tool calls", api.ErrInvalidRequest)
		}
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("%w: user message has no provider content", api.ErrInvalidRequest)
	}
	return blocks, nil
}

// claudeUserContent uses Anthropic content blocks: text plus an image block
// whose source is the authorized URL (images only).
func (a *Adapter) claudeUserContent(ctx context.Context, parts []canonicalPart, resolve AssetResolver) (any, error) {
	if !hasAssetPart(parts) {
		return textOnlyParts(parts, "claude-api user content")
	}
	blocks := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
			}
		case "asset":
			transport, err := resolveImageAsset(ctx, resolve, part, "claude-api")
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, map[string]any{"type": "image",
				"source": map[string]any{"type": "url", "url": transport}})
		case "tool_call":
			return nil, fmt.Errorf("%w: user content cannot carry tool calls", api.ErrInvalidRequest)
		}
	}
	if len(blocks) == 0 {
		return nil, fmt.Errorf("%w: user message has no provider content", api.ErrInvalidRequest)
	}
	return blocks, nil
}

func chatTools(req agentRequest) []map[string]any {
	tools := make([]map[string]any, 0, len(req.ResolvedTools))
	for _, tool := range req.ResolvedTools {
		if strings.TrimSpace(tool.Name) == "" {
			continue
		}
		fn := map[string]any{"name": tool.Name}
		if strings.TrimSpace(tool.Description) != "" {
			fn["description"] = tool.Description
		}
		if len(tool.InputSchema) > 0 {
			fn["parameters"] = json.RawMessage(tool.InputSchema)
		}
		tools = append(tools, map[string]any{"type": "function", "function": fn})
	}
	return tools
}

func claudeTools(req agentRequest) []map[string]any {
	tools := make([]map[string]any, 0, len(req.ResolvedTools))
	for _, tool := range req.ResolvedTools {
		if strings.TrimSpace(tool.Name) == "" {
			continue
		}
		def := map[string]any{"name": tool.Name}
		if strings.TrimSpace(tool.Description) != "" {
			def["description"] = tool.Description
		}
		if len(tool.InputSchema) > 0 {
			def["input_schema"] = json.RawMessage(tool.InputSchema)
		}
		tools = append(tools, def)
	}
	return tools
}

// ParseAgent implements the optional tool-capable text facet and returns the
// provider-neutral canonical `{call_id,name,args}` tool calls plus the raw
// usage map for Task/Billing settlement.
func (a *Adapter) ParseAgent(_ context.Context, body []byte) (api.AgentResult, error) {
	var object map[string]any
	if err := json.Unmarshal(body, &object); err != nil {
		return api.AgentResult{}, fmt.Errorf("%w: decode agent text response: %v", api.ErrInvalidResponse, err)
	}
	result := api.AgentResult{}
	switch a.kind {
	case "chat-completion":
		if choices, ok := object["choices"].([]any); ok && len(choices) > 0 {
			if first, ok := choices[0].(map[string]any); ok {
				if message, ok := first["message"].(map[string]any); ok {
					result.Text = contentText(message["content"])
					if calls, ok := message["tool_calls"].([]any); ok {
						for _, raw := range calls {
							call, ok := raw.(map[string]any)
							if !ok {
								return api.AgentResult{}, fmt.Errorf("%w: malformed tool call", api.ErrInvalidResponse)
							}
							fn, _ := call["function"].(map[string]any)
							id, _ := call["id"].(string)
							name, _ := fn["name"].(string)
							argsRaw, _ := fn["arguments"].(string)
							args, err := decodeArgsObject(argsRaw)
							if err != nil || strings.TrimSpace(id) == "" || strings.TrimSpace(name) == "" {
								return api.AgentResult{}, fmt.Errorf("%w: malformed tool call", api.ErrInvalidResponse)
							}
							result.ToolCalls = append(result.ToolCalls, toolCallOut{CallID: id, Name: name, Args: args}.mapValue())
						}
					}
				}
			}
		}
	case "openai-response":
		if text, ok := object["output_text"].(string); ok {
			result.Text = text
		}
		if output, ok := object["output"].([]any); ok {
			var texts []string
			for _, raw := range output {
				item, _ := raw.(map[string]any)
				if item == nil {
					continue
				}
				if item["type"] == "function_call" {
					callID, _ := item["call_id"].(string)
					name, _ := item["name"].(string)
					argsRaw, _ := item["arguments"].(string)
					args, err := decodeArgsObject(argsRaw)
					if err != nil || callID == "" || name == "" {
						return api.AgentResult{}, fmt.Errorf("%w: malformed function call", api.ErrInvalidResponse)
					}
					result.ToolCalls = append(result.ToolCalls, toolCallOut{CallID: callID, Name: name, Args: args}.mapValue())
					continue
				}
				if content, ok := item["content"].([]any); ok {
					for _, part := range content {
						if m, ok := part.(map[string]any); ok {
							if text, ok := m["text"].(string); ok {
								texts = append(texts, text)
							}
						}
					}
				}
			}
			if result.Text == "" && len(texts) > 0 {
				result.Text = strings.Join(texts, "")
			}
		}
	case "claude-api":
		if content, ok := object["content"].([]any); ok {
			var texts []string
			for _, raw := range content {
				block, _ := raw.(map[string]any)
				if block == nil {
					continue
				}
				switch block["type"] {
				case "text":
					if text, ok := block["text"].(string); ok {
						texts = append(texts, text)
					}
				case "tool_use":
					id, _ := block["id"].(string)
					name, _ := block["name"].(string)
					args, _ := block["input"].(map[string]any)
					if id == "" || name == "" {
						return api.AgentResult{}, fmt.Errorf("%w: malformed tool_use block", api.ErrInvalidResponse)
					}
					if args == nil {
						args = map[string]any{}
					}
					result.ToolCalls = append(result.ToolCalls, toolCallOut{CallID: id, Name: name, Args: args}.mapValue())
				}
			}
			result.Text = strings.Join(texts, "")
		}
	default:
		return api.AgentResult{}, fmt.Errorf("%w: text kind %q has no agent facet", api.ErrInvalidResponse, a.kind)
	}
	if usage, ok := object["usage"].(map[string]any); ok {
		result.Usage = usage
	}
	if result.Text == "" && len(result.ToolCalls) == 0 && result.Usage == nil {
		return api.AgentResult{}, fmt.Errorf("%w: text response had no content", api.ErrInvalidResponse)
	}
	return result, nil
}

func (c toolCallOut) mapValue() map[string]any {
	return map[string]any{"call_id": c.CallID, "name": c.Name, "args": c.Args}
}

func decodeArgsObject(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return nil, fmt.Errorf("%w: tool arguments must be a JSON object", api.ErrInvalidResponse)
	}
	return out, nil
}
