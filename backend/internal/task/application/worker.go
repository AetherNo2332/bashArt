package application

import (
	"context"
	"errors"
	"log"
	"time"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (w *workerRuntime) start(ctx context.Context) {
	slots := make(chan struct{}, w.maxSlots)
	w.dispatch(ctx, slots)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.host.WakeChannel():
			w.dispatch(ctx, slots)
		case <-ticker.C:
			w.dispatch(ctx, slots)
		}
	}
}
func (w *workerRuntime) dispatch(ctx context.Context, slots chan struct{}) {
	if ctx.Err() != nil || w.runtime.effects.Draining() {
		return
	}
	concurrency, err := w.host.Concurrency()
	if err != nil {
		log.Printf("task dispatch paused: stage=runtime_policy worker_id=%s error=%v", w.host.WorkerID(), err)
		return
	}
	for len(slots) < concurrency {
		slot, acquired, err := w.host.AcquireSlot(ctx, concurrency)
		if err != nil || !acquired {
			if err != nil {
				log.Printf("task dispatch paused: stage=global_slot worker_id=%s error=%v", w.host.WorkerID(), err)
			}
			return
		}
		if replayNil(slot) {
			log.Printf("task dispatch paused: acquired slot unavailable")
			return
		}
		claimCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		claim, err := w.claim(claimCtx, slot.Token())
		cancel()
		if err != nil || claim.Task == nil {
			slot.Release()
			if err != nil && !errors.Is(err, taskmod.ErrNoTaskAvailable) {
				log.Printf("task dispatch paused: stage=claim worker_id=%s error=%v", w.host.WorkerID(), err)
			}
			return
		}
		if !w.startClaim(claim, slot, slots) {
			return
		}
	}
}
func (w *workerRuntime) claim(ctx context.Context, owner string) (taskmod.ClaimedWorkerTask, error) {
	if source, ok := w.delivery.(taskmod.WorkerClaimSource); ok {
		return source.ClaimWorkerTask(ctx, owner, 45*time.Second)
	}
	t, err := w.store.ClaimNextTask(ctx, owner, 45*time.Second)
	if err != nil || t == nil {
		return taskmod.ClaimedWorkerTask{}, err
	}
	return taskmod.ClaimedWorkerTask{Task: t}, nil
}
func (w *workerRuntime) startClaim(claim taskmod.ClaimedWorkerTask, slot WorkerLease, slots chan struct{}) bool {
	slots <- struct{}{}
	started := w.host.RunTask(func() {
		defer func() { <-slots; slot.Release(); w.host.Wake() }()
		t := claim.Task
		if err := w.processClaimedTask(t, slot, w.finisher(claim)); err != nil {
			_ = w.runtime.effects.Log(t.UserID, t.ID, "error", "后台任务处理失败", err.Error())
		}
		w.effects.WakeAfterTask(t.ID, t.InputJSON)
	})
	if !started {
		<-slots
		slot.Release()
		_ = w.store.ReleaseTaskLease(claim.Task.ID, claim.Task.LeaseOwner)
	}
	return started
}
func (w *workerRuntime) finisher(claim taskmod.ClaimedWorkerTask) func(*model.Task, error) error {
	lease, fenced := claim.Lease, claim.Controlled
	if !claim.Controlled {
		var err error
		lease, fenced, err = taskmod.FenceClaimed(context.Background(), w.delivery, w.store, claim.Task, time.Now().UTC())
		if err != nil {
			_ = w.store.ReleaseTaskLease(claim.Task.ID, claim.Task.LeaseOwner)
			_ = w.runtime.effects.Log(claim.Task.UserID, claim.Task.ID, "error", "任务控制面租约校验失败", err.Error())
		}
	}
	return func(t *model.Task, cause error) error {
		if errors.Is(cause, ErrExecutionStateConflict) {
			return cause
		}
		return taskmod.FinishClaimed(w.delivery, w.store, t, lease, fenced, cause, w.runtime.effects.Log, time.Now().UTC())
	}
}
