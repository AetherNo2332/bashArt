package main

import (
	"encoding/json"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step17StoryboardExecution struct {
	repo       *repository.Repository
	svc        *service.Service
	run        *model.CloudAgentExecution
	checkpoint json.RawMessage
	bridge     runops.StoryboardBridge
	policy     platform.RuntimePolicySetting
}
type step17StoryboardEditTx struct {
	op      *step17StoryboardExecution
	current *model.CloudAgentExecution
	repo    *repository.Repository
}

func newStep17StoryboardExecution(repo *repository.Repository, svc *service.Service) func(*model.CloudAgentExecution, json.RawMessage, runops.StoryboardBridge) (runops.StoryboardExecution, error) {
	return func(run *model.CloudAgentExecution, checkpoint json.RawMessage, bridge runops.StoryboardBridge) (runops.StoryboardExecution, error) {
		if repo == nil || svc == nil || run == nil || !json.Valid(checkpoint) || bridge.Read == nil || bridge.Commit == nil || bridge.Recorder == nil || svc.AgentStoryboardAdapter == nil || svc.AgentCanvasSplitModels == nil {
			return nil, runops.ErrUnavailable
		}
		return &step17StoryboardExecution{repo: repo, svc: svc, run: run, checkpoint: checkpoint, bridge: bridge}, nil
	}
}
func (h *step17StoryboardExecution) Read(call canvasruntime.Call) (json.RawMessage, error) {
	return h.bridge.Read(call)
}
func (h *step17StoryboardExecution) Replay(call canvasruntime.Call) (json.RawMessage, bool, error) {
	value, found, err := h.svc.AgentStoryboardAdapter.Replay(h.repo, h.run.UserID, h.run.CanvasID, call)
	if err != nil || !found {
		return nil, found, err
	}
	raw, err := json.Marshal(value)
	return raw, found, err
}
func (h *step17StoryboardExecution) Record(call canvasruntime.Call, result json.RawMessage, cause error) error {
	cause = runops.NormalizeStoryboardError(cause)
	if cause != nil && !h.BusinessError(cause) {
		return cause
	}
	return h.repo.MutateCloudAgent(h.run.UserID, h.run.ID, h.run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
		return h.bridge.Commit(current, runops.StoryboardCommit{Call: call, Result: result, Cause: cause, HasReceipt: true})
	})
}
func (h *step17StoryboardExecution) BusinessError(err error) bool {
	return canvasruntime.CloudAgentToolErrorIsBusiness(err)
}
func (h *step17StoryboardExecution) Split(call canvasruntime.Call, fields json.RawMessage, action string) error {
	op := &step17StoryboardSplit{SplitModelReader: h.svc.AgentCanvasSplitModels(h.run.UserID), execution: h, call: call}
	return runops.ExecuteStoryboardSplit(op, h.checkpoint, h.run.UserID, h.run.ID, call, fields, action, 16)
}
func (h *step17StoryboardExecution) WithStoryboardEdit(fn func(runops.StoryboardEditTransaction) error) error {
	if fn == nil {
		return runops.ErrUnavailable
	}
	policy, err := h.svc.Platform().RuntimePolicy()
	if err != nil {
		return err
	}
	h.policy = policy
	locker := h.svc.ResourceStorageLocker()
	if locker == nil {
		return runops.ErrUnavailable
	}
	locker.Lock()
	defer locker.Unlock()
	return h.repo.MutateCloudAgent(h.run.UserID, h.run.ID, h.run.Revision, func(current *model.CloudAgentExecution, tx *repository.Repository) error {
		return fn(&step17StoryboardEditTx{h, current, tx})
	})
}
func (h *step17StoryboardEditTx) Prepare(call canvasruntime.Call, fields json.RawMessage, action string) (canvasruntime.Call, error) {
	_, _, doc, err := h.repo.CanvasDocumentMap(h.op.run.UserID, h.op.run.CanvasID)
	if err != nil {
		return call, err
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return call, err
	}
	return runops.PrepareStoryboardWrite(call, fields, raw, action)
}
func (h *step17StoryboardEditTx) Preview(call canvasruntime.Call) (agentadapter.MutationPreview, error) {
	plan, err := h.op.svc.AgentStoryboardAdapter.PrepareEdit(h.repo, h.op.run.UserID, h.op.run.CanvasID, call)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	return plan.Preview, nil
}
func (h *step17StoryboardEditTx) Apply(call canvasruntime.Call) (json.RawMessage, error) {
	value, err := h.op.svc.AgentStoryboardAdapter.ApplyMutation(h.repo, h.op.run.UserID, h.op.run.CanvasID, call, h.op.policy, h.op.bridge.Recorder)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func (h *step17StoryboardEditTx) RequestApproval(call canvasruntime.Call, preview agentadapter.MutationPreview) error {
	commit, err := runops.StoryboardApproval(h.op.checkpoint, h.current.ID, preview)
	if err != nil {
		return err
	}
	return h.op.bridge.Commit(h.current, commit)
}
func (h *step17StoryboardEditTx) Record(call canvasruntime.Call, result json.RawMessage, cause error) error {
	return h.op.bridge.Commit(h.current, runops.StoryboardCommit{Call: call, Result: result, Cause: cause, HasReceipt: true})
}

var _ runops.StoryboardExecution = (*step17StoryboardExecution)(nil)
var _ runops.StoryboardEditTransaction = (*step17StoryboardEditTx)(nil)
