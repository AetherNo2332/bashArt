package mediaflow

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (r *Runtime) SettlePending(run Run) (bool, error) {
	if r == nil || missing(r.deps.Runs) || missing(r.deps.Documents) || missing(r.deps.Storyboard) {
		return false, ErrUnavailable
	}
	s, err := decodeState(run.Checkpoint)
	if err != nil || len(s.PendingGenerations) == 0 {
		return false, err
	}
	finished, err := r.finishedGenerations(run, s)
	if err != nil || len(finished) == 0 {
		return false, err
	}
	err = r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		outcomes := []cloudAgentGenerationOutcome{}
		remaining := make([]pendingGeneration, 0, len(s.PendingGenerations))
		for _, item := range s.PendingGenerations {
			task, done := finished[item.TaskID]
			if !done {
				remaining = append(remaining, item)
				continue
			}
			outcome, err := r.settleGeneration(tx, run, s, item, task)
			if err != nil {
				return err
			}
			raw, err := json.Marshal(outcome)
			if err != nil {
				return err
			}
			// Host resolves a legacy missing batch ID by source run, in this tx.
			if err := tx.SettleGeneration(run.UserID, item.BatchID, item.TaskID, raw); err != nil {
				return err
			}
			outcomes = append(outcomes, outcome)
		}
		s.PendingGenerations = remaining
		commit, err := s.commit()
		if err != nil {
			return err
		}
		commit.GenerationOutcomes, err = json.Marshal(outcomes)
		if err != nil {
			return err
		}
		return tx.Commit(commit)
	})
	return err == nil, err
}

func (r *Runtime) finishedGenerations(run Run, s *mediaState) (map[string]*model.Task, error) {
	finished := map[string]*model.Task{}
	for _, item := range s.PendingGenerations {
		task, err := r.deps.Documents.ReadTask(run.UserID, item.TaskID)
		if errors.Is(err, ErrMissing) {
			finished[item.TaskID] = nil
			continue
		}
		if err != nil {
			return nil, err
		}
		if task == nil {
			return nil, ErrUnavailable
		}
		if !cloudAgentGenerationTerminal(task.Status) {
			continue
		}
		if err := r.deps.Storyboard.Materialize(task); err != nil {
			return nil, err
		}
		if item.Mode == "storyboard" {
			job, err := r.deps.Documents.ReadMaterialization(task.ID)
			if err != nil {
				return nil, err
			}
			if job.State != "done" {
				continue
			}
		}
		finished[item.TaskID] = task
	}
	return finished, nil
}

func (r *Runtime) settleGeneration(tx Transaction, run Run, s *mediaState, item pendingGeneration, task *model.Task) (cloudAgentGenerationOutcome, error) {
	if item.Mode == "storyboard" {
		return settleStoryboardGeneration(tx, run, s, item, task)
	}
	outcome := cloudAgentGenerationOutcome{TaskID: item.TaskID, NodeID: item.NodeID, Mode: item.Mode, Title: item.Title}
	if task == nil {
		outcome.Status, outcome.Summary = "missing", "生成任务不存在或已失去归属，结果未回写画布"
		return outcome, nil
	}
	outcome.Status = string(task.Status)
	before, readErr := tx.Documents().ReadDocument(run.UserID, run.CanvasID)
	nodeID, writeErr := r.completeMediaNode(tx, run.UserID, run.CanvasID, item.NodeID, task)
	if writeErr != nil && !admittedWriteback(writeErr) {
		return outcome, writeErr
	}
	if nodeID != "" {
		outcome.NodeID = nodeID
		raw := string(before.Raw)
		if readErr != nil {
			raw = ""
		}
		if err := r.deps.Generations.RecordCompletion(tx, run, task.ID, raw); err != nil {
			return outcome, err
		}
	}
	if err := generationOutcome(tx, s, task, writeErr, &outcome); err != nil {
		return outcome, err
	}
	if err := recordSettledGeneration(tx, run, s, item, task, outcome, writeErr); err != nil {
		return outcome, err
	}
	return outcome, nil
}

