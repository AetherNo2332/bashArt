package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	api "bashart/backend/capability/provider/api"
)

// Deps selects one explicit video adapter kind.
type Deps struct {
	Kind string
}

// Adapter is a built-in video protocol adapter.
type Adapter struct {
	kind string
}

// New builds the requested kind without fallback.
func New(deps Deps) (*Adapter, error) {
	kind := strings.ToLower(strings.TrimSpace(deps.Kind))
	switch kind {
	case "ark", "veo", "minimax", "newapi":
		return &Adapter{kind: kind}, nil
	default:
		return nil, fmt.Errorf("%w: video kind %q", api.ErrUnsupportedKind, deps.Kind)
	}
}

// Metadata implements protocol.Adapter.
func (a *Adapter) Metadata() api.Metadata {
	return api.Metadata{ID: "video." + a.kind, Version: "1.0.0", Name: a.kind, Vendor: "builtin",
		Categories: []api.Capability{"video"}, Scopes: []api.Surface{"admin.system-channel", "canvas"},
		Enabled: true, Execution: "builtin", RequiresPublicMediaURLs: true, DetachedPolling: true}
}

// BuildCreate implements protocol.Adapter.
func (a *Adapter) BuildCreate(_ context.Context, c api.RequestContext) (api.RequestSpec, error) {
	r := c.Request
	if strings.TrimSpace(r.Model) == "" {
		return api.RequestSpec{}, fmt.Errorf("%w: model is required", api.ErrInvalidRequest)
	}
	model := strings.TrimSpace(r.Model)
	all := allMedia(r)
	first := findFrame(all, "first_frame")
	last := findFrame(all, "last_frame")
	references := referenceImages(all)
	spec := api.RequestSpec{Method: "POST", ContentType: "application/json"}
	body := map[string]any{"model": model}
	switch a.kind {
	case "ark":
		spec.Path = "/api/v3/contents/generations/tasks"
		content := []any{}
		if strings.TrimSpace(r.Prompt) != "" {
			content = append(content, map[string]any{"type": "text", "text": r.Prompt})
		}
		for _, ref := range all {
			value := mediaURL(ref)
			if value == "" {
				continue
			}
			switch strings.ToLower(strings.TrimSpace(ref.Kind)) {
			case "image":
				content = append(content, map[string]any{"type": "image_url", "role": arkRole(ref.Role),
					"image_url": map[string]any{"url": value}})
			case "video":
				content = append(content, map[string]any{"type": "video_url", "role": "reference_video",
					"video_url": map[string]any{"url": value}})
			case "audio":
				content = append(content, map[string]any{"type": "audio_url", "role": "reference_audio",
					"audio_url": map[string]any{"url": value}})
			}
		}
		body["content"] = content
		if r.Duration > 0 {
			body["duration"] = r.Duration
		}
		if r.AspectRatio != "" {
			body["ratio"] = r.AspectRatio
		}
		if r.Resolution != "" {
			body["resolution"] = r.Resolution
		}
		if r.GenerateAudio {
			body["generate_audio"] = true
		}
		if r.Watermark {
			body["watermark"] = true
		}
	case "veo":
		spec.Path = "/v1beta/models/" + url.PathEscape(model) + ":predictLongRunning"
		instance := map[string]any{"prompt": r.Prompt}
		if first != nil {
			instance["image"] = map[string]any{"imageUri": mediaURL(*first)}
		}
		if last != nil {
			instance["lastFrame"] = map[string]any{"imageUri": mediaURL(*last)}
		}
		if len(references) > 0 {
			items := make([]any, 0, len(references))
			for _, ref := range references {
				items = append(items, map[string]any{"image": map[string]any{"imageUri": mediaURL(ref)}})
			}
			instance["referenceImages"] = items
		}
		parameters := map[string]any{}
		if r.Duration > 0 {
			parameters["durationSeconds"] = r.Duration
		}
		if r.AspectRatio != "" {
			parameters["aspectRatio"] = r.AspectRatio
		}
		if r.Resolution != "" {
			parameters["resolution"] = r.Resolution
		}
		body = map[string]any{"instances": []any{instance}, "parameters": parameters}
	case "minimax":
		spec.Path = "/v1/video_generation"
		body["prompt"] = r.Prompt
		if first != nil {
			body["first_frame_image"] = mediaURL(*first)
		}
		if last != nil {
			body["last_frame_image"] = mediaURL(*last)
		}
		if len(references) > 0 {
			subjects := make([]any, 0, len(references))
			for _, ref := range references {
				subjects = append(subjects, map[string]any{"type": "character", "image_url": mediaURL(ref)})
			}
			body["subject_reference"] = subjects
		}
		if r.Duration > 0 {
			body["duration"] = r.Duration
		}
		if r.Resolution != "" {
			body["resolution"] = r.Resolution
		}
	case "newapi":
		spec.Path = "/v1/video/generations"
		body["prompt"] = r.Prompt
		if r.Duration > 0 {
			body["duration"] = r.Duration
		}
		if r.AspectRatio != "" {
			body["aspect_ratio"] = r.AspectRatio
		}
		if r.Resolution != "" {
			body["size"] = r.Resolution
		}
		if first != nil {
			body["first_frame"] = mediaURL(*first)
		}
		if last != nil {
			body["last_frame"] = mediaURL(*last)
		}
		if len(references) > 0 {
			body["reference_images"] = mediaURLs(references)
		}
		videos := mediaOfKind(all, "video")
		if len(videos) > 0 {
			body["reference_videos"] = mediaURLs(videos)
		}
		audios := mediaOfKind(all, "audio")
		if len(audios) > 0 {
			body["reference_audios"] = mediaURLs(audios)
		}
	}
	spec.Body = body
	return spec, nil
}

