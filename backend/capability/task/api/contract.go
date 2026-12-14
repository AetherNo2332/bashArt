// Package api is the only public contract of capability/task: one submission
// gate, one snapshot read, one quote read and the fenced execution vocabulary.
// It deliberately imports only the standard library.
package api

import (
	"context"
	"encoding/json"
	"time"
)

// ControlPlane is the consumer-facing task contract. The concrete module
// implements it, and api/contracttest exercises the same methods with fakes.
type ControlPlane interface {
	SubmitForPrincipal(ctx context.Context, principal Principal, submission Submission) (Handle, error)
	QuoteTask(ctx context.Context, principal Principal, target Target, intent Intent) (Quote, error)
	Snapshot(ctx context.Context, principal Principal, taskID string) (TaskSnapshot, error)
	TypeForCapability(capability string) string
}

// Principal is the resolved user subject. The adapter in assembly converts the
// identity capability's principal into this value at the contract boundary.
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

// Target is the object a submission acts on.
type Target struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Reference names one input resource and its semantic role.
type Reference struct {
	ResourceID string `json:"resource_id"`
	Kind       string `json:"kind"`
	Role       string `json:"role,omitempty"`
	SlotKey    string `json:"slot_key,omitempty"`
}

// Intent is everything that affects generation and price.
type Intent struct {
	Capability            string         `json:"capability"`
	Operation             string         `json:"operation,omitempty"`
	Model                 string         `json:"model"`
	Prompt                string         `json:"prompt"`
	Width                 int            `json:"width,omitempty"`
	Height                int            `json:"height,omitempty"`
	Resolution            string         `json:"resolution,omitempty"`
	References            []Reference    `json:"references,omitempty"`
	Options               map[string]any `json:"options,omitempty"`
	MaxChargeMicrocredits int64          `json:"max_charge_microcredits,omitempty"`
}

// Submission is the one consumer submission shape. IdempotencyKey is mandatory
// and is scoped by the authenticated principal.
type Submission struct {
	Target         Target            `json:"target"`
	ConsumerKind   string            `json:"consumer_kind"`
	WorkbenchKind  string            `json:"workbench_kind,omitempty"`
	Application    string            `json:"application,omitempty"`
	BusinessRef    string            `json:"business_ref,omitempty"`
	IdempotencyKey string            `json:"idempotency_key"`
	ClientID       string            `json:"client_id,omitempty"`
	OperationID    string            `json:"operation_id,omitempty"`
	Metadata       map[string]string `json:"metadata,omitempty"`
	Intent         Intent            `json:"intent"`
}

// Handle is the durable identity of a submission. Replayed is true when an
// existing idempotency record answered the call.
type Handle struct {
	TaskID   string `json:"task_id"`
	OrderID  string `json:"order_id"`
	Status   string `json:"status"`
	Replayed bool   `json:"replayed"`
}

// Quote is a no-side-effect price and route answer.
type Quote struct {
	AmountMicrocredits     int64    `json:"amount_microcredits"`
	MultiplierBPS          int64    `json:"multiplier_bps"`
	Lines                  []string `json:"lines"`
	LogicalModelID         string   `json:"logical_model_id,omitempty"`
	LogicalModelRevisionID string   `json:"logical_model_revision_id,omitempty"`
	ChannelID              string   `json:"channel_id,omitempty"`
}

// PrepareRequest is the input to the single preflight adapter. The adapter
// composes generation validation, logical routing and billing quotation.
type PrepareRequest struct {
	TaskID                string         `json:"task_id"`
	UserID                string         `json:"user_id"`
	Capability            string         `json:"capability"`
	Operation             string         `json:"operation,omitempty"`
	Model                 string         `json:"model"`
	Prompt                string         `json:"prompt"`
	Width                 int            `json:"width,omitempty"`
	Height                int            `json:"height,omitempty"`
	Resolution            string         `json:"resolution,omitempty"`
	References            []Reference    `json:"references,omitempty"`
	Options               map[string]any `json:"options,omitempty"`
	MaxChargeMicrocredits int64          `json:"max_charge_microcredits,omitempty"`
}

// Prepared is the frozen routing, capability and price plan. InputJSON and
// PlanJSON are persisted only after the task's secret redaction pass.
type Prepared struct {
	TaskType               string `json:"task_type"`
	Capability             string `json:"capability"`
	Operation              string `json:"operation"`
	LogicalModelID         string `json:"logical_model_id"`
	LogicalModelRevisionID string `json:"logical_model_revision_id"`
	RouteID                string `json:"route_id"`
	ChannelModelID         string `json:"channel_model_id"`
	ChannelID              string `json:"channel_id"`
	Model                  string `json:"model"`
	Protocol               string `json:"protocol"`
	InputJSON              string `json:"input_json"`
	PlanJSON               string `json:"plan_json"`
	ChargeMicrocredits     int64  `json:"charge_microcredits"`
	MultiplierBPS          int64  `json:"multiplier_bps"`
}

// Grant is the minted task control grant projection. Only its opaque id and
// expiry are persisted in the binding; the bearer token never enters SQL.
type Grant struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
}

