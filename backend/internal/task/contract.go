package task

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/identity"
)

// This file defines the public task-control-plane contract only. It does not
// implement lifecycle, persistence, dispatch, or consumer behavior.
//
// Identity rules:
//   - identity.Principal values are minted only by the authz layer.
//   - ExecutionLease values are derived only by the task control plane.
//   - Consumers must not construct principals, owner scopes, capabilities, or
//     grants locally, and must never infer ownership from task IDs or bindings.
//   - Empty, unregistered, unknown, or mismatched identity values fail closed.

// TaskID is the global task identity owned by the task control plane.
type TaskID string

// TaskKind identifies the consumer-defined kind of work. The task core does not
// branch on kind; consumer adapters interpret it.
type TaskKind string

// Status is the canonical task lifecycle state exposed by the control plane.
type Status string

const (
	StatusQueued              Status = "queued"
	StatusRunning             Status = "running"
	StatusSucceeded           Status = "succeeded"
	StatusFailed              Status = "failed"
	StatusCancelled           Status = "cancelled"
	StatusSubmissionUncertain Status = "submission_uncertain"
)

// ConsumerKind identifies the registered adapter that owns task-specific
// semantics. It is a routing key, not an authorization decision.
type ConsumerKind string

// TargetRef is the canonical reference to the resource a task acts on. It
// aliases the shared identity type so consumers cannot invent a second target
// shape.
type TargetRef = identity.ResourceRef

