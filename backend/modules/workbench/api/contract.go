// Package api is the only public contract of modules/workbench: the workbench
// catalog, batch vocabulary, submission ledger row and the consumer-facing
// submission/listing service.
package api

import (
	"context"
	"encoding/json"
	"time"
)

// Service is the workbench module contract consumed by its HTTP surface and
// exercised by api/contracttest.
type Service interface {
	Submit(ctx context.Context, principal Principal, request TaskRequest) (Result, error)
	ListTools(ctx context.Context, includeDisabled bool) ([]Tool, error)
	// ListAdminTools returns the complete catalog including disabled tools after
	// the administrator gate allows the caller.
	ListAdminTools(ctx context.Context, principal Principal) ([]Tool, error)
	ListPresets(ctx context.Context, toolID string, includeDisabled bool) ([]Preset, error)
	SaveTool(ctx context.Context, principal Principal, tool Tool) (Tool, error)
	DeleteTool(ctx context.Context, principal Principal, id string) error
	SavePreset(ctx context.Context, principal Principal, preset Preset) (Preset, error)
	DeletePreset(ctx context.Context, principal Principal, id string) error
	ListTasks(ctx context.Context, principal Principal, limit, offset int) ([]TaskItem, int, error)
}

// AgentModel is the safe model-directory projection exposed to Home Agent.
type AgentModel struct {
	ID                 string   `json:"id"`
	Code               string   `json:"code"`
	Name               string   `json:"name"`
	Capability         string   `json:"capability"`
	Operations         []string `json:"operations,omitempty"`
	Resolutions        []string `json:"resolutions,omitempty"`
	DurationSecondsMin int      `json:"duration_seconds_min,omitempty"`
	DurationSecondsMax int      `json:"duration_seconds_max,omitempty"`
}

// AgentQuote is the no-side-effect price projection used by Home Agent.
type AgentQuote struct {
	AmountMicrocredits int64    `json:"amount_microcredits"`
	MultiplierBPS      int64    `json:"multiplier_bps"`
	Lines              []string `json:"lines"`
}

