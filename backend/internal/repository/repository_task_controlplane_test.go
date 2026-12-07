package repository

import (
	"errors"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"yingce/backend/internal/model"
)

func controlPlaneTestRepo(t *testing.T) (*Repository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskControlBinding{}, &model.TaskIdempotency{}); err != nil {
		t.Fatal(err)
	}
	return New(db), db
}

func controlPlaneTestGrant() TaskControlGrant {
	return TaskControlGrant{
		ID: "grant-1", Subject: "user:user-a", CapabilitiesJSON: `["read","write"]`,
		Epoch: 3, ExpiresAt: time.Now().Add(time.Hour),
	}
}

func controlPlaneTestRows() (*model.Task, *model.TaskControlBinding, *model.TaskIdempotency) {
	now := time.Now().UTC()
	task := &model.Task{
		ID: "task-1", UserID: "user-a", OwnerKind: "user", TargetKind: "canvas", TargetID: "canvas-a",
		ConsumerKind: "canvas", Type: "canvas_text", Status: model.TaskStatusQueued, CreatedAt: now, UpdatedAt: now,
	}
	binding := &model.TaskControlBinding{
		TaskID: "task-1", OwnerKind: "user", OwnerID: "user-a", TargetKind: "canvas", TargetID: "canvas-a",
		ConsumerKind: "canvas", IdempotencyKeyHash: "hash-1", CreatedAt: now, UpdatedAt: now,
	}
	idempotency := &model.TaskIdempotency{
		ID: "idem-1", KeyHash: "hash-1", Fingerprint: "fp-1", TaskID: "task-1",
		OwnerKind: "user", OwnerID: "user-a", ConsumerKind: "canvas", TargetKind: "canvas", TargetID: "canvas-a",
		Actor: "user:user-a", ClientID: "client-1", OperationID: "op-1", CreatedAt: now,
	}
	return task, binding, idempotency
}

func TestSubmitTaskControlPlaneRollsBackOnAuthorizationFailure(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	task, binding, idempotency := controlPlaneTestRows()
	_, _, err := repo.SubmitTaskControlPlane(task, binding, idempotency, "fp-1", func() (TaskControlGrant, error) {
		return TaskControlGrant{}, errors.New("denied")
	})
	if err == nil {
		t.Fatal("unauthorized submission succeeded")
	}
	for _, table := range []any{&model.Task{}, &model.TaskControlBinding{}, &model.TaskIdempotency{}} {
		var count int64
		if err := db.Model(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("rollback left %T: count=%d err=%v", table, count, err)
		}
	}
}

func TestSubmitTaskControlPlaneReplayAndFingerprint(t *testing.T) {
	repo, _ := controlPlaneTestRepo(t)
	task, binding, idempotency := controlPlaneTestRows()
	_, replayed, err := repo.SubmitTaskControlPlane(task, binding, idempotency, "fp-1", func() (TaskControlGrant, error) {
		return controlPlaneTestGrant(), nil
	})
	if err != nil || replayed {
		t.Fatalf("first submit = replayed:%v err:%v", replayed, err)
	}
	second, secondBinding, secondIdem := controlPlaneTestRows()
	second.ID, secondBinding.TaskID, secondIdem.TaskID = "task-2", "task-2", "task-2"
	taskID, replayed, err := repo.SubmitTaskControlPlane(second, secondBinding, secondIdem, "fp-1", func() (TaskControlGrant, error) {
		t.Fatal("replay must not re-authorize")
		return TaskControlGrant{}, nil
	})
	if err != nil || !replayed || taskID != "task-1" {
		t.Fatalf("replay = task:%s replayed:%v err:%v", taskID, replayed, err)
	}
	third, thirdBinding, thirdIdem := controlPlaneTestRows()
	third.ID, thirdBinding.TaskID, thirdIdem.TaskID = "task-3", "task-3", "task-3"
	if _, _, err := repo.SubmitTaskControlPlane(third, thirdBinding, thirdIdem, "fp-different", func() (TaskControlGrant, error) {
		return controlPlaneTestGrant(), nil
	}); !errors.Is(err, ErrTaskControlFingerprintMismatch) {
		t.Fatalf("fingerprint mismatch = %v", err)
	}
}

func TestClaimNextControlTaskFailsClosedWithoutBinding(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	if err := db.Create(&model.Task{ID: "legacy", UserID: "user-a", Status: model.TaskStatusQueued, CreatedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ClaimNextControlTask("worker-1", time.Minute); !errors.Is(err, ErrTaskControlBindingMissing) {
		t.Fatalf("legacy claim = %v, want ErrTaskControlBindingMissing", err)
	}
	var task model.Task
	if err := db.First(&task, "id = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if task.Status != model.TaskStatusQueued || task.LeaseOwner != "" {
		t.Fatalf("failed claim mutated task: %+v", task)
	}
}

func TestTaskForControlLeaseRejectsMismatch(t *testing.T) {
	repo, _ := controlPlaneTestRepo(t)
	task, binding, idempotency := controlPlaneTestRows()
	if _, _, err := repo.SubmitTaskControlPlane(task, binding, idempotency, "fp-1", func() (TaskControlGrant, error) {
		return controlPlaneTestGrant(), nil
	}); err != nil {
		t.Fatal(err)
	}
	record, err := repo.ClaimNextControlTask("worker-1", time.Minute)
	if err != nil || record == nil {
		t.Fatalf("claim = %+v %v", record, err)
	}
	if _, err := repo.TaskForControlLease("user", "user-a", "task-1", "canvas", "canvas-a", 3, "worker-1", time.Now()); err != nil {
		t.Fatalf("valid lease read failed: %v", err)
	}
	if _, err := repo.TaskForControlLease("user", "user-b", "task-1", "canvas", "canvas-a", 3, "worker-1", time.Now()); err == nil {
		t.Fatal("owner mismatch lease read succeeded")
	}
	if _, err := repo.TaskForControlLease("user", "user-a", "task-1", "canvas", "canvas-a", 4, "worker-1", time.Now()); err == nil {
		t.Fatal("epoch mismatch lease read succeeded")
	}
}
