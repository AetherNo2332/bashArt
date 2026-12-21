package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/modules/workbench/api"
)

type fakeService struct {
	result           api.Result
	err              error
	lastRequest      api.TaskRequest
	savedTool        api.Tool
	savedPreset      api.Preset
	lastPrincipal    api.Principal
	adminTools       []api.Tool
	adminErr         error
	adminCalls       int
	listToolsInclude []bool
}

func (f *fakeService) Submit(_ context.Context, p api.Principal, req api.TaskRequest) (api.Result, error) {
	f.lastPrincipal, f.lastRequest = p, req
	return f.result, f.err
}
func (f *fakeService) ListTools(_ context.Context, includeDisabled bool) ([]api.Tool, error) {
	f.listToolsInclude = append(f.listToolsInclude, includeDisabled)
	return []api.Tool{{ID: "t1", Name: "Tool"}}, f.err
}
func (f *fakeService) ListAdminTools(_ context.Context, p api.Principal) ([]api.Tool, error) {
	f.adminCalls++
	f.lastPrincipal = p
	if f.adminErr != nil {
		return nil, f.adminErr
	}
	if f.adminTools != nil {
		return f.adminTools, nil
	}
	return []api.Tool{
		{ID: "t1", Name: "Tool", Enabled: true},
		{ID: "t2", Name: "Disabled Tool", Enabled: false},
	}, nil
}
func (f *fakeService) ListPresets(context.Context, string, bool) ([]api.Preset, error) {
	return []api.Preset{{ID: "p1", Name: "Preset"}}, f.err
}
func (f *fakeService) SaveTool(_ context.Context, p api.Principal, tool api.Tool) (api.Tool, error) {
	f.lastPrincipal, f.savedTool = p, tool
	return tool, f.err
}
func (f *fakeService) DeleteTool(context.Context, api.Principal, string) error { return f.err }
func (f *fakeService) SavePreset(_ context.Context, p api.Principal, preset api.Preset) (api.Preset, error) {
	f.lastPrincipal, f.savedPreset = p, preset
	return preset, f.err
}
func (f *fakeService) DeletePreset(context.Context, api.Principal, string) error { return f.err }
func (f *fakeService) ListTasks(context.Context, api.Principal, int, int) ([]api.TaskItem, int, error) {
	return []api.TaskItem{{Submission: api.Submission{ID: "s1"}}}, 1, f.err
}

func newTestHandler(svc *fakeService, auth bool) *Handler {
	h, err := New(Deps{Service: svc, Principal: func(*http.Request) (api.Principal, error) {
		if !auth {
			return api.Principal{}, errors.New("no session")
		}
		return api.Principal{UserID: "user-1", OwnerKind: "user", Actor: "user"}, nil
	}})
	if err != nil {
		panic(err)
	}
	return h
}

func TestPublicToolsAndPresetsNeedNoSession(t *testing.T) {
	h := newTestHandler(&fakeService{}, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/tools", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"t1"`) {
		t.Fatalf("tools status=%d body=%s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/tools/t1/presets", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"p1"`) {
		t.Fatalf("presets status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestSubmitAndListTasksUseAuthenticatedPrincipal(t *testing.T) {
	svc := &fakeService{result: api.Result{TaskID: "task-1", SubmissionID: "sub-1"}}
	h := newTestHandler(svc, true)
	body := `{"kind":"image","tool_id":"t1","prompt":"a cat","model":"image-logical","parameters":{"quality":"standard"}}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workbench/tasks", strings.NewReader(body)))
	if rec.Code != http.StatusCreated || svc.lastPrincipal.UserID != "user-1" || svc.lastRequest.Prompt != "a cat" {
		t.Fatalf("submit status=%d principal=%+v request=%+v body=%s", rec.Code, svc.lastPrincipal, svc.lastRequest, rec.Body)
	}
	svc.result.Replayed = true
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workbench/tasks", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/tasks?limit=10&offset=0", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestUnauthorizedErrorsAndAdminMutationBodies(t *testing.T) {
	svc := &fakeService{}
	h := newTestHandler(svc, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workbench/tasks", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d", rec.Code)
	}
	h = newTestHandler(svc, true)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workbench/admin/tools",
		strings.NewReader(`{"kind":"image","name":"N","capability_json":"{}"}`)))
	if rec.Code != http.StatusCreated || svc.savedTool.Name != "N" {
		t.Fatalf("save tool status=%d saved=%+v", rec.Code, svc.savedTool)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/workbench/admin/presets/p-9",
		strings.NewReader(`{"tool_id":"t1","name":"P"}`)))
	if rec.Code != http.StatusCreated || svc.savedPreset.ID != "p-9" {
		t.Fatalf("save preset status=%d preset=%+v", rec.Code, svc.savedPreset)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workbench/tasks", strings.NewReader(`{"unknown":true}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status=%d", rec.Code)
	}
}

