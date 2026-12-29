// Package api is the only public contract of capability/task: one submission
// gate, one owner-scoped task listing and snapshot read, one quote read, the
// owner-scoped run-log read, the read-only local provider fact view, the
// authorized cancel and retry gates and the fenced execution vocabulary. It
// deliberately imports only the standard library and foundation pure values
// (foundation/tx, foundation/submission).
package api

import (
	"context"
	"encoding/json"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/submission"
)

// ControlPlane is the consumer-facing task contract. The concrete module
// implements it, and api/contracttest exercises the same methods with fakes.
type ControlPlane interface {
	SubmitForPrincipal(ctx context.Context, principal Principal, submission Submission) (Handle, error)
	SubmitControlLease(ctx context.Context, principal Principal, submission Submission) (Handle, error)
	QuoteTask(ctx context.Context, principal Principal, target Target, intent Intent) (TaskQuote, error)
	Snapshot(ctx context.Context, principal Principal, taskID string) (TaskSnapshot, error)
	ListTasks(ctx context.Context, principal Principal, query TaskListQuery) (TaskListPage, error)
	CancelTask(ctx context.Context, principal Principal, taskID, reason string) (Handle, error)
	RetryTask(ctx context.Context, principal Principal, taskID string) (RetryAuthorization, error)
	// RescueMedia re-persists an already-produced task whose result persistence
	// failed. It is owner self-service: no billing decision, no regeneration; a
	// refunded order and any task whose provider call did not succeed refuse to
	// the administrator recovery axis.
	RescueMedia(ctx context.Context, principal Principal, taskID string) (TaskRescueResult, error)
	TypeForCapability(capability string) string
}

// Principal is the resolved authorization subject. Its shape is declared once
// in foundation/identity so a consumer domain can name it without an api→api
// import edge; task never mints or widens it.
type Principal = identity.Principal

// RetryRequeuer is the additive requeue and attempt-history contract.
// *task.Module implements it alongside ControlPlane so existing consumer fakes
// stay intact.
type RetryRequeuer interface {
	RequeueTask(ctx context.Context, principal Principal, req RequeueRequest) (RequeueResult, error)
	ListAttempts(ctx context.Context, principal Principal, taskID string) ([]AttemptRecord, error)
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
	// Snapshot is the optional generic frozen submission produced by a
	// consumer domain (foundation/submission: content + ordered settings +
	// ref1..N + fingerprint). Task stores it verbatim, folds its fingerprint
	// into idempotency and never interprets it; a snapshot whose OwnerScope is
	// not the submitting principal is refused.
	Snapshot *submission.Submission `json:"snapshot,omitempty"`
}

// Handle is the durable receipt of a submission or of an authorized
// cancellation. Replayed is true when an existing idempotency record or the
// already durable cancellation fact answered the call. CancelRequested and
// ProviderCancelStatus are populated by CancelTask: a queued task (or one whose
// lease already expired) answers Status "canceled"; a running task with a live
// lease answers Status "running" plus CancelRequested, and ProviderCancelStatus
// records "requested" when the provider had already accepted the work.
type Handle struct {
	TaskID               string `json:"task_id"`
	OrderID              string `json:"order_id,omitempty"`
	Status               string `json:"status"`
	Replayed             bool   `json:"replayed"`
	CancelRequested      bool   `json:"cancel_requested,omitempty"`
	ProviderCancelStatus string `json:"provider_cancel_status,omitempty"`
}

// TaskQuote is a no-side-effect price and route answer.
type TaskQuote struct {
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
	BusinessRef           string         `json:"business_ref,omitempty"`
	OperationID           string         `json:"operation_id,omitempty"`
	// Snapshot is the frozen generic submission carried by the consumer, when
	// present. Preflight may copy it into the frozen plan input verbatim.
	Snapshot *submission.Submission `json:"snapshot,omitempty"`
}