// Principal mirrors the resolved identity subject at the domain boundary.
type Principal struct {
	UserID       string    `json:"user_id"`
	SessionID    string    `json:"session_id,omitempty"`
	OwnerKind    string    `json:"owner_kind"`
	Actor        string    `json:"actor"`
	Role         string    `json:"role,omitempty"`
	Status       string    `json:"status,omitempty"`
	Capabilities []string  `json:"capabilities,omitempty"`
	IssuedAt     time.Time `json:"issued_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// Batch groups sibling tasks from one user action. ID is 8..64 characters of
// [A-Za-z0-9_-]; count is 1..20 and index is 0..count-1.
type Batch struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	Count int    `json:"count"`
}

// Reference names one input resource for a workbench task.
type Reference struct {
	ResourceID string `json:"resource_id"`
	Kind       string `json:"kind"`
	Role       string `json:"role,omitempty"`
	SlotKey    string `json:"slot_key,omitempty"`
}

// TaskRequest is the workbench submission input. It contains no provider URL
// or credential fields by construction.
type TaskRequest struct {
	Kind                  string         `json:"kind"`
	ToolID                string         `json:"tool_id,omitempty"`
	PresetID              string         `json:"preset_id,omitempty"`
	Prompt                string         `json:"prompt"`
	Model                 string         `json:"model"`
	Operation             string         `json:"operation,omitempty"`
	Resolution            string         `json:"resolution,omitempty"`
	Width                 int            `json:"width,omitempty"`
	Height                int            `json:"height,omitempty"`
	Parameters            map[string]any `json:"parameters,omitempty"`
	References            []Reference    `json:"references,omitempty"`
	Batch                 *Batch         `json:"batch,omitempty"`
	IdempotencyKey        string         `json:"idempotency_key,omitempty"`
	ClientID              string         `json:"client_id,omitempty"`
	OperationID           string         `json:"operation_id,omitempty"`
	MaxChargeMicrocredits int64          `json:"max_charge_microcredits,omitempty"`
}

// Result confirms the task created or replayed by a workbench submission.
type Result struct {
	TaskID       string `json:"task_id"`
	SubmissionID string `json:"submission_id"`
	Replayed     bool   `json:"replayed"`
}

// Tool is one workbench tool row. CapabilityJSON is validated and frozen by the
// catalog subpackage; it never contains prices.
type Tool struct {
	ID              string    `json:"id"`
	Kind            string    `json:"kind"`
	CategoryID      string    `json:"category_id,omitempty"`
	Name            string    `json:"name"`
	Subtitle        string    `json:"subtitle,omitempty"`
	Description     string    `json:"description,omitempty"`
	IconResourceID  string    `json:"icon_resource_id,omitempty"`
	CoverResourceID string    `json:"cover_resource_id,omitempty"`
	SortOrder       int       `json:"sort_order"`
	CapabilityJSON  string    `json:"capability_json"`
	GuideJSON       string    `json:"guide_json,omitempty"`
	Enabled         bool      `json:"enabled"`
	Version         int64     `json:"version"`
	CreatedBy       string    `json:"created_by,omitempty"`
	UpdatedBy       string    `json:"updated_by,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Preset is one prompt/parameter preset attached to a tool.
type Preset struct {
	ID                string    `json:"id"`
	ToolID            string    `json:"tool_id"`
	Name              string    `json:"name"`
	Summary           string    `json:"summary,omitempty"`
	PromptTemplate    string    `json:"prompt_template,omitempty"`
	DefaultParamsJSON string    `json:"default_params_json,omitempty"`
	SortOrder         int       `json:"sort_order"`
	Enabled           bool      `json:"enabled"`
	Version           int64     `json:"version"`
	CreatedBy         string    `json:"created_by,omitempty"`
	UpdatedBy         string    `json:"updated_by,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// Submission is the durable workbench-to-task mapping, unique per batch slot.
type Submission struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	BatchID     string    `json:"batch_id,omitempty"`
	BatchIndex  int       `json:"batch_index"`
	BatchCount  int       `json:"batch_count"`
	TaskID      string    `json:"task_id"`
	ToolID      string    `json:"tool_id,omitempty"`
	PresetID    string    `json:"preset_id,omitempty"`
	RequestHash string    `json:"request_hash"`
	CreatedAt   time.Time `json:"created_at"`
}

// TaskItem is one workbench history row with the unified task snapshot opaque
// to this domain (the task adapter marshals it).
type TaskItem struct {
	Submission Submission      `json:"submission"`
	Task       json.RawMessage `json:"task"`
}

// TaskHandle is the task capability's submission answer projected through the
// assembly adapter. No task types leak into this api package.
type TaskHandle struct {
	TaskID  string `json:"task_id"`
	OrderID string `json:"order_id"`
	Status  string `json:"status"`
}

// TaskView is the task capability's snapshot answer projected through the
// assembly adapter.
type TaskView struct {
	TaskID        string          `json:"task_id"`
	UserID        string          `json:"user_id,omitempty"`
	Application   string          `json:"application,omitempty"`
	Status        string          `json:"status"`
	Stage         string          `json:"stage"`
	Progress      int             `json:"progress"`
	BillingStatus string          `json:"billing_status"`
	Snapshot      json.RawMessage `json:"snapshot"`
}

// TaskSubmission is the normalized workbench request handed to the task
// capability adapter (consumer "workbench", target "workbench:{userID}").
type TaskSubmission struct {
	Kind                  string
	ToolID                string
	PresetID              string
	Prompt                string
	Model                 string
	Operation             string
	Resolution            string
	Width                 int
	Height                int
	Parameters            map[string]any
	References            []Reference
	IdempotencyKey        string
	ClientID              string
	OperationID           string
	MaxChargeMicrocredits int64
	Metadata              map[string]string
	Application           string
}
