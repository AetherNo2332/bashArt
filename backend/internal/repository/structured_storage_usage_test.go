package repository

import (
	"errors"
	"path/filepath"
	"testing"

	"yingce/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestUserStructuredStorageUsage(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "quota.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	// History tables are deliberately absent: canvas quota must not read them.
	if err := db.AutoMigrate(&model.Asset{}); err != nil {
		t.Fatal(err)
	}
	migrateCanvasTruthTables(t, db)
	repo := New(db)
	assetPayload := `{"title":"素材 🎬"}`
	canvasDoc := map[string]any{"title": "画布", "nodes": []any{}}
	assets := []model.Asset{
		{ID: "asset", UserID: "owner", PayloadJSON: assetPayload},
		{ID: "empty", UserID: "owner"},
		{ID: "null", UserID: "owner"},
		{ID: "foreign-asset", UserID: "other", PayloadJSON: assetPayload},
	}
	if err := db.Create(&assets).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Asset{}).Where("id = ?", "null").UpdateColumn("payload_json", nil).Error; err != nil {
		t.Fatal(err)
	}
	seedCanvasTestDoc(t, repo, &model.CanvasProject{ID: "canvas", UserID: "owner"}, `{"title":"画布","nodes":[]}`)
	seedCanvasTestDoc(t, repo, &model.CanvasProject{ID: "foreign-canvas", UserID: "other"}, `{"title":"画布","nodes":[]}`)
	var canvasBytes int64
	if err := db.Raw(`SELECT COALESCE(SUM(length(CAST(COALESCE(cf.value_json, '') AS BLOB))), 0) FROM canvas_fields cf JOIN canvas_document_epoches ce ON ce.canvas_id = cf.canvas_id AND ce.epoch = cf.epoch WHERE ce.owner_id = ? AND cf.deleted = false AND ce.deleted = false`, "owner").Scan(&canvasBytes).Error; err != nil {
		t.Fatal(err)
	}
	if canvasBytes <= 0 {
		t.Fatalf("expected non-zero canvas field bytes, got %d", canvasBytes)
	}
	_ = canvasDoc
	want := UserStorageUsage{AssetCount: 3, AssetBytes: int64(len(assetPayload)), CanvasCount: 1, CanvasBytes: canvasBytes}
	assertUsage := func(repo *Repository, userID string, expected UserStorageUsage) {
		t.Helper()
		got, err := repo.UserStructuredStorageUsage(userID)
		if err != nil {
			t.Fatal(err)
		}
		if got != expected {
			t.Fatalf("usage for %s = %+v, want %+v", userID, got, expected)
		}
	}
	assertUsage(repo, "owner", want)
	assertUsage(repo, "missing", UserStorageUsage{})
	assertUsage(repo, "other", UserStorageUsage{AssetCount: 1, AssetBytes: int64(len(assetPayload)), CanvasCount: 1, CanvasBytes: canvasBytes})

	rollback := errors.New("rollback quota probe")
	err = repo.Transaction(func(tx *Repository) error {
		project := model.CanvasProject{ID: "uncommitted", UserID: "owner"}
		seedCanvasTestDoc(t, tx, &project, `{"title":"画布","nodes":[]}`)
		inside := want
		inside.CanvasCount++
		inside.CanvasBytes += canvasBytes
		assertUsage(tx, "owner", inside)
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("transaction error = %v", err)
	}
	assertUsage(repo, "owner", want)
	if err := db.Migrator().DropTable(&model.Asset{}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UserStructuredStorageUsage("owner"); err == nil {
		t.Fatal("database error must not become zero usage")
	}
}
