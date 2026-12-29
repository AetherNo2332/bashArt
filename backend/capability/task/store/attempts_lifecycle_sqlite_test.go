package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/task/api"
)

func TestSQLite_AttemptsLifecycle_ClaimToSucceeded(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("att-ok", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))

	claim, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim.Task.Attempts != 1 || claim.Lease.Epoch != 2 {
		t.Fatalf("claim = %+v ok=%v err=%v", claim, ok, err)
	}
	attempts, err := s.ListAttempts(ctx, "att-ok")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts after claim = %+v err=%v", attempts, err)
	}
	a := attempts[0]
	if a.TaskID != "att-ok" || a.AttemptNo != 1 || a.WorkerID != "worker-1" || a.LeaseEpoch != 2 ||
		a.Status != "running" || a.ErrorCode != "" || a.ErrorMessage != "" ||
		!a.StartedAt.Equal(base) || !a.FinishedAt.IsZero() {
		t.Fatalf("running attempt = %+v", a)
	}

	finishedAt := base.Add(3 * time.Second)
	if err := s.FinishTask(ctx, "att-ok", "worker-1", claim.Lease.Epoch,
		api.Completion{Status: "succeeded"}, finishedAt); err != nil {
		t.Fatalf("finish succeeded: %v", err)
	}
	attempts, err = s.ListAttempts(ctx, "att-ok")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts after succeed = %+v err=%v", attempts, err)
	}
	a = attempts[0]
	if a.AttemptNo != 1 || a.WorkerID != "worker-1" || a.LeaseEpoch != 2 ||
		a.Status != "succeeded" || a.ErrorCode != "" || a.ErrorMessage != "" ||
		!a.StartedAt.Equal(base) || !a.FinishedAt.Equal(finishedAt) {
		t.Fatalf("succeeded attempt = %+v", a)
	}
}

func TestSQLite_AttemptsLifecycle_ClaimReleaseReclaimSucceed(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("att-rel", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))

	claim1, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim1.Task.Attempts != 1 || claim1.Lease.Epoch != 2 {
		t.Fatalf("claim1 = %+v ok=%v err=%v", claim1, ok, err)
	}
	releasedAt := base.Add(2 * time.Second)
	if err := s.ReleaseLease(ctx, "att-rel", "worker-1", releasedAt); err != nil {
		t.Fatalf("release lease: %v", err)
	}
	reclaimAt := base.Add(5 * time.Second)
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", reclaimAt, time.Minute)
	if err != nil || !ok || claim2.Task.Attempts != 2 || claim2.Lease.Epoch != 4 {
		t.Fatalf("claim2 = %+v ok=%v err=%v", claim2, ok, err)
	}
	finishedAt := base.Add(8 * time.Second)
	if err := s.FinishTask(ctx, "att-rel", "worker-2", claim2.Lease.Epoch,
		api.Completion{Status: "succeeded"}, finishedAt); err != nil {
		t.Fatalf("finish succeeded: %v", err)
	}

	attempts, err := s.ListAttempts(ctx, "att-rel")
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].AttemptNo != 1 || attempts[0].WorkerID != "worker-1" || attempts[0].LeaseEpoch != 2 ||
		attempts[0].Status != "released" || attempts[0].ErrorCode != "" || attempts[0].ErrorMessage != "" ||
		!attempts[0].StartedAt.Equal(base) || !attempts[0].FinishedAt.Equal(releasedAt) {
		t.Fatalf("attempt[0] = %+v", attempts[0])
	}
	if attempts[1].AttemptNo != 2 || attempts[1].WorkerID != "worker-2" || attempts[1].LeaseEpoch != 4 ||
		attempts[1].Status != "succeeded" || attempts[1].ErrorCode != "" || attempts[1].ErrorMessage != "" ||
		!attempts[1].StartedAt.Equal(reclaimAt) || !attempts[1].FinishedAt.Equal(finishedAt) {
		t.Fatalf("attempt[1] = %+v", attempts[1])
	}
}

