package application

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/model"
)

func (w *workerRuntime) enforceClaimedTaskFeaturePolicy(task *model.Task, admissionInput map[string]any, terminal *Runtime) (bool, error) {
	if task.ProviderRequestID == "" && task.PollStage != "accepted" && task.PollStage != "poll" {
		raw, encodeErr := json.Marshal(admissionInput)
		if encodeErr != nil {
			return true, encodeErr
		}
		if featureErr := w.runtime.effects.RequireFeatures(task.UserID, task.ProjectID, task.Type, task.Operation, task.WorkbenchKind, raw); featureErr != nil {
			attempts, readErr := w.store.RouteAttempts(task.ID, task.RouteRun)
			if readErr != nil {
				return true, readErr
			}
			submitted := false
			for _, attempt := range attempts {
				if attempt.DispatchState == "accepted" || attempt.DispatchState == "submission_unknown" {
					submitted = true
				}
			}
			// Submitted work keeps its original polling and result-persistence path.
			if !submitted {
				uncertain := w.effects.BillingReview(task.BillingOrderID, task.ID, featureErr)
				if len(attempts) == 0 && task.RouteRun <= 1 && task.Attempts > 1 {
					uncertain = true
				}
				return true, terminal.MarkPreparationFailure(task, "功能暂未开放", featureErr, uncertain, "功能已关闭，上游请求未发出")
			}
		}
	}
	return false, nil
}

func (w *workerRuntime) enforceClaimedTaskChannelPolicy(task *model.Task, admissionInput map[string]any, terminal *Runtime) (bool, error) {
	if err := (creationHost{runtime: w.runtime}).RequireCustomChannels(admissionInput); err != nil {
		// A reclaimed task may already have submitted upstream. Keep the existing
		// review path for that evidence; only an unsent reservation is refundable.
		attempts, readErr := w.store.RouteAttempts(task.ID, task.RouteRun)
		uncertain := readErr != nil || task.ProviderRequestID != "" || w.effects.BillingReview(task.BillingOrderID, task.ID, err)
		for _, attempt := range attempts {
			if attempt.DispatchState == "accepted" || attempt.DispatchState == "submission_unknown" {
				uncertain = true
			}
		}
		// Legacy tasks without an explicit new retry run retain their conservative
		// submission handling, as in createDirectTaskAttempt.
		if len(attempts) == 0 && task.RouteRun <= 1 && task.Attempts > 1 {
			uncertain = true
		}
		return true, terminal.MarkPreparationFailure(task, "渠道不可用", errors.Join(err, readErr), uncertain, "自定义渠道已关闭，上游请求未发出")
	}
	return false, nil
}