// TaskSnapshot is the unified read model: execution, billing, produced
// resources and currently available actions are returned together.
type TaskSnapshot struct {
	ID            string          `json:"id"`
	UserID        string          `json:"user_id"`
	Type          string          `json:"type"`
	ConsumerKind  string          `json:"consumer_kind"`
	TargetKind    string          `json:"target_kind"`
	TargetID      string          `json:"target_id"`
	WorkbenchKind string          `json:"workbench_kind,omitempty"`
	Application   string          `json:"application,omitempty"`
	BusinessRef   string          `json:"business_ref,omitempty"`
	Execution     Execution       `json:"execution"`
	Billing       Billing         `json:"billing"`
	Resources     []Resource      `json:"resources"`
	Actions       []Action        `json:"actions"`
	Result        json.RawMessage `json:"result,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	CompletedAt   time.Time       `json:"completed_at,omitempty"`
}

// Execution is the task lifecycle projection.
type Execution struct {
	Status            string `json:"status"`
	Stage             string `json:"stage"`
	Progress          int    `json:"progress"`
	Attempts          int    `json:"attempts"`
	ProviderRequestID string `json:"provider_request_id,omitempty"`
	Error             string `json:"error,omitempty"`
}

// Billing is the order projection joined into the task snapshot.
type Billing struct {
	OrderID  string `json:"order_id"`
	Status   string `json:"status"`
	Amount   int64  `json:"amount"`
	Charged  int64  `json:"charged"`
	Refunded int64  `json:"refunded"`
}

// Resource is one media output registered in the assets capability.
type Resource struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
}

// Action is a hint for the consumer UI; the server still authorizes every call.
type Action struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
}

// ExecutionTask is the worker's fenced view of one task and its binding. An
// execution is valid only when the binding epoch equals the task epoch and the
// worker owns the live lease.
type ExecutionTask struct {
	TaskID                 string    `json:"task_id"`
	UserID                 string    `json:"user_id"`
	OwnerKind              string    `json:"owner_kind"`
	Capability             string    `json:"capability"`
	Operation              string    `json:"operation"`
	Model                  string    `json:"model"`
	Protocol               string    `json:"protocol"`
	ChannelID              string    `json:"channel_id"`
	InputJSON              string    `json:"input_json"`
	PlanJSON               string    `json:"plan_json"`
	BillingOrderID         string    `json:"billing_order_id"`
	ProviderRequestID      string    `json:"provider_request_id,omitempty"`
	ConsumerKind           string    `json:"consumer_kind"`
	TargetKind             string    `json:"target_kind"`
	TargetID               string    `json:"target_id"`
	GrantID                string    `json:"grant_id"`
	GrantSubject           string    `json:"grant_subject"`
	CapabilitiesJSON       string    `json:"capabilities_json"`
	GrantExpiresAt         time.Time `json:"grant_expires_at"`
	BindingEpoch           int64     `json:"binding_epoch"`
	TaskEpoch              int64     `json:"task_epoch"`
	LeaseOwner             string    `json:"lease_owner"`
	LeaseExpiresAt         time.Time `json:"lease_expires_at"`
	Status                 string    `json:"status"`
	Stage                  string    `json:"stage"`
	Attempts               int       `json:"attempts"`
	AuthorizedMicrocredits int64     `json:"authorized_microcredits"`
}

// Lease is the only authority a claimed worker may present.
type Lease struct {
	TaskID                 string    `json:"task_id"`
	WorkerID               string    `json:"worker_id"`
	UserID                 string    `json:"user_id"`
	BillingOrderID         string    `json:"billing_order_id"`
	ConsumerKind           string    `json:"consumer_kind"`
	TargetKind             string    `json:"target_kind"`
	TargetID               string    `json:"target_id"`
	Epoch                  int64     `json:"epoch"`
	ExpiresAt              time.Time `json:"expires_at"`
	GrantExpiresAt         time.Time `json:"grant_expires_at"`
	AuthorizedMicrocredits int64     `json:"authorized_microcredits"`
}

// Claim is one atomic worker claim carrying the initial fenced lease.
type Claim struct {
	Lease Lease         `json:"lease"`
	Task  ExecutionTask `json:"task"`
}

// Completion is the terminal fact a worker delivers through a ResultSink.
type Completion struct {
	Status                   string     `json:"status"` // succeeded | failed | canceled
	ResultJSON               string     `json:"result_json,omitempty"`
	Error                    string     `json:"error,omitempty"`
	ActualChargeMicrocredits int64      `json:"actual_charge_microcredits"`
	Resources                []Resource `json:"resources,omitempty"`
}

// Draft is the single transaction input of the store's Submit.
type Draft struct {
	TaskID      string
	Principal   Principal
	Submission  Submission
	Prepared    Prepared
	Grant       Grant
	KeyHash     string
	Fingerprint string
	Now         time.Time
}

// Order is the billing evidence the task capability needs. Amounts are
// microcredits already validated by billing's big.Int boundary.
type Order struct {
	ID                      string
	UserID                  string
	Capability              string
	Status                  string
	ReservedMicrocredits    int64
	ActualMicrocredits      int64
	RefundedMicrocredits    int64
	ProviderReqID           string
	ChargeLimitSet          bool
	ChargeLimitMicrocredits int64
}
