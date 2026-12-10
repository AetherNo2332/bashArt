package bootstrap

import (
	"context"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	canvasapp "yingce/backend/internal/canvas/application"
	"yingce/backend/internal/correlation"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17StoryboardSplit struct {
	runops.SplitModelReader
	execution *step17StoryboardExecution
	call      canvasruntime.Call
	request   canvasapp.StoryboardSplitRequest
	plan      *canvasapp.StoryboardSplitPlan
}
type step17StoryboardSplitTx struct {
	op      *step17StoryboardSplit
	current *model.CloudAgentExecution
	repo    *repository.Repository
}

func (h *step17StoryboardSplit) SplitOrders(ids []string) ([]int64, error) {
	rows, err := h.execution.repo.BillingOrdersByTaskIDs(h.execution.run.UserID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]int64, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.AmountMicrocredits)
	}
	return out, nil
}
func (h *step17StoryboardSplit) PrepareSplit(req runops.SplitRequest, admission runops.SplitAdmission) (runops.SplitQuote, error) {
	h.request = canvasapp.StoryboardSplitRequest{NodeID: req.NodeID, RowIDs: req.RowIDs, Request: req.Request, ShotCount: req.ShotCount, ShotDurationSeconds: req.ShotDurationSeconds, LogicalModelID: req.LogicalModelID, Config: req.Config, ClientID: req.ClientID, OperationID: req.OperationID}
	var err error
	h.plan, err = h.execution.svc.PrepareStoryboardSplit(correlation.WithRequest(context.Background(), step17StoryboardCorrelation(h.execution.repo, h.execution.run)), h.execution.run.UserID, h.execution.run.CanvasID, h.request, &cpapp.Admission{ID: admission.ID, MaxCharge: admission.MaxCharge, AgentRunID: admission.RunID, ApprovalID: admission.ApprovalID})
	if err != nil {
		return runops.SplitQuote{}, err
	}
	if h.plan == nil {
		return runops.SplitQuote{}, runops.ErrUnavailable
	}
	return runops.SplitQuote{Key: h.plan.QuoteKey, Hash: h.plan.Result.Quote.QuoteHash, Amount: h.plan.Result.Quote.AmountMicrocredits, Partial: h.plan.Result.Partial, RowIDs: h.plan.Result.RowIDs}, nil
}
func (h *step17StoryboardSplit) VerifySplitQuote(hash, key string) error {
	return h.execution.svc.VerifyStoryboardQuote(hash, key)
}
func (h *step17StoryboardSplit) RecordSplit(call canvasruntime.Call, err error) error {
	return h.execution.Record(call, nil, err)
}
func (h *step17StoryboardSplit) WakeSplit() { h.execution.svc.WakeTaskDispatcher() }
func (h *step17StoryboardSplit) WithSplitTransaction(fn func(runops.SplitTransaction) error) error {
	if fn == nil {
		return runops.ErrUnavailable
	}
	locker := h.execution.svc.ResourceStorageLocker()
	if locker == nil {
		return runops.ErrUnavailable
	}
	locker.Lock()
	defer locker.Unlock()
	return h.execution.repo.MutateCloudAgent(h.execution.run.UserID, h.execution.run.ID, h.execution.run.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		return fn(&step17StoryboardSplitTx{h, current, tx})
	})
}
func (h *step17StoryboardSplitTx) SubmitSplit() (string, error) {
	if h.op.plan == nil || h.op.execution.svc.SubmitCanvasStoryboardInTx == nil {
		return "", runops.ErrUnavailable
	}
	handle, err := h.op.execution.svc.SubmitCanvasStoryboardInTx(correlation.WithRequest(context.Background(), step17StoryboardCorrelation(h.op.execution.repo, h.op.execution.run)), h.repo, h.op.plan)
	if err != nil {
		return "", err
	}
	h.op.plan.Result.TaskID = handle.TaskID
	return handle.TaskID, nil
}
func (h *step17StoryboardSplitTx) RegisterSplitBatch(taskID, nodeID string) (runops.SplitBatch, error) {
	run := h.op.execution.run
	batch, _, err := h.repo.EnsureAgentGenerationBatchTask(model.AgentGenerationBatch{ID: kernel.NewID(), UserID: run.UserID, CanvasID: run.CanvasID, ConversationID: kernel.FirstNonEmpty(run.ConversationID, run.ID), SourceRunID: run.ID}, model.AgentGenerationBatchTask{TaskID: taskID, UserID: run.UserID, NodeID: nodeID, Mode: "storyboard", Title: "分镜拆镜"})
	if err != nil {
		return runops.SplitBatch{}, err
	}
	return runops.SplitBatch{ID: batch.ID, ExpectedTasks: batch.ExpectedTasks}, nil
}

func (h *step17StoryboardSplitTx) CommitSplit(effects runops.SplitEffects) error {
	return h.op.execution.bridge.Commit(h.current, runops.StoryboardCommit{Changes: effects.Changes, Call: h.op.call, Result: effects.Receipt, HasReceipt: len(effects.Receipt) > 0, SplitReceipt: true, EventKind: effects.EventKind, Event: effects.Event, WaitingApproval: effects.WaitingApproval})
}
func step17StoryboardCorrelation(repo *repository.Repository, run *model.CloudAgentExecution) correlation.IDs {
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

var _ runops.SplitOperation = (*step17StoryboardSplit)(nil)
var _ runops.SplitTransaction = (*step17StoryboardSplitTx)(nil)
