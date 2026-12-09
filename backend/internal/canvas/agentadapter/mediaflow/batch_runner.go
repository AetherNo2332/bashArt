package mediaflow

import (
	"context"
	"errors"
	"time"
	"yingce/backend/internal/kernel"
)

func (r *Runtime) StartBatchRunner(userID, runID string) error {
	if r == nil || missing(r.deps.Runner) {
		return ErrUnavailable
	}
	if runID == "" {
		return kernel.BadAuthRequest("批次缺少运行身份")
	}
	return r.deps.Runner.Start(userID, runID, func(ctx context.Context) error { return r.runBatch(ctx, userID, runID) })
}
func (r *Runtime) runBatch(ctx context.Context, userID, runID string) error {
	conflicts := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		done, err := r.StepBatch(ctx, userID, runID)
		delay := cloudAgentMediaBatchPollInterval
		switch {
		case errors.Is(err, ErrConflict):
			conflicts++
			if conflicts > 50 {
				return err
			}
			delay = time.Duration(min(conflicts, 10)) * 20 * time.Millisecond
		case err != nil:
			return err
		case done:
			return nil
		default:
			conflicts = 0
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
func (r *Runtime) StepBatch(ctx context.Context, userID, runID string) (bool, error) {
	if r == nil {
		return false, ErrUnavailable
	}
	run, err := r.deps.Runs.ReadRun(userID, runID)
	if err != nil {
		return false, err
	}
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return false, err
	}
	b := state.MediaBatch
	if b == nil {
		return true, nil
	}
	if settled, err := r.settleFinished(run, state); settled {
		return false, err
	}
	if cloudAgentRunTerminal(run.Status) {
		return r.closeBatchAfterStop(ctx, run, state)
	}
	if !b.active() {
		return b.inFlight() == 0, nil
	}
	if b.Phase == cloudAgentMediaBatchPhaseCanary && b.Items[0].Status != cloudAgentMediaBatchItemPending && b.Items[0].Status != cloudAgentMediaBatchItemSubmitted {
		return r.finishBatchPhase(run, state, cloudAgentMediaBatchPhaseCanaryDone)
	}
	next := b.nextPending()
	if next < 0 && b.inFlight() == 0 {
		return r.finishBatchPhase(run, state, cloudAgentMediaBatchPhaseDone)
	}
	if next < 0 || b.inFlight() >= b.Concurrency {
		return false, nil
	}
	if err := r.deps.Directory.Verify(run); err != nil {
		return false, err
	}
	policy, err := r.deps.Policy.Policy()
	if err != nil {
		return false, err
	}
	active, err := r.deps.Billing.ActiveTasks(userID)
	if err != nil {
		return false, err
	}
	if active >= int64(policy.Task.ActiveTaskLimit) {
		return false, nil
	}
	err = r.submitBatchItem(run, state, next, policy)
	if errors.Is(err, ErrWait) {
		return false, nil
	}
	return false, err
}
func (r *Runtime) settleFinished(run Run, state *mediaState) (bool, error) {
	for index, item := range state.MediaBatch.Items {
		if item.Status != cloudAgentMediaBatchItemSubmitted {
			continue
		}
		task, err := r.deps.Documents.ReadTask(run.UserID, item.taskID())
		if errors.Is(err, ErrMissing) {
			return true, r.settleBatchItem(run, state, index, nil)
		}
		if err != nil {
			return true, err
		}
		if cloudAgentGenerationTerminal(task.Status) {
			return true, r.settleBatchItem(run, state, index, task)
		}
	}
	return false, nil
}
func (r *Runtime) StartApprovedBatch(run Run, call Call) error {
	state, err := decodeState(run.Checkpoint)
	if err != nil {
		return err
	}
	b := state.MediaBatch
	if b == nil || state.Approval == nil || b.ID != state.Approval.ID || b.CallID != call.ID {
		return r.deps.Cleanup.Terminate(run, "批量生成审批与待执行批次不一致，本轮已停止")
	}
	if b.active() {
		return nil
	}
	return r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		b.Phase = cloudAgentMediaBatchPhaseRunning
		if b.Canary {
			b.Phase = cloudAgentMediaBatchPhaseCanary
		}
		r.emitCloudAgentMediaBatchProgress(run.RunID, state)
		return save(tx, state)
	})
}
func (r *Runtime) finishBatchPhase(run Run, state *mediaState, phase string) (bool, error) {
	b := state.MediaBatch
	err := r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
		b.Phase = phase
		if state.CallIndex < 0 || state.CallIndex >= len(state.Calls) || state.Calls[state.CallIndex].ID != b.CallID {
			return save(tx, state)
		}
		if phase == cloudAgentMediaBatchPhaseDone && !cloudAgentMediaBatchRetryable(b) {
			if err := tx.ReleaseResources(run.UserID, b.ID); err != nil {
				return err
			}
		}
		r.emitCloudAgentMediaBatchProgress(run.RunID, state)
		state.receipt(state.Calls[state.CallIndex], cloudAgentMediaBatchResult(b), nil)
		state.resume = true
		return save(tx, state)
	})
	return err == nil, err
}
func (r *Runtime) closeBatchAfterStop(ctx context.Context, run Run, state *mediaState) (bool, error) {
	b := state.MediaBatch
	changed := []int{}
	for index, item := range b.Items {
		if item.Status == cloudAgentMediaBatchItemPending {
			changed = append(changed, index)
		}
	}
	if len(changed) > 0 || b.active() {
		err := r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error {
			for _, index := range changed {
				b.Items[index].Status = cloudAgentMediaBatchItemCancelled
			}
			if b.inFlight() == 0 {
				b.Phase = cloudAgentMediaBatchPhaseDone
			}
			r.emitCloudAgentMediaBatchProgress(run.RunID, state, changed...)
			return save(tx, state)
		})
		return false, err
	}
	if b.inFlight() > 0 {
		return false, nil
	}
	if err := r.deps.Runs.MutateRun(run.Identity, func(tx Transaction) error { return tx.ReleaseResources(run.UserID, b.ID) }); err != nil {
		return false, err
	}
	latest, err := r.deps.Runs.ReadRun(run.UserID, run.RunID)
	if err != nil {
		return false, err
	}
	return true, r.deps.Cleanup.FinishCleanup(ctx, latest)
}

func (r *Runtime) RunBatch(ctx context.Context, userID, runID string) error {
	if r == nil || ctx == nil {
		return ErrUnavailable
	}
	return r.runBatch(ctx, userID, runID)
}
