package platform

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newPolicySnapshotService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	return New(repository.New(db), nil, nil), db
}

func TestPolicySnapshotFreshReadsBothKeys(t *testing.T) {
	svc, db := newPolicySnapshotService(t)
	if err := db.Create(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"shortDramaEnabled":false}`}).Error; err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.Snapshot(context.Background(), SnapshotFresh)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Mode != SnapshotFresh || snapshot.ReadAt.IsZero() {
		t.Fatalf("snapshot meta = %+v", snapshot)
	}
	if snapshot.Features.ShortDramaEnabled {
		t.Fatal("fresh snapshot ignored persisted feature row")
	}
	if snapshot.Runtime.Task.ActiveTaskLimit == 0 {
		t.Fatalf("runtime policy not loaded: %+v", snapshot.Runtime.Task)
	}
}

func TestPolicySnapshotCachedIsExplicit(t *testing.T) {
	svc, _ := newPolicySnapshotService(t)
	snapshot, err := svc.Snapshot(context.Background(), SnapshotCached)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Mode != SnapshotCached {
		t.Fatalf("mode = %q", snapshot.Mode)
	}
}

func TestPolicyWritesInvalidateCachedSnapshot(t *testing.T) {
	svc, _ := newPolicySnapshotService(t)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	ctx := context.Background()
	if _, err := svc.Snapshot(ctx, SnapshotCached); err != nil {
		t.Fatal(err)
	}
	value := DefaultFeatureAvailability()
	value.ShortDramaEnabled = false
	if _, err := svc.UpdateFeatureAvailability(admin, value); err != nil {
		t.Fatal(err)
	}
	snapshot, err := svc.Snapshot(ctx, SnapshotCached)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Features.ShortDramaEnabled {
		t.Fatal("cached snapshot served the pre-write feature value")
	}
}

func TestPolicySnapshotContextRoundTrip(t *testing.T) {
	want := PolicySnapshot{Mode: SnapshotFresh, ReadAt: time.Now()}
	got, ok := PolicySnapshotFrom(WithPolicySnapshot(context.Background(), want))
	if !ok || got.Mode != want.Mode {
		t.Fatalf("snapshot = %+v, ok=%v", got, ok)
	}
	if _, ok := PolicySnapshotFrom(context.Background()); ok {
		t.Fatal("empty context returned a snapshot")
	}
}