// Spec is the typed task input. Common control-plane fields are explicit;
// consumer-private content is opaque JSON and must not be interpreted by the
// task core.
type Spec struct {
	Operation string          `json:"operation,omitempty"`
	Prompt    string          `json:"prompt,omitempty"`
	Model     string          `json:"model,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

// IdempotencyKey is the caller-visible idempotency input. The control plane
// combines it with principal, owner, consumer, target, epoch, and actor scope;
// callers cannot supply an owner or actor here.
type IdempotencyKey struct {
	OperationID string `json:"operationId"`
	ClientID    string `json:"clientId"`
}

// Submission is the only supported task submission shape. Target ownership is
// resolved from the authz-minted principal and the registered target
// authorizer; it is never accepted from the caller as an owner ID.
type Submission struct {
	Kind        TaskKind       `json:"kind"`
	Target      TargetRef      `json:"target"`
	Consumer    ConsumerKind   `json:"consumer"`
	Spec        Spec           `json:"spec"`
	Idempotency IdempotencyKey `json:"idempotency"`
}

var (
	ErrTaskKindRequired         = errors.New("task: task kind is required")
	ErrTargetRequired           = errors.New("task: target kind and id are required")
	ErrConsumerRequired         = errors.New("task: consumer kind is required")
	ErrIdempotencyRequired      = errors.New("task: idempotency operation id and client id are required")
	ErrSpecPayloadInvalid       = errors.New("task: spec payload is not valid JSON")
	ErrLeaseTaskID              = errors.New("task: execution lease task id is required")
	ErrLeaseOwner               = errors.New("task: execution lease owner is required")
	ErrLeaseWorker              = errors.New("task: execution lease worker id is required")
	ErrLeaseTarget              = errors.New("task: execution lease target is required")
	ErrLeaseGrant               = errors.New("task: execution lease grant id is required")
	ErrLeaseCapabilities        = errors.New("task: execution lease capabilities are required")
	ErrLeaseEpoch               = errors.New("task: execution lease epoch must be positive")
	ErrLeaseExpiry              = errors.New("task: execution lease is expired or has no expiry")
	ErrLeaseClock               = errors.New("task: execution lease validation time is required")
	ErrLeaseBinding             = errors.New("task: execution lease binding is missing or incomplete")
	ErrWorkerRuntimeUnavailable = errors.New("task: worker runtime is unavailable")
	ErrResultNotTerminal        = errors.New("task: result is not terminal")
	ErrSinkRouterUnavailable    = errors.New("task: sink router is unavailable")
	ErrSinkConsumerRequired     = errors.New("task: sink consumer kind is required")
	ErrSinkRequired             = errors.New("task: result sink is required")
	ErrSinkAlreadyRegistered    = errors.New("task: result sink is already registered")
	ErrSinkNotRegistered        = errors.New("task: result sink is not registered")
	ErrResultTaskIDRequired     = errors.New("task: result envelope task id is required")
	ErrResultLeaseMismatch      = errors.New("task: result envelope does not match execution lease")
	ErrSinkContextRequired      = errors.New("task: result sink context is required")
)

// IsTerminalStatus reports whether the control-plane status can no longer
// change through normal execution. Terminal results are the only ones a worker
// may deliver to a consumer sink.
func IsTerminalStatus(status Status) bool {
	switch status {
	case StatusSucceeded, StatusFailed, StatusCancelled, StatusSubmissionUncertain:
		return true
	default:
		return false
	}
}

// Validate rejects submissions that cannot be authorized safely. A non-empty
// target still has to be resolved by the registered target authorizer inside
// the submission transaction; this method only rejects structurally empty or
// malformed input.
func (s Submission) Validate() error {
	if strings.TrimSpace(string(s.Kind)) == "" {
		return ErrTaskKindRequired
	}
	if !s.Target.Valid() {
		return ErrTargetRequired
	}
	if strings.TrimSpace(string(s.Consumer)) == "" {
		return ErrConsumerRequired
	}
	if strings.TrimSpace(s.Idempotency.OperationID) == "" || strings.TrimSpace(s.Idempotency.ClientID) == "" {
		return ErrIdempotencyRequired
	}
	if len(s.Spec.Payload) > 0 && !json.Valid(s.Spec.Payload) {
		return ErrSpecPayloadInvalid
	}
	return nil
}

// Handle is the submission acknowledgement. Replayed reports an idempotent
// replay and is not an authorization signal.
type Handle struct {
	TaskID   TaskID `json:"taskId"`
	Status   Status `json:"status"`
	Replayed bool   `json:"replayed"`
}

// ResultRef points at a consumer-owned result. Ownership and target access must
// still be checked by the result sink against the execution lease.
type ResultRef struct {
	Target  TargetRef `json:"target"`
	Version int64     `json:"version,omitempty"`
}

// ErrorView is the stable public error projection. It must never contain SQL,
// upstream addresses, credentials, cookies, or raw provider responses.
type ErrorView struct {
	Code      string `json:"code"`
	Reason    string `json:"reason"`
	Message   string `json:"message,omitempty"`
	Retryable bool   `json:"retryable"`
}

// View is the owner-scoped public task projection. It deliberately excludes raw
// input JSON, consumer binding rows, secrets, upstream addresses, and provider
// request bodies.
type View struct {
	ID        TaskID       `json:"id"`
	Kind      TaskKind     `json:"kind"`
	Status    Status       `json:"status"`
	Stage     string       `json:"stage,omitempty"`
	Progress  int          `json:"progress"`
	Target    TargetRef    `json:"target"`
	Consumer  ConsumerKind `json:"consumer"`
	Result    *ResultRef   `json:"result,omitempty"`
	Error     *ErrorView   `json:"error,omitempty"`
	CreatedAt time.Time    `json:"createdAt"`
	UpdatedAt time.Time    `json:"updatedAt"`
}

// EventType identifies a normalized task event shared by task consumers.
type EventType string

const (
	EventTypeStatus   EventType = "status"
	EventTypeProgress EventType = "progress"
	EventTypeResult   EventType = "result"
	EventTypeError    EventType = "error"
)

// Event is the public event projection. It must not duplicate View's excluded
// fields or carry consumer-private canvas/ecommerce/drama/shortplay payloads.
type Event struct {
	TaskID   TaskID     `json:"taskId"`
	Sequence int64      `json:"sequence"`
	Type     EventType  `json:"type"`
	Status   Status     `json:"status"`
	Progress int        `json:"progress"`
	Result   *ResultRef `json:"result,omitempty"`
	Error    *ErrorView `json:"error,omitempty"`
}

// Filter narrows an owner-scoped query or subscription. Owner scope comes only
// from the authz-minted principal; it is not a filter field.
type Filter struct {
	Consumers []ConsumerKind `json:"consumers,omitempty"`
	Kinds     []TaskKind     `json:"kinds,omitempty"`
	Statuses  []Status       `json:"statuses,omitempty"`
	Target    *TargetRef     `json:"target,omitempty"`
	After     string         `json:"after,omitempty"`
	Limit     int            `json:"limit,omitempty"`
}

// Page is one owner-scoped result page.
type Page struct {
	Items      []View `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}

