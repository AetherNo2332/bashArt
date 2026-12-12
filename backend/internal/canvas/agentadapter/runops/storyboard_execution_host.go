package runops

import (
	"context"
	"encoding/json"
	"sync"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

// StoryboardSplitAdmission is the typed admission facts the split owner maps to
// the creation-platform admission without exposing that package to bootstrap.
type StoryboardSplitAdmission struct {
	ID, RunID, ApprovalID string
	MaxCharge             int64
}

// StoryboardSplitPreparer is implemented by the canvas storyboard application.
type StoryboardSplitPreparer interface {
	PrepareStoryboardSplit(context.Context, string, string, canvasapp.StoryboardSplitRequest, *cpapp.Admission) (*canvasapp.StoryboardSplitPlan, error)
}

// PrepareStoryboardSplit maps the typed admission facts to the creation-platform
// admission at the owner boundary so bootstrap never imports that domain.
func PrepareStoryboardSplit(owner StoryboardSplitPreparer, ctx context.Context, userID, canvasID string, req canvasapp.StoryboardSplitRequest, admission StoryboardSplitAdmission) (*canvasapp.StoryboardSplitPlan, error) {
	if missing(owner) {
		return nil, ErrUnavailable
	}
	return owner.PrepareStoryboardSplit(ctx, userID, canvasID, req, &cpapp.Admission{ID: admission.ID, MaxCharge: admission.MaxCharge, AgentRunID: admission.RunID, ApprovalID: admission.ApprovalID})
}

// StoryboardExecutionPorts binds the storyboard adapter's persistence and
// business authorities to one run. No port exposes Host or a second service.
type StoryboardExecutionPorts struct {
	Repo         *repository.Repository
	Adapter      *storyboardagent.Adapter
	SplitModels  func(string) SplitModelReader
	Policy       func() (platform.RuntimePolicySetting, error)
	Locker       func() sync.Locker
	PrepareSplit func(context.Context, string, string, canvasapp.StoryboardSplitRequest, StoryboardSplitAdmission) (*canvasapp.StoryboardSplitPlan, error)
	VerifyQuote  func(string, string) error
	Submit       func(context.Context, *repository.Repository, *canvasapp.StoryboardSplitPlan) (string, error)
	Wake         func()
}

func NewStoryboardExecution(ports StoryboardExecutionPorts) func(*model.CloudAgentExecution, json.RawMessage, StoryboardBridge) (StoryboardExecution, error) {
	return func(run *model.CloudAgentExecution, checkpoint json.RawMessage, bridge StoryboardBridge) (StoryboardExecution, error) {
		if ports.Repo == nil || run == nil || !json.Valid(checkpoint) || bridge.Read == nil || bridge.Commit == nil || bridge.Recorder == nil ||
			ports.Adapter == nil || ports.SplitModels == nil || ports.Policy == nil || ports.Locker == nil || ports.PrepareSplit == nil || ports.VerifyQuote == nil || ports.Submit == nil || ports.Wake == nil {
			return nil, ErrUnavailable
		}
		return &storyboardExecution{ports: ports, run: run, checkpoint: checkpoint, bridge: bridge}, nil
	}
}

type storyboardExecution struct {
	ports      StoryboardExecutionPorts
	run        *model.CloudAgentExecution
	checkpoint json.RawMessage
	bridge     StoryboardBridge
	policy     platform.RuntimePolicySetting
}

type storyboardEditTx struct {
	op      *storyboardExecution
	current *model.CloudAgentExecution
	repo    *repository.Repository
}

func (h *storyboardExecution) Read(call canvasruntime.Call) (json.RawMessage, error) {
	return h.bridge.Read(call)
}

func (h *storyboardExecution) Replay(call canvasruntime.Call) (json.RawMessage, bool, error) {
	value, found, err := h.ports.Adapter.Replay(h.ports.Repo, h.run.UserID, h.run.CanvasID, call)
	if err != nil || !found {
		return nil, found, err
	}
	raw, err := json.Marshal(value)
	return raw, found, err
}

func (h *storyboardExecution) Record(call canvasruntime.Call, result json.RawMessage, cause error) error {
	cause = NormalizeStoryboardError(cause)
	if cause != nil && !h.BusinessError(cause) {
		return cause
	}
	return h.ports.Repo.MutateCloudAgent(h.run.UserID, h.run.ID, h.run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return h.bridge.Commit(current, StoryboardCommit{Call: call, Result: result, Cause: cause, HasReceipt: true})
	})
}

