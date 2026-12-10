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

func TestClaimNextControlTaskSkipsRowsWithoutCompleteBinding(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	now := time.Now().UTC()
	legacy := &model.Task{ID: "legacy", UserID: "user-a", Status: model.TaskStatusQueued, CreatedAt: now}
	if err := db.Create(legacy).Error; err != nil {
		t.Fatal(err)
	}
	incompleteTask := &model.Task{ID: "incomplete", UserID: "user-a", Status: model.TaskStatusQueued, CreatedAt: now.Add(time.Second)}
	if err := db.Create(incompleteTask).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.TaskControlBinding{
		TaskID: "incomplete", OwnerKind: "user", OwnerID: "user-a", TargetKind: "canvas", TargetID: "canvas-a",
		ConsumerKind: "canvas", Epoch: 0, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	record, err := repo.ClaimNextControlTask("worker-1", []string{"canvas"}, time.Minute)
	if err != nil || record != nil {
		t.Fatalf("claim without complete binding = %+v %v, want nil nil", record, err)
	}
	for _, id := range []string{"legacy", "incomplete"} {
		var task model.Task
		if err := db.First(&task, "id = ?", id).Error; err != nil {
			t.Fatal(err)
		}
		if task.Status != model.TaskStatusQueued || task.LeaseOwner != "" {
			t.Fatalf("skipped row was mutated: %+v", task)
		}
	}
}

func TestClaimNextControlTaskMixedQueueSkipsLegacyRows(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	now := time.Now().UTC()
	if err := db.Create(&model.Task{ID: "legacy", UserID: "user-a", Status: model.TaskStatusQueued, CreatedAt: now}).Error; err != nil {
		t.Fatal(err)
	}
	task, binding, idempotency := controlPlaneTestRows()
	task.ID, binding.TaskID, idempotency.TaskID = "control", "control", "control"
	task.CreatedAt, task.UpdatedAt = now.Add(time.Second), now.Add(time.Second)
	binding.CreatedAt, binding.UpdatedAt = now.Add(time.Second), now.Add(time.Second)
	if _, _, err := repo.SubmitTaskControlPlane(task, binding, idempotency, "fp-control", func() (TaskControlGrant, error) {
		return controlPlaneTestGrant(), nil
	}); err != nil {
		t.Fatal(err)
	}
	record, err := repo.ClaimNextControlTask("worker-1", []string{"canvas"}, time.Minute)
	if err != nil || record == nil || record.Task.ID != "control" {
		t.Fatalf("mixed queue claim = %+v %v", record, err)
	}
	var legacy model.Task
	if err := db.First(&legacy, "id = ?", "legacy").Error; err != nil {
		t.Fatal(err)
	}
	if legacy.Status != model.TaskStatusQueued || legacy.LeaseOwner != "" {
		t.Fatalf("legacy row was claimed: %+v", legacy)
	}
}

func TestClaimNextControlTaskFiltersConsumers(t *testing.T) {
	repo, _ := controlPlaneTestRepo(t)
	canvasTask, canvasBinding, canvasIdempotency := controlPlaneTestRows()
	if _, _, err := repo.SubmitTaskControlPlane(canvasTask, canvasBinding, canvasIdempotency, "fp-canvas", func() (TaskControlGrant, error) {
		return controlPlaneTestGrant(), nil
	}); err != nil {
		t.Fatal(err)
	}
	ecommerceTask, ecommerceBinding, ecommerceIdempotency := controlPlaneTestRows()
	ecommerceTask.ID, ecommerceBinding.TaskID, ecommerceIdempotency.TaskID = "task-2", "task-2", "task-2"
	ecommerceIdempotency.ID = "idem-2"
	ecommerceBinding.IdempotencyKeyHash, ecommerceIdempotency.KeyHash = "hash-2", "hash-2"
	ecommerceTask.ConsumerKind, ecommerceBinding.ConsumerKind = "ecommerce", "ecommerce"
	ecommerceTask.CreatedAt = ecommerceTask.CreatedAt.Add(time.Second)
	ecommerceBinding.CreatedAt = ecommerceBinding.CreatedAt.Add(time.Second)
	if _, _, err := repo.SubmitTaskControlPlane(ecommerceTask, ecommerceBinding, ecommerceIdempotency, "fp-ecommerce", func() (TaskControlGrant, error) {
		return controlPlaneTestGrant(), nil
	}); err != nil {
		t.Fatal(err)
	}
	record, err := repo.ClaimNextControlTask("worker-1", []string{"ecommerce"}, time.Minute)
	if err != nil || record == nil || record.Task.ID != "task-2" {
		t.Fatalf("ecommerce claim = %+v %v", record, err)
	}
	record, err = repo.ClaimNextControlTask("worker-1", []string{"canvas"}, time.Minute)
	if err != nil || record == nil || record.Task.ID != "task-1" {
		t.Fatalf("canvas claim = %+v %v", record, err)
	}
	if _, err := repo.ClaimNextControlTask("worker-1", nil, time.Minute); !errors.Is(err, ErrTaskControlConsumersRequired) {
		t.Fatalf("empty consumer claim = %v, want ErrTaskControlConsumersRequired", err)
	}
}

func TestClaimNextControlTaskSkipsExpiredOrCapabilitylessBindings(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	now := time.Now().UTC()
	cases := []struct {
		id      string
		binding model.TaskControlBinding
	}{
		{
			id: "expired",
			binding: model.TaskControlBinding{
				TaskID: "expired", OwnerKind: "user", OwnerID: "user-a", TargetKind: "canvas", TargetID: "canvas-a",
				ConsumerKind: "canvas", GrantID: "grant-1", CapabilitiesJSON: `["read","write"]`, Epoch: 1,
				GrantExpiresAt: now.Add(-time.Minute), CreatedAt: now, UpdatedAt: now,
			},
		},
		{
			id: "no-capabilities",
			binding: model.TaskControlBinding{
				TaskID: "no-capabilities", OwnerKind: "user", OwnerID: "user-a", TargetKind: "canvas", TargetID: "canvas-a",
				ConsumerKind: "canvas", GrantID: "grant-1", Epoch: 1,
				GrantExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now,
			},
		},
	}
	for index, testCase := range cases {
		task := &model.Task{ID: testCase.id, UserID: "user-a", Status: model.TaskStatusQueued, CreatedAt: now.Add(time.Duration(index))}
		if err := db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&testCase.binding).Error; err != nil {
			t.Fatal(err)
		}
	}
	record, err := repo.ClaimNextControlTask("worker-1", []string{"canvas"}, time.Minute)
	if err != nil || record != nil {
		t.Fatalf("claim with broken bindings = %+v %v, want nil nil", record, err)
	}
	for _, testCase := range cases {
		var task model.Task
		if err := db.First(&task, "id = ?", testCase.id).Error; err != nil {
			t.Fatal(err)
		}
		if task.Status != model.TaskStatusQueued || task.LeaseOwner != "" {
			t.Fatalf("broken binding row was claimed: %+v", task)
		}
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
	record, err := repo.ClaimNextControlTask("worker-1", []string{"canvas"}, time.Minute)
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
