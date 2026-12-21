package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"bashart/backend/capability/protocol/api"
)

// Deps is the raw manifest document.
type Deps struct {
	Data []byte
}

// T is a parsed manifest adapter.
type T struct {
	adapter *adapter
}

// New parses and validates the document.
func New(deps Deps) (*T, error) {
	var doc document
	if err := json.Unmarshal(deps.Data, &doc); err != nil {
		return nil, fmt.Errorf("%w: decode: %v", api.ErrInvalidManifest, err)
	}
	if err := validateDocument(&doc); err != nil {
		return nil, err
	}
	return &T{adapter: &adapter{doc: doc}}, nil
}

// Adapter returns the immutable adapter.
func (t *T) Adapter() (api.Adapter, error) {
	if t == nil || t.adapter == nil {
		return nil, fmt.Errorf("%w: nil adapter", api.ErrInvalidManifest)
	}
	return t.adapter, nil
}

type document struct {
	APIVersion    string         `json:"apiVersion"`
	ID            string         `json:"id"`
	Version       string         `json:"version"`
	Name          string         `json:"name"`
	Vendor        string         `json:"vendor"`
	Description   string         `json:"description"`
	Categories    []string       `json:"categories"`
	Scopes        []string       `json:"scopes"`
	LegacyAliases []string       `json:"legacyAliases"`
	Enabled       *bool          `json:"enabled"`
	Execution     string         `json:"execution"`
	Capabilities  *capabilities  `json:"capabilities,omitempty"`
	Create        operation      `json:"create"`
	Poll          operation      `json:"poll"`
	Cancel        *operation     `json:"cancel"`
	Response      responseConfig `json:"response"`
}

type operation struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Query   map[string]string `json:"query"`
	Body    any               `json:"body"`
}

type responseConfig struct {
	TaskIDPath string            `json:"taskIdPath"`
	StatusPath string            `json:"statusPath"`
	StatusMap  map[string]string `json:"statusMap"`
	ImagesPath string            `json:"imagesPath"`
	VideosPath string            `json:"videosPath"`
	AudiosPath string            `json:"audiosPath"`
	TextPath   string            `json:"textPath"`
	UsagePath  string            `json:"usagePath"`
}

func validateDocument(doc *document) error {
	if strings.TrimSpace(doc.APIVersion) == "" {
		doc.APIVersion = "bashart.protocol/v1"
	}
	if strings.TrimSpace(doc.ID) == "" || strings.TrimSpace(doc.Version) == "" || strings.TrimSpace(doc.Name) == "" {
		return fmt.Errorf("%w: id, version and name are required", api.ErrInvalidManifest)
	}
	if len(doc.Categories) == 0 {
		return fmt.Errorf("%w: at least one category is required", api.ErrInvalidManifest)
	}
	for i, raw := range doc.Categories {
		value := api.Capability(strings.ToLower(strings.TrimSpace(raw)))
		if value != api.CapabilityText && value != api.CapabilityImage && value != api.CapabilityVideo && value != api.CapabilityAudio {
			return fmt.Errorf("%w: unknown category %q", api.ErrInvalidManifest, raw)
		}
		doc.Categories[i] = string(value)
	}
	if err := validateCapabilities(doc.Capabilities); err != nil {
		return err
	}
	if err := validateOperation("create", doc.Create, true); err != nil {
		return err
	}
	if err := validateOperation("poll", doc.Poll, true); err != nil {
		return err
	}
	if doc.Cancel != nil {
		if err := validateOperation("cancel", *doc.Cancel, false); err != nil {
			return err
		}
	}
	if strings.Contains(doc.Response.TaskIDPath, "..") || strings.Contains(doc.Response.StatusPath, "..") {
		return fmt.Errorf("%w: invalid response path", api.ErrInvalidManifest)
	}
	return nil
}

func validateOperation(name string, op operation, requireBodyMethod bool) error {
	op.Method = strings.ToUpper(strings.TrimSpace(op.Method))
	if op.Method == "" || (requireBodyMethod && op.Method == "") {
		return fmt.Errorf("%w: %s method is required", api.ErrInvalidManifest, name)
	}
	switch op.Method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return fmt.Errorf("%w: %s has unsupported method %q", api.ErrInvalidManifest, name, op.Method)
	}
	raw := strings.TrimSpace(op.Path)
	if raw == "" || strings.Contains(raw, "://") || !strings.HasPrefix(raw, "/") || strings.Contains(raw, "..") {
		return fmt.Errorf("%w: %s path must be an absolute path on the configured base URL", api.ErrInvalidManifest, name)
	}
	for _, value := range op.Headers {
		if strings.ContainsAny(value, "\r\n") || strings.ContainsAny(value, "\x00") {
			return fmt.Errorf("%w: %s header contains control characters", api.ErrInvalidManifest, name)
		}
	}
	return nil
}

type adapter struct {
	doc document
}

