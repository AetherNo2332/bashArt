package api

import (
	"context"
	"time"

	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/foundation/toolapi"
)

// Sessions is the read/lifecycle facade of the unified agent panel. Every
// method authorizes the caller against the owner and the session's scope.
type Sessions interface {
	List(ctx context.Context, req dto.ListSessionsRequest) (dto.SessionPage, error)
	Get(ctx context.Context, ref SessionRef) (dto.Session, error)
	History(ctx context.Context, req dto.HistoryRequest) (dto.RunPage, error)
	Rename(ctx context.Context, req dto.RenameRequest) (dto.Session, error)
	Archive(ctx context.Context, ref SessionRef) (dto.Session, error)
	Delete(ctx context.Context, ref SessionRef) (dto.DeleteResult, error)
}

// SessionRef names one session for the caller.
type SessionRef struct {
	Caller    dto.Caller
	SessionID string
}

// Messages is the queue and send facade.
type Messages interface {
	Send(ctx context.Context, req dto.SendRequest) (dto.SendResult, error)
	Queue(ctx context.Context, ref SessionRef) (dto.Queue, error)
	Withdraw(ctx context.Context, req dto.WithdrawRequest) (dto.WithdrawResult, error)
	UpdateQueue(ctx context.Context, req dto.UpdateQueueRequest) (dto.Queue, error)
	EditQueuedMessage(ctx context.Context, req dto.EditQueuedRequest) (dto.QueuedMessage, error)
}

// Runs is the run control facade.
type Runs interface {
	Get(ctx context.Context, ref dto.RunRef) (dto.Run, error)
	Subscribe(ctx context.Context, req dto.SubscribeRequest) (Subscription, error)
	Decide(ctx context.Context, req dto.DecideRequest) (dto.DecideResult, error)
	Cancel(ctx context.Context, req dto.CancelRequest) (dto.CancelResult, error)
}

// DefinitionResolver freezes the server-side agent definition for one scope.
// It is the only source of system prompt, allowed tools, model limits and the
// permission ceiling; a request can choose a definition id, never its content.
type DefinitionResolver interface {
	Resolve(ctx context.Context, req ResolveDefinitionRequest) (RunDefinition, error)
}

type ResolveDefinitionRequest struct {
	Scope        dto.ScopeRef
	DefinitionID string
	// Version pins one exact published definition version. Zero asks the
	// resolver for the server's current default binding (first send only); an
	// existing session/run always pins the version it froze.
	Version int
}

// RunSkill is the exact skill version frozen into a run, never "latest".
type RunSkill struct {
	ID          string
	Version     int
	ContentHash string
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
	// ModelContextWindow is the server-admitted input window of ModelID.
	ModelContextWindow int
	// Tools are the already scope-filtered specs the worker may disclose.
	// ToolNames, when set, must be a subset of these names.
	Tools []toolapi.Spec
	// Skills are the frozen skill versions; SkillIDs, when set, name them as
	// "<id>@v<n>".
	Skills []RunSkill
}

// ScopeGate decides whether a scope is enabled for agent sessions. A disabled
// scope is an explicit ErrScopeNotEnabled (never a fabricated definition).
type ScopeGate interface {
	CheckScope(ctx context.Context, caller dto.Caller, scope dto.ScopeRef) error
}

// Authorizer is the single permission axis for the management surface. Action
// is one of the api.Action* constants; target carries the owned object.
type Authorizer interface {
	Authorize(ctx context.Context, caller dto.Caller, action string, target AuthTarget) error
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
	Scope       dto.ScopeRef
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
	WorkerID               string
	UserID                 string
	ExpiresAt              time.Time
	GrantExpiresAt         time.Time
	AuthorizedMicrocredits int64
	CancelRequested        bool
	ProviderCancelStatus   string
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

// Subscription reads events strictly after AfterSeq. Next returns io.EOF after
// the terminal event has been delivered; Close is idempotent.
type Subscription interface {
	Next(ctx context.Context) (dto.Event, error)
	Close() error
}
