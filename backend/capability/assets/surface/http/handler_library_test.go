package http

// Caller-facing resource library, folder listing, recycle-bin lifecycle, scope
// binding and storage-connection probe HTTP contracts. The surface only parses
// wire input, binds the resolved caller as owner and forwards to the capability;
// every response/error code asserted here is the stable wire contract.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/assets/api"
)

type scopeCall struct {
	UserID     string
	ResourceID string
	Scope      api.ResourceScope
}

type libraryServices struct {
	*fakeAdminServices

	listFilters []api.AdminResourceFilter
	listPage    api.AdminResourcePage
	listErr     error

	trashUser    string
	trashCalls   [][]string
	trashResult  api.TrashResult
	trashErr     error
	restoreUser  string
	restoreCalls [][]string
	restoreRes   api.RestoreResult
	restoreErr   error
	callerDelete string
	deleteCalls  [][]string
	deleteResult api.DeleteResult
	deleteErr    error

	bindCalls   []scopeCall
	bindErr     error
	unbindCalls []scopeCall
	unbindErr   error

	folderOwner   string
	folderFilters []api.AssetFolderFilter
	folderPage    api.AssetFolderPage
	folderErr     error

	probeResult api.StorageProbeResult
	probeErr    error

	ossUserOSS UserOSS
}

func (s *libraryServices) ListResources(_ context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error) {
	s.listFilters = append(s.listFilters, filter)
	if s.listErr != nil {
		return api.AdminResourcePage{}, s.listErr
	}
	return s.listPage, nil
}

func (s *libraryServices) TrashResources(_ context.Context, userID string, ids []string) (api.TrashResult, error) {
	s.trashUser = userID
	s.trashCalls = append(s.trashCalls, ids)
	if s.trashErr != nil {
		return api.TrashResult{}, s.trashErr
	}
	return s.trashResult, nil
}

func (s *libraryServices) RestoreResources(_ context.Context, userID string, ids []string) (api.RestoreResult, error) {
	s.restoreUser = userID
	s.restoreCalls = append(s.restoreCalls, ids)
	if s.restoreErr != nil {
		return api.RestoreResult{}, s.restoreErr
	}
	return s.restoreRes, nil
}

func (s *libraryServices) DeleteResources(_ context.Context, userID string, ids []string) (api.DeleteResult, error) {
	s.callerDelete = userID
	s.deleteCalls = append(s.deleteCalls, ids)
	if s.deleteErr != nil {
		return api.DeleteResult{}, s.deleteErr
	}
	return s.deleteResult, nil
}

func (s *libraryServices) BindResourceScope(_ context.Context, userID, resourceID string, scope api.ResourceScope) error {
	s.bindCalls = append(s.bindCalls, scopeCall{UserID: userID, ResourceID: resourceID, Scope: scope})
	return s.bindErr
}

func (s *libraryServices) UnbindResourceScope(_ context.Context, userID, resourceID string, scope api.ResourceScope) error {
	s.unbindCalls = append(s.unbindCalls, scopeCall{UserID: userID, ResourceID: resourceID, Scope: scope})
	return s.unbindErr
}

func (s *libraryServices) ListFolders(_ context.Context, ownerUserID string, filter api.AssetFolderFilter) (api.AssetFolderPage, error) {
	s.folderOwner = ownerUserID
	s.folderFilters = append(s.folderFilters, filter)
	if s.folderErr != nil {
		return api.AssetFolderPage{}, s.folderErr
	}
	return s.folderPage, nil
}

func (s *libraryServices) TestPlatformStorage(_ context.Context) (api.StorageProbeResult, error) {
	if s.probeErr != nil {
		return api.StorageProbeResult{}, s.probeErr
	}
	return s.probeResult, nil
}

func newLibraryHandler(t *testing.T, services *libraryServices) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Resources:   services,
		Catalog:     services,
		Media:       services,
		Maintenance: services,
		ReadTokens:  services,
		Admin:       services,
		UserOSS:     services.ossUserOSS,
		UserID: func(r *http.Request) (string, bool) {
			user := r.Header.Get("X-User-ID")
			return user, user != ""
		},
		AdminActor: func(r *http.Request) (string, error) {
			actor := r.Header.Get("X-Admin-Actor")
			if actor == "" {
				return "", errors.New("not an administrator")
			}
			return actor, nil
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return handler
}