func generationOutcome(tx Transaction, s *mediaState, task *model.Task, writeErr error, outcome *cloudAgentGenerationOutcome) error {
	switch {
	case task.Status != model.TaskStatusSucceeded:
		outcome.Summary, outcome.Error = "生成未成功，任务记录保留在任务中心，不会自动重试收费生成", safeTaskError(task)
		if task.Status == model.TaskStatusSubmissionUncertain {
			outcome.Summary = "上游接单状态待核对，请先核对原任务，不要重新生成"
		}
	case writeErr != nil:
		outcome.Summary, outcome.Error = "生成成功，但画布回写未完成，作品保留在资源库", kernel.TruncateRunes(cloudAgentSafeToolError(writeErr), 60)
	default:
		s.invalidate = true
		outcome.Summary = "已生成并写入画布"
		facts, err := tx.GenerationFacts(task)
		if err != nil {
			return err
		}
		var value struct {
			VersionID string `json:"versionId"`
			Adopted   *bool  `json:"adopted"`
		}
		if err := json.Unmarshal(facts, &value); err != nil {
			return err
		}
		outcome.VersionID, outcome.Adopted = value.VersionID, value.Adopted
		if value.Adopted != nil && !*value.Adopted {
			outcome.Summary = "已生成，新版本已加入节点版本历史，保留手动选择的当前版本"
		}
	}
	return nil
}

func recordSettledGeneration(tx Transaction, run Run, s *mediaState, item pendingGeneration, task *model.Task, outcome cloudAgentGenerationOutcome, writeErr error) error {
	status, reason := "succeeded", ""
	if writeErr != nil {
		status, reason = "failed", writebackReason(writeErr)
	}
	taskmod.RecordWritebackDiagnostic(task, item.NodeID, status, reason, writeErr, cloudAgentSafeToolError)
	if err := tx.SaveDiagnostic(run.UserID, task.ID, task.ExecutionDiagnosticJSON); err != nil {
		return err
	}
	settled := map[string]any{"taskId": task.ID, "nodeId": outcome.NodeID, "callId": item.CallID, "mode": item.Mode, "status": outcome.Status, "summary": outcome.Summary, "error": outcome.Error}
	if outcome.VersionID != "" {
		settled["versionId"] = outcome.VersionID
	}
	if outcome.Adopted != nil {
		settled["adopted"] = *outcome.Adopted
	}
	s.event(run.RunID, "generation_settled", settled)
	return nil
}
func writebackReason(err error) string {
	var problem *writebackError
	if errors.As(err, &problem) {
		return problem.reason
	}
	return "canvas_writeback_failed"
}

func settleStoryboardGeneration(tx Transaction, run Run, s *mediaState, item pendingGeneration, task *model.Task) (cloudAgentGenerationOutcome, error) {
	outcome := cloudAgentGenerationOutcome{TaskID: item.TaskID, NodeID: item.NodeID, Mode: item.Mode, Title: item.Title}
	if task == nil {
		outcome.Status, outcome.Summary = "missing", "拆镜任务不存在或已失去归属，结果未写回画布"
		return outcome, nil
	}
	outcome.Status = string(task.Status)
	job, err := tx.Documents().ReadMaterialization(task.ID)
	if err != nil && !errors.Is(err, ErrMissing) {
		return outcome, err
	}
	switch {
	case task.Status != model.TaskStatusSucceeded:
		outcome.Summary, outcome.Error = "拆镜未成功，任务记录保留在任务中心", safeTaskError(task)
	case job.State != "done" || job.Outcome != "applied":
		outcome.Status, outcome.Summary, outcome.Error = "writeback_failed", "拆镜任务完成，但结果未写入画布", "请读取分镜节点状态并重新拆镜"
	default:
		s.invalidate = true
		outcome.Summary = "已拆镜并写入画布"
		binding, err := tx.Documents().ReadBinding(task.ID)
		if err == nil && binding != nil {
			var context commands.StoryboardTaskContext
			if json.Unmarshal([]byte(binding.ResultContextJSON), &context) == nil && context.Result != nil {
				outcome.SplitResult = context.Result
			}
		}
	}
	s.event(run.RunID, "generation_settled", map[string]any{"taskId": task.ID, "nodeId": item.NodeID, "callId": item.CallID, "mode": item.Mode, "status": outcome.Status, "summary": outcome.Summary, "error": outcome.Error, "splitResult": outcome.SplitResult})
	return outcome, nil
}

func (r *Runtime) SettleAllPending(limit int) (int, error) {
	if r == nil || missing(r.deps.Runs) {
		return 0, ErrUnavailable
	}
	runs, err := r.deps.Runs.PendingRuns(limit)
	if err != nil {
		return 0, err
	}
	settled := 0
	for _, id := range runs {
		run, err := r.deps.Runs.ReadRun(id.UserID, id.RunID)
		if err != nil {
			return settled, err
		}
		changed, err := r.SettlePending(run)
		if errors.Is(err, ErrConflict) {
			continue
		}
		if err != nil {
			return settled, err
		}
		if changed {
			settled++
		}
	}
	return settled, nil
}