func (a *adapter) Metadata() api.Metadata {
	enabled := true
	if a.doc.Enabled != nil {
		enabled = *a.doc.Enabled
	}
	meta := api.Metadata{
		ID: a.doc.ID, Version: a.doc.Version, Name: a.doc.Name, Vendor: a.doc.Vendor,
		Description: a.doc.Description, LegacyAliases: append([]string(nil), a.doc.LegacyAliases...),
		Enabled: enabled, Execution: a.doc.Execution,
	}
	for _, raw := range a.doc.Categories {
		meta.Categories = append(meta.Categories, api.Capability(raw))
	}
	for _, raw := range a.doc.Scopes {
		meta.Scopes = append(meta.Scopes, api.Surface(raw))
	}
	if meta.Scopes == nil {
		meta.Scopes = []api.Surface{api.Surface("canvas")}
	}
	if meta.Execution == "" {
		meta.Execution = "declarative"
	}
	return meta
}

func (a *adapter) BuildCreate(_ context.Context, c api.RequestContext) (api.RequestSpec, error) {
	return a.build(a.doc.Create, templateValues(c.Request, ""))
}

func (a *adapter) ParseCreate(_ context.Context, body []byte) (api.CreateResult, error) {
	result, err := a.parse(body, false)
	if err != nil {
		return api.CreateResult{}, err
	}
	return result, nil
}

func (a *adapter) BuildPoll(_ context.Context, c api.PollContext) (api.RequestSpec, error) {
	return a.build(a.doc.Poll, templateValues(c.Request, c.TaskID))
}

func (a *adapter) ParsePoll(_ context.Context, _ api.PollContext, body []byte) (api.PollResult, error) {
	result, err := a.parse(body, true)
	if err != nil {
		return api.PollResult{}, err
	}
	return api.PollResult{TaskID: result.TaskID, Status: result.Status, Result: result.Result, Message: result.Message, Stage: result.Stage}, nil
}

func (a *adapter) BuildCancel(_ context.Context, c api.PollContext) (api.RequestSpec, error) {
	if a.doc.Cancel == nil {
		return api.RequestSpec{}, fmt.Errorf("%w: cancel is not declared", api.ErrInvalidManifest)
	}
	return a.build(*a.doc.Cancel, templateValues(c.Request, c.TaskID))
}

func (a *adapter) build(op operation, values map[string]string) (api.RequestSpec, error) {
	path := expand(op.Path, values)
	if strings.Contains(path, "{{") {
		return api.RequestSpec{}, fmt.Errorf("%w: unresolved path placeholder", api.ErrInvalidManifest)
	}
	if _, err := url.Parse(path); err != nil {
		return api.RequestSpec{}, fmt.Errorf("%w: path: %v", api.ErrInvalidManifest, err)
	}
	headers := make(map[string]string, len(op.Headers))
	for k, v := range op.Headers {
		headers[k] = expand(v, values)
	}
	var query map[string][]string
	if len(op.Query) > 0 {
		query = map[string][]string{}
		for k, v := range op.Query {
			query[k] = []string{expand(v, values)}
		}
	}
	spec := api.RequestSpec{
		Method: strings.ToUpper(op.Method), Path: path, Headers: headers, Query: query,
		ContentType: "application/json",
	}
	if op.Body != nil {
		spec.Body = expandValue(op.Body, values)
	}
	return spec, nil
}

func (a *adapter) parse(body []byte, poll bool) (api.CreateResult, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return api.CreateResult{}, fmt.Errorf("%w: decode response: %v", api.ErrInvalidManifest, err)
	}
	out := api.CreateResult{}
	if value, ok := lookup(root, a.doc.Response.TaskIDPath); ok {
		out.TaskID = scalarString(value)
	}
	if value, ok := lookup(root, a.doc.Response.StatusPath); ok {
		raw := strings.ToLower(strings.TrimSpace(scalarString(value)))
		if mapped, exists := a.doc.Response.StatusMap[raw]; exists {
			raw = mapped
		}
		switch api.Status(raw) {
		case api.StatusPending, api.StatusProcessing, api.StatusSucceeded, api.StatusFailed, api.StatusCancelled:
			out.Status = api.Status(raw)
		default:
			out.Status = api.StatusProcessing
		}
	}
	result := &api.Result{}
	hasResult := false
	if value, ok := lookup(root, a.doc.Response.ImagesPath); ok {
		result.Images = extractMedia(value, "image")
		hasResult = hasResult || len(result.Images) > 0
	}
	if value, ok := lookup(root, a.doc.Response.VideosPath); ok {
		result.Videos = extractMedia(value, "video")
		hasResult = hasResult || len(result.Videos) > 0
	}
	if value, ok := lookup(root, a.doc.Response.AudiosPath); ok {
		result.Audios = extractMedia(value, "audio")
		hasResult = hasResult || len(result.Audios) > 0
	}
	if value, ok := lookup(root, a.doc.Response.TextPath); ok {
		result.Text = scalarString(value)
		hasResult = hasResult || result.Text != ""
	}
	if value, ok := lookup(root, a.doc.Response.UsagePath); ok {
		if usage, ok := value.(map[string]any); ok {
			result.Usage = usage
		}
	}
	if hasResult {
		out.Result = result
	}
	if out.Status == "" {
		if hasResult {
			out.Status = api.StatusSucceeded
		} else if poll && out.TaskID == "" {
			out.Status = api.StatusPending
		} else {
			out.Status = api.StatusPending
		}
	}
	return out, nil
}

