package http_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
	canvasapi "bashart/backend/modules/canvas/api"
	project "bashart/backend/modules/project"
	"bashart/backend/modules/project/api"
	projstore "bashart/backend/modules/project/store"
	projecthttp "bashart/backend/modules/project/surface/http"
)

// realHTTPFixture wires the real project Module + SQLite store behind the real
// HTTP handler. Only the externally owned capability ports are test doubles.
type realHTTPFixture struct {
	t        *testing.T
	mod      *project.Module
	handler  *projecthttp.Handler
	refs     *httpFakeReferences
	access   *httpFakeAccess
	audit    *httpFakeAudit
	assets   *httpFakeAssets
	canvases *httpFakeCanvases
	occ      *httpFakeOccupancy
	now      time.Time
	seq      int
}

type httpFakeAssets struct{}

func (*httpFakeAssets) Pin(_ context.Context, ownerUserID, assetID string, version int32) (assetsapi.AssetVersion, error) {
	if ownerUserID != "user-a" || assetID != "asset-1" || version != 2 {
		return assetsapi.AssetVersion{}, errors.New("asset version not found")
	}
	return assetsapi.AssetVersion{ID: "ver-2", AssetID: "asset-1", Version: 2, ResourceID: "res-1"}, nil
}

type httpFakeCanvases struct {
	summaries map[string]canvasapi.CanvasSummary
}

func (f *httpFakeCanvases) SummariesByIDs(_ context.Context, _ string, ids []string) ([]canvasapi.CanvasSummary, error) {
	out := []canvasapi.CanvasSummary{}
	for _, id := range ids {
		if summary, ok := f.summaries[id]; ok {
			out = append(out, summary)
		}
	}
	return out, nil
}

type httpFakeReferences struct{ refs map[string]api.AssetReference }

func (f *httpFakeReferences) Acquire(_ context.Context, ref api.AssetReference) error {
	if ref.OwnerUserID != "user-a" || ref.ResourceID != "res-1" {
		return errors.New("resource refused")
	}
	f.refs[ref.RefID] = ref
	return nil
}

func (f *httpFakeReferences) Release(_ context.Context, ref api.AssetReference) error {
	delete(f.refs, ref.RefID)
	return nil
}

type httpFakeOccupancy struct{}

func (httpFakeOccupancy) Check(context.Context, string, string) (api.OccupancyReport, error) {
	return api.OccupancyReport{Sources: []api.SourceOccupancy{
		{Source: api.SourceTask, State: api.OccupancyClear},
		{Source: api.SourcePendingDispatch, State: api.OccupancyClear},
		{Source: api.SourceRelated, State: api.OccupancyClear},
		{Source: api.SourceCanvas, State: api.OccupancyClear},
	}}, nil
}

type httpFakeAccess struct{ allow bool }

func (f *httpFakeAccess) AllowAdmin(context.Context, api.Principal) error {
	if !f.allow {
		return errors.New("not an administrator")
	}
	return nil
}

type httpFakeAudit struct{ calls int }

func (f *httpFakeAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	f.calls++
	return nil
}

func newRealHTTPFixture(t *testing.T) *realHTTPFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "project.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	wrapped, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	st, err := projstore.New(projstore.Deps{DB: wrapped})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	f := &realHTTPFixture{t: t, refs: &httpFakeReferences{refs: map[string]api.AssetReference{}},
		access: &httpFakeAccess{allow: true}, audit: &httpFakeAudit{}, assets: &httpFakeAssets{},
		canvases: &httpFakeCanvases{summaries: map[string]canvasapi.CanvasSummary{
			"canvas-1": {ID: "canvas-1", Title: "首幅画布"},
		}},
		occ: &httpFakeOccupancy{},
		now: time.Date(2026, 12, 17, 14, 0, 0, 0, time.UTC)}
	mod, err := project.New(api.Deps{
		Store: st, Assets: f.assets, References: f.refs, Canvases: f.canvases, Occupancy: f.occ, Access: f.access, Audit: f.audit,
		Now: func() time.Time { return f.now },
		NewID: func() (string, error) {
			f.seq++
			return fmt.Sprintf("real-%04d", f.seq), nil
		},
	})
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	handler, err := projecthttp.New(projecthttp.Deps{Service: mod, Principal: func(r *http.Request) (api.Principal, error) {
		user := r.Header.Get("X-Test-User")
		if user == "" {
			return api.Principal{}, errors.New("no principal")
		}
		return api.Principal{UserID: user, OwnerKind: "user", Actor: user}, nil
	}})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	f.mod = mod
	f.handler = handler
	return f
}

