package materializer

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// TestMediaOutputMetadataMatchesCanvasContract pins the node metadata the
// browser reads after a media result is written back.
func TestMediaOutputMetadataMatchesCanvasContract(t *testing.T) {
	for _, mode := range []string{"image", "video", "audio"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			snap, _ := f.commands.ReadSnapshot(context.Background(), f.principal, f.request.Command.CanvasID)
			node := findNode(snap.Document, "target")
			node["type"] = mode
			metadata(node)["unknownFixture"] = "preserved"
			raw, _ := json.Marshal(snap.Document)
			f.db.Model(&model.CanvasProject{}).Where("id = ?", snap.CanvasID).Update("payload_json", string(raw))
			if err := f.repo.ReplaceCanvasFieldSource(f.principal.OwnerID, snap.CanvasID, snap.Document); err != nil {
				t.Fatal(err)
			}
			f.request.Task.Mode = mode
			h, err := f.service.Submit(context.Background(), f.principal, f.request)
			if err != nil {
				t.Fatal(err)
			}
			resource := model.Resource{ID: "media-fixture", UserID: f.principal.OwnerID, Kind: mode, Status: model.ResourceStatusReady, MimeType: mode + "/fixture", Size: 1024, Width: 1920, Height: 1080, DurationMs: 2300}
			if err = f.db.Create(&resource).Error; err != nil {
				t.Fatal(err)
			}
			result := fmt.Sprintf(`{"%s":{"storageKey":"resource:media-fixture","dataUrl":"/api/resources/media-fixture/file","hasAudio":true}}`, mode)
			if mode == "image" {
				result = `{"images":[{"storageKey":"resource:media-fixture","dataUrl":"/api/resources/media-fixture/file"}]}`
			}
			f.db.Model(&model.Task{}).Where("id = ?", h.TaskID).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": result})
			f.repo.EnqueueCanvasMaterialization(h.TaskID)
			if err = f.engine.Materialize(context.Background(), h.TaskID); err != nil {
				t.Fatal(err)
			}
			snap, _ = f.commands.ReadSnapshot(context.Background(), f.principal, snap.CanvasID)
			m := metadata(findNode(snap.Document, "target"))
			if m["status"] != "success" || m["storageKey"] != "resource:media-fixture" || numeric(m["bytes"]) != 1024 || m["mimeType"] != mode+"/fixture" || m["unknownFixture"] != "preserved" {
				t.Fatalf("metadata mismatch: %+v", m)
			}
		})
	}
}

// TestReopenedSQLiteOnlyAppliesSavedOutput proves the crash window between
// durable output registration and the canvas write: a reopened process applies
// the saved output and never regenerates it.
func TestReopenedSQLiteOnlyAppliesSavedOutput(t *testing.T) {
	f := newFixture(t)
	h, err := f.service.Submit(context.Background(), f.principal, f.request)
	if err != nil {
		t.Fatal(err)
	}
	f.db.Model(&model.Task{}).Where("id = ?", h.TaskID).Updates(map[string]any{"status": model.TaskStatusSucceeded, "result_json": `{"text":"saved before crash"}`})
	if err = f.repo.EnqueueCanvasMaterialization(h.TaskID); err != nil {
		t.Fatal(err)
	}
	outputs, err := materializeOutputs(context.Background(), f.repo, Options{}, model.Task{ID: h.TaskID, UserID: f.principal.OwnerID, Status: model.TaskStatusSucceeded, ResultJSON: `{"text":"saved before crash"}`})
	if err != nil || len(outputs) != 1 {
		t.Fatal(err)
	}
	var paths []struct{ Name, File string }
	if err = f.db.Raw("PRAGMA database_list").Scan(&paths).Error; err != nil {
		t.Fatal(err)
	}
	var path string
	for _, entry := range paths {
		if entry.Name == "main" {
			path = entry.File
		}
	}
	oldSQL, _ := f.db.DB()
	if err = oldSQL.Close(); err != nil {
		t.Fatal(err)
	}
	newDB, err := gorm.Open(sqlite.Open(path+"?_journal_mode=WAL&_busy_timeout=5000"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sql, _ := newDB.DB(); _ = sql.Close() })
	newRepo := repository.New(newDB)
	newCommands := commands.NewService(newRepo, commands.ServiceOptions{})
	reopened := New(newRepo, newCommands)
	if err = reopened.Materialize(context.Background(), h.TaskID); err != nil {
		t.Fatal(err)
	}
	snap, _ := newCommands.ReadSnapshot(context.Background(), f.principal, f.request.Command.CanvasID)
	raw, _ := json.Marshal(snap.Document)
	if !strings.Contains(string(raw), "saved before crash") || f.submitter.calls != 1 {
		t.Fatal("regenerated saved result")
	}
}
