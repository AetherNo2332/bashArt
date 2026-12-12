// Package mediaflow owns canvas Agent media admission and asynchronous execution.
// Checkpoints cross this boundary as opaque JSON with compared field patches.
package mediaflow

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"yingce/backend/internal/agent/checkpointpatch"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

var ErrUnavailable = errors.New("Agent media dependency is not configured")
var ErrWait = errors.New("media batch submission must wait")
var ErrMissing = errors.New("owned media record is missing")
var ErrConflict = errors.New("media run revision conflict")

type Call = canvasruntime.Call
type Identity struct {
	UserID   string
	RunID    string
	Revision int64
}
type Run struct {
	Identity
	CanvasID       string
	ConversationID string
	Status         string
	Checkpoint     json.RawMessage
}
type Event struct {
	Kind    string
	Payload json.RawMessage
}
type Receipt struct {
	Call   Call
	Result json.RawMessage
	Cause  error
}

// Commit is applied to the transaction's current checkpoint, never a typed
// re-encoding of a complete runtime. The host also commits journal/transcript.
type Commit struct {
	Changes              []checkpointpatch.Change
	Events               []Event
	Receipts             []Receipt
	Status               string
	FailureMessage       string
	Resume               bool
	InvalidateCanvasRead bool
	GenerationOutcomes   json.RawMessage
}
type RunStore interface {
	ReadRun(userID, runID string) (Run, error)
	PendingRuns(limit int) ([]Identity, error)
	MutateRun(Identity, func(Transaction) error) error
}

// NewRun binds one decoded checkpoint to its durable run identity.
func NewRun(run *model.CloudAgentExecution, canvasID string, checkpoint json.RawMessage) Run {
	return Run{
		Identity:       Identity{UserID: run.UserID, RunID: run.ID, Revision: run.Revision},
		CanvasID:       canvasID,
		ConversationID: run.ConversationID,
		Status:         run.Status,
		Checkpoint:     checkpoint,
	}
}

// Transaction is tied to the same storage/quota lock and CAS transaction as
// node updates, approval leases, billing reservation and task insertion.
type Transaction interface {
	Current() Run
	Commit(Commit) error
	SaveDocument(Document, json.RawMessage) error
	CommitTask(*model.Task, *model.BillingOrder, platform.RuntimePolicySetting) error
	LeaseResources(userID, runID, leaseID string, ids []string, expires time.Time) error
	ReleaseResources(userID, leaseID string) error
	SaveDiagnostic(userID, taskID, diagnostic string) error
	RecordMutation(Mutation) error
	SettleGeneration(userID, batchID, taskID string, outcome json.RawMessage) error
	Documents() DocumentStore
	References() ReferencePort
	GenerationFacts(*model.Task) (json.RawMessage, error)
	PrepareApproval(userID string, document Document, plan Plan, request TaskRequest, task *model.Task, order *model.BillingOrder) (*Prepared, error)
	ReplaceLeases(userID, runID, approvalID string, ids []string, expiry time.Time) error
}
type Document struct {
	UserID    string
	CanvasID  string
	ProjectID string
	Revision  int64
	Raw       json.RawMessage
}
type Mutation struct {
	RunID     string
	CallID    string
	Operation string
	Before    Document
	After     json.RawMessage
	TaskID    string
}
type DocumentStore interface {
	ReadDocument(userID, canvasID string) (Document, error)
	ReadTask(userID, taskID string) (*model.Task, error)
	ReadResource(userID, resourceID string) (*model.Resource, error)
	ReadOwnerRun(userID, runID string) (*model.CloudAgentExecution, error)
	ReadMaterialization(taskID string) (Materialization, error)
	ReadBinding(taskID string) (*model.CanvasTaskBinding, error)
	VersionTargetIssue(userID, canvasID string, node json.RawMessage, intent, mode string) (string, string)
	AuthorizeVersionRead(Run) error
}
type Materialization struct {
	State        string
	Outcome      string
	OutputNodeID string
	SplitResult  json.RawMessage
}
type Order struct {
	TaskID string
	Amount int64
}
type BillingReader interface {
	Orders(userID string, taskIDs []string) ([]Order, error)
	ActiveTasks(userID string) (int64, error)
}
type Admission struct {
	ID           string
	MaxCharge    int64
	AgentRunID   string
	GenerationID string
	ApprovalID   string
}
type TaskRequest struct {
	ProjectID      string
	Type           string
	Operation      string
	Prompt         string
	LogicalModelID string
	Model          string
	Input          json.RawMessage
	PinnedRoute    *logicalmodel.PinnedRoute
	Admission      *Admission
	DryRun         bool
}
type TaskPreparation struct {
	Task  *model.Task
	Order *model.BillingOrder
}
type TaskAdmission interface {
	Prepare(userID string, request TaskRequest) (TaskPreparation, error)
	ProtectInput(json.RawMessage) (json.RawMessage, error)
}
type PolicyReader interface {
	Policy() (platform.RuntimePolicySetting, error)
}
type DirectoryGuard interface{ Verify(Run) error }
type RunnerHost interface {
	Start(userID, runID string, run func(context.Context) error) error
}
type CleanupHost interface {
	Terminate(Run, string) error
	FinishCleanup(context.Context, Run) error
}
type StoryboardPort interface {
	ResolveArguments(Run, Call, Args) (Args, error)
	ComposePrompt(string, json.RawMessage, json.RawMessage) (string, error)
	BindOutput(Transaction, string, string, json.RawMessage, Args, *model.Task) (json.RawMessage, error)
	Materialize(*model.Task) error
}
type ReferencePort interface {
	Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error)
	PreparedReferences(userID string, prepared *Prepared) (json.RawMessage, error)
	Dependency(userID, canvasID string, document json.RawMessage, args Args) (string, error)
	Characters(userID, projectID string, document json.RawMessage, args Args) ([]Character, error)
	ValidatePrepared(userID string, prepared *Prepared, task *model.Task, order *model.BillingOrder, document json.RawMessage, args Args) error
}
type Character struct {
	NodeID            string
	Name              string
	VersionID         string
	Version           int
	Prompt            string
	VoiceKey          string
	VoiceInstructions string
}
type ResourceOpener interface {
	Open(userID, resourceID string) (io.ReadCloser, error)
}
type GenerationHost interface {
	RecordCompletion(tx Transaction, run Run, taskID, before string) error
	EnsureBatch(tx Transaction, run Run, taskID, nodeID, mode, title string) (string, error)
}
type Dependencies struct {
	BoundTransaction Transaction
	Runs             RunStore
	Documents        DocumentStore
	Billing          BillingReader
	Admission        TaskAdmission
	Policy           PolicyReader
	Models           ModelPort
	References       ReferencePort
	Storyboard       StoryboardPort
	Runner           RunnerHost
	Cleanup          CleanupHost
	Directory        DirectoryGuard
	Resources        ResourceOpener
	Generations      GenerationHost
}
type Runtime struct{ deps Dependencies }

func New(deps Dependencies) (*Runtime, error) {
	if missing(deps.Runs) || missing(deps.Documents) || missing(deps.Billing) || missing(deps.Admission) || missing(deps.Policy) || missing(deps.Models) || missing(deps.References) || missing(deps.Storyboard) || missing(deps.Runner) || missing(deps.Cleanup) || missing(deps.Directory) || missing(deps.Resources) || missing(deps.Generations) {
		return nil, ErrUnavailable
	}
	return &Runtime{deps: deps}, nil
}