// ControlPlane is the public task facade. Every operation receives an
// authz-minted principal; there is no bare userID or ownerID entry point.
// Implementations must deny empty principals, unknown targets, unregistered
// authorizers, cross-owner reads and writes, and expired or mismatched grants.
type ControlPlane interface {
	Submit(ctx context.Context, principal identity.Principal, submission Submission) (Handle, error)
	Get(ctx context.Context, principal identity.Principal, id TaskID) (View, error)
	List(ctx context.Context, principal identity.Principal, filter Filter) (Page, error)
	Cancel(ctx context.Context, principal identity.Principal, id TaskID) error
	Retry(ctx context.Context, principal identity.Principal, id TaskID) error
	Subscribe(ctx context.Context, principal identity.Principal, filter Filter) (<-chan Event, error)
}

// ExecutionLease is derived only by the task control plane after a worker
// claims work. It binds task, owner, target, grant, capabilities, epoch, and
// expiry; consumers must treat it as the only execution authority and must not
// construct or widen it locally.
type ExecutionLease struct {
	TaskID       TaskID                 `json:"taskId"`
	Owner        identity.OwnerScope    `json:"owner"`
	WorkerID     string                 `json:"workerId"`
	Target       identity.ResourceRef   `json:"target"`
	GrantID      string                 `json:"grantId"`
	Capabilities identity.CapabilitySet `json:"capabilities"`
	Epoch        int64                  `json:"epoch"`
	ExpiresAt    time.Time              `json:"expiresAt"`
}

// Validate checks structural completeness, positive epoch, and expiry at now.
// Every empty or missing authority component fails closed.
func (l ExecutionLease) Validate(now time.Time) error {
	if strings.TrimSpace(string(l.TaskID)) == "" {
		return ErrLeaseTaskID
	}
	if !l.Owner.Valid() {
		return ErrLeaseOwner
	}
	if strings.TrimSpace(l.WorkerID) == "" {
		return ErrLeaseWorker
	}
	if !l.Target.Valid() {
		return ErrLeaseTarget
	}
	if strings.TrimSpace(l.GrantID) == "" {
		return ErrLeaseGrant
	}
	if !l.Capabilities.Valid() {
		return ErrLeaseCapabilities
	}
	if l.Epoch <= 0 {
		return ErrLeaseEpoch
	}
	if l.ExpiresAt.IsZero() {
		return ErrLeaseExpiry
	}
	if now.IsZero() {
		return ErrLeaseClock
	}
	if !now.Before(l.ExpiresAt) {
		return ErrLeaseExpiry
	}
	return nil
}

// ExecutionTask is the lease-scoped task payload available to a worker. It is
// not a public query projection and must only be read with a validated lease.
type ExecutionTask struct {
	ID        TaskID       `json:"id"`
	Kind      TaskKind     `json:"kind"`
	Status    Status       `json:"status"`
	Target    TargetRef    `json:"target"`
	Consumer  ConsumerKind `json:"consumer"`
	Spec      Spec         `json:"spec"`
	CreatedAt time.Time    `json:"createdAt"`
}

// WorkerGrant is the verified task-worker grant projection consumed by the
// control plane. The identity layer adapts its signed token into this shape, so
// the task core never imports identity/worker.
type WorkerGrant struct {
	WorkerID  string
	Consumers []ConsumerKind
}

// TaskWorkerAuthorizer verifies a signed task-worker claim grant. Implementations
// must fail closed on an empty token, a bad signature, expiry, an empty worker
// ID, or an empty consumer set.
type TaskWorkerAuthorizer interface {
	VerifyTaskWorkerGrant(token string, now time.Time) (WorkerGrant, error)
}

