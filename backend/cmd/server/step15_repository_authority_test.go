package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

// Build only the storage/hub authorities; no workers, catalogs or generation run.
func newStep15RepositoryAuthorityFixture(t *testing.T) (*repository.Repository, *step15CanvasRuntime) {
	t.Helper()
	t.Setenv("REDIS_URL", "")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "authority.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.Asset{}, &model.CanvasProject{}, &model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	original := repository.New(db)
	svc := newAppService(original, t.TempDir())
	t.Cleanup(func() { _ = svc.Close() })
	configured := svc.HostRepository()
	if configured == nil || configured == original || configured != svc.HostRepository() {
		t.Fatal("composition root did not receive the single configured repository")
	}
	runtime, err := newStep15CanvasRuntime(configured, svc, svc.CanvasRealtimeHub())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.repo != configured || runtime.Hub != svc.CanvasRealtimeHub() {
		t.Fatal("canvas bundle replaced repository or realtime authority")
	}
	return original, runtime
}

func step15AuthorityNextChange(t *testing.T, session *canvas.RealtimeSession) canvas.RealtimeEvent {
	t.Helper()
	for {
		select {
		case event := <-session.Events:
			if event.Type == "canvas_changed" {
				return event
			}
		default:
			t.Fatal("configured repository did not publish to the actual hub")
			return canvas.RealtimeEvent{}
		}
	}
}

func step15AuthorityNoChange(t *testing.T, session *canvas.RealtimeSession) {
	t.Helper()
	for {
		select {
		case event := <-session.Events:
			if event.Type == "canvas_changed" || event.Type == "invalidate" {
				t.Fatalf("unexpected uncommitted notification: %+v", event)
			}
		default:
			return
		}
	}
}

func TestStep15RepositoryAuthorityPublishesOnlyAfterCommit(t *testing.T) {
	original, runtime := newStep15RepositoryAuthorityFixture(t)
	session, _, err := runtime.Hub.Open(context.Background(), "owner", "canvas")
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	change := repository.CanvasChange{UserID: "owner", CanvasID: "canvas", Revision: 7,
		Actor: repository.CanvasChangeActorAgent, Surface: repository.CanvasChangeSurfaceAgent,
		OperationID: "operation", DocumentEpoch: "epoch", EventSeq: 9, ChangesJSON: `{"fields":{}}`}
	// The constructor wraps rather than mutates the original repository.
	original.RecordCanvasChange(change)
	step15AuthorityNoChange(t, session)
	err = runtime.repo.CommandTransaction(context.Background(), func(tx *repository.Repository) error {
		if !tx.InTransaction() {
			t.Fatal("canvas writer lost its transaction")
		}
		tx.WithContext(context.Background()).RecordCanvasChange(change)
		step15AuthorityNoChange(t, session)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	event := step15AuthorityNextChange(t, session)
	if event.Revision != change.Revision || event.Actor != change.Actor || event.Surface != change.Surface ||
		event.OperationID != change.OperationID || event.DocumentEpoch != change.DocumentEpoch ||
		event.EventSeq != change.EventSeq || string(event.Changes) != change.ChangesJSON {
		t.Fatalf("notifier changed committed metadata: %+v", event)
	}
	step15AuthorityNoChange(t, session)
	rollback := errors.New("rollback authority probe")
	err = runtime.repo.Transaction(func(tx *repository.Repository) error {
		tx.RecordCanvasChange(change)
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("lost rollback identity: %v", err)
	}
	step15AuthorityNoChange(t, session)
}

func TestStep15RepositoryAuthorityRetainsStructuredQuotaInTransaction(t *testing.T) {
	original, runtime := newStep15RepositoryAuthorityFixture(t)
	const excessiveBytes int64 = 1 << 50
	if err := original.CheckStructuredCanvasQuota("owner", true, excessiveBytes); err != nil {
		t.Fatalf("fixture original unexpectedly has a quota hook: %v", err)
	}
	err := runtime.repo.CommandTransaction(context.Background(), func(tx *repository.Repository) error {
		// Exercise the actual row writer, with no explicit request quota callback.
		return tx.WithContext(context.Background()).CreateCanvasCommandRow(
			&model.CanvasProject{ID: "rejected", UserID: "owner"}, excessiveBytes)
	})
	var quota *kernel.AppError
	if !errors.As(err, &quota) || quota.Reason != kernel.ReasonQuotaExceeded {
		t.Fatalf("structured quota hook did not reject the write: %v", err)
	}
	rows, err := original.AllCanvasProjects()
	if err != nil || len(rows) != 0 {
		t.Fatalf("quota rejection persisted a row: %v, %v", rows, err)
	}
	rollback := errors.New("rollback accepted row")
	err = runtime.repo.Transaction(func(tx *repository.Repository) error {
		if err := tx.CreateCanvasCommandRow(&model.CanvasProject{ID: "allowed", UserID: "owner"}, 1); err != nil {
			return err
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("valid write failed or lost rollback identity: %v", err)
	}
	rows, err = original.AllCanvasProjects()
	if err != nil || len(rows) != 0 {
		t.Fatalf("writer escaped the supplied transaction: %v, %v", rows, err)
	}
}

func TestStep15RepositoryAuthorityMissingHostFailsClosed(t *testing.T) {
	for _, svc := range []*service.Service{nil, {}} {
		if svc.HostRepository() != nil {
			t.Fatal("missing host returned a usable repository")
		}
		if err := prepareTaskServices(svc, &repository.Repository{}, t.TempDir()); err == nil {
			t.Fatal("bootstrap fell back to the supplied unconfigured repository")
		}
	}
}
