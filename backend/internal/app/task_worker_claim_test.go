package app

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// claimSourceRuntime implements both the worker delivery surface and the
// optional control-plane claim source, so claimNextTask must prefer it.
type claimSourceRuntime struct {
	claim taskmod.ClaimedWorkerTask
	err   error
	calls int
}

func (r *claimSourceRuntime) ClaimWorkerTask(_ context.Context, _ string, _ time.Duration) (taskmod.ClaimedWorkerTask, error) {
	r.calls++
	return r.claim, r.err
}

func (r *claimSourceRuntime) TaskForExecution(_ context.Context, _ taskmod.ExecutionLease) (taskmod.ExecutionTask, error) {
	return taskmod.ExecutionTask{}, taskmod.ErrLeaseNotHeld
}

func (r *claimSourceRuntime) Route(_ context.Context, _ taskmod.ExecutionLease, _ taskmod.ResultEnvelope) error {
	return taskmod.ErrSinkRouterUnavailable
}

func TestClaimNextTaskUsesControlSourceWhenWired(t *testing.T) {
	runtime := &claimSourceRuntime{claim: taskmod.ClaimedWorkerTask{
		Task: &model.Task{ID: "control-task", LeaseOwner: "worker-1"}, Controlled: true,
	}}
	coordinator := newTaskWorkerCoordinator(&Service{taskWorkerDelivery: runtime})
	claimed, err := coordinator.claimNextTask(context.Background(), "legacy-owner")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if runtime.calls != 1 || !claimed.Controlled || claimed.Task == nil || claimed.Task.ID != "control-task" {
		t.Fatalf("claimed = %#v, calls = %d", claimed, runtime.calls)
	}
}

func TestClaimNextTaskKeepsLegacyQueueWithoutSource(t *testing.T) {
	db := newSQLiteTestDB(t)
	if err := db.AutoMigrate(&model.Task{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	if err := db.Create(&model.Task{ID: "legacy-task", UserID: "user", Type: "canvas_text", Status: model.TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	coordinator := newTaskWorkerCoordinator(&Service{repo: repo})
	claimed, err := coordinator.claimNextTask(context.Background(), "legacy-owner")
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed.Controlled || claimed.Task == nil || claimed.Task.ID != "legacy-task" {
		t.Fatalf("claimed = %#v", claimed)
	}
	if claimed.Task.LeaseOwner != "legacy-owner" {
		t.Fatalf("lease owner = %q", claimed.Task.LeaseOwner)
	}
}
