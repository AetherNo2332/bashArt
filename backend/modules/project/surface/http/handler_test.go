package http_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/modules/project/api"
	projecthttp "bashart/backend/modules/project/surface/http"
)

type stubService struct {
	api.Service
	createResult api.CreateProjectResult
	createErr    error
	getResult    api.ProjectDetail
	getErr       error
	archiveErr   error
	folderResult api.Folder
	folderErr    error
	moveErr      error
	linkErr      error
	unlinkErr    error
	adminErr     error
	canvasList   []api.CanvasSummary
	canvasLink   api.CanvasLink
	canvasErr    error
}

func (s *stubService) CreateProject(context.Context, api.Principal, api.CreateProjectRequest) (api.CreateProjectResult, error) {
	return s.createResult, s.createErr
}

func (s *stubService) ListProjects(context.Context, api.Principal, api.ListQuery) (api.ProjectPage, error) {
	return api.ProjectPage{Items: []api.Project{{ID: "p1"}}, NextCursor: "next"}, nil
}

func (s *stubService) GetProject(context.Context, api.Principal, string) (api.ProjectDetail, error) {
	return s.getResult, s.getErr
}

func (s *stubService) RenameProject(context.Context, api.Principal, string, string, int64) (api.Project, error) {
	return api.Project{ID: "p1", Name: "renamed"}, nil
}

func (s *stubService) ArchiveProject(context.Context, api.Principal, string, int64) (api.Project, error) {
	return api.Project{ID: "p1", Status: api.StatusArchived}, s.archiveErr
}

func (s *stubService) DeleteProject(context.Context, api.Principal, string) error { return nil }

func (s *stubService) CreateFolder(context.Context, api.Principal, string, api.CreateFolderRequest) (api.Folder, error) {
	return s.folderResult, s.folderErr
}

func (s *stubService) MoveFolder(context.Context, api.Principal, string, string, string) (api.Folder, error) {
	return api.Folder{ID: "f1"}, s.moveErr
}

func (s *stubService) LinkAsset(context.Context, api.Principal, string, api.LinkAssetRequest) (api.AssetLink, error) {
	return api.AssetLink{ID: "l1"}, s.linkErr
}

func (s *stubService) UnlinkAsset(context.Context, api.Principal, string, string) (api.AssetLink, error) {
	return api.AssetLink{ID: "l1"}, s.unlinkErr
}

func (s *stubService) ListCanvasLinks(context.Context, api.Principal, string) ([]api.CanvasSummary, error) {
	return s.canvasList, s.canvasErr
}

func (s *stubService) LinkCanvas(context.Context, api.Principal, string, api.LinkCanvasRequest) (api.CanvasLink, error) {
	return s.canvasLink, s.canvasErr
}

func (s *stubService) UnlinkCanvas(context.Context, api.Principal, string, string) (api.CanvasLink, error) {
	return s.canvasLink, s.canvasErr
}

func (s *stubService) History(context.Context, api.Principal, string, int) ([]api.HistoryEntry, error) {
	return []api.HistoryEntry{{ID: "e1"}}, nil
}

func (s *stubService) AdminSummary(context.Context, api.Principal) (api.AdminSummary, error) {
	return api.AdminSummary{Projects: 3}, s.adminErr
}

func newHandler(t *testing.T, stub *stubService) *projecthttp.Handler {
	t.Helper()
	h, err := projecthttp.New(projecthttp.Deps{Service: stub, Principal: func(r *http.Request) (api.Principal, error) {
		user := r.Header.Get("X-Test-User")
		if user == "" {
			return api.Principal{}, errors.New("missing test principal")
		}
		return api.Principal{UserID: user, OwnerKind: "user"}, nil
	}})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return h
}

