package mediaflow

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (r *Runtime) CompleteLegacy(run Run, call Call) error {
	if r == nil {
		return ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return err
	}
	task, err := r.deps.Documents.ReadTask(run.UserID, state.MediaTaskID)
	if errors.Is(err, ErrMissing) {
		return r.RecordFailure(run, "completion", true, true, kernel.BadAuthRequest("媒体任务不存在或已失去归属，结果未回写画布"))
	}
	if err != nil {
		return err
	}
	if task == nil {
		return ErrUnavailable
	}
	if !cloudAgentGenerationTerminal(task.Status) {
		return nil
	}
	if err := r.deps.Storyboard.Materialize(task); err != nil {
		return err
	}
	target, err := legacyMediaTarget(call, task)
	if err != nil {
		return r.RecordFailure(run, "completion", true, true, err)
	}
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error { return r.commitLegacyCompletion(tx, run, state, call, task, target) })
}
func legacyMediaTarget(call Call, task *model.Task) (string, error) {
	var target struct {
		NodeID string `json:"nodeId"`
	}
	if err := json.Unmarshal([]byte(call.Function.Arguments), &target); err != nil {
		return "", kernel.BadAuthRequest("已提交媒体任务的目标记录无效")
	}
	if target.NodeID == "" {
		var input struct {
			Metadata struct {
				NodeID string `json:"nodeId"`
			} `json:"metadata"`
		}
		if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
			return "", err
		}
		target.NodeID = input.Metadata.NodeID
	}
	if err := validateCloudAgentID(target.NodeID, "生成节点ID", 80); err != nil {
		return "", kernel.BadAuthRequest("已提交媒体任务的目标节点记录无效，未回写画布")
	}
	return target.NodeID, nil
}
func (r *Runtime) commitLegacyCompletion(tx Transaction, run Run, state *mediaState, call Call, task *model.Task, target string) error {
	before, readErr := tx.Documents().ReadDocument(run.UserID, run.CanvasID)
	nodeID, writeErr := r.completeMediaNode(tx, run.UserID, run.CanvasID, target, task)
	if writeErr != nil && !admittedWriteback(writeErr) {
		return writeErr
	}
	if nodeID != "" {
		beforeJSON := string(before.Raw)
		if readErr != nil {
			beforeJSON = ""
		}
		if err := r.deps.Generations.RecordCompletion(tx, run, task.ID, beforeJSON); err != nil {
			return err
		}
	}
	result := map[string]any{"phase": "completion", "taskSubmitted": true, "taskId": task.ID, "nodeId": nodeID, "targetNodeId": target, "status": task.Status}
	facts, err := tx.GenerationFacts(task)
	if err != nil {
		return err
	}
	diagnostics, err := object(facts)
	if err != nil {
		return err
	}
	for key, value := range diagnostics {
		result[key] = value
	}
	toolErr, generationMessage, reason := legacyMediaOutcome(state, task, target, writeErr, result)
	status := "succeeded"
	if writeErr != nil {
		status = "failed"
	}
	taskmod.RecordWritebackDiagnostic(task, target, status, reason, writeErr, cloudAgentSafeToolError)
	if err := tx.SaveDiagnostic(run.UserID, task.ID, task.ExecutionDiagnosticJSON); err != nil {
		return err
	}
	state.receipt(call, result, toolErr)
	state.MediaTaskID = ""
	commit, err := state.commit()
	if err != nil {
		return err
	}
	if writeErr != nil {
		if run.Status != "cancelled" {
			commit.Status = "failed"
		}
		commit.FailureMessage = cloudAgentSafeToolError(toolErr)
		raw, err := json.Marshal(map[string]any{"text": commit.FailureMessage, "taskId": task.ID, "nodeId": target, "reason": result["writebackReason"], "generationStatus": task.Status, "generationError": generationMessage, "writebackError": result["writebackError"]})
		if err != nil {
			return err
		}
		commit.Events = append(commit.Events, Event{Kind: "run_failed", Payload: raw})
	}
	return tx.Commit(commit)
}
func legacyMediaOutcome(state *mediaState, task *model.Task, targetNodeID string, writeErr error, result map[string]any) (error, string, string) {
	var toolErr error
	generationMessage := ""
	writebackMessage, writebackReason := "", ""
	if task.Status != model.TaskStatusSucceeded {
		generationMessage = kernel.TruncateRunes(cloudAgentSafeMediaTaskError(task), 90)
		if !cloudAgentSafeUserMessage(generationMessage) {
			generationMessage = "媒体任务未成功"
		}
		result["generationError"] = generationMessage
		toolErr = kernel.BadAuthRequest("媒体任务未成功：" + generationMessage + "；请在任务中心查看任务详情，不会自动重试收费生成")
		result["summary"] = "媒体任务未成功；任务记录保留在任务中心"
		if task.Status == model.TaskStatusSubmissionUncertain {
			// 上游可能已接单并计费：回执归类为不可重试，要求先核对原提交，不能重新生成。
			toolErr = canvasruntime.NewMediaAdmissionError("submission_uncertain", targetNodeID, task.ID, kernel.BadAuthRequest("上游接单状态尚未确认，请核对原任务；不会自动重试收费生成"))
			result["summary"] = "上游接单状态待核对；任务记录保留在任务中心"
		}
	}
	if writeErr != nil {
		writebackMessage = kernel.TruncateRunes(cloudAgentSafeToolError(writeErr), 60)
		writebackReason = "canvas_writeback_failed"
		var writeback *writebackError
		if errors.As(writeErr, &writeback) {
			writebackReason = writeback.reason
		}
		result["writebackError"], result["writebackReason"] = writebackMessage, writebackReason
		message := "媒体任务已成功，但画布回写未完成：" + writebackMessage
		if generationMessage != "" {
			message = "媒体任务未成功：" + generationMessage + "；任务状态也未回写画布：" + writebackMessage
		}
		toolErr = kernel.BadAuthRequest(message + "。请在任务中心查看详情，不会自动重试收费生成")
		result["summary"] = "画布回写未完成；任务记录保留在任务中心"
	}
	if task.Status == model.TaskStatusSucceeded && writeErr == nil {
		// Completion writes the generated asset into the canvas. Invalidate
		// the same-run snapshot cache just like ordinary canvas writes.
		state.invalidate = true
		result["summary"] = "生成结果已回写画布节点"
		if result["adopted"] == false {
			result["summary"] = "新版本已加入节点版本历史，保留手动选择的当前版本"
		}
	}
	return toolErr, generationMessage, writebackReason
}

func (r *Runtime) RecordFailure(run Run, phase string, submitted, terminal bool, cause error) error {
	if r == nil {
		return ErrUnavailable
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return err
	}
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) {
			state.event(run.RunID, "run_failed", map[string]any{"text": "Agent 媒体调用状态无效，本轮已停止"})
			commit, err := state.commit()
			if err != nil {
				return err
			}
			commit.Status = "failed"
			return tx.Commit(commit)
		}
		state.receipt(state.Calls[state.CallIndex], map[string]any{"phase": phase, "taskSubmitted": submitted}, cause)
		state.AutoPreparedMedia = nil
		state.AutoPreparedCallHash = ""
		if submitted {
			state.MediaTaskID = ""
		}
		if terminal {
			state.event(run.RunID, "run_failed", map[string]any{"text": "媒体任务已提交，但结果处理失败；任务不会自动重试"})
		}
		commit, err := state.commit()
		if err != nil {
			return err
		}
		if terminal {
			commit.Status = "failed"
		}
		return tx.Commit(commit)
	})
}
