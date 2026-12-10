package mediaflow

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	taskmod "yingce/backend/internal/task"
)

func (r *Runtime) failBatchItem(run Run, state *mediaState, index int, message string) error {
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		item := &state.MediaBatch.Items[index]
		item.Status, item.Error = cloudAgentMediaBatchItemFailed, kernel.TruncateRunes(message, 200)
		r.emitCloudAgentMediaBatchProgress(run.RunID, state, index)
		return save(tx, state)
	})
}
func (r *Runtime) batchBudget(run Run, s *mediaState, amount int64) (bool, error) {
	orders, err := r.deps.Billing.Orders(run.UserID, s.TaskIDs)
	if err != nil {
		return false, err
	}
	remaining := int64(math.Floor(s.Request.Budget.MaxCredits * float64(billing.CreditScale)))
	batchTasks := map[string]bool{}
	for _, item := range s.MediaBatch.Items {
		for _, id := range item.TaskIDs {
			batchTasks[id] = true
		}
	}
	var spent int64
	for _, order := range orders {
		remaining -= order.Amount
		if batchTasks[order.TaskID] {
			spent += order.Amount
		}
	}
	return remaining >= amount && s.MediaBatch.CapMicrocredits-spent >= amount, nil
}
func (r *Runtime) submitBatchItem(run Run, state *mediaState, index int, policy platform.RuntimePolicySetting) error {
	b := state.MediaBatch
	item := b.Items[index]
	budget := state.Request.Budget
	if budget.MaxGenerationTasks > 0 && state.Generations >= budget.MaxGenerationTasks {
		return r.failBatchItem(run, state, index, "已达到本轮媒体生成次数上限，未提交")
	}
	if b.Mode == "video" && budget.MaxVideoSeconds > 0 && state.VideoSeconds+item.Duration > budget.MaxVideoSeconds {
		return r.failBatchItem(run, state, index, "已超过本轮视频时长预算，未提交")
	}
	allowed, err := r.batchBudget(run, state, item.Amount)
	if err != nil {
		return err
	}
	if !allowed {
		return r.failBatchItem(run, state, index, "本轮积分预算或批次总额上限不足，未提交")
	}
	request, plan, prepared, err := r.prepareBatchSubmission(run, state, index)
	if err != nil {
		if strings.Contains(err.Error(), "同时排队或运行的任务") {
			return ErrWait
		}
		return r.failBatchItem(run, state, index, "提交前校验未通过："+cloudAgentSafeToolError(err))
	}
	if err := validateBatchQuote(item, prepared.Task); err != nil {
		return r.failBatchItem(run, state, index, err.Error())
	}
	protected, err := r.deps.Admission.ProtectInput(json.RawMessage(prepared.Task.InputJSON))
	if err != nil {
		return err
	}
	prepared.Task.InputJSON = string(protected)
	if prepared.Order != nil {
		prepared.Task.BillingOrderID = prepared.Order.ID
	}
	_ = request
	return r.commitBatchSubmission(run, state, index, plan, prepared, policy)
}
func (r *Runtime) prepareBatchSubmission(run Run, state *mediaState, index int) (TaskRequest, Plan, TaskPreparation, error) {
	b := state.MediaBatch
	item := b.Items[index]
	var a Args
	if err := json.Unmarshal([]byte(item.Arguments), &a); err != nil {
		return TaskRequest{}, Plan{}, TaskPreparation{}, err
	}
	call, err := cloudAgentMediaBatchItemCall(b.CallID, index, a)
	if err != nil {
		return TaskRequest{}, Plan{}, TaskPreparation{}, err
	}
	probe := *state
	probe.Approval = &approval{}
	probe.AutoPreparedMedia = nil
	probe.AutoPreparedCallHash = ""
	req, plan, err := r.prepareInternal(run, &probe, call, a)
	if err != nil {
		return TaskRequest{}, Plan{}, TaskPreparation{}, err
	}
	req.PinnedRoute = item.PinnedRoute
	req.Admission = &Admission{ID: agentruntime.ExecutionID(run.UserID, fmt.Sprintf("%s:batch:%s:%d:%d", run.RunID, b.ID, index, item.Attempts)), MaxCharge: item.Amount, AgentRunID: run.RunID, GenerationID: kernel.NewID(), ApprovalID: b.ID}
	prepared, err := r.deps.Admission.Prepare(run.UserID, req)
	if err == nil && prepared.Task == nil {
		err = ErrUnavailable
	}
	return req, plan, prepared, err
}
func validateBatchQuote(item cloudAgentMediaBatchItem, task *model.Task) error {
	if item.PromptChanged {
		hash, err := specHash(task)
		if err != nil {
			return err
		}
		if hash != item.SpecHash {
			return kernel.BadAuthRequest("模型或规格与批准时不同，未提交；需要重新申请批次")
		}
	} else {
		hash, err := cloudAgentResolvedMediaHash(task)
		if err != nil {
			return err
		}
		if hash != item.ResolvedHash {
			return kernel.BadAuthRequest("节点内容、参考或规格与批准时不同，未提交；需要重新申请批次")
		}
	}
	return nil
}
func (r *Runtime) commitBatchSubmission(run Run, state *mediaState, index int, plan Plan, prepared TaskPreparation, policy platform.RuntimePolicySetting) error {
	item := state.MediaBatch.Items[index]
	task := prepared.Task
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		document, err := tx.Documents().ReadDocument(run.UserID, state.Request.CanvasID)
		if err != nil {
			return err
		}
		doc, err := object(document.Raw)
		if err != nil {
			return err
		}
		plan.Args.SnapshotHash = mediaContentHash(doc)
		if err := r.createMediaNode(tx, document, plan, task); err != nil {
			return err
		}
		if err := tx.CommitTask(task, prepared.Order, policy); err != nil {
			return err
		}
		if len(item.ResourceIDs) > 0 {
			if err := tx.LeaseResources(run.UserID, run.RunID, "task:"+task.ID, item.ResourceIDs, time.Now().UTC().Add(cloudAgentMediaBatchTaskLease)); err != nil {
				return err
			}
		}
		state.TaskIDs = append(state.TaskIDs, task.ID)
		state.Generations++
		state.VideoSeconds += plan.Args.Duration
		entry := &state.MediaBatch.Items[index]
		entry.Status, entry.Error = cloudAgentMediaBatchItemSubmitted, ""
		entry.TaskIDs = append(entry.TaskIDs, task.ID)
		r.emitCloudAgentMediaBatchProgress(run.RunID, state, index)
		return save(tx, state)
	})
}
func (r *Runtime) settleBatchItem(run Run, state *mediaState, index int, task *model.Task) error {
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		item := &state.MediaBatch.Items[index]
		if task == nil {
			item.Status, item.Error = cloudAgentMediaBatchItemFailed, "任务记录不存在或已失去归属，结果未回写画布"
			r.emitCloudAgentMediaBatchProgress(run.RunID, state, index)
			return save(tx, state)
		}
		before, readErr := tx.Documents().ReadDocument(run.UserID, state.Request.CanvasID)
		nodeID, writeErr := r.completeMediaNode(tx, run.UserID, state.Request.CanvasID, item.NodeID, task)
		if writeErr != nil && !admittedWriteback(writeErr) {
			return writeErr
		}
		if nodeID != "" {
			if readErr != nil {
				return readErr
			}
			if err := r.deps.Generations.RecordCompletion(tx, run, task.ID, string(before.Raw)); err != nil {
				return err
			}
		}
		switch {
		case task.Status == model.TaskStatusSucceeded && writeErr == nil:
			item.Status, item.Error = cloudAgentMediaBatchItemSucceeded, ""
			state.invalidate = true
		case writeErr != nil:
			item.Status, item.Error = cloudAgentMediaBatchItemFailed, "画布回写未完成："+kernel.TruncateRunes(cloudAgentSafeToolError(writeErr), 80)
		default:
			item.Status, item.Error = cloudAgentMediaBatchItemFailed, safeTaskError(task)
		}
		outcome, reason := "succeeded", ""
		if writeErr != nil {
			outcome, reason = "failed", "canvas_writeback_failed"
		}
		taskmod.RecordWritebackDiagnostic(task, item.NodeID, outcome, reason, writeErr, cloudAgentSafeToolError)
		if err := tx.SaveDiagnostic(run.UserID, task.ID, task.ExecutionDiagnosticJSON); err != nil {
			return err
		}
		r.emitCloudAgentMediaBatchProgress(run.RunID, state, index)
		return save(tx, state)
	})
}