func TestSQLite_AttemptsLifecycle_ClaimFailRequeueReclaimSucceed(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("att-rq", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))

	claim1, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim1.Task.Attempts != 1 || claim1.Lease.Epoch != 2 {
		t.Fatalf("claim1 = %+v ok=%v err=%v", claim1, ok, err)
	}
	failedAt := base.Add(2 * time.Second)
	if err := s.FinishTask(ctx, "att-rq", "worker-1", claim1.Lease.Epoch,
		api.Completion{Status: "failed", Error: "upstream 502"}, failedAt); err != nil {
		t.Fatalf("finish failed: %v", err)
	}
	requeueAt := base.Add(4 * time.Second)
	rq, err := s.RequeueTask(ctx, api.RequeueDraft{
		TaskID: "att-rq", UserID: "user-1", IdempotencyKey: "rk-1",
		ActorUserID: "user-1", Reason: "retry", Now: requeueAt,
	})
	if err != nil || rq.AttemptNo != 2 || rq.LeaseEpoch != 3 {
		t.Fatalf("requeue = %+v err=%v", rq, err)
	}
	beforeClaim, err := s.ListAttempts(ctx, "att-rq")
	if err != nil || len(beforeClaim) != 2 || beforeClaim[1].Status != "queued" || beforeClaim[1].AttemptNo != 2 {
		t.Fatalf("attempts after requeue = %+v err=%v", beforeClaim, err)
	}
	queuedID := beforeClaim[1].AttemptID

	reclaimAt := base.Add(6 * time.Second)
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", reclaimAt, time.Minute)
	if err != nil || !ok || claim2.Task.Attempts != 2 || claim2.Lease.Epoch != 4 {
		t.Fatalf("claim2 = %+v ok=%v err=%v", claim2, ok, err)
	}
	succeededAt := base.Add(9 * time.Second)
	if err := s.FinishTask(ctx, "att-rq", "worker-2", claim2.Lease.Epoch,
		api.Completion{Status: "succeeded"}, succeededAt); err != nil {
		t.Fatalf("finish succeeded: %v", err)
	}

	exec, err := s.LoadExecution(ctx, "att-rq")
	if err != nil || exec.Attempts != 2 || exec.TaskEpoch != 4 {
		t.Fatalf("execution = %+v err=%v", exec, err)
	}
	attempts, err := s.ListAttempts(ctx, "att-rq")
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].AttemptNo != 1 || attempts[0].WorkerID != "worker-1" || attempts[0].LeaseEpoch != 2 ||
		attempts[0].Status != "failed" || attempts[0].ErrorMessage != "upstream 502" ||
		!attempts[0].StartedAt.Equal(base) || !attempts[0].FinishedAt.Equal(failedAt) {
		t.Fatalf("attempt[0] = %+v", attempts[0])
	}
	if attempts[1].AttemptID != queuedID || attempts[1].AttemptNo != 2 || attempts[1].WorkerID != "worker-2" ||
		attempts[1].LeaseEpoch != 4 || attempts[1].Status != "succeeded" ||
		attempts[1].ErrorCode != "" || attempts[1].ErrorMessage != "" ||
		!attempts[1].StartedAt.Equal(reclaimAt) || !attempts[1].FinishedAt.Equal(succeededAt) {
		t.Fatalf("attempt[1] = %+v", attempts[1])
	}
}

