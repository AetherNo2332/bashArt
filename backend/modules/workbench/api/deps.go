package api

import (
	"context"
	"time"
)

// Store is the workbench persistence port. It owns catalog rows and the
// (user_id, batch_id, batch_index) unique ledger.
type Store interface {
	ListTools(ctx context.Context, includeDisabled bool) ([]Tool, error)
	Tool(ctx context.Context, id string) (Tool, error)
	SaveTool(ctx context.Context, tool Tool, now time.Time) (Tool, error)
	DeleteTool(ctx context.Context, id string) error
	ListPresets(ctx context.Context, toolID string, includeDisabled bool) ([]Preset, error)
	Preset(ctx context.Context, id string) (Preset, error)
	SavePreset(ctx context.Context, preset Preset, now time.Time) (Preset, error)
	DeletePreset(ctx context.Context, id string) error
	SubmissionByBatch(ctx context.Context, userID, batchID string, index int) (Submission, bool, error)
	SaveSubmission(ctx context.Context, submission Submission) (Submission, bool, error)
	ListSubmissions(ctx context.Context, userID string, limit, offset int) ([]Submission, int, error)
}

// Tasks is the assembly adapter to capability/task. It is a port in this api;
// workbench never imports the task implementation directly.
type Tasks interface {
	Submit(ctx context.Context, principal Principal, request TaskSubmission) (TaskHandle, error)
	Snapshot(ctx context.Context, principal Principal, taskID string) (TaskView, error)
}

// AgentTaskQuoter is the optional Task quote port used by Home Agent.
type AgentTaskQuoter interface {
	Quote(ctx context.Context, principal Principal, request TaskRequest) (AgentQuote, error)
}

// AgentModelDirectory supplies enabled logical model facts for Home Agent.
type AgentModelDirectory interface {
	Models(ctx context.Context, kind string) ([]AgentModel, error)
}

// AccessGate is the administrator decision seam. Assembly implements it with
// identity's TargetAuthorizer; workbench never grows its own admin gate.
type AccessGate interface {
	AllowAdmin(ctx context.Context, principal Principal) error
}

// ResourceGate verifies that a referenced resource belongs to the principal.
// Assembly implements it with the assets capability.
type ResourceGate interface {
	CheckReference(ctx context.Context, userID, resourceID, kind string) error
}

// FeatureGate is the policysettings feature decision seam. A missing setting
// must be reported as an error so the caller can fail closed.
type FeatureGate interface {
	Enabled(ctx context.Context, key string) (bool, error)
}

// AuditSink is the narrow audit projection used by governance.
type AuditSink interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}

// Deps is the complete dependency statement of modules/workbench.
type Deps struct {
	Store       Store
	Tasks       Tasks
	AgentModels AgentModelDirectory
	Access      AccessGate
	Resources   ResourceGate
	Features    FeatureGate
	Audit       AuditSink
	Now         func() time.Time
	NewID       func() (string, error)
}