func TestErrorClassification(t *testing.T) {
	cases := []struct {
		err  error
		want int
	}{
		{api.ErrInvalid, http.StatusBadRequest},
		{api.ErrDenied, http.StatusForbidden},
		{api.ErrNotFound, http.StatusNotFound},
		{api.ErrBatchConflict, http.StatusConflict},
		{api.ErrFingerprintMismatch, http.StatusConflict},
		{api.ErrChargeLimitExceeded, http.StatusConflict},
		{api.ErrDisabled, http.StatusConflict},
		{api.ErrUnavailable, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		svc := &fakeService{err: tc.err}
		h := newTestHandler(svc, true)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/tasks", nil))
		if rec.Code != tc.want {
			t.Errorf("%v status=%d want=%d body=%s", tc.err, rec.Code, tc.want, rec.Body)
			continue
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] == "" {
			t.Errorf("%v response body=%s", tc.err, rec.Body)
		}
	}
}

func TestAdminToolsListIncludesDisabledAndIsGated(t *testing.T) {
	// Unauthenticated callers are refused before the service is touched.
	svc := &fakeService{}
	h := newTestHandler(svc, false)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/admin/tools", nil))
	if rec.Code != http.StatusUnauthorized || svc.adminCalls != 0 {
		t.Fatalf("anonymous admin tools status=%d calls=%d body=%s", rec.Code, svc.adminCalls, rec.Body)
	}

	// The module's admin gate rejects a non-administrator principal.
	denied := &fakeService{adminErr: api.ErrDenied}
	h = newTestHandler(denied, true)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/admin/tools", nil))
	if rec.Code != http.StatusForbidden || denied.adminCalls != 1 || denied.lastPrincipal.UserID != "user-1" {
		t.Fatalf("non-admin admin tools status=%d calls=%d principal=%+v body=%s",
			rec.Code, denied.adminCalls, denied.lastPrincipal, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), `"code":"workbench.denied"`) {
		t.Fatalf("non-admin body = %s", rec.Body)
	}

	// An administrator receives the complete catalog, including disabled tools.
	adminSvc := &fakeService{}
	h = newTestHandler(adminSvc, true)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/admin/tools", nil))
	if rec.Code != http.StatusOK || adminSvc.adminCalls != 1 || adminSvc.lastPrincipal.UserID != "user-1" {
		t.Fatalf("admin tools status=%d calls=%d principal=%+v body=%s",
			rec.Code, adminSvc.adminCalls, adminSvc.lastPrincipal, rec.Body)
	}
	var listed struct {
		Tools []api.Tool `json:"tools"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil || len(listed.Tools) != 2 {
		t.Fatalf("admin tools decode err=%v tools=%+v body=%s", err, listed.Tools, rec.Body)
	}
	if listed.Tools[0].ID != "t1" || !listed.Tools[0].Enabled || listed.Tools[1].ID != "t2" || listed.Tools[1].Enabled {
		t.Fatalf("admin tools = %+v", listed.Tools)
	}

	// The public list stays enabled-only and keeps its own path.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/workbench/tools", nil))
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "t2") || len(adminSvc.listToolsInclude) != 1 ||
		adminSvc.listToolsInclude[0] {
		t.Fatalf("public tools status=%d include=%v body=%s", rec.Code, adminSvc.listToolsInclude, rec.Body)
	}

	// Existing POST admin CRUD on the same path still routes to save.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/workbench/admin/tools",
		strings.NewReader(`{"kind":"image","name":"N","capability_json":"{}"}`)))
	if rec.Code != http.StatusCreated || adminSvc.savedTool.Name != "N" || adminSvc.adminCalls != 1 {
		t.Fatalf("POST admin tools status=%d saved=%+v adminCalls=%d body=%s",
			rec.Code, adminSvc.savedTool, adminSvc.adminCalls, rec.Body)
	}
}