func (h *storyboardExecution) BusinessError(err error) bool {
	return canvasruntime.CloudAgentToolErrorIsBusiness(err)
}

func (h *storyboardExecution) Split(call canvasruntime.Call, fields json.RawMessage, action string) error {
	op := &storyboardSplitHost{SplitModelReader: h.ports.SplitModels(h.run.UserID), execution: h, call: call}
	return ExecuteStoryboardSplit(op, h.checkpoint, h.run.UserID, h.run.ID, call, fields, action, 16)
}

func (h *storyboardExecution) WithStoryboardEdit(fn func(StoryboardEditTransaction) error) error {
	if fn == nil {
		return ErrUnavailable
	}
	policy, err := h.ports.Policy()
	if err != nil {
		return err
	}
	h.policy = policy
	locker := h.ports.Locker()
	if missing(locker) {
		return ErrUnavailable
	}
	locker.Lock()
	defer locker.Unlock()
	return h.ports.Repo.MutateCloudAgent(h.run.UserID, h.run.ID, h.run.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		return fn(&storyboardEditTx{h, current, tx})
	})
}

func (h *storyboardEditTx) Prepare(call canvasruntime.Call, fields json.RawMessage, action string) (canvasruntime.Call, error) {
	_, _, doc, err := h.repo.CanvasDocumentMap(h.op.run.UserID, h.op.run.CanvasID)
	if err != nil {
		return call, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return call, err
	}
	return PrepareStoryboardWrite(call, fields, raw, action)
}

func (h *storyboardEditTx) Preview(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	plan, err := h.op.ports.Adapter.PrepareEdit(h.repo, h.op.run.UserID, h.op.run.CanvasID, call)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	return plan.Preview, nil
}

func (h *storyboardEditTx) Apply(call canvasruntime.Call) (json.RawMessage, error) {
	value, err := h.op.ports.Adapter.ApplyMutation(h.repo, h.op.run.UserID, h.op.run.CanvasID, call, h.op.policy, h.op.bridge.Recorder)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (h *storyboardEditTx) RequestApproval(call canvasruntime.Call, preview agentadapter.MutationPreview) error {
	commit, err := StoryboardApproval(h.op.checkpoint, h.current.ID, preview)
	if err != nil {
		return err
	}
	return h.op.bridge.Commit(h.current, commit)
}

func (h *storyboardEditTx) Record(call canvasruntime.Call, result json.RawMessage, cause error) error {
	return h.op.bridge.Commit(h.current, StoryboardCommit{Call: call, Result: result, Cause: cause, HasReceipt: true})
}

var _ StoryboardExecution = (*storyboardExecution)(nil)
var _ StoryboardEditTransaction = (*storyboardEditTx)(nil)

type storyboardSplitHost struct {
	SplitModelReader
	execution *storyboardExecution
	call      canvasruntime.Call
	request   canvasapp.StoryboardSplitRequest
	plan      *canvasapp.StoryboardSplitPlan
}

type storyboardSplitTx struct {
	op      *storyboardSplitHost
	current *model.CloudAgentExecution
	repo    *repository.Repository
}

func (h *storyboardSplitHost) SplitOrders(ids []string) ([]int64, error) {
	rows, err := h.execution.ports.Repo.BillingOrdersByTaskIDs(h.execution.run.UserID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.AmountMicrocredits)
	}
	return out, nil
}