func TestSQLite_AttemptsLifecycle_ClaimCancel(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now

	// Terminal cancellation reported by the owning worker via FinishTask.
	mustInsertControl(t, s, controlDraft("att-cancel-w", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))
	claimW, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok {
		t.Fatalf("claimW ok=%v err=%v", ok, err)
	}
	canceledAt := base.Add(3 * time.Second)
	if err := s.FinishTask(ctx, "att-cancel-w", "worker-1", claimW.Lease.Epoch,
		api.Completion{Status: "canceled", Error: "worker stopped"}, canceledAt); err != nil {
		t.Fatalf("finish canceled: %v", err)
	}
	attempts, err := s.ListAttempts(ctx, "att-cancel-w")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("worker-canceled attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].AttemptNo != 1 || attempts[0].WorkerID != "worker-1" || attempts[0].LeaseEpoch != 2 ||
		attempts[0].Status != "canceled" || attempts[0].ErrorMessage != "worker stopped" ||
		!attempts[0].StartedAt.Equal(base) || !attempts[0].FinishedAt.Equal(canceledAt) {
		t.Fatalf("worker-canceled attempt = %+v", attempts[0])
	}

	// Owner cancellation of a running task whose lease already expired via FinishCanceled.
	mustInsertControl(t, s, controlDraft("att-cancel-exp", "workbench", "image", "canvas_image", base.Add(time.Second), base.Add(time.Hour)))
	claimE, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", base.Add(time.Second), time.Minute)
	if err != nil || !ok {
		t.Fatalf("claimE ok=%v err=%v", ok, err)
	}
	expiredCancelAt := base.Add(2 * time.Minute)
	changed, err := s.FinishCanceled(ctx, "att-cancel-exp", claimE.Lease.Epoch, "running", "user-1", "owner canceled", expiredCancelAt)
	if err != nil || !changed {
		t.Fatalf("finish canceled running changed=%v err=%v", changed, err)
	}
	attempts, err = s.ListAttempts(ctx, "att-cancel-exp")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("expired-canceled attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].AttemptNo != 1 || attempts[0].WorkerID != "worker-2" || attempts[0].LeaseEpoch != 2 ||
		attempts[0].Status != "canceled" || attempts[0].ErrorMessage != "owner canceled" ||
		!attempts[0].StartedAt.Equal(base.Add(time.Second)) || !attempts[0].FinishedAt.Equal(expiredCancelAt) {
		t.Fatalf("expired-canceled attempt = %+v", attempts[0])
	}

	// Canceling a never-claimed queued task creates no synthetic attempt row.
	mustInsertControl(t, s, controlDraft("att-cancel-q", "workbench", "image", "canvas_image", base.Add(2*time.Second), base.Add(time.Hour)))
	changed, err = s.FinishCanceled(ctx, "att-cancel-q", 1, "queued", "user-1", "cancel queued", base.Add(3*time.Second))
	if err != nil || !changed {
		t.Fatalf("finish canceled queued changed=%v err=%v", changed, err)
	}
	attempts, err = s.ListAttempts(ctx, "att-cancel-q")
	if err != nil || len(attempts) != 0 {
		t.Fatalf("queued-canceled attempts = %+v err=%v", attempts, err)
	}
}

func TestSQLite_AttemptsLifecycle_ExpiredLeaseReclaim(t *testing.T) {
	ctx := context.Background()
	s, _, clock := newControlSQLite(t)
	base := clock.now
	mustInsertControl(t, s, controlDraft("att-exp", "workbench", "image", "canvas_image", base, base.Add(time.Hour)))

	claim1, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-1", base, time.Minute)
	if err != nil || !ok || claim1.Lease.Epoch != 2 || claim1.Task.Attempts != 1 {
		t.Fatalf("claim1 = %+v ok=%v err=%v", claim1, ok, err)
	}
	reclaimAt := base.Add(2 * time.Minute)
	claim2, ok, err := s.ClaimNext(ctx, "workbench", "", "", "worker-2", reclaimAt, time.Minute)
	if err != nil || !ok || claim2.Lease.Epoch != 3 || claim2.Task.Attempts != 2 {
		t.Fatalf("claim2 = %+v ok=%v err=%v", claim2, ok, err)
	}
	if err := s.FinishTask(ctx, "att-exp", "worker-1", claim1.Lease.Epoch,
		api.Completion{Status: "failed", Error: "stale"}, reclaimAt.Add(time.Second)); !errors.Is(err, api.ErrLeaseLost) {
		t.Fatalf("stale finish err = %v, want ErrLeaseLost", err)
	}
	attempts, err := s.ListAttempts(ctx, "att-exp")
	if err != nil || len(attempts) != 2 {
		t.Fatalf("attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].AttemptNo != 1 || attempts[0].WorkerID != "worker-1" || attempts[0].LeaseEpoch != 2 ||
		attempts[0].Status != "released" || attempts[0].ErrorCode != "lease_expired" ||
		attempts[0].ErrorMessage != "execution lease expired" ||
		!attempts[0].StartedAt.Equal(base) || !attempts[0].FinishedAt.Equal(reclaimAt) {
		t.Fatalf("attempt[0] = %+v", attempts[0])
	}
	if attempts[1].AttemptNo != 2 || attempts[1].WorkerID != "worker-2" || attempts[1].LeaseEpoch != 3 ||
		attempts[1].Status != "running" || !attempts[1].StartedAt.Equal(reclaimAt) || !attempts[1].FinishedAt.IsZero() {
		t.Fatalf("attempt[1] = %+v", attempts[1])
	}
}