// ReserveSnapshot is the frozen billing reservation snapshot produced by
// preflight. Every monetary field is an int64 microcredit value already
// validated at billing's boundary; Capability/BillingMode/UserGroup/
// PriceTier*/PriceCurrency are the rest of the billing-side ReserveRequest
// seam's price snapshot.
//
// The four model/route facts below store key/id only, never a display name:
// Model is the provider/model key, LogicalModelID/ChannelID/ChannelModelID are
// the frozen routing ids. They are copied from the Prepared top-level facts so
// billing can persist and project them without interpreting the submission.
type ReserveSnapshot struct {
	Capability  string `json:"capability"`
	BillingMode string `json:"billing_mode"`
	// Model is the provider/model key (Prepared.Model); key/id only, no display
	// name.
	Model string `json:"model,omitempty"`
	// LogicalModelID is the frozen logical model id; key/id only.
	LogicalModelID string `json:"logical_model_id,omitempty"`
	// ChannelID is the frozen channel id; key/id only.
	ChannelID string `json:"channel_id,omitempty"`
	// ChannelModelID is the frozen channel model id; key/id only.
	ChannelModelID string `json:"channel_model_id,omitempty"`
	// Quantity is the persisted billable usage fact (image count for a fixed
	// image order). 0 means not provided / unknown and must never be defaulted
	// to 1; non-image callers may leave 0 (the non-image fixed quantity=1 rule
	// lives on the billing side, this DTO fabricates no count). It carries a
	// count fact only, never a display label.
	Quantity int64 `json:"quantity,omitempty"`
	// Resolution and VideoSeconds are the request-side selector facts the upstream
	// cost tier matches on. They are carried through unchanged for billing tier
	// matching only: task persists them verbatim, never interprets them, never
	// fabricates a value, and never derives a price from them. Empty / 0 means
	// unknown.
	Resolution string `json:"resolution,omitempty"`
	// VideoSeconds is the requested video duration selector fact, in seconds; 0
	// means unknown. It carries a selector count only, never a duration label.
	VideoSeconds                     int64  `json:"video_seconds,omitempty"`
	Microcredits                     int64  `json:"microcredits"`
	ChargeLimitSet                   bool   `json:"charge_limit_set"`
	ChargeLimitMicrocredits          int64  `json:"charge_limit_microcredits"`
	MultiplierBPS                    int64  `json:"multiplier_bps"`
	PriceTierID                      string `json:"price_tier_id,omitempty"`
	PriceTierVersion                 int64  `json:"price_tier_version,omitempty"`
	UserGroup                        string `json:"user_group,omitempty"`
	PriceCurrency                    string `json:"price_currency,omitempty"`
	CurrencyRateMicrocredits         int64  `json:"currency_rate_microcredits"`
	VideoFormulaTokens               int64  `json:"video_formula_tokens"`
	ReferenceVideoDurationMillis     int64  `json:"reference_video_duration_millis"`
	ReferenceVideoPixels             int64  `json:"reference_video_pixels"`
	InputTokenPriceMicrocredits      int64  `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64  `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64  `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64  `json:"cache_write_token_price_microcredits"`
	UnitPriceMicrocredits            int64  `json:"unit_price_microcredits"`
}

// OrderReserveRequest is the task capability's request to the billing order
// seam. It duplicates ReserveSnapshot's fields flat (rather than embedding it)
// so callers can build the request with an ordinary struct literal; the Orders
// port receives the Then callback as a separate argument, never in this DTO.
// seam: task / 订单计费预留快照请求，映射 billingapi.ReserveRequest 在 assembly
type OrderReserveRequest struct {
	UserID         string
	OrderID        string
	IdempotencyKey string
	Capability     string
	BillingMode    string
	// Model is the provider/model key carried from Prepared.Model; key/id only,
	// no display name.
	Model string
	// LogicalModelID/ChannelID/ChannelModelID are the frozen routing ids carried
	// from Prepared; key/id only, no display name.
	LogicalModelID string
	ChannelID      string
	ChannelModelID string
	// Quantity duplicates the ReserveSnapshot count fact: billable usage count
	// (image count for fixed image). 0 = not provided / unknown, never defaulted
	// to 1; non-image fixed quantity=1 is decided on the billing side.
	Quantity int64
	// Resolution and VideoSeconds are copied flat from the ReserveSnapshot
	// selector facts; task carries them through unchanged and fabricates no
	// value. Empty / 0 means unknown.
	Resolution string
	// VideoSeconds is the requested video duration selector fact, in seconds; 0
	// means unknown.
	VideoSeconds                     int64
	Microcredits                     int64
	ChargeLimitSet                   bool
	ChargeLimitMicrocredits          int64
	MultiplierBPS                    int64
	PriceTierID                      string
	PriceTierVersion                 int64
	UserGroup                        string
	PriceCurrency                    string
	CurrencyRateMicrocredits         int64
	VideoFormulaTokens               int64
	ReferenceVideoDurationMillis     int64
	ReferenceVideoPixels             int64
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
	UnitPriceMicrocredits            int64
}

// Usage is the measured usage a worker reports at completion. Task never sends
// a settled amount: billing prices this usage against the reserved snapshot.
type Usage struct {
	InputTokens          int64 `json:"input_tokens"`
	OutputTokens         int64 `json:"output_tokens"`
	CachedTokens         int64 `json:"cached_tokens"`
	CacheWriteTokens     int64 `json:"cache_write_tokens"`
	ActualDurationMillis int64 `json:"actual_duration_millis"`
	// Quantity is the actual delivered billable count the completer reports,
	// derived from the persisted produced artifacts. 0 means not provided /
	// unknown; a negative value is invalid. Task never defaults it to 1; the
	// non-image fixed quantity=1 rule belongs to the billing side.
	Quantity int64 `json:"quantity,omitempty"`
}

// Prepared is the frozen routing, capability and price plan. InputJSON and
// PlanJSON are persisted only after the task's secret redaction pass. Reserve
// is the billing snapshot used by the single reserve + task-insert commit;
// ChargeMicrocredits and MultiplierBPS are kept as the same values for
// consumers that read the quote projection.
type Prepared struct {
	TaskType               string          `json:"task_type"`
	Capability             string          `json:"capability"`
	Operation              string          `json:"operation"`
	LogicalModelID         string          `json:"logical_model_id"`
	LogicalModelRevisionID string          `json:"logical_model_revision_id"`
	RouteID                string          `json:"route_id"`
	ChannelModelID         string          `json:"channel_model_id"`
	ChannelID              string          `json:"channel_id"`
	Model                  string          `json:"model"`
	Protocol               string          `json:"protocol"`
	InputJSON              json.RawMessage `json:"input_json"`
	PlanJSON               json.RawMessage `json:"plan_json"`
	ChargeMicrocredits     int64           `json:"charge_microcredits"`
	MultiplierBPS          int64           `json:"multiplier_bps"`
	Reserve                ReserveSnapshot `json:"reserve"`
	// Unbilled marks an explicitly non-billing control lease plan. Only a
	// trusted preparer may set it; SubmitControlLease consumes it and the paid
	// submission path refuses it. Such a task has no billing order and never
	// reserves, settles or refunds money.
	Unbilled bool `json:"unbilled,omitempty"`
}

// TaskControlGrant is the minted task control grant projection. Only its opaque
// id and expiry are persisted in the binding; the bearer token never enters SQL.
// The store binds exactly Subject and Capabilities from this value.
type TaskControlGrant struct {
	ID           string                   `json:"id"`
	ExpiresAt    time.Time                `json:"expires_at"`
	Subject      string                   `json:"subject"`
	OwnerUserID  string                   `json:"owner_user_id"`
	Capabilities []identityapi.Capability `json:"capabilities"`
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
	// InputJSON is available to trusted in-process readers only and is never
	// serialized by the Task HTTP surface.
	InputJSON     string          `json:"-"`
	Execution     Execution       `json:"execution"`
	Billing       Billing         `json:"billing"`
	Resources     []TaskResource  `json:"resources"`
	Actions       []Action        `json:"actions"`
	Result        json.RawMessage `json:"result,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
	CompletedAt   time.Time       `json:"completed_at,omitempty"`
}

