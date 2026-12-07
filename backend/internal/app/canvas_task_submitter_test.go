package app

import (
	"context"
	"errors"
	"testing"

	"yingce/backend/internal/authz"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
	tasks "yingce/backend/internal/task/canvasbinding"
	canvasadapter "yingce/backend/internal/taskadapters/canvas"
)

// canvasControlFixture wires the real control plane to the canvas submitter, so
// the binding tests exercise the same target authorizer, grant minting, and
// verifyGrant path as production instead of a permissive stub.
func canvasControlFixture(t *testing.T) *platformImageFixture {
	t.Helper()
	f := newPlatformImageFixture(t)
	f.svc.canvasCommandMode = true
	authorizer, err := canvasadapter.NewAuthorizer(canvasadapter.AuthorizerOptions{Repository: f.svc.repo})
	if err != nil {
		t.Fatal(err)
	}
	targets := authz.NewRegistry()
	if err := targets.RegisterTarget(canvasadapter.KindCanvas, authorizer); err != nil {
		t.Fatal(err)
	}
	control, err := taskmod.NewControlService(taskmod.ControlOptions{Repository: f.svc.repo, Targets: targets})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.SetTaskControl(control)
	return f
}

func canvasSubmitPrincipal(t *testing.T, svc *Service, userID string) identity.Principal {
	t.Helper()
	principal, err := svc.TaskPrincipal(userID)
	if err != nil {
		t.Fatal(err)
	}
	return withLegacyCanvasScopes(principal)
}

func canvasSubmitRequest(f *platformImageFixture, canvasID string) tasks.TaskRequest {
	return tasks.TaskRequest{
		Mode: "image", Type: "canvas_image", Prompt: "画布任务控制面绑定",
		CanvasID: canvasID,
		Input: map[string]any{
			"mode": "image", "prompt": "画布任务控制面绑定",
			"config": map[string]any{"channelId": f.channelID, "model": f.modelKey, "size": "1024x1024"},
		},
	}
}

func canvasTestCanvas(t *testing.T, f *platformImageFixture, canvasID, ownerID string) {
	t.Helper()
	if err := f.db.Create(&model.CanvasProject{ID: canvasID, UserID: ownerID, Revision: 1}).Error; err != nil {
		t.Fatal(err)
	}
}

