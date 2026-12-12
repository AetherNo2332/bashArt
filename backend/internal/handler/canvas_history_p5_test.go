package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/canvas/snapshots"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func newCanvasHistoryP5TestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "history-p5.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, row := range []any{
		&model.User{ID: "p5-owner", Username: "p5-owner", Role: model.UserRoleUser, Status: model.UserStatusActive},
		&model.AuthSession{ID: "p5-session", UserID: "p5-owner", TokenHash: auth.HashToken("p5-token"), ExpiresAt: now.Add(time.Hour)},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	seedHandlerCanvasDoc(t, db, &model.CanvasProject{
		ID: "canvas-p5", UserID: "p5-owner", Title: "当前版本", Revision: 3,
		CreatedAt: now.Add(-time.Hour), UpdatedAt: now,
	}, `{"id":"canvas-p5","title":"当前版本","revision":3,"nodes":[{"id":"current"}],"connections":[]}`)
	dataDir := t.TempDir()
	svc := bootstrap.New(repository.New(db), dataDir)
	prepareHandlerDomains(t, svc, svc.HostRepository(), dataDir)
	previous := runtimeService
	ConfigureRuntime(svc.Platform())
	t.Cleanup(func() {
		ConfigureRuntime(previous)
		svc.Close()
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})
	router := gin.New()
	RegisterCanvasHistoryRoutes(router.Group("/api"), svc, svc.CanvasService, svc.Platform())
	return router, db
}

func callCanvasHistoryP5Preview(t *testing.T, router *gin.Engine, snapshotID string) (int, struct {
	Data struct {
		Snapshot map[string]any  `json:"snapshot"`
		Project  json.RawMessage `json:"project"`
	} `json:"data"`
}) {
	t.Helper()
	var envelope struct {
		Data struct {
			Snapshot map[string]any  `json:"snapshot"`
			Project  json.RawMessage `json:"project"`
		} `json:"data"`
	}
	request := httptest.NewRequest(http.MethodGet, "/api/canvas-projects/canvas-p5/history/"+snapshotID, nil)
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "p5-session.p5-token"})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return recorder.Code, envelope
}

func TestCanvasHistoryLegacySnapshotStillReturnsEquivalentDocument(t *testing.T) {
	router, db := newCanvasHistoryP5TestRouter(t)
	now := time.Now().UTC().Truncate(time.Second)
	legacy := `{"id":"canvas-p5","title":"旧版本","revision":1,"nodes":[{"id":"legacy-node"}],"connections":[]}`
	if err := db.Create(&model.CanvasSnapshot{
		ID: "snapshot-legacy", CanvasID: "canvas-p5", UserID: "p5-owner", Revision: 1,
		Title: "旧版本", PayloadJSON: legacy, PayloadBytes: len(legacy), Reason: "automatic",
		ContentUpdatedAt: now.Add(-30 * time.Minute), CreatedAt: now.Add(-20 * time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasCommandEvent{
		CanvasID: "canvas-p5", Sequence: 10, OwnerID: "p5-owner", Epoch: "e1",
		OperationID: "legacy-op", EventJSON: `{"receipt":true}`, CreatedAt: now.Add(-20 * time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}

	code, envelope := callCanvasHistoryP5Preview(t, router, "snapshot-legacy")
	if code != http.StatusOK {
		t.Fatalf("legacy history preview = %d", code)
	}
	if !bytes.Contains(envelope.Data.Project, []byte("legacy-node")) || !bytes.Contains(envelope.Data.Project, []byte("旧版本")) {
		t.Fatalf("legacy snapshot lost its document: %s", envelope.Data.Project)
	}
	var decoded map[string]any
	if err := json.Unmarshal(envelope.Data.Project, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["revision"] != float64(1) {
		t.Fatalf("legacy document revision changed: %s", envelope.Data.Project)
	}
	if _, exists := envelope.Data.Snapshot["projectJson"]; exists {
		t.Fatal("ephemeral projection leaked into snapshot response")
	}
}

func TestCanvasHistoryBaselineReplaysActionJSON(t *testing.T) {
	router, db := newCanvasHistoryP5TestRouter(t)
	now := time.Now().UTC().Truncate(time.Second)
	doc := map[string]any{"id": "canvas-p5", "title": "基线标题", "revision": 1, "nodes": []any{}, "connections": []any{}}
	entities, fields, err := fieldsource.FlattenDocument("canvas-p5", "snapshot-baseline", doc, 1, "snapshot-1", now.Add(-20*time.Minute), nil)
	if err != nil {
		t.Fatal(err)
	}
	baselineJSON, err := snapshots.EncodeCanvasSnapshotBaseline(snapshots.CanvasSnapshotBaseline{
		Revision: 1, EventSeq: 1, Entities: entities, Fields: fields,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasSnapshot{
		ID: "snapshot-baseline", CanvasID: "canvas-p5", UserID: "p5-owner", Revision: 1,
		Title: "基线标题", PayloadJSON: `{"stale":true}`, BaselineJSON: baselineJSON,
		Reason: "automatic", ContentUpdatedAt: now.Add(-30 * time.Minute), CreatedAt: now.Add(-20 * time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}
	action := commands.Action{
		ID: "replay-op", Kind: commands.ActionKindSetField, CanvasID: "canvas-p5",
		Ops: []commands.Operation{{Type: "set_field", Patch: map[string]any{"title": "重放标题"}}},
	}
	actionJSON, err := json.Marshal(action)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.CanvasCommandEvent{
		CanvasID: "canvas-p5", Sequence: 11, OwnerID: "p5-owner", Epoch: "e1",
		OperationID: action.ID, EventJSON: `{"receipt":true}`, ActionJSON: string(actionJSON),
		CreatedAt: now.Add(-10 * time.Minute),
	}).Error; err != nil {
		t.Fatal(err)
	}

	code, envelope := callCanvasHistoryP5Preview(t, router, "snapshot-baseline")
	if code != http.StatusOK {
		t.Fatalf("baseline history preview = %d %s", code, envelope.Data.Project)
	}
	if !bytes.Contains(envelope.Data.Project, []byte("重放标题")) || bytes.Contains(envelope.Data.Project, []byte("基线标题")) {
		t.Fatalf("action replay did not win over baseline: %s", envelope.Data.Project)
	}
	if bytes.Contains(envelope.Data.Project, []byte("stale")) {
		t.Fatalf("compatibility payload was used instead of replay: %s", envelope.Data.Project)
	}
	if !strings.Contains(string(envelope.Data.Project), `"nodes"`) {
		t.Fatalf("response shape changed: %s", envelope.Data.Project)
	}
}