// Execution is the task lifecycle projection.
type Execution struct {
	Status               string    `json:"status"`
	Stage                string    `json:"stage"`
	Progress             int       `json:"progress"`
	Attempts             int       `json:"attempts"`
	ProviderRequestID    string    `json:"provider_request_id,omitempty"`
	Error                string    `json:"error,omitempty"`
	CancelRequested      bool      `json:"cancel_requested,omitempty"`
	CancelRequestedAt    time.Time `json:"cancel_requested_at,omitempty"`
	CancelReason         string    `json:"cancel_reason,omitempty"`
	ProviderCancelStatus string    `json:"provider_cancel_status,omitempty"`
	Unbilled             bool      `json:"unbilled,omitempty"`
	DeliveryState        string    `json:"delivery_state,omitempty"`
	DeliveryAttempts     int       `json:"delivery_attempts,omitempty"`
	DeliveryLastError    string    `json:"delivery_last_error,omitempty"`
	// ProviderStatus is the upstream provider job status recorded by the worker
	// (e.g. pending/processing/succeeded/failed). The task row persists no such
	// upstream status fact yet: tasks.poll_state_json is a dormant column and
	// generation's PollState.Status is held in memory only. It therefore stays ""
	// ("unknown") and is never derived from provider_succeeded or the task stage;
	// the upstream status fact source has to be added by the worker/generation
	// side before this field can project a real value.
	ProviderStatus string `json:"provider_status,omitempty"`
	// PollCount projects the persisted tasks.attempts counter (worker claim /
	// reclaim rounds). The task row has no separate upstream-poll observation
	// counter, so this is the available attempt fact, not a count of upstream
	// observations.
	PollCount int `json:"poll_count,omitempty"`
}

// Billing is the order projection joined into the task snapshot.
type Billing struct {
	OrderID  string `json:"order_id"`
	Status   string `json:"status"`
	Amount   int64  `json:"amount"`
	Charged  int64  `json:"charged"`
	Refunded int64  `json:"refunded"`
}