func canvasRowCount(t *testing.T, f *platformImageFixture, value any) int64 {
	t.Helper()
	var count int64
	if err := f.db.Model(value).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func commitPreparedCanvasTask(t *testing.T, f *platformImageFixture, prepared tasks.PreparedTask) error {
	t.Helper()
	return f.svc.repo.Transaction(func(tx *repository.Repository) error {
		return f.svc.CanvasTaskSubmitter().Commit(context.Background(), tx, prepared)
	})
}

func TestCanvasTaskSubmitterWritesControlBindingInSameTransaction(t *testing.T) {
	f := canvasControlFixture(t)
	canvasTestCanvas(t, f, "canvas-a", "user-a")
	submitter := f.svc.CanvasTaskSubmitter()
	prepared, err := submitter.Prepare(context.Background(), canvasSubmitPrincipal(t, f.svc, "user-a"), canvasSubmitRequest(f, "canvas-a"))
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	binding := prepared.ControlBinding
	if binding == nil {
		t.Fatal("canvas submission prepared without a control binding")
	}
	if binding.TaskID != prepared.Task.ID || binding.TargetKind != "canvas" || binding.TargetID != "canvas-a" ||
		binding.ConsumerKind != "canvas" || binding.OwnerKind != string(identity.OwnerUser) ||
		binding.OwnerID != "user-a" || binding.GrantID == "" {
		t.Fatalf("binding = %+v", binding)
	}
	prepared.Task.ProjectID, prepared.Task.CanvasID = "canvas-a", "canvas-a"
	if err = commitPreparedCanvasTask(t, f, prepared); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if got := canvasRowCount(t, f, &model.Task{}); got != 1 {
		t.Fatalf("tasks = %d, want 1", got)
	}
	if got := canvasRowCount(t, f, &model.TaskControlBinding{}); got != 1 {
		t.Fatalf("task_control_bindings = %d, want 1", got)
	}
	stored, err := f.svc.repo.TaskControlBindingForTask(prepared.Task.ID)
	if err != nil || stored.TargetID != "canvas-a" || stored.ConsumerKind != "canvas" || stored.GrantID != binding.GrantID {
		t.Fatalf("stored binding = %+v, %v", stored, err)
	}
}

func TestCanvasTaskSubmitterRejectsCrossAccountCanvasTarget(t *testing.T) {
	f := canvasControlFixture(t)
	canvasTestCanvas(t, f, "canvas-a", "user-a")
	prepared, err := f.svc.CanvasTaskSubmitter().Prepare(context.Background(), canvasSubmitPrincipal(t, f.svc, "user-b"), canvasSubmitRequest(f, "canvas-a"))
	if err == nil {
		t.Fatal("cross-account canvas target was authorized")
	}
	if !errors.Is(err, taskmod.ErrTargetUnauthorized) {
		t.Fatalf("Prepare error = %v, want ErrTargetUnauthorized", err)
	}
	if prepared.Task.ID != "" {
		t.Fatalf("rejected submission returned a task: %+v", prepared.Task)
	}
	if got := canvasRowCount(t, f, &model.Task{}); got != 0 {
		t.Fatalf("tasks = %d after rejected submission, want 0", got)
	}
	if got := canvasRowCount(t, f, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("task_control_bindings = %d after rejected submission, want 0", got)
	}
}

func TestCanvasTaskCommitRollsBackTaskWhenBindingInsertFails(t *testing.T) {
	f := canvasControlFixture(t)
	canvasTestCanvas(t, f, "canvas-a", "user-a")
	submitter := f.svc.CanvasTaskSubmitter()
	prepared, err := submitter.Prepare(context.Background(), canvasSubmitPrincipal(t, f.svc, "user-a"), canvasSubmitRequest(f, "canvas-a"))
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	// A binding row that already owns this task ID makes the insert fail after
	// the task insert, proving both writes share one transaction.
	conflict := model.TaskControlBinding{TaskID: prepared.Task.ID, OwnerKind: string(identity.OwnerUser), OwnerID: "user-a"}
	if err = f.db.Create(&conflict).Error; err != nil {
		t.Fatal(err)
	}
	prepared.Task.ProjectID, prepared.Task.CanvasID = "canvas-a", "canvas-a"
	if err = commitPreparedCanvasTask(t, f, prepared); err == nil {
		t.Fatal("binding conflict did not fail the commit")
	}
	if got := canvasRowCount(t, f, &model.Task{}); got != 0 {
		t.Fatalf("tasks = %d after rollback, want 0", got)
	}
	if got := canvasRowCount(t, f, &model.TaskControlBinding{}); got != 1 {
		t.Fatalf("task_control_bindings = %d after rollback, want the pre-existing row only", got)
	}
}

func TestCanvasTaskSubmitterLegacySubmissionWritesNoBinding(t *testing.T) {
	f := newPlatformImageFixture(t)
	f.svc.canvasCommandMode = true
	submitter := f.svc.CanvasTaskSubmitter()
	prepared, err := submitter.Prepare(context.Background(), canvasSubmitPrincipal(t, f.svc, "user-a"), canvasSubmitRequest(f, ""))
	if err != nil {
		t.Fatalf("legacy Prepare: %v", err)
	}
	if prepared.ControlBinding != nil {
		t.Fatalf("legacy submission fabricated a control binding: %+v", prepared.ControlBinding)
	}
	prepared.Task.ProjectID, prepared.Task.CanvasID = "legacy-canvas", "legacy-canvas"
	if err = commitPreparedCanvasTask(t, f, prepared); err != nil {
		t.Fatalf("legacy Commit: %v", err)
	}
	if got := canvasRowCount(t, f, &model.Task{}); got != 1 {
		t.Fatalf("tasks = %d, want 1", got)
	}
	if got := canvasRowCount(t, f, &model.TaskControlBinding{}); got != 0 {
		t.Fatalf("task_control_bindings = %d for a legacy submission, want 0", got)
	}
	// A declared canvas target without a wired grantor must fail closed instead
	// of committing an unbound canvas task.
	if _, err = submitter.Prepare(context.Background(), canvasSubmitPrincipal(t, f.svc, "user-a"), canvasSubmitRequest(f, "canvas-a")); !errors.Is(err, errTaskControlUnavailable) {
		t.Fatalf("targeted submission without grantor = %v, want errTaskControlUnavailable", err)
	}
	if got := canvasRowCount(t, f, &model.Task{}); got != 1 {
		t.Fatalf("tasks = %d after fail-closed prepare, want 1", got)
	}
}
