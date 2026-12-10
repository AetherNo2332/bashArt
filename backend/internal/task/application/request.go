package application

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

// TaskIntent is public intent only. Runtime authority is supplied separately.
type TaskIntent struct {
	ProjectID         string          `json:"projectId"`
	Type              string          `json:"type"`
	Operation         string          `json:"operation"`
	Prompt            string          `json:"prompt"`
	Provider          string          `json:"provider"`
	Model             string          `json:"model"`
	LogicalModelID    string          `json:"logicalModelId"`
	RouteKind         string          `json:"routeKind,omitempty"`
	IdempotencyKey    string          `json:"idempotencyKey,omitempty"`
	ClientOperationID string          `json:"clientOperationId,omitempty"`
	Input             json.RawMessage `json:"input"`
	TraceID           string          `json:"-"`
	RequestID         string          `json:"-"`
}

type Admission struct {
	ID           string
	MaxCharge    int64
	AgentRunID   string
	GenerationID string
	ApprovalID   string
	Status       model.TaskStatus
	Stage        string
}

// Preparation is process-local. Routed and ChannelModel are opaque owner state,
// because those legacy owner structs contain maps. No callback is JSON encoded.
type Preparation struct {
	Order                            *model.BillingOrder
	Routed                           json.RawMessage
	PinnedRoute                      *logicalmodel.PinnedRoute
	ChannelID, ChannelModelID        string
	ChannelModel                     json.RawMessage
	ChannelUpdatedAt, ModelUpdatedAt time.Time
}

type Control struct {
	Target   taskmod.TargetRef
	Consumer taskmod.ConsumerKind
}

// StoreTxPort is a semantic view of the caller's existing transaction. The cmd
// adapter retains its concrete repository; a domain callback cannot replace it.
type StoreTxPort interface {
	CreateControlBinding(*model.TaskControlBinding) error
}

type TaskCreatedEffect func(context.Context, StoreTxPort, *model.Task) error

// SubmissionAuthority never crosses the JSON boundary. Lock ownership is an
// assertion made only by a trusted in-process caller, not a user input field.
type SubmissionAuthority struct {
	Admission            *Admission        `json:"-"`
	Preparation          *Preparation      `json:"-"`
	Control              *Control          `json:"-"`
	WorkbenchKind        string            `json:"-"`
	AfterTaskCreate      TaskCreatedEffect `json:"-"`
	CallerHoldsStorageMu bool              `json:"-"`
}

type PreparedTask struct {
	Task        *model.Task
	Preparation Preparation
}

type ResolvedSubmission struct {
	UserID, Key, Fingerprint, ObjectID string
	Intent                             TaskIntent
	Prepare                            func() (PreparedTask, error)
	Commit                             func(*model.Task, *model.BillingOrder, *model.PlatformSubmission) error
}

type ControlGrantor interface {
	TaskPrincipal(string) (identity.Principal, error)
	GrantForTarget(context.Context, identity.Principal, taskmod.TargetRef) (identity.Grant, error)
}
