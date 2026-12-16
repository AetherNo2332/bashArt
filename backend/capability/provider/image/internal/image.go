package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	api "bashart/backend/capability/provider/api"
)

// Deps selects one explicit image adapter kind.
type Deps struct {
	Kind string
}

// Adapter is an explicit built-in image protocol adapter.
type Adapter struct {
	kind string
}

// New builds the requested kind without any fallback.
func New(deps Deps) (*Adapter, error) {
	kind := strings.ToLower(strings.TrimSpace(deps.Kind))
	switch kind {
	case "openai", "gemini", "ark", "grok", "jimeng":
		return &Adapter{kind: kind}, nil
	default:
		return nil, fmt.Errorf("%w: image kind %q", api.ErrUnsupportedKind, deps.Kind)
	}
}

// Metadata implements protocol.Adapter.
func (a *Adapter) Metadata() api.Metadata {
	return api.Metadata{ID: "image." + a.kind, Version: "1.0.0", Name: a.kind, Vendor: "builtin",
		Categories: []api.Capability{"image"}, Scopes: []api.Surface{"admin.system-channel", "canvas"},
		Enabled: true, Execution: "builtin"}
}

// BuildCreate implements protocol.Adapter.
func (a *Adapter) BuildCreate(_ context.Context, c api.RequestContext) (api.RequestSpec, error) {
	r := c.Request
	if strings.TrimSpace(r.Model) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	model := strings.TrimSpace(r.Model)
	refs := collectImageRefs(r)
	body := map[string]any{}
	spec := api.RequestSpec{Method: "POST", ContentType: "application/json"}
	switch a.kind {
	case "openai":
		spec.Path = "/v1/images/generations"
		body["model"], body["prompt"] = model, r.Prompt
		body["n"] = max(1, r.ImageCount)
		body["size"] = resolutionOr(r.Resolution, "1024x1024")
		if len(refs) > 0 {
			body["image"] = mediaURLs(refs)
		}
	case "grok":
		spec.Path = "/v1/images/generations"
		body["model"], body["prompt"], body["n"] = model, r.Prompt, max(1, r.ImageCount)
		body["response_format"] = "url"
		if len(refs) > 0 {
			body["image"] = mediaURLs(refs)
		}
	case "ark", "jimeng":
		spec.Path = "/api/v3/images/generations"
		body["model"], body["prompt"] = model, r.Prompt
		body["size"] = resolutionOr(r.Resolution, "1024x1024")
		body["response_format"] = "url"
		if r.ImageCount > 0 {
			body["n"] = r.ImageCount
		}
		if len(refs) > 0 {
			body["image"] = mediaURLs(refs)
		}
	case "gemini":
		spec.Path = "/v1beta/models/" + url.PathEscape(model) + ":generateContent"
		parts := []any{map[string]any{"text": r.Prompt}}
		for _, ref := range refs {
			if inline := geminiInlinePart(ref); inline != nil {
				parts = append(parts, inline)
				continue
			}
			if ref.URL != "" {
				parts = append(parts, map[string]any{"fileData": map[string]any{"fileUri": ref.URL}})
			}
		}
		body["contents"] = []any{map[string]any{"role": "user", "parts": parts}}
		if len(r.Images) > 0 {
			body["generationConfig"] = map[string]any{"responseModalities": []string{"IMAGE"}}
		}
	}
	spec.Body = body
	return spec, nil
}

func geminiInlinePart(ref api.MediaReference) map[string]any {
	raw := ref.DataURL
	if !strings.HasPrefix(raw, "data:") {
		return nil
	}
	meta, data, ok := strings.Cut(strings.TrimPrefix(raw, "data:"), ",")
	if !ok {
		return nil
	}
	mime, _, _ := strings.Cut(meta, ";base64")
	return map[string]any{"inlineData": map[string]any{"mimeType": mime, "data": data}}
}

// ParseCreate implements protocol.Adapter.
func (a *Adapter) ParseCreate(_ context.Context, body []byte) (api.CreateResult, error) {
	return a.parse(body)
}

func (a *Adapter) parse(body []byte) (api.CreateResult, error) {
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return api.CreateResult{}, fmt.Errorf("%w: decode image response: %v", api.ErrInvalidResponse, err)
	}
	images := collectFromRoot(root)
	status := normalizedStatus(root)
	result := &api.Result{}
	if len(images) > 0 {
		result.Images = images
		if status == "" {
			status = "succeeded"
		}
	}
	if status == "" {
		if taskIDOf(root) != "" {
			status = "pending"
		} else {
			return api.CreateResult{}, fmt.Errorf("%w: image response has neither images nor task id", api.ErrInvalidResponse)
		}
	}
	out := api.CreateResult{TaskID: taskIDOf(root), Status: api.Status(status)}
	if len(images) > 0 {
		out.Result = result
	}
	if message := errorMessage(root); message != "" {
		out.Message = message
	}
	return out, nil
}

