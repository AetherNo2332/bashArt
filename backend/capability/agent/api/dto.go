// Package api is the only public contract of capability/agent. The three
// management facades (Sessions, Messages, Runs) are the panel's whole surface;
// Run DTOs never embed events (SSE is the only event source).
//
// Caller is always minted by the transport from the authenticated principal or
// from a server-verified worker lease. Its fields are json:"-" so a decoded
// request body can never set them.
package api

import (
	"context"
	"time"
)

// Caller is the trusted subject of a management call.
type Caller struct {
	UserID    string    `json:"-"`
	TenantID  string    `json:"-"`
	SessionID string    `json:"-"`
	IssuedAt  time.Time `json:"-"`
	ExpiresAt time.Time `json:"-"`
}

// ScopeRef is the business scope a session belongs to. An unknown or disabled
// scope fails closed with ErrScopeNotEnabled.
type ScopeRef struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// Session statuses.
const (
	SessionActive   = "active"
	SessionArchived = "archived"
)

// Run statuses.
const (
	RunQueued          = "queued"
	RunRunning         = "running"
	RunWaitingApproval = "waiting_approval"
	RunSucceeded       = "succeeded"
	RunFailed          = "failed"
	RunCanceled        = "canceled"
)

// Message / queue statuses.
const (
	MessageQueued    = "queued"
	MessageClaimed   = "claimed"
	MessageCompleted = "completed"
	MessageWithdrawn = "withdrawn"
)

// Approval statuses.
const (
	ApprovalPending  = "pending"
	ApprovalApproved = "approved"
	ApprovalDenied   = "denied"
	ApprovalExpired  = "expired"
)

// Selection is one ordered reference attached to a SendRequest.
type Selection struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
}