func libraryRequest(method, target, body string) *http.Request {
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	req.Header.Set("X-User-ID", "u1")
	req.Header.Set("X-Admin-Actor", "admin")
	return req
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("body is not JSON (%v): %s", err, rec.Body.String())
	}
	return out
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON (%v): %s", err, rec.Body.String())
	}
	return body["code"]
}

func TestResources_ListPaginatesFiltersAndBindsCaller(t *testing.T) {
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.listPage = api.AdminResourcePage{
		Items:    []api.AdminResourceItem{{Resource: api.Resource{ID: "r1", UserID: "u1"}}, {Resource: api.Resource{ID: "r2", UserID: "u1"}}},
		Total:    7,
		Page:     2,
		PageSize: 5,
	}
	handler := newLibraryHandler(t, services)

	target := "/assets/resources?kind=image&keyword=hero&location=object_storage&project_id=p1&canvas_id=c1&sort=stored_bytes_desc&page=2&page_size=5"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, target, ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.listFilters) != 1 {
		t.Fatalf("list calls = %d, want 1", len(services.listFilters))
	}
	got := services.listFilters[0]
	if got.UserID != "u1" || got.State != api.ResourceStateActive || got.Kind != "image" || got.Keyword != "hero" ||
		got.Location != "object_storage" || got.Sort != api.SortStoredBytesDesc || got.Page != 2 || got.PageSize != 5 {
		t.Fatalf("filter = %+v", got)
	}
	if len(got.Scopes) != 2 || got.Scopes[0] != (api.ResourceScope{Type: "project", ID: "p1"}) ||
		got.Scopes[1] != (api.ResourceScope{Type: "canvas", ID: "c1"}) {
		t.Fatalf("scopes = %+v", got.Scopes)
	}
	body := decodeBody[struct {
		Items    []api.Resource `json:"items"`
		Total    int64          `json:"total"`
		Page     int            `json:"page"`
		PageSize int            `json:"page_size"`
	}](t, rec)
	if body.Total != 7 || body.Page != 2 || body.PageSize != 5 || len(body.Items) != 2 || body.Items[0].ID != "r1" {
		t.Fatalf("body = %+v", body)
	}

	// trashed=true and state=trashed both select the recycle bin; explicit
	// generic scope_type/scope_id pair is accepted too.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources?trashed=true&scope_type=folder&scope_id=f9", ""))
	if rec.Code != http.StatusOK || len(services.listFilters) != 2 {
		t.Fatalf("trashed list: status=%d calls=%d", rec.Code, len(services.listFilters))
	}
	got = services.listFilters[1]
	if got.State != api.ResourceStateTrashed || len(got.Scopes) != 1 || got.Scopes[0] != (api.ResourceScope{Type: "folder", ID: "f9"}) {
		t.Fatalf("trashed filter = %+v", got)
	}

	// Invalid queries are refused before the capability is called.
	for _, tc := range []struct {
		name   string
		target string
	}{
		{"bad_page", "/assets/resources?page=abc"},
		{"bad_page_size", "/assets/resources?page_size=xyz"},
		{"bad_state", "/assets/resources?state=deleted"},
		{"bad_trashed", "/assets/resources?trashed=maybe"},
		{"conflict", "/assets/resources?state=active&trashed=true"},
		{"half_scope", "/assets/resources?scope_type=project"},
		{"half_scope_id", "/assets/resources?scope_id=p1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, libraryRequest(http.MethodGet, tc.target, ""))
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "assets.invalid_input" {
				t.Fatalf("status=%d code=%s, want 400 assets.invalid_input", rec.Code, errorCode(t, rec))
			}
		})
	}
	if len(services.listFilters) != 2 {
		t.Fatalf("invalid queries reached the port: %d calls", len(services.listFilters))
	}

	// A caller cannot widen the owner scope through user_id; self is accepted.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources?user_id=u2", ""))
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "assets.forbidden" {
		t.Fatalf("foreign user_id: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources?user_id=u1", ""))
	if rec.Code != http.StatusOK || len(services.listFilters) != 3 || services.listFilters[2].UserID != "u1" {
		t.Fatalf("self user_id: status=%d calls=%d", rec.Code, len(services.listFilters))
	}

	// Unauthenticated reads are 401; wrong methods are 405.
	rec = httptest.NewRecorder()
	anon := httptest.NewRequest(http.MethodGet, "/assets/resources", nil)
	handler.ServeHTTP(rec, anon)
	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "assets.unauthenticated" {
		t.Fatalf("anonymous list: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources", `{}`))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /assets/resources status = %d, want 405", rec.Code)
	}

	// A classified capability error is mapped, not swallowed.
	services.listErr = api.ErrInvalidInput
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources?sort=bad", ""))
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "assets.invalid_input" {
		t.Fatalf("classified list error: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
}

func TestTrash_ListRestorePurgeEndpoints(t *testing.T) {
	services := &libraryServices{
		fakeAdminServices: &fakeAdminServices{},
		trashResult: api.TrashResult{
			Trashed:    []string{"r1"},
			Referenced: []string{"r2"},
			NotFound:   []string{"r3"},
			Outcomes: []api.ResourceOutcome{
				{ResourceID: "r1", Outcome: api.OutcomeTrashed},
				{ResourceID: "r2", Outcome: api.OutcomeReferenced, Reason: api.ReasonReferenced},
				{ResourceID: "r3", Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound},
			},
		},
		restoreRes: api.RestoreResult{
			Restored: []string{"r1"},
			NotFound: []string{"r3"},
			Outcomes: []api.ResourceOutcome{
				{ResourceID: "r1", Outcome: api.OutcomeRestored},
				{ResourceID: "r3", Outcome: api.OutcomeNotFound, Reason: api.ReasonNotFound},
			},
		},
		deleteResult: api.DeleteResult{
			Deleted: []string{"r1"},
			Failed:  []string{"r2"},
			Outcomes: []api.ResourceOutcome{
				{ResourceID: "r1", Outcome: api.OutcomeDeleted},
				{ResourceID: "r2", Outcome: api.OutcomeFailed, Reason: api.ReasonDeleteFailed},
			},
		},
	}
	handler := newLibraryHandler(t, services)

	// GET /assets/trash always lists trashed rows of the resolved caller even
	// when the query tries to flip state; scope filters narrow it.
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/trash?state=active&project_id=p1", ""))
	if rec.Code != http.StatusOK || len(services.listFilters) != 1 {
		t.Fatalf("trash list: status=%d calls=%d", rec.Code, len(services.listFilters))
	}
	got := services.listFilters[0]
	if got.UserID != "u1" || got.State != api.ResourceStateTrashed || len(got.Scopes) != 1 || got.Scopes[0].Type != "project" {
		t.Fatalf("trash filter = %+v", got)
	}

	// POST /assets/resources/trash: resolved caller + ids forwarded; classified
	// result returned as 200 JSON with PascalCase DTO fields.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/trash", `{"resource_ids":["r1","r2","r3"]}`))
	if rec.Code != http.StatusOK || services.trashUser != "u1" || len(services.trashCalls) != 1 || len(services.trashCalls[0]) != 3 {
		t.Fatalf("trash: status=%d user=%q calls=%+v", rec.Code, services.trashUser, services.trashCalls)
	}
	trashBody := decodeBody[struct {
		Result api.TrashResult `json:"result"`
	}](t, rec)
	if len(trashBody.Result.Trashed) != 1 || trashBody.Result.Trashed[0] != "r1" ||
		len(trashBody.Result.Referenced) != 1 || trashBody.Result.Referenced[0] != "r2" ||
		len(trashBody.Result.Outcomes) != 3 || trashBody.Result.Outcomes[1].Reason != api.ReasonReferenced {
		t.Fatalf("trash result body = %+v", trashBody.Result)
	}

	// POST /assets/resources/restore.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/restore", `{"resource_ids":["r1","r3"]}`))
	if rec.Code != http.StatusOK || services.restoreUser != "u1" || len(services.restoreCalls) != 1 || len(services.restoreCalls[0]) != 2 {
		t.Fatalf("restore: status=%d user=%q calls=%+v", rec.Code, services.restoreUser, services.restoreCalls)
	}
	restoreBody := decodeBody[struct {
		Result api.RestoreResult `json:"result"`
	}](t, rec)
	if len(restoreBody.Result.Restored) != 1 || restoreBody.Result.Restored[0] != "r1" ||
		len(restoreBody.Result.Outcomes) != 2 || restoreBody.Result.Outcomes[0].Outcome != api.OutcomeRestored {
		t.Fatalf("restore result body = %+v", restoreBody.Result)
	}

	// POST /assets/resources/purge maps to the hard-delete arbitration.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/purge", `{"resource_ids":["r1","r2"]}`))
	if rec.Code != http.StatusOK || services.callerDelete != "u1" || len(services.deleteCalls) != 1 || len(services.deleteCalls[0]) != 2 {
		t.Fatalf("purge: status=%d user=%q calls=%+v", rec.Code, services.callerDelete, services.deleteCalls)
	}
	purgeBody := decodeBody[struct {
		Result api.DeleteResult `json:"result"`
	}](t, rec)
	if len(purgeBody.Result.Deleted) != 1 || purgeBody.Result.Deleted[0] != "r1" ||
		len(purgeBody.Result.Failed) != 1 || purgeBody.Result.Failed[0] != "r2" ||
		len(purgeBody.Result.Outcomes) != 2 || purgeBody.Result.Outcomes[1].Reason != api.ReasonDeleteFailed {
		t.Fatalf("purge result body = %+v", purgeBody.Result)
	}
	// DELETE is the guard-exempt spelling of the same purge batch, so an
	// over-limit account can still reclaim storage through the surface.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodDelete, "/assets/resources/purge", `{"resource_ids":["r1"]}`))
	if rec.Code != http.StatusOK || len(services.deleteCalls) != 2 || len(services.deleteCalls[1]) != 1 {
		t.Fatalf("DELETE purge: status=%d calls=%+v", rec.Code, services.deleteCalls)
	}

	// Empty lists and malformed bodies are refused before any port call.
	for _, tc := range []struct {
		name, path, body string
	}{
		{"trash_empty", "/assets/resources/trash", `{"resource_ids":[]}`},
		{"trash_malformed", "/assets/resources/trash", `{"resource_ids":["r1"]} {}`},
		{"restore_empty", "/assets/resources/restore", `{"resource_ids":[]}`},
		{"purge_empty", "/assets/resources/purge", `{"resource_ids":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, libraryRequest(http.MethodPost, tc.path, tc.body))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
			}
		})
	}
	if len(services.trashCalls) != 1 || len(services.restoreCalls) != 1 || len(services.deleteCalls) != 2 {
		t.Fatalf("invalid bodies reached ports: trash=%d restore=%d delete=%d", len(services.trashCalls), len(services.restoreCalls), len(services.deleteCalls))
	}

	// Wrong methods and anonymous calls are classified at the surface.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources/trash", ""))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET trash action status = %d, want 405", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources/purge", ""))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST, DELETE" {
		t.Fatalf("GET purge: status=%d allow=%q, want 405 with Allow POST, DELETE", rec.Code, rec.Header().Get("Allow"))
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/assets/resources/trash", strings.NewReader(`{"resource_ids":["r1"]}`)))
	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "assets.unauthenticated" {
		t.Fatalf("anonymous trash action: status=%d code=%s", rec.Code, errorCode(t, rec))
	}

	// Capability errors keep their classified wire mapping.
	services.trashErr = api.ErrInvalidInput
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/trash", `{"resource_ids":["r1"]}`))
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "assets.invalid_input" {
		t.Fatalf("trash error: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
}

func TestResourceScopes_BindUnbindHTTP(t *testing.T) {
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/r1/scopes", `{"scope_type":"project","scope_id":"p1"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("bind status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.bindCalls) != 1 {
		t.Fatalf("bind calls = %d, want 1", len(services.bindCalls))
	}
	call := services.bindCalls[0]
	if call.UserID != "u1" || call.ResourceID != "r1" || call.Scope != (api.ResourceScope{Type: "project", ID: "p1"}) {
		t.Fatalf("bind call = %+v", call)
	}
	body := decodeBody[struct {
		Scope api.ResourceScope `json:"scope"`
	}](t, rec)
	if body.Scope != (api.ResourceScope{Type: "project", ID: "p1"}) {
		t.Fatalf("bind response = %+v", body)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodDelete, "/assets/resources/r1/scopes?scope_type=canvas&scope_id=c9", ""))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unbind status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.unbindCalls) != 1 {
		t.Fatalf("unbind calls = %d, want 1", len(services.unbindCalls))
	}
	call = services.unbindCalls[0]
	if call.UserID != "u1" || call.ResourceID != "r1" || call.Scope != (api.ResourceScope{Type: "canvas", ID: "c9"}) {
		t.Fatalf("unbind call = %+v", call)
	}

	// Malformed JSON/trailing data is 400 before the port.
	for _, body := range []string{`{`, `{"scope_type":"project","scope_id":"p1"} {}`} {
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/r1/scopes", body))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("malformed bind body %q: status = %d, want 400", body, rec.Code)
		}
	}
	if len(services.bindCalls) != 1 {
		t.Fatalf("malformed bind reached port: %d calls", len(services.bindCalls))
	}

	// A classified bind failure (missing/foreign/invalid/trashed) is forwarded.
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrInvalidInput, http.StatusBadRequest, "assets.invalid_input"},
		{api.ErrNotFound, http.StatusNotFound, "assets.not_found"},
		{api.ErrReferenced, http.StatusConflict, "assets.referenced"},
	} {
		services.bindErr = tc.err
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/resources/r1/scopes", `{"scope_type":"project","scope_id":"p1"}`))
		if rec.Code != tc.status || errorCode(t, rec) != tc.code {
			t.Fatalf("bind error %v: status=%d code=%s, want %d %s", tc.err, rec.Code, errorCode(t, rec), tc.status, tc.code)
		}
	}
	services.unbindErr = api.ErrNotFound
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodDelete, "/assets/resources/r1/scopes?scope_type=project&scope_id=p1", ""))
	if rec.Code != http.StatusNotFound || errorCode(t, rec) != "assets.not_found" {
		t.Fatalf("unbind error: status=%d code=%s", rec.Code, errorCode(t, rec))
	}

	// Wrong methods, unauthenticated calls and unknown scope subpaths.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPut, "/assets/resources/r1/scopes", `{}`))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST, DELETE" {
		t.Fatalf("PUT scopes: status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/assets/resources/r1/scopes", strings.NewReader(`{}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous bind status = %d, want 401", rec.Code)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/resources/r1/other", ""))
	if rec.Code != http.StatusNotFound || errorCode(t, rec) != "assets.route" {
		t.Fatalf("unknown resource subpath: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
}

func TestFolders_ListPaginatesFiltersAndCreates(t *testing.T) {
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.folderPage = api.AssetFolderPage{
		Items:    []api.AssetFolder{{ID: "f2", OwnerUserID: "u1", ParentID: "f1", Name: "Shots"}},
		Total:    3,
		Page:     2,
		PageSize: 10,
	}
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/catalog/folders?parent_id=f1&keyword=Shot&sort=name_asc&page=2&page_size=10", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("folder list status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if services.folderOwner != "u1" || len(services.folderFilters) != 1 {
		t.Fatalf("folder calls: owner=%q filters=%d", services.folderOwner, len(services.folderFilters))
	}
	got := services.folderFilters[0]
	if got.OwnerUserID != "u1" || got.ParentID != "f1" || got.Keyword != "Shot" || got.RootOnly ||
		got.Sort != api.SortNameAsc || got.Page != 2 || got.PageSize != 10 {
		t.Fatalf("folder filter = %+v", got)
	}
	body := decodeBody[struct {
		Items    []api.AssetFolder `json:"items"`
		Total    int64             `json:"total"`
		Page     int               `json:"page"`
		PageSize int               `json:"page_size"`
	}](t, rec)
	if body.Total != 3 || body.Page != 2 || body.PageSize != 10 || len(body.Items) != 1 || body.Items[0].ID != "f2" {
		t.Fatalf("folder page body = %+v", body)
	}

	// root=true lists top-level folders; foreign user_id is refused; invalid
	// root values are 400 before the port.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/catalog/folders?root=true", ""))
	if rec.Code != http.StatusOK || len(services.folderFilters) != 2 || !services.folderFilters[1].RootOnly {
		t.Fatalf("root folders: status=%d filters=%+v", rec.Code, services.folderFilters)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/catalog/folders?root=maybe", ""))
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "assets.invalid_input" {
		t.Fatalf("bad root: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/catalog/folders?page=abc", ""))
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "assets.invalid_input" {
		t.Fatalf("bad page: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
	if len(services.folderFilters) != 2 {
		t.Fatalf("invalid folder queries reached port: %d calls", len(services.folderFilters))
	}

	// POST on the same path still creates a folder through the catalog port.
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/catalog/folders", `{"parent_id":"f1","name":"New"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create folder status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPut, "/assets/catalog/folders", `{}`))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, POST" {
		t.Fatalf("PUT folders: status=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/catalog/folders", nil))
	if rec.Code != http.StatusUnauthorized || errorCode(t, rec) != "assets.unauthenticated" {
		t.Fatalf("anonymous folder list: status=%d code=%s", rec.Code, errorCode(t, rec))
	}

	// Capability validation errors keep their classified mapping.
	services.folderErr = api.ErrInvalidInput
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/catalog/folders?sort=bad", ""))
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "assets.invalid_input" {
		t.Fatalf("folder error: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
}

func TestStorageProbe_HTTPVerdictsAndErrors(t *testing.T) {
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.probeResult = api.StorageProbeResult{
		OK: true, Reason: api.StorageProbeOK, Digest: "abc", Bytes: 31, Message: "",
	}
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, adminRequest(http.MethodPost, "/assets/admin/storage/test", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("probe status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := decodeBody[struct {
		Probe api.StorageProbeResult `json:"probe"`
	}](t, rec)
	if !body.Probe.OK || body.Probe.Reason != api.StorageProbeOK || body.Probe.Digest != "abc" || body.Probe.Bytes != 31 {
		t.Fatalf("probe body = %+v", body.Probe)
	}

	// A backing-store failure is a classified 503 storage_unavailable, never a
	// 200 OK=false and never the generic store code.
	services.probeErr = api.ErrStorageConnectionFailed
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, adminRequest(http.MethodPost, "/assets/admin/storage/test", nil))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "assets.storage_unavailable" {
		t.Fatalf("probe failure: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
	services.probeErr = api.ErrStoreUnavailable
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, adminRequest(http.MethodPost, "/assets/admin/storage/test", nil))
	if rec.Code != http.StatusServiceUnavailable || errorCode(t, rec) != "assets.unavailable" {
		t.Fatalf("generic store failure: status=%d code=%s", rec.Code, errorCode(t, rec))
	}

	// Only a live administrator may trigger the probe.
	rec = httptest.NewRecorder()
	req := adminRequest(http.MethodPost, "/assets/admin/storage/test", nil)
	req.Header.Del("X-Admin-Actor")
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "assets.forbidden" {
		t.Fatalf("non-admin probe: status=%d code=%s", rec.Code, errorCode(t, rec))
	}
}

func TestAdminResources_ListAcceptsStateScopeAndSort(t *testing.T) {
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.listPage = api.AdminResourcePage{Items: []api.AdminResourceItem{}, Total: 0, Page: 1, PageSize: 50}
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, adminRequest(http.MethodGet, "/assets/admin/resources?user_id=u2&state=trashed&project_id=p1&canvas_id=c1&sort=stored_bytes_asc&page=1&page_size=50", nil))
	if rec.Code != http.StatusOK || len(services.listFilters) != 1 {
		t.Fatalf("admin list: status=%d calls=%d body=%s", rec.Code, len(services.listFilters), rec.Body.String())
	}
	got := services.listFilters[0]
	if got.UserID != "u2" || got.State != api.ResourceStateTrashed || got.Sort != api.SortStoredBytesAsc ||
		got.Page != 1 || got.PageSize != 50 || len(got.Scopes) != 2 {
		t.Fatalf("admin filter = %+v", got)
	}
	if got.Scopes[0] != (api.ResourceScope{Type: "project", ID: "p1"}) || got.Scopes[1] != (api.ResourceScope{Type: "canvas", ID: "c1"}) {
		t.Fatalf("admin scopes = %+v", got.Scopes)
	}

	// The admin surface keeps spanning owners when user_id is omitted and keeps
	// the historical "all states" default when state/trashed are omitted.
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, adminRequest(http.MethodGet, "/assets/admin/resources", nil))
	if rec.Code != http.StatusOK || len(services.listFilters) != 2 {
		t.Fatalf("admin default list: status=%d calls=%d", rec.Code, len(services.listFilters))
	}
	got = services.listFilters[1]
	if got.UserID != "" || got.State != "" || got.Sort != "" {
		t.Fatalf("admin default filter = %+v", got)
	}
}

func TestWriteClassified_DeletionPendingAndStorageUnavailable(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{api.ErrDeletionPending, http.StatusConflict, "assets.deletion_pending"},
		{api.ErrStorageConnectionFailed, http.StatusServiceUnavailable, "assets.storage_unavailable"},
	} {
		rec := httptest.NewRecorder()
		WriteClassified(rec, tc.err)
		if rec.Code != tc.status || errorCode(t, rec) != tc.code {
			t.Fatalf("%v: status=%d code=%s, want %d %s", tc.err, rec.Code, errorCode(t, rec), tc.status, tc.code)
		}
		// Wrapping keeps the classified mapping.
		rec = httptest.NewRecorder()
		WriteClassified(rec, errors.Join(tc.err, errors.New("detail")))
		if rec.Code != tc.status || errorCode(t, rec) != tc.code {
			t.Fatalf("wrapped %v: status=%d code=%s, want %d %s", tc.err, rec.Code, errorCode(t, rec), tc.status, tc.code)
		}
	}
}
