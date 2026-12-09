package storyboard

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func testHost() Host {
	return Host{
		CanvasHash: func(doc map[string]any) string { return hashValue(doc) }, CanvasContent: func(doc map[string]any) map[string]any { return doc },
		FieldError: func(field, issue, message string) error {
			return kernel.BadAuthRequest(field + "/" + issue + "/" + message)
		},
		ArgumentError: func(err error) error { return err }, JSONArgumentError: func(err error) error { return err },
		SnapshotConflict:           func(message string) error { return kernel.NewAppError(409, message) },
		ValidateReferenceMigration: func(map[string]any) error { return nil },
		SaveDocument: func(*repository.Repository, *model.CanvasProject, map[string]any, platform.RuntimePolicySetting) error {
			return nil
		},
		CreateNode: func(_ map[string]any, args CreateArgs, rows []any) map[string]any {
			return map[string]any{"id": args.NodeID, "type": "script", "title": args.Title, "metadata": map[string]any{"storyboard": map[string]any{"rows": rows}}}
		},
		ReferenceResolver: func(*repository.Repository, string, string, map[string]any) func(references.Scope) map[string]any {
			return func(references.Scope) map[string]any { return map[string]any{"state": "resolved"} }
		},
		CharacterVersion: func(*repository.Repository, string, map[string]any) (map[string]any, error) { return nil, nil },
		FullState:        func(board map[string]any, _ int) map[string]any { return board },
		ComposeVideo:     func(_, _ map[string]any, _ []map[string]any, prompt string) string { return prompt },
	}
}

func TestNewRequiresEveryHostPolicy(t *testing.T) {
	if _, err := New(Host{}); err == nil {
		t.Fatal("empty host accepted")
	}
	fields := reflect.TypeOf(Host{})
	for i := 0; i < fields.NumField(); i++ {
		t.Run(fields.Field(i).Name, func(t *testing.T) {
			host := testHost()
			reflect.ValueOf(&host).Elem().Field(i).SetZero()
			if _, err := New(host); err == nil {
				t.Fatal("missing policy accepted")
			}
		})
	}
}

func testRepository(t *testing.T) *repository.Repository {
	t.Helper()
	repo, _ := testRepositoryWithDB(t)
	return repo
}

func testRepositoryWithDB(t *testing.T) (*repository.Repository, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "storyboard.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.CanvasProject{}, &model.CanvasDocumentEpoch{}); err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	canvas := &model.CanvasProject{ID: "board-canvas", UserID: "owner", Title: "Storyboard", Revision: 1}
	if err := db.Create(canvas).Error; err != nil {
		t.Fatal(err)
	}
	return repository.New(db), db
}

func createCall(hash string) Call {
	return Call{ID: "create-1", Name: "canvas_create_storyboard", Arguments: fmt.Sprintf(`{"nodeId":"board","title":"Scene","snapshotHash":%q,"rows":[{"durationSeconds":4,"plotDescription":"An actor enters"}]}`, hash)}
}

func TestCreateRejectsCrossOwnerBeforeHostWrite(t *testing.T) {
	repo := testRepository(t)
	host := testHost()
	host.CreateNode = func(map[string]any, CreateArgs, []any) map[string]any {
		t.Fatal("cross-owner request reached node creation")
		return nil
	}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"other-owner", ""} {
		if _, err := adapter.PrepareCreate(repo, owner, "board-canvas", createCall("snapshot")); !repo.IsMissing(err) {
			t.Fatalf("owner %q returned %v", owner, err)
		}
	}
}

func TestApplyPassesTransactionRepositoryToSave(t *testing.T) {
	repo := testRepository(t)
	host := testHost()
	host.CanvasHash = func(map[string]any) string { return "snapshot" }
	stop := errors.New("stop at save")
	called := false
	host.SaveDocument = func(tx *repository.Repository, canvas *model.CanvasProject, _ map[string]any, _ platform.RuntimePolicySetting) error {
		called = true
		if tx == repo || !tx.InTransaction() || canvas.UserID != "owner" {
			t.Fatal("save lost transaction or authorized owner")
		}
		return stop
	}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ApplyMutation(repo, "owner", "board-canvas", createCall("snapshot"), platform.RuntimePolicySetting{}); !errors.Is(err, stop) {
		t.Fatalf("save error lost: %v", err)
	}
	if !called {
		t.Fatal("save callback was not invoked")
	}
	canvas, err := repo.CanvasProjectForUser("owner", "board-canvas")
	if err != nil || canvas.Revision != 1 {
		t.Fatalf("failed save changed persisted revision: %#v %v", canvas, err)
	}
}

func TestRowIDErrorPreservesCauseAndInvalidIDs(t *testing.T) {
	host := testHost()
	cause := errors.New("field cause")
	host.FieldError = func(field, issue, _ string) error {
		if field != "updates" || issue != "invalid_row_ids" {
			t.Fatalf("wrong field contract: %s %s", field, issue)
		}
		return cause
	}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	err = adapter.ValidateRowIDs([]map[string]any{{"id": "row-1"}}, []string{"missing", "row-1", "row-1"}, "updates")
	var rowErr *RowIDError
	if !errors.As(err, &rowErr) || !errors.Is(err, cause) {
		t.Fatalf("typed error or cause lost: %v", err)
	}
	if !reflect.DeepEqual(rowErr.InvalidRowIDs, []string{"missing"}) || !reflect.DeepEqual(rowErr.DuplicateRowIDs, []string{"row-1"}) {
		t.Fatalf("wrong repair IDs: %#v", rowErr)
	}
}

type testRecorder func(*repository.Repository, MutationInput) error

func (record testRecorder) RecordStoryboard(tx *repository.Repository, input MutationInput) error {
	return record(tx, input)
}

func TestRecorderSharesSaveTransactionAndRollsBack(t *testing.T) {
	repo := testRepository(t)
	host := testHost()
	host.CanvasHash = func(map[string]any) string { return "snapshot" }
	var savedTx *repository.Repository
	host.SaveDocument = func(tx *repository.Repository, canvas *model.CanvasProject, _ map[string]any, _ platform.RuntimePolicySetting) error {
		savedTx = tx
		canvas.Revision++
		return nil
	}
	stop := errors.New("stop at recorder")
	called := false
	record := testRecorder(func(tx *repository.Repository, input MutationInput) error {
		called = true
		if tx != savedTx || tx == repo || !tx.InTransaction() {
			t.Fatal("recorder did not receive the save transaction")
		}
		if input.UserID != "owner" || input.BeforeRevision != 1 || input.AfterRevision != 2 || input.Preview == nil {
			t.Fatalf("recorder lost owner or revision anchors: %#v", input)
		}
		if err := tx.SaveCommandEpoch(&model.CanvasDocumentEpoch{OwnerID: "owner", CanvasID: "board-canvas", Epoch: "rolled-back"}); err != nil {
			return err
		}
		return stop
	})
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.ApplyMutation(repo, "owner", "board-canvas", createCall("snapshot"), platform.RuntimePolicySetting{}, record); !errors.Is(err, stop) {
		t.Fatalf("recorder failure lost: %v", err)
	}
	if !called {
		t.Fatal("recorder was not invoked")
	}
	if _, err := repo.CommandEpoch("owner", "board-canvas"); !repo.IsMissing(err) {
		t.Fatalf("recorder failure did not roll back its transaction: %v", err)
	}
}