func (f *realHTTPFixture) do(method, path, body string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Test-User", "user-a")
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

// TestHandler_RealProjectFlow is the independent project scenario over the
// real module + store + HTTP surface: create/replay, list, detail, folder,
// pinned asset link, move, unlink, archive read-only, history after archive and
// protected delete. No canvas-derived data appears anywhere.
func TestHandler_RealProjectFlow(t *testing.T) {
	f := newRealHTTPFixture(t)

	// Create and idempotent replay.
	rec := f.do(http.MethodPost, "/api/projects", `{"name":"独立项目","idempotency_key":"real-create-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	created := decodeBody[api.CreateProjectResult](t, rec)
	if created.Replayed || created.Project.ID == "" || created.Project.Status != api.StatusActive {
		t.Fatalf("created=%+v", created)
	}
	pid := created.Project.ID
	rec = f.do(http.MethodPost, "/api/projects", `{"name":"独立项目","idempotency_key":"real-create-1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status=%d body=%s", rec.Code, rec.Body.String())
	}
	replay := decodeBody[api.CreateProjectResult](t, rec)
	if !replay.Replayed || replay.Project.ID != pid {
		t.Fatalf("replay=%+v", replay)
	}
	// Same key with a different name is a conflict.
	if rec := f.do(http.MethodPost, "/api/projects", `{"name":"另一个","idempotency_key":"real-create-1"}`); rec.Code != http.StatusConflict {
		t.Fatalf("conflict status=%d body=%s", rec.Code, rec.Body.String())
	}

	// List / detail.
	rec = f.do(http.MethodGet, "/api/projects?limit=10", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	page := decodeBody[api.ProjectPage](t, rec)
	if len(page.Items) != 1 || page.Items[0].ID != pid {
		t.Fatalf("page=%+v", page)
	}
	rec = f.do(http.MethodGet, "/api/projects/"+pid, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", rec.Code, rec.Body.String())
	}
	detail := decodeBody[api.ProjectDetail](t, rec)
	if detail.Project.ID != pid || len(detail.Folders) != 0 || len(detail.AssetLinks) != 0 || len(detail.Canvases) != 0 {
		t.Fatalf("detail=%+v", detail)
	}

	// Folder create under root.
	rec = f.do(http.MethodPost, "/api/projects/"+pid+"/folders", `{"name":"角色"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("folder create status=%d body=%s", rec.Code, rec.Body.String())
	}
	folder := decodeBody[struct {
		Folder api.Folder `json:"folder"`
	}](t, rec).Folder
	if folder.ID == "" || folder.ParentID != "" || folder.Name != "角色" {
		t.Fatalf("folder=%+v", folder)
	}

	// Wrong asset version is rejected before any link exists.
	rec = f.do(http.MethodPost, "/api/projects/"+pid+"/assets", `{"asset_id":"asset-1","version":99}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong version status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Pin the concrete asset version into the folder.
	rec = f.do(http.MethodPost, "/api/projects/"+pid+"/assets",
		fmt.Sprintf(`{"asset_id":"asset-1","version":2,"folder_id":%q}`, folder.ID))
	if rec.Code != http.StatusCreated {
		t.Fatalf("link status=%d body=%s", rec.Code, rec.Body.String())
	}
	link := decodeBody[struct {
		AssetLink api.AssetLink `json:"asset_link"`
	}](t, rec).AssetLink
	if link.ID == "" || link.AssetVersionID != "ver-2" || link.Version != 2 || link.FolderID != folder.ID {
		t.Fatalf("link=%+v", link)
	}
	if len(f.refs.refs) != 1 {
		t.Fatalf("reference ledger=%+v, want one binding", f.refs.refs)
	}
	// Detail now shows the folder and the pinned link.
	rec = f.do(http.MethodGet, "/api/projects/"+pid, "")
	detail = decodeBody[api.ProjectDetail](t, rec)
	if len(detail.Folders) != 1 || len(detail.AssetLinks) != 1 || detail.AssetLinks[0].ResourceID != "res-1" {
		t.Fatalf("detail after link=%+v", detail)
	}

	// Move the link to the project root, then delete the now-empty folder.
	rec = f.do(http.MethodPost, "/api/projects/"+pid+"/assets/"+link.ID+"/move", `{"folder_id":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move link status=%d body=%s", rec.Code, rec.Body.String())
	}
	moved := decodeBody[struct {
		AssetLink api.AssetLink `json:"asset_link"`
	}](t, rec).AssetLink
	if moved.FolderID != "" {
		t.Fatalf("moved link folder=%q", moved.FolderID)
	}
	if rec := f.do(http.MethodDelete, "/api/projects/"+pid+"/folders/"+folder.ID, ""); rec.Code != http.StatusOK {
		t.Fatalf("delete folder status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unlink releases only this binding's reference id; the resource survives.
	rec = f.do(http.MethodDelete, "/api/projects/"+pid+"/assets/"+link.ID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unlink status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(f.refs.refs) != 0 {
		t.Fatalf("unlink left references: %+v", f.refs.refs)
	}

	// Admin summary is gated and audited.
	f.access.allow = false
	if rec := f.do(http.MethodGet, "/api/admin/projects/summary", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin summary status=%d body=%s", rec.Code, rec.Body.String())
	}
	f.access.allow = true
	rec = f.do(http.MethodGet, "/api/admin/projects/summary", "")
	if rec.Code != http.StatusOK || f.audit.calls == 0 {
		t.Fatalf("admin summary status=%d body=%s audit=%d", rec.Code, rec.Body.String(), f.audit.calls)
	}
	summary := decodeBody[struct {
		Summary api.AdminSummary `json:"summary"`
	}](t, rec).Summary
	if summary.Projects != 1 || summary.ActiveProjects != 1 || summary.AssetLinks != 0 {
		t.Fatalf("summary=%+v", summary)
	}

	// Archive -> content mutation refused; history/billing note still allowed.
	rec = f.do(http.MethodPost, "/api/projects/"+pid+"/archive", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("archive status=%d body=%s", rec.Code, rec.Body.String())
	}
	archived := decodeBody[struct {
		Project api.Project `json:"project"`
	}](t, rec).Project
	if archived.Status != api.StatusArchived {
		t.Fatalf("archived=%+v", archived)
	}
	if rec := f.do(http.MethodPatch, "/api/projects/"+pid, `{"name":"改名"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "project.archived") {
		t.Fatalf("rename archived status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := f.do(http.MethodPost, "/api/projects/"+pid+"/folders", `{"name":"新目录"}`); rec.Code != http.StatusConflict {
		t.Fatalf("folder after archive status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := f.mod.AppendHistory(context.Background(), api.Principal{UserID: "user-a", OwnerKind: "user"}, pid,
		api.HistoryNote{Action: "task.settled", TargetID: "task-1", Summary: "settled"}); err != nil {
		t.Fatalf("append history after archive: %v", err)
	}
	afterHistory, err := f.mod.ReadProject(context.Background(), api.Principal{UserID: "user-a", OwnerKind: "user"}, pid)
	if err != nil || afterHistory.Revision != archived.Revision || afterHistory.Status != api.StatusArchived {
		t.Fatalf("history changed project: %+v err=%v", afterHistory, err)
	}
	rec = f.do(http.MethodGet, "/api/projects/"+pid+"/history?limit=10", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "task.settled") {
		t.Fatalf("history status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Delete with clear occupancy removes the project; detail becomes 404.
	if rec := f.do(http.MethodDelete, "/api/projects/"+pid, ""); rec.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := f.do(http.MethodGet, "/api/projects/"+pid, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted status=%d body=%s", rec.Code, rec.Body.String())
	}
}

// TestHandler_CanvasBindUnlinkFlow exercises the project-owned canvas binding
// over the real module + store + HTTP surface: bind, list, detail, duplicate
// conflict, missing canvas 404, unbind, and archive refusing a bind.
func TestHandler_CanvasBindUnlinkFlow(t *testing.T) {
	f := newRealHTTPFixture(t)

	rec := f.do(http.MethodPost, "/api/projects", `{"name":"画布绑定","idempotency_key":"canvas-flow-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	pid := decodeBody[api.CreateProjectResult](t, rec).Project.ID

	// Bind a known canvas through the catalog port.
	rec = f.do(http.MethodPost, "/api/projects/"+pid+"/canvases", `{"canvas_id":"canvas-1"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("bind status=%d body=%s", rec.Code, rec.Body.String())
	}
	bound := decodeBody[struct {
		Link api.CanvasLink `json:"canvas_link"`
	}](t, rec).Link
	if bound.CanvasID != "canvas-1" || bound.ProjectID != pid {
		t.Fatalf("bound=%+v", bound)
	}

	// List and detail surface the live summary.
	rec = f.do(http.MethodGet, "/api/projects/"+pid+"/canvases", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	listed := decodeBody[struct {
		Canvases []api.CanvasSummary `json:"canvases"`
	}](t, rec).Canvases
	if len(listed) != 1 || listed[0].ID != "canvas-1" || listed[0].Title != "首幅画布" {
		t.Fatalf("listed=%+v", listed)
	}
	rec = f.do(http.MethodGet, "/api/projects/"+pid, "")
	detail := decodeBody[api.ProjectDetail](t, rec)
	if len(detail.Canvases) != 1 || detail.Canvases[0].ID != "canvas-1" {
		t.Fatalf("detail canvases=%+v", detail.Canvases)
	}

	// Re-binding the same canvas is a conflict.
	if rec := f.do(http.MethodPost, "/api/projects/"+pid+"/canvases", `{"canvas_id":"canvas-1"}`); rec.Code != http.StatusConflict {
		t.Fatalf("rebind status=%d body=%s", rec.Code, rec.Body.String())
	}
	// A canvas the catalog does not resolve is a 404.
	if rec := f.do(http.MethodPost, "/api/projects/"+pid+"/canvases", `{"canvas_id":"canvas-ghost"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing canvas status=%d body=%s", rec.Code, rec.Body.String())
	}

	// Unbind, then list/detail are empty.
	rec = f.do(http.MethodDelete, "/api/projects/"+pid+"/canvases/canvas-1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("unbind status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = f.do(http.MethodGet, "/api/projects/"+pid+"/canvases", "")
	if rec.Code != http.StatusOK || len(decodeBody[struct {
		Canvases []api.CanvasSummary `json:"canvases"`
	}](t, rec).Canvases) != 0 {
		t.Fatalf("list after unbind=%s", rec.Body.String())
	}

	// Archive refuses a new bind.
	if rec := f.do(http.MethodPost, "/api/projects/"+pid+"/archive", ""); rec.Code != http.StatusOK {
		t.Fatalf("archive status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := f.do(http.MethodPost, "/api/projects/"+pid+"/canvases", `{"canvas_id":"canvas-1"}`); rec.Code != http.StatusConflict {
		t.Fatalf("bind after archive status=%d body=%s", rec.Code, rec.Body.String())
	}
}
