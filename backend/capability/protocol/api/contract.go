// Package api is the contract of the protocol capability: a pure translation
// layer from platform generation requests to provider wire requests. It owns no
// credentials, database, billing or polling lease.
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

// CapabilitySpec is one protocol-level capability specification carried by the
// catalog. It is the runtime wire projection of a manifest declaration: the
// JSON files remain the single source of truth. ContextWindow and
// MaxOutputTokens are root-level numeric declarations for text protocols; they
// carry no default so an omitted value falls back to the platform default.
type CapabilitySpec = struct {
	Ratios          *FieldSpec            `json:"ratios,omitempty"`
	Resolutions     *FieldSpec            `json:"resolutions,omitempty"`
	Durations       *FieldSpec            `json:"durations,omitempty"`
	Voices          *FieldSpec            `json:"voices,omitempty"`
	Quality         *FieldSpec            `json:"quality,omitempty"`
	MaxOutputs      *FieldSpec            `json:"maxOutputs,omitempty"`
	ContextWindow   *FieldSpec            `json:"context_window,omitempty"`
	MaxOutputTokens *FieldSpec            `json:"max_output_tokens,omitempty"`
	References      map[string]*FieldSpec `json:"references,omitempty"`
	Parameters      map[string]*FieldSpec `json:"parameters,omitempty"`
}

// FieldSpec declares one selector: its control, semantic kind, value domain,
// numeric bounds, default, required flag and integer-only numeric constraint.
// Control and Kind are closed sets validated when the declaration is parsed.
type FieldSpec = struct {
	Control  string   `json:"control"`
	Kind     string   `json:"kind"`
	Values   []string `json:"values,omitempty"`
	Default  any      `json:"default,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Step     *float64 `json:"step,omitempty"`
	Integer  bool     `json:"integer,omitempty"`
	Required bool     `json:"required,omitempty"`
}

// CapabilityProvider serves protocol-level capability declarations by id. It
// is a read-only facet of the catalog; a miss returns nil.
type CapabilityProvider interface {
	Capabilities(id string) *CapabilitySpec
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

// Adapter owns protocol translation only.
type Adapter interface {
	Metadata() Metadata
	BuildCreate(context.Context, RequestContext) (RequestSpec, error)
	ParseCreate(context.Context, []byte) (CreateResult, error)
	BuildPoll(context.Context, PollContext) (RequestSpec, error)
	ParsePoll(context.Context, PollContext, []byte) (PollResult, error)
	BuildCancel(context.Context, PollContext) (RequestSpec, error)
}

// RequestAwareCreateParser is an optional create parser that needs the request.
type RequestAwareCreateParser interface {
	ParseCreateWithRequest(context.Context, GenerationRequest, []byte) (CreateResult, error)
}

// AgentAdapter is the optional tool-capable text facet.
type AgentAdapter interface {
	BuildAgent(context.Context, AgentRequestContext) (RequestSpec, error)
	ParseAgent(context.Context, []byte) (AgentResult, error)
}

// AgentCapability declares whether the agent facet is usable.
type AgentCapability interface {
	AgentAvailable() bool
}

// OptionCapability is the optional display-metadata facet for model options.
// Keys are flattened option names (for example ratio, duration or voice); each
// value carries machine-readable values, optional labels, numeric bounds,
// default and required keys. It is advisory metadata, never a validation bypass.
type OptionCapability interface {
	Options() map[string]map[string]any
}

// ResultAdapter resolves an authenticated binary result.
type ResultAdapter interface {
	BuildResult(context.Context, PollContext) (RequestSpec, error)
}

// ResultCapability declares whether a result fetch is usable.
type ResultCapability interface {
	ResultAvailable() bool
}

// MediaUploadAdapter is the optional pre-upload facet.
type MediaUploadAdapter interface {
	UploadKinds() []string
	BuildUpload(context.Context, RequestContext, MediaReference) (RequestSpec, error)
	ParseUpload(context.Context, []byte) (string, error)
}

// Registry is an immutable, frozen lookup table of installed adapters.
type Registry interface {
	Resolve(id string) (Adapter, bool)
	List(surface Surface, capability Capability, includeUnavailable bool) []Metadata
	IsCapability(id string, capability Capability) bool
}
