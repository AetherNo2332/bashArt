package canvas

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func TestCanvasHistoryRestore(t *testing.T) {
	svc := newCanvasHistoryTestService(t)
	actor := &model.User{ID: "owner"}
	save := func(raw string) UserDataSummary {
		t.Helper()
		result, err := svc.UpsertUserCanvasProject(actor.ID, json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	save(`{"id":"canvas","revision":0,"title":"original","nodes":[{"id":"video"}],"connections":[]}`)
	save(`{"id":"canvas","revision":1,"title":"original","nodes":[{"id":"video"}],"connections":[],"viewport":{"x":20}}`)
	list, err := svc.CanvasHistory(actor.ID, "canvas")
	if err != nil || len(list.Snapshots) != 0 {
		t.Fatalf("no-op created snapshot: %#v %v", list, err)
	}
	save(`{"id":"canvas","revision":2,"title":"edited","nodes":[],"connections":[]}`)
	list, err = svc.CanvasHistory(actor.ID, "canvas")
	if err != nil || len(list.Snapshots) != 1 || list.CurrentRevision != 3 || list.Snapshots[0].NodeCount != 1 {
		t.Fatalf("history: %#v %v", list, err)
	}
	entry := list.Snapshots[0]
	if entry.PayloadJSON != "" {
		t.Fatal("history list loaded full payload")
	}
	preview, err := svc.CanvasHistorySnapshot(actor.ID, "canvas", entry.ID)
	if err != nil || !strings.Contains(preview.PayloadJSON, "video") {
		t.Fatalf("preview = %#v %v", preview, err)
	}
	for _, scenario := range []struct {
		actor    *model.User
		canvasID string
	}{
		{actor: &model.User{ID: "stranger"}, canvasID: "canvas"},
		{actor: actor, canvasID: "missing-canvas"},
	} {
		var notFound *kernel.AppError
		if _, err := svc.CanvasHistory(scenario.actor.ID, scenario.canvasID); !errors.As(err, &notFound) || notFound.Status != http.StatusNotFound {
			t.Fatalf("inaccessible history must return 404: %v", err)
		}
		if _, err := svc.CanvasHistorySnapshot(scenario.actor.ID, scenario.canvasID, entry.ID); !errors.As(err, &notFound) || notFound.Status != http.StatusNotFound {
			t.Fatalf("inaccessible preview must return 404: %v", err)
		}
		currentRevision := int64(3)
		if _, err := svc.RestoreCanvasHistory(scenario.actor.ID, scenario.canvasID, entry.ID, &currentRevision); !errors.As(err, &notFound) || notFound.Status != http.StatusNotFound {
			t.Fatalf("inaccessible restore must return 404: %v", err)
		}
	}
	if _, err := svc.CanvasHistorySnapshot(actor.ID, "canvas", "other-canvas-snapshot"); err == nil {
		t.Fatal("unrelated snapshot readable")
	}
	if _, err := svc.RestoreCanvasHistory(actor.ID, "canvas", entry.ID, nil); err == nil {
		t.Fatal("missing revision accepted")
	}
	stale := int64(2)
	_, err = svc.RestoreCanvasHistory(actor.ID, "canvas", entry.ID, &stale)
	var appError *kernel.AppError
	if !errors.As(err, &appError) || appError.Status != http.StatusConflict {
		t.Fatalf("stale restore = %v", err)
	}
	current := int64(3)
	result, err := svc.RestoreCanvasHistory(actor.ID, "canvas", entry.ID, &current)
	if err != nil || result.Revision != 4 {
		t.Fatalf("restore = %#v %v", result, err)
	}
	raw, _ := svc.UserCanvasProject(actor.ID, "canvas")
	if !strings.Contains(string(raw), "video") || !strings.Contains(string(raw), "original") {
		t.Fatalf("wrong restored content: %s", raw)
	}
	list, _ = svc.CanvasHistory(actor.ID, "canvas")
	if len(list.Snapshots) != 2 || list.Snapshots[0].Revision != 3 || list.Snapshots[0].Reason != "before_restore" {
		t.Fatalf("pre-restore backup missing: %#v", list)
	}
	current = 4
	if _, err := svc.RestoreCanvasHistory(actor.ID, "canvas", list.Snapshots[0].ID, &current); err != nil {
		t.Fatal(err)
	}
	raw, _ = svc.UserCanvasProject(actor.ID, "canvas")
	if strings.Contains(string(raw), "video") {
		t.Fatal("could not undo restore")
	}
}

func TestApplyCanvasOperationsCapturesAndRollsBackDocumentHistory(t *testing.T) {
	svc, db := newCanvasOperationTestServiceWithDB(t)
	seedCanvasServiceTestDoc(t, svc.repo, &model.CanvasProject{
		ID: "canvas", UserID: "user", Title: "原始标题", Revision: 1,
	}, `{"title":"原始标题","nodes":[{"id":"node-1","type":"text","metadata":{"title":"原始节点"}}],"connections":[]}`)
	rename := func(mutation, before, title string) {
		t.Helper()
		_, err := svc.ApplyUserCanvasOperations("user", "canvas", CanvasOperationsRequest{
			MutationID: mutation,
			Operations: []CanvasOperation{{
				Type: "set_field", Field: "title", Value: json.RawMessage(`"` + title + `"`), BeforeValue: json.RawMessage(`"` + before + `"`),
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	rename("history-save-1", "原始标题", "第一次保存")
	list, err := svc.CanvasHistory("user", "canvas")
	if err != nil || len(list.Snapshots) != 1 || list.Snapshots[0].Revision != 1 || list.CurrentRevision != 2 {
		t.Fatalf("first operations save history = %#v, err = %v", list, err)
	}
	preview, err := svc.CanvasHistorySnapshot("user", "canvas", list.Snapshots[0].ID)
	if err != nil || !strings.Contains(preview.PayloadJSON, "原始标题") || strings.Contains(preview.PayloadJSON, "第一次保存") {
		t.Fatalf("operations history preimage = %#v, err = %v", preview, err)
	}
	rename("history-save-2", "第一次保存", "第二次保存")
	list, err = svc.CanvasHistory("user", "canvas")
	if err != nil || len(list.Snapshots) != 1 || list.CurrentRevision != 3 {
		t.Fatalf("second operations save history = %#v, err = %v", list, err)
	}

	seedCanvasServiceTestDoc(t, svc.repo, &model.CanvasProject{
		ID: "rollback", UserID: "user", Title: "回滚前", Revision: 1,
	}, `{"title":"回滚前","nodes":[],"connections":[]}`)
	if err := db.Exec(`CREATE TRIGGER fail_canvas_snapshot BEFORE INSERT ON canvas_snapshots BEGIN SELECT RAISE(ABORT, 'snapshot unavailable'); END;`).Error; err != nil {
		t.Fatal(err)
	}
	_, err = svc.ApplyUserCanvasOperations("user", "rollback", CanvasOperationsRequest{
		MutationID: "history-rollback",
		Operations: []CanvasOperation{{
			Type: "set_field", Field: "title", Value: json.RawMessage(`"不应落库"`), BeforeValue: json.RawMessage(`"回滚前"`),
		}},
	})
	if err == nil {
		t.Fatal("snapshot failure did not roll back operations save")
	}
	var stored model.CanvasProject
	if err := db.First(&stored, "id = ?", "rollback").Error; err != nil {
		t.Fatal(err)
	}
	storedJSON := mustCanvasServiceTestJSON(t, svc.repo, &stored)
	if stored.Revision != 1 || stored.Title != "回滚前" || strings.Contains(storedJSON, "不应落库") {
		t.Fatalf("failed history write changed canvas: %#v %s", stored, storedJSON)
	}
}

func TestCanvasHistoryRestoreKeepsFieldReferencesWithoutConnectionCache(t *testing.T) {
	svc, db := newCanvasOperationTestServiceWithDB(t)
	document := func(title, content string) string {
		return `{"referenceFieldsVersion":1,"title":"` + title + `","nodes":[` +
			`{"id":"source","type":"image","metadata":{}},` +
			`{"id":"target","type":"image","metadata":{"content":"` + content + `","inputBindings":[{"id":"node:source:reference","nodeId":"source","mediaType":"image","role":"reference","order":0,"resolution":"latest"}]}}` +
			`],"connections":[]}`
	}
	current := model.CanvasProject{
		ID: "field-references", UserID: "user", Title: "当前", Revision: 2,
	}
	seedCanvasServiceTestDoc(t, svc.repo, &current, document("当前", "当前内容"))
	snapshot := model.CanvasSnapshot{
		ID: "field-references-v1", CanvasID: current.ID, UserID: current.UserID,
		Revision: 1, Title: "历史", NodeCount: 2, ConnectionCount: 0,
		PayloadJSON: document("历史", "恢复内容"), PayloadBytes: len(document("历史", "恢复内容")),
		Reason: "automatic", ContentUpdatedAt: time.Now().Add(-time.Hour), CreatedAt: time.Now().Add(-time.Minute),
	}
	if err := db.Create(&snapshot).Error; err != nil {
		t.Fatal(err)
	}
	revision := int64(2)
	result, err := svc.RestoreCanvasHistory("user", current.ID, snapshot.ID, &revision)
	if err != nil || result.Revision != 3 {
		t.Fatalf("restore = %#v, err = %v", result, err)
	}
	stored, err := svc.repo.CanvasProjectForUser("user", current.ID)
	if err != nil {
		t.Fatal(err)
	}
	storedJSON := mustCanvasServiceTestJSON(t, svc.repo, stored)
	var payload map[string]any
	if err := json.Unmarshal([]byte(storedJSON), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["referenceFieldsVersion"] != float64(1) || len(payload["connections"].([]any)) != 0 {
		t.Fatalf("restored field-reference document kept derived connections: %s", storedJSON)
	}
	if !strings.Contains(storedJSON, "恢复内容") || !strings.Contains(storedJSON, `"inputBindings"`) {
		t.Fatalf("restored field data missing: %s", storedJSON)
	}
	list, err := svc.CanvasHistory("user", current.ID)
	if err != nil || len(list.Snapshots) != 2 || list.Snapshots[0].Reason != "before_restore" || list.Snapshots[0].Revision != 2 {
		t.Fatalf("restore backup = %#v, err = %v", list, err)
	}
}