// Session is the durable conversation record. A session keeps the definition
// binding it was created with; continuation never silently rebinds it.
type Session struct {
	ID                string     `json:"id"`
	Scope             ScopeRef   `json:"scope"`
	DefinitionID      string     `json:"definition_id"`
	DefinitionVersion int        `json:"definition_version"`
	Title             string     `json:"title"`
	Status            string     `json:"status"`
	ActiveRunID       string     `json:"active_run_id,omitempty"`
	LatestRunID       string     `json:"latest_run_id,omitempty"`
	QueueDepth        int        `json:"queue_depth"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ArchivedAt        *time.Time `json:"archived_at,omitempty"`
	DeletedAt         *time.Time `json:"deleted_at,omitempty"`
}

// SessionPage is a cursor page of sessions.
type SessionPage struct {
	Sessions   []Session `json:"sessions"`
	NextCursor string    `json:"next_cursor,omitempty"`
}

// Run is the observable run projection. It deliberately carries no event
// slice: events are only read from Subscribe / SSE.
type Run struct {
	ID                 string        `json:"id"`
	SessionID          string        `json:"session_id"`
	Scope              ScopeRef      `json:"scope"`
	Status             string        `json:"status"`
	Model              string        `json:"model,omitempty"`
	SkillIDs           []string      `json:"skill_ids,omitempty"`
	BudgetMicrocredits int64         `json:"budget_microcredits,omitempty"`
	LatestSeq          int64         `json:"latest_seq"`
	EventCount         int           `json:"event_count"`
	CleanupPending     bool          `json:"cleanup_pending"`
	Approval           *ApprovalView `json:"approval,omitempty"`
	Error              *RunError     `json:"error,omitempty"`
	CreatedAt          time.Time     `json:"created_at"`
	UpdatedAt          time.Time     `json:"updated_at"`
	StartedAt          *time.Time    `json:"started_at,omitempty"`
	CompletedAt        *time.Time    `json:"completed_at,omitempty"`
}

// RunPage is a cursor page of runs (session history).
type RunPage struct {
	Runs       []Run  `json:"runs"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// ApprovalView is the panel projection of one pending/decided approval.
type ApprovalView struct {
	ID          string     `json:"id"`
	RunID       string     `json:"run_id"`
	ToolName    string     `json:"tool_name"`
	CallID      string     `json:"call_id"`
	Status      string     `json:"status"`
	Summary     string     `json:"summary,omitempty"`
	RequestedAt time.Time  `json:"requested_at"`
	DecidedAt   *time.Time `json:"decided_at,omitempty"`
}

// RunError is the classified terminal error of a run.
type RunError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// Event is one ordered run stream event. Seq is the single authority order;
// the stream value is assigned only by Go.
type Event struct {
	Seq      int64         `json:"seq"`
	RunID    string        `json:"run_id"`
	Kind     string        `json:"kind"`
	At       time.Time     `json:"at"`
	Run      *Run          `json:"run,omitempty"`
	Text     string        `json:"text,omitempty"`
	CallID   string        `json:"call_id,omitempty"`
	Name     string        `json:"name,omitempty"`
	Status   string        `json:"status,omitempty"`
	Approval *ApprovalView `json:"approval,omitempty"`
}

// QueuedMessage is one ordered panel message in a session queue.
type QueuedMessage struct {
	ID        string    `json:"id"`
	SessionID string    `json:"session_id"`
	Text      string    `json:"text"`
	Status    string    `json:"status"`
	Mode      string    `json:"mode,omitempty"`
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"created_at"`
}

// Queue is the session queue projection.
type Queue struct {
	SessionID   string          `json:"session_id"`
	Paused      bool            `json:"paused"`
	Revision    int64           `json:"revision"`
	ActiveRunID string          `json:"active_run_id,omitempty"`
	Items       []QueuedMessage `json:"items"`
}

// ---- Requests / results (Sessions facade) ----

type ListSessionsRequest struct {
	Caller Caller
	Scope  ScopeRef
	Cursor string
	Limit  int
}

type RenameRequest struct {
	Caller    Caller
	SessionID string
	Title     string
}

type HistoryRequest struct {
	Caller    Caller
	SessionID string
	Cursor    string
	Limit     int
}

type DeleteResult struct {
	SessionID      string `json:"session_id"`
	Deleted        bool   `json:"deleted"`
	CleanupPending bool   `json:"cleanup_pending"`
}

// ---- Requests / results (Messages facade) ----

// SendRequest is the only message submission shape. Who/definition are never
// read from the wire; the caller is the trusted Caller. A SessionID-less send
// writes session + control row + first message atomically and returns no RunID.
type SendRequest struct {
	Caller             Caller
	Scope              ScopeRef
	SessionID          string
	IdempotencyKey     string
	Text               string
	Selections         []Selection
	ModelID            string
	SkillIDs           []string
	BudgetMicrocredits int64
	QueueMode          string
}

type SendResult struct {
	SessionID string `json:"session_id"`
	MessageID string `json:"message_id"`
	Revision  int64  `json:"revision"`
	Replayed  bool   `json:"replayed"`
	RunID     string `json:"run_id,omitempty"`
}

type WithdrawRequest struct {
	Caller    Caller
	SessionID string
	MessageID string
	Revision  int64
}

type WithdrawResult struct {
	Queue Queue `json:"queue"`
}

// UpdateQueueRequest pauses/resumes or explicitly promotes one queued message.
// Revision is a CAS precondition on the queue control row.
type UpdateQueueRequest struct {
	Caller           Caller
	SessionID        string
	Revision         int64
	Paused           *bool
	PromoteMessageID string
}

type EditQueuedRequest struct {
	Caller    Caller
	SessionID string
	MessageID string
	Text      string
	Revision  int64
}

// ---- Requests / results (Runs facade) ----

type RunRef struct {
	Caller Caller
	RunID  string
}

type SubscribeRequest struct {
	Caller   Caller
	RunID    string
	AfterSeq int64
}

// Subscription reads events strictly after AfterSeq. Next returns io.EOF after
// the terminal event has been delivered; Close is idempotent.
type Subscription interface {
	Next(ctx context.Context) (Event, error)
	Close() error
}

// DecideRequest records an approve/deny decision. The approval key binds
// owner, run, operation, target, definition, tool version and call digest;
// an idempotent replay with the same decision returns the same result.
type DecideRequest struct {
	Caller         Caller
	RunID          string
	ApprovalID     string
	Decision       string // approve | deny
	IdempotencyKey string
}

type DecideResult struct {
	Approval ApprovalView `json:"approval"`
	Run      Run          `json:"run"`
}

type CancelRequest struct {
	Caller         Caller
	RunID          string
	Reason         string
	IdempotencyKey string
}

type CancelResult struct {
	Run Run `json:"run"`
}