func allMedia(r api.GenerationRequest) []api.MediaReference {
	out := append([]api.MediaReference{}, r.Inputs...)
	out = append(out, r.Images...)
	out = append(out, r.Videos...)
	out = append(out, r.Audios...)
	return out
}

func normalizeRole(role string) string {
	role = strings.ToLower(strings.TrimSpace(role))
	role = strings.ReplaceAll(role, "-", "_")
	switch role {
	case "", "reference", "image", "ref":
		return "reference_image"
	case "first_frame", "start_frame":
		return "first_frame"
	case "last_frame", "end_frame":
		return "last_frame"
	default:
		return role
	}
}

func arkRole(role string) string {
	normalized := normalizeRole(role)
	if normalized == "reference_image" {
		return "reference_image"
	}
	return normalized
}

func mediaURL(ref api.MediaReference) string {
	if strings.TrimSpace(ref.URL) != "" {
		return ref.URL
	}
	return ref.DataURL
}

func findFrame(refs []api.MediaReference, role string) *api.MediaReference {
	for i := range refs {
		if strings.EqualFold(strings.TrimSpace(refs[i].Kind), "image") && normalizeRole(refs[i].Role) == role {
			return &refs[i]
		}
	}
	return nil
}

func referenceImages(refs []api.MediaReference) []api.MediaReference {
	var out []api.MediaReference
	for _, ref := range refs {
		if !strings.EqualFold(strings.TrimSpace(ref.Kind), "image") {
			continue
		}
		role := normalizeRole(ref.Role)
		if role == "first_frame" || role == "last_frame" {
			continue
		}
		out = append(out, ref)
	}
	return out
}

func mediaOfKind(refs []api.MediaReference, kind string) []api.MediaReference {
	var out []api.MediaReference
	for _, ref := range refs {
		if strings.EqualFold(strings.TrimSpace(ref.Kind), kind) {
			out = append(out, ref)
		}
	}
	return out
}

func mediaURLs(refs []api.MediaReference) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if value := mediaURL(ref); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// ParseCreate implements protocol.Adapter.
func (a *Adapter) ParseCreate(_ context.Context, body []byte) (api.CreateResult, error) {
	return a.parse(body)
}