func templateValues(r api.GenerationRequest, taskID string) map[string]string {
	values := map[string]string{
		"model": r.Model, "prompt": r.Prompt, "operation": r.Operation,
		"duration": strconv.Itoa(r.Duration), "aspect_ratio": r.AspectRatio,
		"resolution": r.Resolution, "quality": r.Quality, "task_id": taskID,
	}
	if r.Operation == "" {
		values["operation"] = string(r.Capability)
	}
	if r.Output.AspectRatio != "" {
		values["aspect_ratio"] = r.Output.AspectRatio
	}
	if r.Output.Duration != 0 {
		values["duration"] = strconv.Itoa(r.Output.Duration)
	}
	if r.Output.Resolution != "" {
		values["resolution"] = r.Output.Resolution
	}
	for _, ref := range allMedia(r) {
		role := strings.ToLower(strings.TrimSpace(ref.Role))
		value := ref.URL
		if value == "" {
			value = ref.DataURL
		}
		if value == "" {
			continue
		}
		if _, exists := values[role]; !exists && role != "" {
			values[role] = value
		}
		if _, exists := values["media_"+ref.Kind]; !exists {
			values["media_"+ref.Kind] = value
		}
	}
	return values
}

func allMedia(r api.GenerationRequest) []api.MediaReference {
	out := append([]api.MediaReference{}, r.Inputs...)
	out = append(out, r.Images...)
	out = append(out, r.Videos...)
	out = append(out, r.Audios...)
	return out
}

func expandValue(value any, values map[string]string) any {
	switch typed := value.(type) {
	case string:
		return expand(typed, values)
	case []any:
		out := make([]any, len(typed))
		for i := range typed {
			out[i] = expandValue(typed[i], values)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = expandValue(v, values)
		}
		return out
	default:
		return value
	}
}

func expand(input string, values map[string]string) string {
	out := input
	for i := 0; i < 8; i++ {
		start := strings.Index(out, "{{")
		if start < 0 {
			break
		}
		end := strings.Index(out[start+2:], "}}")
		if end < 0 {
			break
		}
		end += start + 2
		key := strings.TrimSpace(out[start+2 : end])
		out = out[:start] + values[key] + out[end+2:]
	}
	return out
}

func lookup(root any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, false
	}
	current := root
	for _, segment := range strings.Split(path, ".") {
		if segment == "" {
			continue
		}
		switch typed := current.(type) {
		case map[string]any:
			next, ok := typed[segment]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(segment)
			if err != nil || index < 0 || index >= len(typed) {
				return nil, false
			}
			current = typed[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func scalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func extractMedia(value any, kind string) []api.MediaReference {
	var out []api.MediaReference
	appendValue := func(v any) {
		switch typed := v.(type) {
		case string:
			if strings.TrimSpace(typed) == "" {
				return
			}
			ref := api.MediaReference{Kind: kind}
			if strings.HasPrefix(typed, "data:") {
				ref.DataURL = typed
			} else {
				ref.URL = typed
			}
			out = append(out, ref)
		case map[string]any:
			ref := api.MediaReference{Kind: kind}
			for _, key := range []string{"url", "URL"} {
				if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
					ref.URL = text
				}
			}
			for _, key := range []string{"dataUrl", "data_url", "dataURL"} {
				if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
					ref.DataURL = text
				}
			}
			for _, key := range []string{"b64_json", "b64Json", "base64"} {
				if text, ok := typed[key].(string); ok && strings.TrimSpace(text) != "" {
					ref.DataURL = "data:" + defaultMIME(kind) + ";base64," + text
				}
			}
			if inline, ok := typed["inlineData"].(map[string]any); ok {
				if text, ok := inline["data"].(string); ok {
					mime := "image/png"
					if m, ok := inline["mimeType"].(string); ok && m != "" {
						mime = m
					}
					ref.DataURL = "data:" + mime + ";base64," + text
				}
			}
			if inline, ok := typed["inline_data"].(map[string]any); ok {
				if text, ok := inline["data"].(string); ok {
					mime := "image/png"
					if m, ok := inline["mime_type"].(string); ok && m != "" {
						mime = m
					}
					ref.DataURL = "data:" + mime + ";base64," + text
				}
			}
			if ref.URL != "" || ref.DataURL != "" {
				out = append(out, ref)
			}
		}
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			appendValue(item)
		}
	default:
		appendValue(typed)
	}
	return out
}

func defaultMIME(kind string) string {
	switch kind {
	case "image":
		return "image/png"
	case "video":
		return "video/mp4"
	case "audio":
		return "audio/mpeg"
	default:
		return "application/octet-stream"
	}
}
