// Package api is the narrow contract of capability/provider. It mirrors the
// protocol DTO types from capability/protocol/api field-for-field as structurally
// identical unnamed types. They cannot be type aliases to protocolapi: G2 forbids
// a capability api/ package from importing another capability's api/ package.
// Tests in the provider root package lock the mirror and the full RequestSpec
// round-trip.
package api

import "context"

// Capability is the generation axis a protocol adapter serves.
type Capability = string

const (
	CapabilityText  Capability = "text"
	CapabilityImage Capability = "image"
	CapabilityVideo Capability = "video"
	CapabilityAudio Capability = "audio"
)

// Surface is a consumer surface on which a protocol may be selected.
type Surface = string

const (
	SurfaceAdminSystemChannel Surface = "admin.system-channel"
)

// Status is the normalized asynchronous lifecycle state.
type Status = string

const (
	StatusPending    Status = "pending"
	StatusProcessing Status = "processing"
	StatusSucceeded  Status = "succeeded"
	StatusFailed     Status = "failed"
	StatusCancelled  Status = "cancelled"
)

// MediaReference is one provider-neutral input or output media reference.
type MediaReference = struct {
	ID       string         `json:"id,omitempty"`
	URL      string         `json:"url,omitempty"`
	DataURL  string         `json:"dataUrl,omitempty"`
	Kind     string         `json:"kind,omitempty"`
	Role     string         `json:"role,omitempty"`
	MIMEType string         `json:"mimeType,omitempty"`
	Name     string         `json:"name,omitempty"`
	Order    int            `json:"order,omitempty"`
	Weight   float64        `json:"weight,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// OutputOptions is the provider-neutral output projection.
type OutputOptions = struct {
	Count         int            `json:"count,omitempty"`
	Duration      int            `json:"duration,omitempty"`
	AspectRatio   string         `json:"aspectRatio,omitempty"`
	Width         int            `json:"width,omitempty"`
	Height        int            `json:"height,omitempty"`
	Resolution    string         `json:"resolution,omitempty"`
	Quality       string         `json:"quality,omitempty"`
	FPS           float64        `json:"fps,omitempty"`
	GenerateAudio bool           `json:"generateAudio,omitempty"`
	Watermark     bool           `json:"watermark,omitempty"`
	Format        string         `json:"format,omitempty"`
	Options       map[string]any `json:"options,omitempty"`
}

// Message is one chat message.
type Message = struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// GenerationRequest is the shared provider-neutral request.
type GenerationRequest = struct {
	Capability      Capability                `json:"capability,omitempty"`
	Model           string                    `json:"model"`
	Prompt          string                    `json:"prompt,omitempty"`
	Instructions    string                    `json:"instructions,omitempty"`
	Messages        []Message                 `json:"messages,omitempty"`
	Inputs          []MediaReference          `json:"inputs,omitempty"`
	Images          []MediaReference          `json:"images,omitempty"`
	Videos          []MediaReference          `json:"videos,omitempty"`
	Audios          []MediaReference          `json:"audios,omitempty"`
	Duration        int                       `json:"duration,omitempty"`
	AspectRatio     string                    `json:"aspectRatio,omitempty"`
	Resolution      string                    `json:"resolution,omitempty"`
	Quality         string                    `json:"quality,omitempty"`
	GenerateAudio   bool                      `json:"generateAudio,omitempty"`
	Watermark       bool                      `json:"watermark,omitempty"`
	ImageCount      int                       `json:"imageCount,omitempty"`
	Operation       string                    `json:"operation,omitempty"`
	Output          OutputOptions             `json:"output,omitempty"`
	ProviderOptions map[string]map[string]any `json:"providerOptions,omitempty"`
	ImageParameters map[string]any            `json:"imageParameters,omitempty"`
	Extra           map[string]any            `json:"extra,omitempty"`
}

// RequestContext is the create-request input.
type RequestContext = struct {
	BaseURL string
	Request GenerationRequest
}

// PollContext is the poll/cancel input.
type PollContext = struct {
	BaseURL  string
	Model    string
	Request  GenerationRequest
	TaskID   string
	Metadata map[string]any
}

// RequestFilePart describes one multipart input.
type RequestFilePart = struct {
	Name      string
	Filename  string
	MIMEType  string
	Reference MediaReference
}

// RequestSpec is a fully described relative upstream request. Credentials are
// injected by the trusted host, never by an adapter.
type RequestSpec = struct {
	Method      string              `json:"method"`
	Path        string              `json:"path"`
	OriginPath  bool                `json:"originPath,omitempty"`
	ContentType string              `json:"contentType"`
	Headers     map[string]string   `json:"headers,omitempty"`
	Query       map[string][]string `json:"query,omitempty"`
	Body        any                 `json:"body,omitempty"`
	Files       []RequestFilePart   `json:"files,omitempty"`
}

// Result is the normalized result payload.
type Result = struct {
	Images    []MediaReference `json:"images,omitempty"`
	Videos    []MediaReference `json:"videos,omitempty"`
	Audios    []MediaReference `json:"audios,omitempty"`
	Text      string           `json:"text,omitempty"`
	Reasoning string           `json:"reasoning,omitempty"`
	Usage     map[string]any   `json:"usage,omitempty"`
}

// CreateResult is the normalized create response.
type CreateResult = struct {
	TaskID  string  `json:"taskId,omitempty"`
	Status  Status  `json:"status"`
	Result  *Result `json:"result,omitempty"`
	Message string  `json:"message,omitempty"`
	Stage   string  `json:"stage,omitempty"`
}

// PollResult is the normalized poll response.
type PollResult = struct {
	TaskID  string  `json:"taskId,omitempty"`
	Status  Status  `json:"status"`
	Result  *Result `json:"result,omitempty"`
	Message string  `json:"message,omitempty"`
	Stage   string  `json:"stage,omitempty"`
}

// Metadata describes an installed protocol adapter.
type Metadata = struct {
	ID                      string       `json:"id"`
	Version                 string       `json:"version"`
	Name                    string       `json:"name"`
	Vendor                  string       `json:"vendor"`
	Description             string       `json:"description,omitempty"`
	Categories              []Capability `json:"categories"`
	Scopes                  []Surface    `json:"scopes"`
	LegacyAliases           []string     `json:"-"`
	Enabled                 bool         `json:"enabled"`
	UnavailableReason       string       `json:"-"`
	Execution               string       `json:"-"`
	RequiresPublicMediaURLs bool         `json:"-"`
	DetachedPolling         bool         `json:"-"`
	IdempotentCreate        bool         `json:"-"`
}

// AgentRequestContext is the optional tool-capable text request.
type AgentRequestContext = struct {
	BaseURL string
	Model   string
	Request map[string]any
}

// AgentResult is the normalized tool-capable text response.
type AgentResult = struct {
	Text      string
	Reasoning string
	ToolCalls []map[string]any
	Usage     map[string]any
}

// FetchRequest is the transport-neutral upstream request handed to the injected
// Fetch port. foundation/outbound is adapted to this shape only in assembly/.
// seam: provider/transport / 出站 fetch 端口形状，不出 wire
type FetchRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

// FetchResponse is the neutral upstream response.
// seam: provider/transport / 出站响应端口形状（Body []byte），不出 wire
type FetchResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// ExecuteRequest is the trusted adapter's call to the neutral transport.
// seam: provider/transport / 传输中性调用端口，不出 wire
type ExecuteRequest struct {
	BaseURL      string
	Spec         RequestSpec
	ExtraHeaders map[string]string
}

// ExecuteResult is the bounded, redacted upstream response.
// seam: provider/transport / 脱敏上游响应端口，不出 wire
type ExecuteResult struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// Executor is the provider capability's neutral execution surface.
type Executor interface {
	Execute(ctx context.Context, request ExecuteRequest) (ExecuteResult, error)
}

// QueryTaskRequest is the read-only upstream task query. The caller records the
// upstream protocol id and request identity from the durable task snapshot;
// the provider capability never invents or re-derives them. Headers are extra
// outbound headers injected by the trusted host, never by an adapter.
// seam: provider/query / 上游任务查询端口，不出 wire
type QueryTaskRequest struct {
	// Protocol is the adapter metadata ID (legacy aliases are accepted as a
	// fallback). It selects the adapter that owns the poll translation.
	Protocol string
	// BaseURL is the configured upstream root for the selected adapter.
	BaseURL string
	// Model is the model recorded on the submitted task.
	Model string
	// Capability is the generation axis (text/image/video/audio) of the task.
	Capability string
	// Operation is the recorded provider operation, when the adapter needs it.
	Operation string
	// ProviderTaskID is the upstream request id recorded at acceptance.
	ProviderTaskID string
	// Headers are extra outbound headers injected by the trusted host.
	Headers map[string]string
	// Metadata is the opaque adapter metadata recorded at submission.
	Metadata map[string]any
}

// QueryTaskResult is the bounded, redacted projection of one upstream poll.
// Media carries URL references only; large base64 data URLs, weights and free
// metadata are not copied out of the adapter result.
// seam: provider/query / 上游轮询脱敏投影端口，不出 wire
type QueryTaskResult struct {
	TaskID  string
	Status  Status
	Stage   string
	Message string
	Media   []MediaReference
}

// TaskQuerier is the narrow read-only upstream task query surface. It performs
// exactly one request: no polling loop, no persistence, no call log.
type TaskQuerier interface {
	QueryTask(ctx context.Context, request QueryTaskRequest) (QueryTaskResult, error)
}