func (a *Adapter) parse(body []byte) (api.CreateResult, error) {
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return api.CreateResult{}, fmt.Errorf("%w: decode video response: %v", api.ErrInvalidResponse, err)
	}
	videos := walkVideos(root, "", 0)
	status := normalizedStatus(root)
	if len(videos) > 0 && status == "" {
		status = "succeeded"
	}
	if status == "" && taskIDOf(root) != "" {
		status = "pending"
	}
	if status == "" {
		return api.CreateResult{}, fmt.Errorf("%w: video response has neither a task id nor a result", api.ErrInvalidResponse)
	}
	out := api.CreateResult{TaskID: taskIDOf(root), Status: api.Status(status), Message: errorMessage(root)}
	if len(videos) > 0 {
		out.Result = &api.Result{Videos: videos}
	}
	return out, nil
}

func normalizedStatus(root map[string]any) string {
	for _, key := range []string{"status", "state"} {
		value, _ := root[key].(string)
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "queued", "pending", "submitted", "waiting", "starting":
			return "pending"
		case "running", "processing", "in_progress", "in-progress":
			return "processing"
		case "succeeded", "success", "successful", "completed", "complete", "done", "finished":
			return "succeeded"
		case "failed", "error", "expired":
			return "failed"
		case "cancelled", "canceled", "cancel":
			return "cancelled"
		}
	}
	if done, ok := root["done"].(bool); ok {
		if !done {
			return "pending"
		}
		if errorMessage(root) != "" {
			return "failed"
		}
		return "succeeded"
	}
	return ""
}

func taskIDOf(root map[string]any) string {
	for _, key := range []string{"task_id", "taskId", "id", "name", "request_id", "requestId"} {
		if value, ok := root[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	for _, key := range []string{"data", "output", "result"} {
		if child, ok := root[key].(map[string]any); ok {
			if id := taskIDOf(child); id != "" {
				return id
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

func walkVideos(value any, keyHint string, depth int) []api.MediaReference {
	if depth > 8 || value == nil {
		return nil
	}
	var out []api.MediaReference
	add := func(text string) {
		text = strings.TrimSpace(text)
		if strings.HasPrefix(text, "http://") || strings.HasPrefix(text, "https://") || strings.HasPrefix(text, "data:") {
			out = append(out, api.MediaReference{Kind: "video", URL: text})
		}
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			out = append(out, walkVideos(item, keyHint, depth+1)...)
		}
	case map[string]any:
		for _, key := range []string{"video_url", "videoUrl", "video_uri", "videoUri"} {
			if text, ok := typed[key].(string); ok {
				add(text)
			}
		}
		for _, key := range []string{"url", "uri"} {
			if text, ok := typed[key].(string); ok && isVideoContext(keyHint) {
				add(text)
			}
		}
		if len(out) > 0 {
			return out
		}
		for key, child := range typed {
			lower := strings.ToLower(key)
			if !isVideoDescend(lower) {
				continue
			}
			out = append(out, walkVideos(child, lower, depth+1)...)
		}
	}
	return out
}

func isVideoContext(key string) bool {
	lower := strings.ToLower(key)
	return strings.Contains(lower, "video") || strings.Contains(lower, "response") ||
		strings.Contains(lower, "result") || strings.Contains(lower, "output") || lower == "data" || lower == "content"
}

func isVideoDescend(key string) bool {
	if strings.Contains(key, "image") || strings.Contains(key, "audio") || strings.Contains(key, "poster") || strings.Contains(key, "thumbnail") {
		return false
	}
	switch key {
	case "videos", "video", "video_url", "videourl", "output", "result", "results", "data", "response",
		"content", "generatedsamples", "generated_samples", "file":
		return true
	}
	return strings.Contains(key, "video")
}

func (a *Adapter) pollPath(taskID string) string {
	id := url.PathEscape(strings.TrimSpace(taskID))
	switch a.kind {
	case "ark":
		return "/api/v3/contents/generations/tasks/" + id
	case "veo":
		return "/v1beta/" + id
	case "minimax":
		return "/v1/video_generation/" + id
	default:
		return "/v1/video/generations/" + id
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
