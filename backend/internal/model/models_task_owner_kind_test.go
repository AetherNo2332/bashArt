package model

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func ownerKindTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&Task{}); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestTaskBeforeCreateStampsUserOwnerKind(t *testing.T) {
	db := ownerKindTestDB(t)
	if err := db.Create(&Task{ID: "task-default", UserID: "user-a", Status: TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	var stored Task
	if err := db.First(&stored, "id = ?", "task-default").Error; err != nil {
		t.Fatal(err)
	}
	if stored.OwnerKind != "user" {
		t.Fatalf("owner_kind = %q, want user", stored.OwnerKind)
	}
}

func TestTaskBeforeCreateKeepsExplicitOwnerKind(t *testing.T) {
	db := ownerKindTestDB(t)
	if err := db.Create(&Task{ID: "task-explicit", UserID: "user-a", OwnerKind: "team", Status: TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	var stored Task
	if err := db.First(&stored, "id = ?", "task-explicit").Error; err != nil {
		t.Fatal(err)
	}
	if stored.OwnerKind != "team" {
		t.Fatalf("explicit owner_kind overwritten: %q", stored.OwnerKind)
	}
}

func TestTaskBeforeCreateDoesNotDefaultWithoutUserID(t *testing.T) {
	db := ownerKindTestDB(t)
	if err := db.Create(&Task{ID: "task-orphan", Status: TaskStatusQueued}).Error; err != nil {
		t.Fatal(err)
	}
	var stored Task
	if err := db.First(&stored, "id = ?", "task-orphan").Error; err != nil {
		t.Fatal(err)
	}
	if stored.OwnerKind != "" {
		t.Fatalf("owner_kind without user_id = %q, want empty", stored.OwnerKind)
	}
}