func (h *storyboardSplitHost) PrepareSplit(req SplitRequest, admission SplitAdmission) (SplitQuote, error) {
	h.request = canvasapp.StoryboardSplitRequest{NodeID: req.NodeID, RowIDs: req.RowIDs, Request: req.Request, ShotCount: req.ShotCount, ShotDurationSeconds: req.ShotDurationSeconds, LogicalModelID: req.LogicalModelID, Config: req.Config, ClientID: req.ClientID, OperationID: req.OperationID}
	var err error
	h.plan, err = h.execution.ports.PrepareSplit(correlation.WithRequest(context.Background(), storyboardCorrelation(h.execution.ports.Repo, h.execution.run)), h.execution.run.UserID, h.execution.run.CanvasID, h.request, StoryboardSplitAdmission{ID: admission.ID, MaxCharge: admission.MaxCharge, RunID: admission.RunID, ApprovalID: admission.ApprovalID})
	if err != nil {
		return SplitQuote{}, err
	}
	if h.plan == nil {
		return SplitQuote{}, ErrUnavailable
	}
	return SplitQuote{Key: h.plan.QuoteKey, Hash: h.plan.Result.Quote.QuoteHash, Amount: h.plan.Result.Quote.AmountMicrocredits, Partial: h.plan.Result.Partial, RowIDs: h.plan.Result.RowIDs}, nil
}

func (h *storyboardSplitHost) VerifySplitQuote(hash, key string) error {
	return h.execution.ports.VerifyQuote(hash, key)
}

func (h *storyboardSplitHost) RecordSplit(call canvasruntime.Call, err error) error {
	return h.execution.Record(call, nil, err)
}

func (h *storyboardSplitHost) WakeSplit() { h.execution.ports.Wake() }

func (h *storyboardSplitHost) WithSplitTransaction(fn func(SplitTransaction) error) error {
	if fn == nil {
		return ErrUnavailable
	}
	locker := h.execution.ports.Locker()
	if missing(locker) {
		return ErrUnavailable
	}
	locker.Lock()
	defer locker.Unlock()
	return h.execution.ports.Repo.MutateCloudAgent(h.execution.run.UserID, h.execution.run.ID, h.execution.run.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		return fn(&storyboardSplitTx{h, current, tx})
	})
}

func (h *storyboardSplitTx) SubmitSplit() (string, error) {
	if h.op.plan == nil || h.op.execution.ports.Submit == nil {
		return "", ErrUnavailable
	}
	return h.op.execution.ports.Submit(correlation.WithRequest(context.Background(), storyboardCorrelation(h.op.execution.ports.Repo, h.op.execution.run)), h.repo, h.op.plan)
}

func (h *storyboardSplitTx) RegisterSplitBatch(taskID, nodeID string) (SplitBatch, error) {
	run := h.op.execution.run
	batch, _, err := h.repo.EnsureAgentGenerationBatchTask(model.AgentGenerationBatch{ID: kernel.NewID(), UserID: run.UserID, CanvasID: run.CanvasID, ConversationID: kernel.FirstNonEmpty(run.ConversationID, run.ID), SourceRunID: run.ID}, model.AgentGenerationBatchTask{TaskID: taskID, UserID: run.UserID, NodeID: nodeID, Mode: "storyboard", Title: "分镜拆镜"})
	if err != nil {
		return SplitBatch{}, err
	}
	return SplitBatch{ID: batch.ID, ExpectedTasks: batch.ExpectedTasks}, nil
}

func (h *storyboardSplitTx) CommitSplit(effects SplitEffects) error {
	return h.op.execution.bridge.Commit(h.current, StoryboardCommit{Changes: effects.Changes, Call: h.op.call, Result: effects.Receipt, HasReceipt: len(effects.Receipt) > 0, SplitReceipt: true, EventKind: effects.EventKind, Event: effects.Event, WaitingApproval: effects.WaitingApproval})
}

func storyboardCorrelation(repo *repository.Repository, run *model.CloudAgentExecution) correlation.IDs {
	if repo == nil || run == nil {
		return correlation.IDs{}
	}
	id := run.ActiveTaskID
	if id == "" {
		id = run.MediaTaskID
	}
	task, err := repo.TaskForUser(run.UserID, id)
	if err != nil || task == nil {
		return correlation.IDs{}
	}
	return correlation.IDs{RequestID: task.RequestID, TraceID: task.TraceID}
}

var _ SplitOperation = (*storyboardSplitHost)(nil)
var _ SplitTransaction = (*storyboardSplitTx)(nil)