func normalizedStatus(root map[string]any) string {
	for _, key := range []string{"status", "state"} {
		value, _ := root[key].(string)
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "queued", "pending", "waiting", "submitted":
			return "pending"
		case "running", "processing", "in_progress", "in-progress":
			return "processing"
		case "succeeded", "success", "completed", "done":
			return "succeeded"
		case "failed", "error":
			return "failed"
		case "cancelled", "canceled":
			return "cancelled"
		}
	}
	if done, ok := root["done"].(bool); ok && done {
		return "succeeded"
	}
	return ""
}

func taskIDOf(root map[string]any) string {
	for _, key := range []string{"task_id", "taskId", "id", "name"} {
		if value, ok := root[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if data, ok := root["data"].(map[string]any); ok {
		if value, ok := data["task_id"].(string); ok {
			return value
		}
	}
	return ""
}

func errorMessage(root map[string]any) string {
	if value, ok := root["error"].(string); ok {
		return value
	}
	if value, ok := root["error"].(map[string]any); ok {
		if message, ok := value["message"].(string); ok {
			return message
		}
	}
	if message, ok := root["message"].(string); ok {
		return message
	}
	return ""
}

func collectImageRefs(r api.GenerationRequest) []api.MediaReference {
	out := append([]api.MediaReference(nil), r.Images...)
	for _, ref := range r.Inputs {
		if ref.Kind == "" || strings.EqualFold(ref.Kind, "image") {
			out = append(out, ref)
		}
	}
	return out
}

func mediaURLs(refs []api.MediaReference) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref.URL != "" {
			out = append(out, ref.URL)
		} else if ref.DataURL != "" {
			out = append(out, ref.DataURL)
		}
	}
	return out
}

func resolutionOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func collectFromRoot(root map[string]any) []api.MediaReference {
	var out []api.MediaReference
	for _, key := range []string{"data", "images", "output", "result", "results", "candidates", "content"} {
		if value, ok := root[key]; ok {
			out = append(out, collectImageRefsAny(value, 0)...)
		}
	}
	return out
}

func collectImageRefsAny(value any, depth int) []api.MediaReference {
	if depth > 8 || value == nil {
		return nil
	}
	var out []api.MediaReference
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			out = append(out, collectImageRefsAny(item, depth+1)...)
		}
	case map[string]any:
		appendRef := func(ref api.MediaReference) {
			if ref.URL != "" || ref.DataURL != "" {
				out = append(out, ref)
			}
		}
		for _, key := range []string{"url", "image_url", "imageUrl", "uri"} {
			if text, ok := typed[key].(string); ok && text != "" {
				appendRef(api.MediaReference{Kind: "image", URL: text})
				break
			}
		}
		for _, key := range []string{"b64_json", "b64Json", "base64"} {
			if text, ok := typed[key].(string); ok && text != "" {
				appendRef(api.MediaReference{Kind: "image", DataURL: "data:image/png;base64," + text})
				break
			}
		}
		if inline, ok := typed["inlineData"].(map[string]any); ok {
			data, _ := inline["data"].(string)
			mime, _ := inline["mimeType"].(string)
			if data != "" {
				if mime == "" {
					mime = "image/png"
				}
				appendRef(api.MediaReference{Kind: "image", DataURL: "data:" + mime + ";base64," + data})
			}
		}
		if inline, ok := typed["inline_data"].(map[string]any); ok {
			data, _ := inline["data"].(string)
			mime, _ := inline["mime_type"].(string)
			if data != "" {
				if mime == "" {
					mime = "image/png"
				}
				appendRef(api.MediaReference{Kind: "image", DataURL: "data:" + mime + ";base64," + data})
			}
		}
		if len(out) > 0 {
			return out
		}
		for _, key := range []string{"data", "images", "output", "result", "results", "candidates", "content", "parts"} {
			if child, ok := typed[key]; ok {
				out = append(out, collectImageRefsAny(child, depth+1)...)
			}
		}
	}
	return out
}

func (a *Adapter) pollPath(taskID string) string {
	id := url.PathEscape(strings.TrimSpace(taskID))
	switch a.kind {
	case "ark", "jimeng":
		return "/api/v3/images/generations/" + id
	case "gemini":
		return "/v1beta/" + id
	default:
		return "/v1/images/generations/" + id
	}
}

// BuildPoll implements protocol.Adapter.
func (a *Adapter) BuildPoll(_ context.Context, c api.PollContext) (api.RequestSpec, error) {
	if strings.TrimSpace(c.TaskID) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: task id is required", api.ErrInvalidRequest)
	}
	return api.RequestSpec{Method: "GET", Path: a.pollPath(c.TaskID)}, nil
}

// ParsePoll implements protocol.Adapter.
func (a *Adapter) ParsePoll(_ context.Context, _ api.PollContext, body []byte) (api.PollResult, error) {
	created, err := a.parse(body)
	if err != nil {
		return api.PollResult{}, err
	}
	return api.PollResult{TaskID: created.TaskID, Status: created.Status, Result: created.Result, Message: created.Message}, nil
}

// BuildCancel implements protocol.Adapter.
func (a *Adapter) BuildCancel(_ context.Context, c api.PollContext) (api.RequestSpec, error) {
	if strings.TrimSpace(c.TaskID) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: task id is required", api.ErrInvalidRequest)
	}
	return api.RequestSpec{Method: "DELETE", Path: a.pollPath(c.TaskID)}, nil
}
