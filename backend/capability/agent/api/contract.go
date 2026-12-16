package api

import (
	"context"
	"time"
)

// Sessions is the read/lifecycle facade of the unified agent panel. Every
// method authorizes the caller against the owner and the session's scope.
type Sessions interface {
	List(ctx context.Context, req ListSessionsRequest) (SessionPage, error)
	Get(ctx context.Context, ref SessionRef) (Session, error)
	History(ctx context.Context, req HistoryRequest) (RunPage, error)
	Rename(ctx context.Context, req RenameRequest) (Session, error)
	Archive(ctx context.Context, ref SessionRef) (Session, error)
	Delete(ctx context.Context, ref SessionRef) (DeleteResult, error)
}

// SessionRef names one session for the caller.
type SessionRef struct {
	Caller    Caller
	SessionID string
}

// Messages is the queue and send facade.
type Messages interface {
	Send(ctx context.Context, req SendRequest) (SendResult, error)
	Queue(ctx context.Context, ref SessionRef) (Queue, error)
	Withdraw(ctx context.Context, req WithdrawRequest) (WithdrawResult, error)
	UpdateQueue(ctx context.Context, req UpdateQueueRequest) (Queue, error)
	EditQueuedMessage(ctx context.Context, req EditQueuedRequest) (QueuedMessage, error)
}

// Runs is the run control facade.
type Runs interface {
	Get(ctx context.Context, ref RunRef) (Run, error)
	Subscribe(ctx context.Context, req SubscribeRequest) (Subscription, error)
	Decide(ctx context.Context, req DecideRequest) (DecideResult, error)
	Cancel(ctx context.Context, req CancelRequest) (CancelResult, error)
}

// DefinitionResolver freezes the server-side agent definition for one scope.
// It is the only source of system prompt, allowed tools, model limits and the
// permission ceiling; a request can choose a definition id, never its content.
type DefinitionResolver interface {
	Resolve(ctx context.Context, req ResolveDefinitionRequest) (RunDefinition, error)
}

type ResolveDefinitionRequest struct {
	Scope        ScopeRef
	DefinitionID string
}

// RunDefinition is the frozen, server-owned definition snapshot.
type RunDefinition struct {
	ID                  string
	Version             int
	SystemPrompt        string
	ModelID             string
	ToolNames           []string
	SkillIDs            []string
	PermissionMode      string
	MaxSteps            int
	MaxTokensPerStep    int
	MaxCostMicrocredits int64
}

// ScopeGate decides whether a scope is enabled for agent sessions. A disabled
// scope is an explicit ErrScopeNotEnabled (never a fabricated definition).
type ScopeGate interface {
	CheckScope(ctx context.Context, caller Caller, scope ScopeRef) error
}

// Authorizer is the single permission axis for the management surface. Action
// is one of the api.Action* constants; target carries the owned object.
type Authorizer interface {
	Authorize(ctx context.Context, caller Caller, action string, target AuthTarget) error
}

// Action constants for Authorizer.
const (
	ActionReadSession  = "agent.session.read"
	ActionWriteSession = "agent.session.write"
	ActionReadRun      = "agent.run.read"
	ActionDecide       = "agent.approval.decide"
	ActionCancel       = "agent.run.cancel"
)

// AuthTarget is the narrow authorized object reference.
type AuthTarget struct {
	Scope       ScopeRef
	SessionID   string
	RunID       string
	OwnerUserID string
}

// LeaseGrant is the agent-owned projection of a Task worker lease. It is the
// only authority a worker may present. It is minted by the Task adapter; the
// agent never invents or renews a lease itself.
type LeaseGrant struct {
	RunID                  string
	LeaseID                string
	Fence                  int64
	ExpiresAt              time.Time
	GrantExpiresAt         time.Time
	AuthorizedMicrocredits int64
}

// Leases is the narrow consumer port for capability/task. Implementations
// (assembly adapter) translate to the real task api; agent code never opens
// task tables and never implements claims itself.
type Leases interface {
	Claim(ctx context.Context, workerID string, slotsFree int) (LeaseGrant, bool, error)
	Renew(ctx context.Context, grant LeaseGrant) (LeaseGrant, error)
	Release(ctx context.Context, grant LeaseGrant) error
}

// Clock and ID generation are injected functions, never package globals.
type Deps struct {
	Definitions DefinitionResolver
	Scopes      ScopeGate
	Authorizer  Authorizer
	Leases      Leases
	Now         func() time.Time
	NewID       func() (string, error)
	// Wake is the post-commit hint that a run became claimable. A wake failure
	// never changes the durable outcome; the worker still polls durably.
	Wake func(ctx context.Context, runID string) error
}
