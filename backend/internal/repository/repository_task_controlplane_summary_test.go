package repository

import (
	"fmt"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestTasksForControlOwnerIDsFencesOwner(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	now := time.Now().UTC()
	rows := []model.Task{
		{ID: "task-a1", UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-a2", UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
		{ID: "task-b1", UserID: "user-b", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now},
	}
	if err := db.Create(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got, err := repo.TasksForControlOwnerIDs("user", "user-a", []string{"task-a1", "task-a2", "task-b1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("rows = %+v, want 2", got)
	}
	for _, row := range got {
		if row.UserID != "user-a" {
			t.Fatalf("cross-owner row leaked: %+v", row)
		}
	}
}

func TestTasksForControlOwnerIDsEmptyAndBlankInputs(t *testing.T) {
	repo, _ := controlPlaneTestRepo(t)
	got, err := repo.TasksForControlOwnerIDs("user", "user-a", nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty ids = %+v, %v", got, err)
	}
	got, err = repo.TasksForControlOwnerIDs("user", "user-a", []string{" ", ""})
	if err != nil || len(got) != 0 {
		t.Fatalf("blank ids = %+v, %v", got, err)
	}
	got, err = repo.TasksForControlOwnerIDs("", "", []string{"task-a1"})
	if err != nil || len(got) != 0 {
		t.Fatalf("empty owner = %+v, %v", got, err)
	}
}

func TestTasksForControlOwnerIDsCapsBatch(t *testing.T) {
	repo, db := controlPlaneTestRepo(t)
	ids := make([]string, 0, maxControlOwnerIDBatch+10)
	rows := make([]model.Task, 0, maxControlOwnerIDBatch+10)
	now := time.Now().UTC()
	for index := 0; index < maxControlOwnerIDBatch+10; index++ {
		id := fmt.Sprintf("task-%d", index)
		ids = append(ids, id)
		rows = append(rows, model.Task{ID: id, UserID: "user-a", OwnerKind: "user", Status: model.TaskStatusQueued, CreatedAt: now})
	}
	if err := db.CreateInBatches(&rows, 100).Error; err != nil {
		t.Fatal(err)
	}
	got, err := repo.TasksForControlOwnerIDs("user", "user-a", ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) > maxControlOwnerIDBatch {
		t.Fatalf("batch cap exceeded: %d", len(got))
	}
}
