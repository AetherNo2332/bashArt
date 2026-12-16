package internal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	api "bashart/backend/capability/provider/api"
)

// Deps selects one explicit audio adapter kind.
type Deps struct {
	Kind string
}

// Adapter is a built-in audio protocol adapter.
type Adapter struct {
	kind string
}

// New builds the requested kind without fallback.
func New(deps Deps) (*Adapter, error) {
	kind := strings.ToLower(strings.TrimSpace(deps.Kind))
	switch kind {
	case "openai", "async", "doubao-tts":
		return &Adapter{kind: kind}, nil
	default:
		return nil, fmt.Errorf("%w: audio kind %q", api.ErrUnsupportedKind, deps.Kind)
	}
}

// Metadata implements protocol.Adapter.
func (a *Adapter) Metadata() api.Metadata {
	id := a.kind
	if id == "doubao-tts" {
		id = "doubao-tts"
	}
	return api.Metadata{ID: "audio." + id, Version: "1.0.0", Name: id, Vendor: "builtin",
		Categories: []api.Capability{"audio"}, Scopes: []api.Surface{"admin.system-channel", "canvas"},
		Enabled: true, Execution: "builtin"}
}

// BuildCreate implements protocol.Adapter.
func (a *Adapter) BuildCreate(_ context.Context, c api.RequestContext) (api.RequestSpec, error) {
	r := c.Request
	if strings.TrimSpace(r.Model) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	text := strings.TrimSpace(r.Prompt)
	if text == "" {
		text = r.Instructions
	}
	voice := stringOption(r.Extra, "voice", "alloy")
	format := stringOption(r.Extra, "response_format", "mp3")
	if r.Output.Format != "" {
		format = r.Output.Format
	}
	body := map[string]any{"model": r.Model}
	spec := api.RequestSpec{Method: "POST", ContentType: "application/json"}
	switch a.kind {
	case "openai":
		spec.Path = "/v1/audio/speech"
		body["input"], body["voice"], body["response_format"] = text, voice, format
	case "async":
		spec.Path = "/v1/audio/generations"
		body["input"], body["voice"], body["response_format"] = text, voice, format
	case "doubao-tts":
		spec.Path = "/api/v1/tts"
		body["text"], body["voice"], body["response_format"] = text, voice, format
	}
	spec.Body = body
	return spec, nil
}

func stringOption(values map[string]any, key, fallback string) string {
	if value, ok := values[key].(string); ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

// ParseCreate implements protocol.Adapter.
func (a *Adapter) ParseCreate(_ context.Context, body []byte) (api.CreateResult, error) {
	return a.parse(body)
}

func (a *Adapter) parse(body []byte) (api.CreateResult, error) {
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		if len(body) == 0 {
			return api.CreateResult{}, fmt.Errorf("%w: empty audio response", api.ErrInvalidResponse)
		}
		return api.CreateResult{Status: "succeeded", Result: &api.Result{Audios: []api.MediaReference{{
			Kind: "audio", DataURL: "data:audio/mpeg;base64," + base64.StdEncoding.EncodeToString(body),
		}}}}, nil
	}
	audios := collectAudio(root)
	status := normalizedStatus(root)
	id := taskIDOf(root)
	if len(audios) > 0 && status == "" {
		status = "succeeded"
	}
	if status == "" && id != "" {
		status = "pending"
	}
	if status == "" {
		if message := errorMessage(root); message != "" {
			return api.CreateResult{}, fmt.Errorf("%w: %s", api.ErrInvalidResponse, message)
		}
		return api.CreateResult{}, fmt.Errorf("%w: audio response has no audio or task id", api.ErrInvalidResponse)
	}
	out := api.CreateResult{TaskID: id, Status: api.Status(status), Message: errorMessage(root)}
	if len(audios) > 0 {
		out.Result = &api.Result{Audios: audios}
	}
	return out, nil
}

func collectAudio(root map[string]any) []api.MediaReference {
	var out []api.MediaReference
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		ref := api.MediaReference{Kind: "audio"}
		if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") || strings.HasPrefix(value, "data:") {
			ref.URL = value
		} else {
			ref.DataURL = "data:audio/mpeg;base64," + value
		}
		out = append(out, ref)
	}
	for _, key := range []string{"audio_url", "audioUrl"} {
		if value, ok := root[key].(string); ok {
			add(value)
		}
	}
	for _, key := range []string{"audio", "data"} {
		if value, ok := root[key].(string); ok {
			add(value)
		}
	}
	for _, key := range []string{"audios", "results"} {
		if items, ok := root[key].([]any); ok {
			for _, item := range items {
				switch typed := item.(type) {
				case string:
					add(typed)
				case map[string]any:
					for _, sub := range []string{"url", "audio_url", "data", "b64_json"} {
						if value, ok := typed[sub].(string); ok {
							add(value)
							break
						}
					}
				}
			}
		}
	}
	return out
}

func normalizedStatus(root map[string]any) string {
	for _, key := range []string{"status", "state"} {
		value, _ := root[key].(string)
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "queued", "pending", "submitted", "waiting":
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
	return ""
}

func taskIDOf(root map[string]any) string {
	for _, key := range []string{"task_id", "taskId", "id"} {
		if value, ok := root[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	if data, ok := root["data"].(map[string]any); ok {
		for _, key := range []string{"task_id", "id"} {
			if value, ok := data[key].(string); ok {
				return value
			}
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

// BuildPoll implements protocol.Adapter.
func (a *Adapter) BuildPoll(_ context.Context, c api.PollContext) (api.RequestSpec, error) {
	if a.kind != "async" {
		return api.RequestSpec{}, fmt.Errorf("%w: %s audio is synchronous and has no poll request", api.ErrInvalidRequest, a.kind)
	}
	if strings.TrimSpace(c.TaskID) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: task id is required", api.ErrInvalidRequest)
	}
	return api.RequestSpec{Method: "GET", Path: "/v1/audio/generations/" + strings.TrimSpace(c.TaskID)}, nil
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
	if a.kind != "async" {
		return api.RequestSpec{}, fmt.Errorf("%w: %s audio is synchronous", api.ErrInvalidRequest, a.kind)
	}
	if strings.TrimSpace(c.TaskID) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: task id is required", api.ErrInvalidRequest)
	}
	return api.RequestSpec{Method: "DELETE", Path: "/v1/audio/generations/" + strings.TrimSpace(c.TaskID)}, nil
}
