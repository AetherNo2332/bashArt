package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	api "bashart/backend/capability/provider/api"
)

const canonicalContentPrefix = "\u0001bashart/content/v1\u0001"

type canonicalPart struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Ref     string         `json:"ref,omitempty"`
	Version string         `json:"version,omitempty"`
	Kind    string         `json:"kind,omitempty"`
	CallID  string         `json:"call_id,omitempty"`
	Name    string         `json:"name,omitempty"`
	Args    map[string]any `json:"args,omitempty"`
}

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
	MaxOutputTokens int `json:"max_output_tokens"`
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

// decodeCanonicalContent mirrors the TS canonical envelope. Plain text stays a
// single text part. The envelope carries ordered text, pinned asset references
// and assistant tool calls; no URL or credential is ever encoded here.
func decodeCanonicalContent(content string) ([]canonicalPart, error) {
	if !strings.HasPrefix(content, canonicalContentPrefix) {
		return []canonicalPart{{Type: "text", Text: content}}, nil
	}
	var envelope struct {
		Parts []canonicalPart `json:"parts"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(content, canonicalContentPrefix)), &envelope); err != nil ||
		len(envelope.Parts) == 0 {
		return nil, fmt.Errorf("%w: malformed canonical content envelope", api.ErrInvalidRequest)
	}
	for _, part := range envelope.Parts {
		switch part.Type {
		case "text":
		case "asset":
			return nil, fmt.Errorf("%w: asset content needs an authorized resolver before provider submission", api.ErrInvalidRequest)
		case "tool_call":
			if strings.TrimSpace(part.CallID) == "" || strings.TrimSpace(part.Name) == "" {
				return nil, fmt.Errorf("%w: tool_call part needs call_id and name", api.ErrInvalidRequest)
			}
		default:
			return nil, fmt.Errorf("%w: unsupported canonical content part %q", api.ErrInvalidRequest, part.Type)
		}
	}
	return envelope.Parts, nil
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

type toolCallOut struct {
	CallID string         `json:"call_id"`
	Name   string         `json:"name"`
	Args   map[string]any `json:"args"`
}

// BuildAgent implements the optional tool-capable text facet. The request map
// is the canonical model-step request plus resolved frozen tool schemas added
// by the agent runtime. The three text protocols keep their distinct wire
// shapes; none accepts provider credentials from this layer.
func (a *Adapter) BuildAgent(_ context.Context, c api.AgentRequestContext) (api.RequestSpec, error) {
	req, err := decodeAgentRequest(c.Request)
	if err != nil {
		return api.RequestSpec{}, err
	}
	if strings.TrimSpace(c.Model) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	spec := api.RequestSpec{Method: "POST", ContentType: "application/json", Headers: map[string]string{}}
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
				msg := map[string]any{"role": "tool", "content": textOfParts(parts)}
				if strings.TrimSpace(message.ToolCallID) != "" {
					msg["tool_call_id"] = message.ToolCallID
				}
				messages = append(messages, msg)
			case "user":
				messages = append(messages, map[string]any{"role": "user", "content": textOfParts(parts)})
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
		spec.Body = body
	case "openai-response":
		spec.Path = "/v1/responses"
		items := make([]map[string]any, 0, len(req.Messages))
		for _, message := range req.Messages {
			parts, err := decodeCanonicalContent(message.Content)
			if err != nil {
				return api.RequestSpec{}, err
			}
			items = append(items, map[string]any{"role": message.Role, "content": textOfParts(parts)})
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
		spec.Body = body
	case "claude-api":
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
					case "tool_call":
						blocks = append(blocks, map[string]any{"type": "tool_use", "id": part.CallID,
							"name": part.Name, "input": part.Args})
					}
				}
				messages = append(messages, map[string]any{"role": "assistant", "content": blocks})
			case "tool":
				block := map[string]any{"type": "tool_result", "tool_use_id": message.ToolCallID,
					"content": textOfParts(parts)}
				messages = append(messages, map[string]any{"role": "user", "content": []map[string]any{block}})
			case "user":
				messages = append(messages, map[string]any{"role": "user", "content": textOfParts(parts)})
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
