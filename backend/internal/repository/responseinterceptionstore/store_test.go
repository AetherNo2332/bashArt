package responseinterceptionstore

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings/responseinterception"
	"yingce/backend/internal/repository"
)

func openTestStore(t *testing.T) Store {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "settings.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	return New(repository.New(db))
}

func isUnavailable(err error) bool {
	var appErr *kernel.AppError
	return errors.As(err, &appErr) && appErr.Status == 503 && appErr.Message == responseinterception.UnavailableMessage
}

func TestNilRepositoryReportsUnavailable(t *testing.T) {
	store := New(nil)
	if record, err := store.Load(); record != nil || !isUnavailable(err) {
		t.Fatalf("Load() = %#v, %v; want nil, 503 unavailable", record, err)
	}
	if err := store.Save(responseinterception.Record{ValueJSON: "{}"}); !isUnavailable(err) {
		t.Fatalf("Save() = %v; want 503 unavailable", err)
	}
}

func TestLoadMissingSettingReturnsNil(t *testing.T) {
	record, err := openTestStore(t).Load()
	if err != nil || record != nil {
		t.Fatalf("Load() = %#v, %v; want nil, nil", record, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	store := openTestStore(t)
	want := responseinterception.Record{
		ValueJSON: `{"enabled":true,"rules":[]}`,
		UpdatedBy: "admin-1",
		CreatedAt: time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC),
	}
	if err := store.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load()
	if err != nil || got == nil {
		t.Fatalf("Load() = %#v, %v", got, err)
	}
	if got.ValueJSON != want.ValueJSON || got.UpdatedBy != want.UpdatedBy || !got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("Load() = %#v; want %#v", got, want)
	}
}