// TaskResource is one media output registered in the assets capability.
type TaskResource struct {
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

// Task listing pagination: page is 1-based; zero takes the default and a
// negative value is ErrInvalid. A zero page_size takes the default; an explicit
// page_size outside 1..MaxTaskPageSize is ErrInvalid. A page past the last
// match is an empty page with the true total, never an error.
const (
	DefaultTaskPageSize = 20
	MaxTaskPageSize     = 100
)

// TaskListQuery narrows the caller's own task listing. Every non-empty field is
// an exact-match filter and all supplied filters are ANDed. Owner is never a
// query field: the capability always scopes by the authenticated principal.
// Status accepts only the durable task status vocabulary: queued, running,
// succeeded, failed or canceled; any other value is ErrInvalid.
//
// CanvasID selects canvas-scoped tasks through the existing task model
// (Target{Kind: "canvas", ID: canvasID}) and therefore resolves to
// TargetKind=canvas and TargetID=canvasID. Supplying a conflicting TargetKind
// or TargetID with CanvasID is ErrInvalid. LogicalModelID matches the frozen
// logical model chosen at submission; Model matches the frozen routed provider
// model key, never a request alias. Keyword is a narrow substring match over
// task-owned persisted text (prompt payload, routed model, task class, target
// id and business ref); it is a parameterized LIKE, not a full-text search,
// and never crosses into another domain's table.
type TaskListQuery struct {
	Status         string `json:"status,omitempty"`
	CanvasID       string `json:"canvas_id,omitempty"`
	TargetKind     string `json:"target_kind,omitempty"`
	TargetID       string `json:"target_id,omitempty"`
	ConsumerKind   string `json:"consumer_kind,omitempty"`
	Type           string `json:"type,omitempty"`
	Capability     string `json:"capability,omitempty"`
	LogicalModelID string `json:"logical_model_id,omitempty"`
	Model          string `json:"model,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
	Page           int    `json:"page,omitempty"`
	PageSize       int    `json:"page_size,omitempty"`
}

// TaskListItem is one summary row of the owner's task listing. It carries the
// frozen submission/routing identity, the live execution facts, the charge
// authorized at submission and the produced resources. It is not a settlement
// record: the live billing projection and the raw result stay in TaskSnapshot
// (the detail read).
type TaskListItem struct {
	ID                     string         `json:"id"`
	Type                   string         `json:"type"`
	Capability             string         `json:"capability"`
	Operation              string         `json:"operation,omitempty"`
	ConsumerKind           string         `json:"consumer_kind"`
	TargetKind             string         `json:"target_kind"`
	TargetID               string         `json:"target_id"`
	WorkbenchKind          string         `json:"workbench_kind,omitempty"`
	Application            string         `json:"application,omitempty"`
	BusinessRef            string         `json:"business_ref,omitempty"`
	LogicalModelID         string         `json:"logical_model_id,omitempty"`
	Model                  string         `json:"model,omitempty"`
	Status                 string         `json:"status"`
	Stage                  string         `json:"stage"`
	Progress               int            `json:"progress"`
	Attempts               int            `json:"attempts"`
	Error                  string         `json:"error,omitempty"`
	CancelRequested        bool           `json:"cancel_requested,omitempty"`
	ProviderCancelStatus   string         `json:"provider_cancel_status,omitempty"`
	AuthorizedMicrocredits int64          `json:"authorized_microcredits,omitempty"`
	Resources              []TaskResource `json:"resources"`
	CreatedAt              time.Time      `json:"created_at"`
	UpdatedAt              time.Time      `json:"updated_at"`
	CompletedAt            time.Time      `json:"completed_at,omitempty"`
}

// TaskListPage is one owner-scoped page of task summaries. Items is never nil
// (an empty page is []). Total is the number of matching tasks for the owner
// before pagination.
type TaskListPage struct {
	Items    []TaskListItem `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}

// RetryAuthorization is the classified outcome of the authorized retry gate.
// It records the task's current durable status and the approved maximum charge
// from the existing retry ceiling. The gate never changes task state or money.
type RetryAuthorization struct {
	TaskID                string `json:"task_id"`
	OrderID               string `json:"order_id"`
	Status                string `json:"status"`
	MaxChargeMicrocredits int64  `json:"max_charge_microcredits"`
}

// AttemptRecord is one durable execution attempt row of a task.
type AttemptRecord struct {
	AttemptID    string    `json:"attempt_id"`
	TaskID       string    `json:"task_id"`
	AttemptNo    int       `json:"attempt_no"`
	WorkerID     string    `json:"worker_id,omitempty"`
	LeaseEpoch   int64     `json:"lease_epoch"`
	Status       string    `json:"status"`
	ErrorCode    string    `json:"error_code,omitempty"`
	ErrorMessage string    `json:"error_message,omitempty"`
	StartedAt    time.Time `json:"started_at,omitempty"`
	FinishedAt   time.Time `json:"finished_at,omitempty"`
}

// RetryRequestRecord is one durable idempotent requeue request row.
type RetryRequestRecord struct {
	RequestID      string    `json:"request_id"`
	TaskID         string    `json:"task_id"`
	IdempotencyKey string    `json:"idempotency_key"`
	ActorUserID    string    `json:"actor_user_id"`
	AttemptNo      int       `json:"attempt_no"`
	CreatedAt      time.Time `json:"created_at"`
}

// RequeueRequest asks to requeue a failed or canceled task idempotently.
// IdempotencyKey is scoped per task_id; ActorUserID must match the live
// principal when supplied (or is defaulted from it when blank).
type RequeueRequest struct {
	TaskID         string `json:"task_id"`
	IdempotencyKey string `json:"idempotency_key"`
	ActorUserID    string `json:"actor_user_id"`
	Reason         string `json:"reason,omitempty"`
}

// RequeueResult is the durable outcome of RequeueTask / RequeueTx. Replayed is
// true when an existing (task_id, idempotency_key) row answered the call
// without bumping the epoch or creating a second attempt.
type RequeueResult struct {
	TaskID     string `json:"task_id"`
	Status     string `json:"status"`
	AttemptNo  int    `json:"attempt_no"`
	LeaseEpoch int64  `json:"lease_epoch"`
	Replayed   bool   `json:"replayed"`
}

// RequeueDraft is the single-transaction input to Store.RequeueTx. It runs
// inside either the optional billing PrepareRetry callback's tx.Tx or the
// store's own Atomic transaction.
type RequeueDraft struct {
	TaskID         string
	UserID         string
	IdempotencyKey string
	ActorUserID    string
	Reason         string
	Now            time.Time
}

// ExecutionTask is the worker's fenced view of one task and its binding. An
// execution is valid only when the binding epoch equals the task epoch and the
// worker owns the live lease.
type ExecutionTask struct {
	TaskID                 string          `json:"task_id"`
	UserID                 string          `json:"user_id"`
	OwnerKind              string          `json:"owner_kind"`
	Capability             string          `json:"capability"`
	Operation              string          `json:"operation"`
	Model                  string          `json:"model"`
	Protocol               string          `json:"protocol"`
	ChannelID              string          `json:"channel_id"`
	InputJSON              json.RawMessage `json:"input_json"`
	PlanJSON               json.RawMessage `json:"plan_json"`
	BillingOrderID         string          `json:"billing_order_id"`
	ProviderRequestID      string          `json:"provider_request_id,omitempty"`
	ConsumerKind           string          `json:"consumer_kind"`
	TargetKind             string          `json:"target_kind"`
	TargetID               string          `json:"target_id"`
	TaskType               string          `json:"task_type"`
	BusinessRef            string          `json:"business_ref,omitempty"`
	Unbilled               bool            `json:"unbilled,omitempty"`
	GrantID                string          `json:"grant_id"`
	GrantSubject           string          `json:"grant_subject"`
	Capabilities           []string        `json:"capabilities"`
	GrantExpiresAt         time.Time       `json:"grant_expires_at"`
	BindingEpoch           int64           `json:"binding_epoch"`
	TaskEpoch              int64           `json:"task_epoch"`
	LeaseOwner             string          `json:"lease_owner"`
	LeaseExpiresAt         time.Time       `json:"lease_expires_at"`
	Status                 string          `json:"status"`
	Stage                  string          `json:"stage"`
	Attempts               int             `json:"attempts"`
	AuthorizedMicrocredits int64           `json:"authorized_microcredits"`
	CancelRequestedAt      time.Time       `json:"cancel_requested_at,omitempty"`
	CancelReason           string          `json:"cancel_reason,omitempty"`
	ProviderCancelStatus   string          `json:"provider_cancel_status,omitempty"`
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
	CancelRequested        bool      `json:"cancel_requested,omitempty"`
	ProviderCancelStatus   string    `json:"provider_cancel_status,omitempty"`
}

// Claim is one atomic worker claim carrying the initial fenced lease.
type Claim struct {
	Lease Lease         `json:"lease"`
	Task  ExecutionTask `json:"task"`
}

// Completion is the terminal fact a worker delivers through a ResultSink. It
// carries measured Usage, never a settled amount.
type Completion struct {
	Status     string          `json:"status"` // succeeded | failed | canceled
	ResultJSON json.RawMessage `json:"result_json,omitempty"`
	Error      string          `json:"error,omitempty"`
	Usage      Usage           `json:"usage"`
	Resources  []TaskResource  `json:"resources,omitempty"`
	// OwnerUserID and BusinessRef are the trusted routing identity rebuilt by
	// Task from the durable snapshot at delivery time. Values on a caller's
	// Completion are ignored; a registered ResultSink reads these facts only.
	OwnerUserID string `json:"owner_user_id,omitempty"`
	BusinessRef string `json:"business_ref,omitempty"`
	// ProviderSucceeded records that the upstream call returned success even
	// though the task ends failed (for example result persistence failed).
	// ResultPersistenceFailed records that the result could not be stored.
	// Both facts feed billing's refund evidence; Task never refunds itself.
	ProviderSucceeded       bool `json:"provider_succeeded,omitempty"`
	ResultPersistenceFailed bool `json:"result_persistence_failed,omitempty"`
}

// Draft is the single transaction input of the store's InsertSubmitted. It is
// written inside the billing reserve callback's tx.Tx, never through a
// transaction opened by the store.
// seam: task/intake / 单事务 store 插入输入（在 billing reserve 回调内写入），不出 wire
type Draft struct {
	TaskID      string
	OrderID     string
	Principal   Principal
	Submission  Submission
	Prepared    Prepared
	Grant       TaskControlGrant
	KeyHash     string
	Fingerprint string
	Now         time.Time
}

// AdminTaskQuery is the administrator's read filter over one user's tasks.
// seam: task/admin / 管理员单用户任务读过滤端口，不出 wire
type AdminTaskQuery struct {
	Status   string
	Page     int
	PageSize int
}

// AdminUserTaskReader is the administrator read axis over one user's tasks.
// It reads only task-owned rows; user existence and roles stay in identity.
type AdminUserTaskReader interface {
	AdminUserTasks(ctx context.Context, userID string, query AdminTaskQuery) (TaskListPage, error)
}

// AdminTaskCounts is the platform-wide task overview snapshot for the admin
// overview KPI (H-CHANNEL-18). Every figure is aggregated on read from
// task-owned rows; the aggregate never writes, never joins another capability's
// table, and builds no second analytics table. Unbilled control-lease tasks
// (billing_kind 'none', the agent.run control path) are excluded the same way
// the per-account active ceiling excludes them: they are internal control
// work, not generation tasks. The five status buckets are disjoint and their
// sum equals Total over the same exclusion.
type AdminTaskCounts struct {
	Total     int64 `json:"total"`
	Queued    int64 `json:"queued"`
	Running   int64 `json:"running"`
	Succeeded int64 `json:"succeeded"`
	Failed    int64 `json:"failed"`
	Canceled  int64 `json:"canceled"`
}

// AdminQueueQuery narrows the global non-terminal task snapshot. Page is
// 1-based; PageSize defaults to DefaultTaskPageSize and is capped at
// MaxTaskPageSize, the same pagination rules as TaskListQuery. There is no
// owner, status, model or capability filter: the snapshot always covers every
// queued and running task platform-wide, oldest first.
// seam: task/admin / 平台全局非终态队列分页过滤端口，不出 wire
type AdminQueueQuery struct {
	Page     int
	PageSize int
}

// TaskAdminOverviewReader is the platform-wide read axis for the admin overview.
// It reads only task-owned rows; user existence, roles and other capabilities'
// facts stay in their own ports. The actor gate lives at the surface, never in
// this capability. It is a separate narrow interface from AdminUserTaskReader
// so the frozen per-user read shape stays untouched.
type TaskAdminOverviewReader interface {
	// TaskCounts returns the platform-wide status buckets of generation tasks.
	TaskCounts(ctx context.Context) (AdminTaskCounts, error)
	// QueuedTasks returns one page of the current non-terminal (queued/running)
	// task snapshot, global scope. It is a real-time snapshot, not a cumulative
	// trend series.
	QueuedTasks(ctx context.Context, query AdminQueueQuery) (TaskListPage, error)
}

// Media recovery (administrator manual rescue / re-run) vocabulary. A refunded
// task is recoverable only through this axis: the request must carry one
// explicit billing decision and be idempotent. The owner self-service retry gate
// still refuses a refunded order without a decision.
const (
	// MediaRecoveryDecisionRestoreCharge re-charges the refunded amount before
	// the task is requeued; AmountMicrocredits must be positive.
	MediaRecoveryDecisionRestoreCharge = "restore_charge"
	// MediaRecoveryDecisionWaive forgoes the refunded amount and requeues the
	// task without a new charge.
	MediaRecoveryDecisionWaive = "waive"
	// MaxMediaRecoveryBatchSize caps one batch recovery request.
	MaxMediaRecoveryBatchSize = 50
)

// Audit vocabulary owned by this capability. foundation/audit keeps the shared
// result and metadata-key constants; this package declares its own target_type
// and action strings so no bare literal appears at an audit write site.
const (
	AuditTargetTypeTask           = "task"
	AuditActionMediaRecover       = "task.media_recover"
	AuditActionMediaRecoverURL    = "task.media_recover_url"
	AuditActionMediaQueryUpstream = "task.media_query_upstream"
	AuditActionMediaRescue        = "task.media_rescue"

	// MetadataRecoverySourceURL and MetadataRecoveryError are the capability-owned
	// audit metadata keys for the recover-by-URL axis: the redacted source URL
	// (scheme/host/path only, no userinfo/query/fragment) and the classified
	// failure code.
	MetadataRecoverySourceURL = "source_url"
	MetadataRecoveryError     = "error"

	// MetadataQueryUpstreamProviderStatus, Stage and ProviderRequestID are the
	// capability-owned audit metadata keys for the query-upstream axis: the
	// normalized upstream job status, the upstream stage, and the frozen
	// provider request identity. The raw upstream body, media URL query string
	// and credentials never reach the ledger.
	MetadataQueryUpstreamProviderStatus    = "provider_status"
	MetadataQueryUpstreamProviderStage     = "provider_stage"
	MetadataQueryUpstreamProviderRequestID = "provider_request_id"
)

// MediaRecoveryRequest is one administrator recovery action on a single task.
// Decision must be restore_charge (AmountMicrocredits positive) or waive;
// Reason is mandatory. IdempotencyKey is caller-supplied; when empty the
// capability mints one. The task side persists the key and detects replays.
// The actor never travels in the request body: it comes from the admin gate.
type MediaRecoveryRequest struct {
	TaskID             string `json:"task_id"`
	Decision           string `json:"decision"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// MediaRecoveryResult is the classified outcome of one recovery action.
// Replayed is true when a stored idempotency record answered the call instead
// of running the decision, salvage and requeue again.
type MediaRecoveryResult struct {
	TaskID   string `json:"task_id"`
	OrderID  string `json:"order_id,omitempty"`
	Status   string `json:"status"` // recovered | replayed
	Replayed bool   `json:"replayed"`
}

// TaskRescueResult is the outcome of one owner self-service resave. Status is
// recovered when this call re-sealed the produced media; replayed when an
// already-succeeded task answered the call without a second salvage or write.
type TaskRescueResult struct {
	TaskID   string        `json:"task_id"`
	Status   string        `json:"status"` // recovered | replayed
	Replayed bool          `json:"replayed"`
	Resource *TaskResource `json:"resource,omitempty"`
}

// RescueFacts is the internal eligibility projection the rescue axis reads from
// the owner's own task row. It is a seam: no wire DTO, no second owner of these
// facts.
// seam: task/rescue / 主人重存资格事实内部投影，不出 wire
type RescueFacts struct {
	Status              string
	OrderID             string
	TargetKind          string
	TargetID            string
	ConsumerKind        string
	ProviderSucceeded   bool
	ResultPersistFailed bool
	CheckpointJSON      string
	Resources           []TaskResource
}

// MediaRecoveryBatchRequest carries up to MaxMediaRecoveryBatchSize recovery
// actions; the batch answers partial success with one receipt per item.
type MediaRecoveryBatchRequest struct {
	Items []MediaRecoveryRequest `json:"items"`
}

// Stable receipt codes for the recovery/query-upstream batch answer. These are
// the fixed vocabulary carried in MediaRecoveryReceipt.Error and mirrored by
// downstream admin surfaces; do not rewrite the literal values. The audit and
// receipt layer maps the classified error sentinels onto these codes; callers
// branch on the sentinel, not on the code string.
const (
	// RecoveryErrorCodeIdempotencyConflict marks a reused idempotency key with a
	// mismatched fingerprint.
	RecoveryErrorCodeIdempotencyConflict = "task.recovery_idempotency_conflict"
	// RecoveryErrorCodeStateConflict marks a task whose state does not allow the
	// recovery action.
	RecoveryErrorCodeStateConflict = "task.recovery_state_conflict"
	// RecoveryErrorCodeNotFound marks the referenced task/order not found.
	RecoveryErrorCodeNotFound = "task.not_found"
	// RecoveryErrorCodeInvalid marks an invalid request (missing/illegal
	// decision, amount, reason or missing required fact, including the refunded
	// decision required case).
	RecoveryErrorCodeInvalid = "task.invalid"
	// RecoveryErrorCodeUnavailable marks a dependency or port being unavailable.
	RecoveryErrorCodeUnavailable = "task.recovery_unavailable"
	// RecoveryErrorCodeInternal is the fallback for any unmapped failure.
	RecoveryErrorCodeInternal = "task.internal"
)

// MediaRecoveryReceipt is one per-task receipt in the batch answer. Exactly
// one of Result and Error is populated: Error holds the classified code when
// that item failed; the batch itself still returns 200 with partial success.
type MediaRecoveryReceipt struct {
	TaskID string               `json:"task_id"`
	Result *MediaRecoveryResult `json:"result,omitempty"`
	Error  string               `json:"error,omitempty"`
}

// MediaRecoveryBatchResult is the partial-success batch answer. Items is never
// nil (an empty batch is an invalid request, not an empty answer).
type MediaRecoveryBatchResult struct {
	Items []MediaRecoveryReceipt `json:"items"`
}

// MediaRecoverByURLRequest is one administrator recover-by-URL action: the
// pasted upstream media URL is copied into object storage through the injected
// assets salvage seam, the refunded order is closed by the explicit billing
// decision, and the terminal task is sealed succeeded with the registered
// resource. The task capability never opens an upstream HTTP connection itself;
// the URL is only validated here and handed to the salvage port.
type MediaRecoverByURLRequest struct {
	TaskID             string `json:"task_id"`
	SourceURL          string `json:"source_url"`
	Decision           string `json:"decision"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// MediaRecoverURLResult is the classified outcome of one recover-by-URL action.
// Replayed is true when a stored idempotency record or an already succeeded
// task answered the call without a second decision, salvage or task write.
type MediaRecoverURLResult struct {
	TaskID   string       `json:"task_id"`
	OrderID  string       `json:"order_id,omitempty"`
	Status   string       `json:"status"` // recovered | replayed
	Replayed bool         `json:"replayed"`
	Resource TaskResource `json:"resource,omitempty"`
}

// MediaQueryUpstreamRequest is one administrator query-upstream action: the
// frozen task is looked up on the upstream provider, and when the upstream
// job already succeeded its media is salvaged back into object storage and the
// terminal task is sealed succeeded. Decision, AmountMicrocredits and Reason
// are only carried when the task's billing order was refunded; a non-refunded
// task refuses any decision. The actor never travels in the request body.
type MediaQueryUpstreamRequest struct {
	TaskID             string `json:"task_id"`
	Decision           string `json:"decision,omitempty"`
	AmountMicrocredits int64  `json:"amount_microcredits,omitempty"`
	Reason             string `json:"reason,omitempty"`
	IdempotencyKey     string `json:"idempotency_key,omitempty"`
}

// MediaQueryUpstreamResult is the classified outcome of one query-upstream
// action. UpstreamStatus is the normalized upstream job status
// (pending/processing/succeeded/failed/cancelled/not_found); not_found means
// the upstream record no longer exists — an explicit query conclusion, not a
// dependency failure. TaskStatus is the durable task status. Recovered is true
// when the task was sealed succeeded by this call; Replayed is true when a
// stored idempotency record or an already succeeded task answered without a
// second query, salvage or task write.
type MediaQueryUpstreamResult struct {
	TaskID         string        `json:"task_id"`
	OrderID        string        `json:"order_id,omitempty"`
	UpstreamStatus string        `json:"upstream_status"`
	TaskStatus     string        `json:"task_status"`
	Recovered      bool          `json:"recovered"`
	Replayed       bool          `json:"replayed"`
	Resource       *TaskResource `json:"resource,omitempty"`
}

// UpstreamQueryRequest is the frozen task identity the injected provider query
// seam needs to look up the upstream job. The task capability owns no upstream
// route or protocol fact; these values are the frozen submission facts.
// seam: task/upstream-query / 注入 provider 查询 seam 的冻结任务身份，不出 wire
type UpstreamQueryRequest struct {
	ChannelID         string
	Model             string
	Protocol          string
	Capability        string
	TaskType          string
	Operation         string
	ProviderRequestID string
}

// UpstreamQueryMedia is one media entry returned by the upstream job lookup.
// URL is the upstream fetch address; the task side never opens it itself.
// seam: task/upstream-query / 上游产物条目内部投影，不出 wire
type UpstreamQueryMedia struct {
	URL      string
	Kind     string
	Role     string
	MIMEType string
	Name     string
	Order    int
}

// UpstreamQueryResult is the upstream job facts returned by the query seam.
// Status is normalized by the task axis to its own vocabulary; Media carries
// the produced upstream entries.
// seam: task/upstream-query / 上游作业事实 seam 结果，不出 wire
type UpstreamQueryResult struct {
	Status  string
	Stage   string
	Message string
	Media   []UpstreamQueryMedia
}

// TaskSalvageRequest carries the durable task facts the assets salvage seam
// needs to re-seal the produced media back into object storage. The task
// capability owns no storage rule; assets validate the kind, size and location.
// The source mirrors the assets SalvageRequest: SourceURL or Bytes supplies the
// salvaged payload; ResourceID names the produced asset already on the
// snapshot, which the assembly adapter resolves through the assets read seam
// when SourceURL/Bytes are empty.
// seam: task/salvage / assets 打捞 seam 端口入参（Bytes []byte），不出 wire
type TaskSalvageRequest struct {
	ResourceID   string
	SourceURL    string
	Bytes        []byte
	OwnerUserID  string
	Kind         string
	ReferenceKey string
}

// SalvageResult aliases the assets salvage outcome (X13① same wrapper fact:
// produced resource reference plus the replay flag). The task-owned TaskResource
// is the read-face subset retained at the task boundary; Role and Name are
// task-envelope facts not persisted on the assets row.
// seam: task/salvage / assets 打捞 seam 结果，不出 wire
type SalvageResult = assetsapi.SalvageResult

// RecoveryRecord is one persisted administrator recovery request. The key hash
// is the unique idempotency boundary; the fingerprint guards a key reused with
// a different decision, amount or reason.
// seam: task/recovery / 持久化管理员打捞请求行，不出 wire
type RecoveryRecord struct {
	ID                 string
	IdempotencyKey     string
	KeyHash            string
	Fingerprint        string
	TaskID             string
	Actor              string
	Decision           string
	AmountMicrocredits int64
	Reason             string
	Status             string // pending | recovered | failed
	ResultJSON         json.RawMessage
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// MediaRecoveryAdmin owns the administrator manual recovery / rescue axis. The
// actor resolves from the injected admin gate; the request body never names an
// actor.
type MediaRecoveryAdmin interface {
	AdminRecoverMedia(ctx context.Context, actor string, req MediaRecoveryRequest) (MediaRecoveryResult, error)
	RecoverMediaBatch(ctx context.Context, actor string, req MediaRecoveryBatchRequest) (MediaRecoveryBatchResult, error)
	AdminRecoverMediaByURL(ctx context.Context, actor string, req MediaRecoverByURLRequest) (MediaRecoverURLResult, error)
	AdminQueryUpstreamTask(ctx context.Context, actor string, req MediaQueryUpstreamRequest) (MediaQueryUpstreamResult, error)
}
