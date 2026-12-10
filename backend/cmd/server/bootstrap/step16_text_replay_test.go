package bootstrap

import (
	"context"
	"errors"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	replay "yingce/backend/internal/task/application"
)

func replayTestEffects() replay.ReplayEffects {
	return replay.ReplayEffects{RequireAdmin: func(*model.User) error { return nil }, Log: func(string, string, string, string, string) error { return nil }, RunLoop: func(func(context.Context)) bool { return false }}
}
func TestCachedTextReplayIsolatesUsersCursorsAndCopies(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskTextDelta{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "task", UserID: "user", Type: "canvas_text", Status: model.TaskStatusRunning}).Error; err != nil {
		t.Fatal(err)
	}
	for i, content := range []string{"one", "two"} {
		if err := db.Create(&model.TaskTextDelta{ID: content, UserID: "user", TaskID: "task", Sequence: int64(i + 1), Content: content, ExpiresAt: time.Now().Add(time.Hour)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc, err := newStep16TextReplay(repository.New(db), replayTestEffects())
	if err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int32
	if err := db.Callback().Query().Before("gorm:query").Register("cache-count", func(*gorm.DB) { queries.Add(1) }); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := svc.CachedTaskTextReplay(context.Background(), "user", "task", 0)
			if err != nil {
				t.Error(err)
				return
			}
			if len(result.Deltas) != 2 || result.Deltas[0].Content != "one" {
				t.Errorf("unexpected replay: %#v", result)
				return
			}
			result.Deltas[0].Content = "caller mutation"
		}()
	}
	wg.Wait()
	if queries.Load() != 2 {
		t.Fatalf("expected one task+delta query, got %d queries", queries.Load())
	}
	if _, err := svc.CachedTaskTextReplay(context.Background(), "other", "task", 0); err == nil {
		t.Fatal("cross-user cache leak")
	}
	result, err := svc.CachedTaskTextReplay(context.Background(), "user", "task", 1)
	if err != nil || len(result.Deltas) != 1 || result.Deltas[0].Sequence != 2 {
		t.Fatalf("cursor isolation: %#v %v", result, err)
	}
	svc.ClearReplayCache()
	if err := db.Model(&model.Task{}).Where("id = ?", "task").Update("status", model.TaskStatusSucceeded).Error; err != nil {
		t.Fatal(err)
	}
	result, err = svc.CachedTaskTextReplay(context.Background(), "user", "task", 0)
	if err != nil || !result.Complete {
		t.Fatalf("terminal refresh: %#v %v", result, err)
	}
}

func TestReplayAppendChecksOwnershipBeforeContentAndPreservesStoreErrors(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Task{}, &model.TaskTextDelta{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.Task{ID: "task", UserID: "user", Type: "canvas_text", Status: model.TaskStatusTextReplay}).Error; err != nil {
		t.Fatal(err)
	}
	runtime, err := newStep16TextReplay(repository.New(db), replayTestEffects())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.AppendTaskTextDelta("other", "task", ""); !errors.Is(err, gorm.ErrRecordNotFound) || !errors.Is(err, replay.ErrReplayNotFound) {
		t.Fatalf("ownership check/error chain: %v", err)
	}
	if _, err := runtime.AppendTaskTextDelta("user", "task", "draft"); err != nil {
		t.Fatal(err)
	}
	if err := runtime.FinalizeTaskTextReplay("task", model.TaskStatusFailed); err != nil {
		t.Fatal(err)
	}
	var row model.Task
	if err := db.First(&row, "id = ?", "task").Error; err != nil {
		t.Fatal(err)
	}
	if row.TextDraft != "draft" {
		t.Fatalf("failed draft: %q", row.TextDraft)
	}
	if _, err := runtime.CompleteTextReplayTask("user", "task", "final"); err != nil {
		t.Fatal(err)
	}
	result, err := runtime.TaskTextReplay("user", "task", 0)
	if err != nil || !result.Complete || result.FinalText != "final" {
		t.Fatalf("completion: %#v %v", result, err)
	}
	if _, err := runtime.AppendTaskTextDelta("user", "task", "late"); err == nil || err.Error() != "已结束任务不能继续写入文本增量" {
		t.Fatalf("late append: %v", err)
	}
}