// ExecutionControl is the worker-facing task surface. ClaimNext verifies a
// signed task-worker grant and returns a lease bound to that grant's worker and
// consumer kinds; TaskForExecution reads only through that lease. There is
// deliberately no TaskForExecution(taskID) or other bare-ID execution entry
// point.
type ExecutionControl interface {
	ClaimNext(ctx context.Context, token string) (*ExecutionLease, error)
	TaskForExecution(ctx context.Context, lease ExecutionLease) (ExecutionTask, error)
}

// ResultEnvelope is the control-plane result handoff. It carries no owner,
// capability, or grant claims; the sink must derive authority from the lease
// and revalidate owner, target, epoch, and expiry in the target domain.
type ResultEnvelope struct {
	TaskID            TaskID       `json:"taskId"`
	Consumer          ConsumerKind `json:"consumer"`
	Result            ResultRef    `json:"result"`
	ResolutionVersion int64        `json:"resolutionVersion"`
	ProducedAt        time.Time    `json:"producedAt"`
}

// ResultSink delivers a result for one consumer. Implementations must:
//   - validate the lease at the current time and reauthorize its owner, target,
//     epoch, and expiry inside the target domain;
//   - reject mismatched task IDs, consumers, targets, or stale epochs;
//   - be idempotent by task identity and resolution version.
//
// A missing, empty, unregistered, expired, or mismatched sink fails closed.
type ResultSink interface {
	Deliver(ctx context.Context, lease ExecutionLease, envelope ResultEnvelope) error
}

// SinkRegistry registers result sinks by consumer kind. Registration is the
// only way to enable delivery; there is no default or permissive sink.
type SinkRegistry interface {
	Register(consumer ConsumerKind, sink ResultSink) error
}

// SinkRouter is a fail-closed SinkRegistry and dispatcher. It does not import
// canvas, ecommerce, drama, shortplay, or cloud agent packages.
type SinkRouter struct {
	mu    sync.RWMutex
	sinks map[ConsumerKind]ResultSink
}

// NewSinkRouter returns an empty router. Unknown consumers remain denied until
// an explicit sink is registered.
func NewSinkRouter() *SinkRouter {
	return &SinkRouter{sinks: make(map[ConsumerKind]ResultSink)}
}

// Register adds one sink for one consumer. Empty consumers, nil sinks
// (including typed nils), and duplicate registrations are rejected.
func (r *SinkRouter) Register(consumer ConsumerKind, sink ResultSink) error {
	if r == nil {
		return ErrSinkRouterUnavailable
	}
	consumer = normalizeConsumer(consumer)
	if consumer == "" {
		return ErrSinkConsumerRequired
	}
	if isNilResultSink(sink) {
		return ErrSinkRequired
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sinks == nil {
		r.sinks = make(map[ConsumerKind]ResultSink)
	}
	if _, exists := r.sinks[consumer]; exists {
		return ErrSinkAlreadyRegistered
	}
	r.sinks[consumer] = sink
	return nil
}

// Route dispatches one result to the sink registered for the envelope's
// consumer. The router checks routing identity only; the sink still owns
// target-domain authorization and lease revalidation.
func (r *SinkRouter) Route(ctx context.Context, lease ExecutionLease, envelope ResultEnvelope) error {
	if r == nil {
		return ErrSinkRouterUnavailable
	}
	if ctx == nil {
		return ErrSinkContextRequired
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(string(envelope.TaskID)) == "" {
		return ErrResultTaskIDRequired
	}
	if envelope.TaskID != lease.TaskID {
		return ErrResultLeaseMismatch
	}
	consumer := normalizeConsumer(envelope.Consumer)
	if consumer == "" {
		return ErrSinkConsumerRequired
	}
	r.mu.RLock()
	sink := r.sinks[consumer]
	r.mu.RUnlock()
	if sink == nil {
		return ErrSinkNotRegistered
	}
	return sink.Deliver(ctx, lease, envelope)
}

func normalizeConsumer(consumer ConsumerKind) ConsumerKind {
	return ConsumerKind(strings.TrimSpace(string(consumer)))
}

func isNilResultSink(sink ResultSink) bool {
	if sink == nil {
		return true
	}
	value := reflect.ValueOf(sink)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

var _ SinkRegistry = (*SinkRouter)(nil)