func serve(h *projecthttp.Handler, method, path, body, user string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if user != "" {
		req.Header.Set("X-Test-User", user)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandler_CreateListDetailRoutes(t *testing.T) {
	stub := &stubService{createResult: api.CreateProjectResult{Project: api.Project{ID: "p1", Name: "X"}}}
	h := newHandler(t, stub)
	rec := serve(h, http.MethodPost, "/api/projects", `{"name":"X","idempotency_key":"k1"}`, "user-a")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if created["replayed"] != false {
		t.Fatalf("created=%v", created)
	}
	// Replayed create returns 200.
	stub.createResult.Replayed = true
	if rec := serve(h, http.MethodPost, "/api/projects", `{"name":"X","idempotency_key":"k1"}`, "user-a"); rec.Code != http.StatusOK {
		t.Fatalf("replayed create status=%d", rec.Code)
	}
	// Missing principal is a 401.
	rec = serve(h, http.MethodGet, "/api/projects", "", "")
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "project.unauthenticated") {
		t.Fatalf("unauth status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, "/api/projects?limit=2", "", "user-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"next_cursor":"next"`) {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	stub.getResult = api.ProjectDetail{Project: api.Project{ID: "p1"}, Folders: []api.Folder{}, AssetLinks: []api.AssetLink{}, Canvases: []api.CanvasSummary{}}
	rec = serve(h, http.MethodGet, "/api/projects/p1", "", "user-a")
	if rec.Code != http.StatusOK {
		t.Fatalf("detail status=%d body=%s", rec.Code, rec.Body.String())
	}
	var detail api.ProjectDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if len(detail.Canvases) != 0 {
		t.Fatalf("detail must expose an empty canvas list: %+v", detail.Canvases)
	}
	if rec := serve(h, http.MethodPatch, "/api/projects/p1", `{"name":"renamed","expected_revision":2}`, "user-a"); rec.Code != http.StatusOK {
		t.Fatalf("patch status=%d body=%s", rec.Code, rec.Body.String())
	}
	// Unknown fields are rejected.
	if rec := serve(h, http.MethodPatch, "/api/projects/p1", `{"name":"x","surprise":1}`, "user-a"); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status=%d", rec.Code)
	}
	// Archive accepts an empty body.
	stub.archiveErr = nil
	if rec := serve(h, http.MethodPost, "/api/projects/p1/archive", "", "user-a"); rec.Code != http.StatusOK {
		t.Fatalf("archive status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodDelete, "/api/projects/p1", "", "user-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":true`) {
		t.Fatalf("delete status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FolderAssetAndAdminRoutes(t *testing.T) {
	stub := &stubService{folderResult: api.Folder{ID: "f1", Name: "F"}}
	h := newHandler(t, stub)
	if rec := serve(h, http.MethodPost, "/api/projects/p1/folders", `{"name":"F"}`, "user-a"); rec.Code != http.StatusCreated {
		t.Fatalf("create folder status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodPost, "/api/projects/p1/folders/f1/move", `{"parent_id":""}`, "user-a"); rec.Code != http.StatusOK {
		t.Fatalf("move folder status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodPost, "/api/projects/p1/assets", `{"asset_id":"a1","version":2}`, "user-a"); rec.Code != http.StatusCreated {
		t.Fatalf("link asset status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodDelete, "/api/projects/p1/assets/l1", "", "user-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unlinked":true`) {
		t.Fatalf("unlink asset status=%d body=%s", rec.Code, rec.Body.String())
	}
	stub.canvasLink = api.CanvasLink{ID: "cl1", CanvasID: "c1"}
	stub.canvasList = []api.CanvasSummary{{ID: "c1", Title: "C"}}
	if rec := serve(h, http.MethodPost, "/api/projects/p1/canvases", `{"canvas_id":"c1"}`, "user-a"); rec.Code != http.StatusCreated {
		t.Fatalf("bind canvas status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, "/api/projects/p1/canvases", "", "user-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"c1"`) {
		t.Fatalf("list canvases status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodDelete, "/api/projects/p1/canvases/c1", "", "user-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"unlinked":true`) {
		t.Fatalf("unbind canvas status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, "/api/projects/p1/history?limit=5", "", "user-a"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"entries"`) {
		t.Fatalf("history status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, "/api/admin/projects/summary", "", "admin"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"summary"`) {
		t.Fatalf("summary status=%d body=%s", rec.Code, rec.Body.String())
	}
	stub.adminErr = api.ErrDenied
	if rec := serve(h, http.MethodGet, "/api/admin/projects/summary", "", "user-a"); rec.Code != http.StatusForbidden {
		t.Fatalf("denied summary status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, http.MethodGet, "/api/nope", "", "user-a"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown route status=%d", rec.Code)
	}
}

func TestHandler_ErrorClassification(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalid, http.StatusBadRequest, "project.invalid"},
		{api.ErrDenied, http.StatusForbidden, "project.denied"},
		{api.ErrNotFound, http.StatusNotFound, "project.not_found"},
		{api.ErrConflict, http.StatusConflict, "project.conflict"},
		{api.ErrArchived, http.StatusConflict, "project.archived"},
		{api.ErrRevisionConflict, http.StatusConflict, "project.revision_conflict"},
		{api.ErrWriteBusy, http.StatusConflict, "project.write_busy"},
		{api.ErrWriteExpired, http.StatusConflict, "project.write_expired"},
		{api.ErrInUse, http.StatusConflict, "project.in_use"},
		{api.ErrUndecidable, http.StatusConflict, "project.occupancy_undecidable"},
		{api.ErrUnavailable, http.StatusServiceUnavailable, "project.unavailable"},
		{errors.New("boom"), http.StatusInternalServerError, "project.error"},
	}
	for _, tc := range cases {
		stub := &stubService{getErr: tc.err}
		h := newHandler(t, stub)
		rec := serve(h, http.MethodGet, "/api/projects/p1", "", "user-a")
		if rec.Code != tc.status {
			t.Fatalf("%v: status=%d want %d body=%s", tc.err, rec.Code, tc.status, rec.Body.String())
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if body["code"] != tc.code {
			t.Fatalf("%v: code=%q want %q", tc.err, body["code"], tc.code)
		}
		if tc.code == "project.error" && body["message"] != "project request failed" {
			t.Fatalf("internal error leaked message: %q", body["message"])
		}
	}
}
