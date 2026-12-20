package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/assets/access"
	"bashart/backend/capability/assets/api"
)

// fakeAdminServices satisfies every handler Deps interface used by the admin
// routes. The other ports are zero stubs: the admin surface only forwards the
// management calls, it never re-implements the capability rules.
type fakeAdminServices struct {
	page        api.AdminResourcePage
	stats       api.AdminStorageStats
	result      api.DeleteResult
	err         error
	listCalls   []api.AdminResourceFilter
	deleteCalls [][]string
}

// AdminResources.

func (f *fakeAdminServices) ListResources(_ context.Context, filter api.AdminResourceFilter) (api.AdminResourcePage, error) {
	f.listCalls = append(f.listCalls, filter)
	if f.err != nil {
		return api.AdminResourcePage{}, f.err
	}
	return f.page, nil
}

func (f *fakeAdminServices) StorageStats(_ context.Context) (api.AdminStorageStats, error) {
	if f.err != nil {
		return api.AdminStorageStats{}, f.err
	}
	return f.stats, nil
}

func (f *fakeAdminServices) DeleteResourcesAsAdmin(_ context.Context, resourceIDs []string) (api.DeleteResult, error) {
	f.deleteCalls = append(f.deleteCalls, resourceIDs)
	if f.err != nil {
		return api.DeleteResult{}, f.err
	}
	return f.result, nil
}

func (f *fakeAdminServices) TestPlatformStorage(_ context.Context) (api.StorageProbeResult, error) {
	if f.err != nil {
		return api.StorageProbeResult{}, f.err
	}
	return api.StorageProbeResult{OK: true}, nil
}

func (f *fakeAdminServices) ReadResourceAsAdmin(_ context.Context, resourceID string) (api.Resource, []byte, error) {
	if f.err != nil {
		return api.Resource{}, nil, f.err
	}
	return api.Resource{}, nil, api.ErrNotFound
}

// ResourceManager (zero stubs; the admin routes never call these).

func (f *fakeAdminServices) ReserveUpload(context.Context, api.UploadRequest) (api.Reservation, error) {
	return api.Reservation{}, nil
}
func (f *fakeAdminServices) ReleaseUpload(context.Context, string, string) error { return nil }
func (f *fakeAdminServices) UploadChunk(context.Context, api.ChunkRequest) (api.ChunkState, error) {
	return api.ChunkState{}, nil
}
func (f *fakeAdminServices) CompleteChunk(context.Context, api.UploadRequest) (api.Resource, error) {
	return api.Resource{}, nil
}
func (f *fakeAdminServices) RegisterDirect(context.Context, api.UploadRequest) (api.Resource, error) {
	return api.Resource{}, nil
}
func (f *fakeAdminServices) RegisterStore(context.Context, api.UploadRequest) (api.Resource, error) {
	return api.Resource{}, nil
}
func (f *fakeAdminServices) Resource(context.Context, string, string) (api.Resource, error) {
	return api.Resource{}, api.ErrNotFound
}
func (f *fakeAdminServices) PutBytes(context.Context, api.UploadRequest, []byte) (api.Resource, error) {
	return api.Resource{}, nil
}
func (f *fakeAdminServices) DeleteResources(context.Context, string, []string) (api.DeleteResult, error) {
	return api.DeleteResult{}, nil
}
func (f *fakeAdminServices) ResolveURL(context.Context, string, string, string) (api.ResolvedURL, error) {
	return api.ResolvedURL{}, nil
}
func (f *fakeAdminServices) TrashResources(context.Context, string, []string) (api.TrashResult, error) {
	return api.TrashResult{}, nil
}
func (f *fakeAdminServices) RestoreResources(context.Context, string, []string) (api.RestoreResult, error) {
	return api.RestoreResult{}, nil
}
func (f *fakeAdminServices) BindResourceScope(context.Context, string, string, api.ResourceScope) error {
	return nil
}
func (f *fakeAdminServices) UnbindResourceScope(context.Context, string, string, api.ResourceScope) error {
	return nil
}

// QuotaChecker.

func (f *fakeAdminServices) Status(context.Context, string) (api.QuotaStatus, error) {
	return api.QuotaStatus{}, nil
}
func (f *fakeAdminServices) CanWrite(context.Context, string, int64) error     { return nil }
func (f *fakeAdminServices) GrantStorage(context.Context, string, int64) error { return nil }

// AssetCatalog.

func (f *fakeAdminServices) Create(context.Context, string, string, string, string) (api.Asset, error) {
	return api.Asset{}, nil
}
func (f *fakeAdminServices) CreateFolder(context.Context, string, string, string) (api.AssetFolder, error) {
	return api.AssetFolder{}, nil
}
func (f *fakeAdminServices) Get(context.Context, string, string) (api.Asset, error) {
	return api.Asset{}, nil
}
func (f *fakeAdminServices) AddVersion(context.Context, string, string, string) (api.AssetVersion, error) {
	return api.AssetVersion{}, nil
}
func (f *fakeAdminServices) AddRepresentation(context.Context, string, string, string, string) (api.AssetRepresentation, error) {
	return api.AssetRepresentation{}, nil
}
func (f *fakeAdminServices) Pin(context.Context, string, string, int32) (api.AssetVersion, error) {
	return api.AssetVersion{}, nil
}
func (f *fakeAdminServices) ListFolders(context.Context, string, api.AssetFolderFilter) (api.AssetFolderPage, error) {
	return api.AssetFolderPage{}, nil
}

// MediaProber.

func (f *fakeAdminServices) Probe([]byte) (api.ProbeInfo, error) { return api.ProbeInfo{}, nil }

// Maintenance.

func (f *fakeAdminServices) RetryDeletions(context.Context, string, int) (int, error) { return 0, nil }
func (f *fakeAdminServices) DrainOffloads(context.Context, string, int) (int, error)  { return 0, nil }
func (f *fakeAdminServices) BackfillProbe(context.Context, string) (int, error)       { return 0, nil }

// ReadTokens.

func (f *fakeAdminServices) DecodeReadToken(context.Context, string, string) (access.Descriptor, error) {
	return access.Descriptor{}, nil
}

func newAdminHandler(t *testing.T, services *fakeAdminServices) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Resources:   services,
		Quota:       services,
		Catalog:     services,
		Media:       services,
		Maintenance: services,
		ReadTokens:  services,
		Admin:       services,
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

func adminRequest(method, target string, body []byte) *http.Request {
	reader := strings.NewReader("")
	if body != nil {
		reader = strings.NewReader(string(body))
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("X-User-ID", "u1")
	req.Header.Set("X-Admin-Actor", "admin")
	return req
}

func TestAdmin_RejectsUnauthenticatedAndNonAdmin(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	// No caller identity: 401 before the admin check.
	req := httptest.NewRequest(http.MethodGet, "/assets/admin/resources", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	// A caller without the administrator role: 403.
	req = httptest.NewRequest(http.MethodGet, "/assets/admin/resources", nil)
	req.Header.Set("X-User-ID", "u1")
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}
}

func TestAdmin_ListResourcesForwardsFilterAndPagination(t *testing.T) {
	services := &fakeAdminServices{
		page: api.AdminResourcePage{
			Items: []api.Resource{{ID: "r1", UserID: "u1"}},
			Total: 1, Page: 1, PageSize: 20,
		},
	}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodGet, "/assets/admin/resources?user_id=u1&keyword=r1&kind=image&location=local&page=1&page_size=20", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.listCalls) != 1 {
		t.Fatalf("list calls = %d, want 1", len(services.listCalls))
	}
	got := services.listCalls[0]
	if got.UserID != "u1" || got.Keyword != "r1" || got.Kind != "image" || got.Location != "local" ||
		got.Page != 1 || got.PageSize != 20 {
		t.Fatalf("filter = %+v", got)
	}
	var body struct {
		Items    []api.Resource `json:"items"`
		Total    int64          `json:"total"`
		Page     int            `json:"page"`
		PageSize int            `json:"page_size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Total != 1 || body.Page != 1 || body.PageSize != 20 || len(body.Items) != 1 || body.Items[0].ID != "r1" {
		t.Fatalf("body = %+v", body)
	}
}

func TestAdmin_ListRejectsInvalidPagination(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	for _, target := range []string{
		"/assets/admin/resources?page=abc",
		"/assets/admin/resources?page_size=xyz",
	} {
		req := adminRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", target, rec.Code)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("body is not JSON: %v", err)
		}
		if body["code"] != "assets.invalid_input" {
			t.Fatalf("code = %q, want assets.invalid_input", body["code"])
		}
	}
	if len(services.listCalls) != 0 {
		t.Fatalf("invalid pagination reached the port: %d calls", len(services.listCalls))
	}
}

func TestAdmin_StorageStats(t *testing.T) {
	services := &fakeAdminServices{
		stats: api.AdminStorageStats{
			TotalResources: 3, TotalStoredBytes: 600, PendingOffload: 2, FailedDeletion: 1,
			ByKind:     []api.AdminResourceStat{{Key: "video", Resources: 2, StoredBytes: 300}},
			ByLocation: []api.AdminResourceStat{{Key: "local", Resources: 1, StoredBytes: 100}},
		},
	}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodGet, "/assets/admin/resources/stats", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Stats api.AdminStorageStats `json:"stats"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if body.Stats.TotalResources != 3 || body.Stats.TotalStoredBytes != 600 ||
		body.Stats.PendingOffload != 2 || body.Stats.FailedDeletion != 1 {
		t.Fatalf("stats body = %+v", body.Stats)
	}
}

func TestAdmin_DeleteMergesResultAndRejectsEmptyList(t *testing.T) {
	services := &fakeAdminServices{
		result: api.DeleteResult{Deleted: []string{"r1"}, Referenced: []string{"r2"}, Failed: []string{"r3"}},
	}
	handler := newAdminHandler(t, services)

	body := []byte(`{"resource_ids":["r1","r2","r3"]}`)
	req := adminRequest(http.MethodPost, "/assets/admin/resources/delete", body)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(services.deleteCalls) != 1 || len(services.deleteCalls[0]) != 3 {
		t.Fatalf("delete calls = %+v", services.deleteCalls)
	}
	var parsed struct {
		Result api.DeleteResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	result := parsed.Result
	if len(result.Deleted) != 1 || result.Deleted[0] != "r1" ||
		len(result.Referenced) != 1 || result.Referenced[0] != "r2" ||
		len(result.Failed) != 1 || result.Failed[0] != "r3" {
		t.Fatalf("result = %+v", result)
	}

	// An empty list is a 400 before the port is called.
	empty := []byte(`{"resource_ids":[]}`)
	req = adminRequest(http.MethodPost, "/assets/admin/resources/delete", empty)
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty delete status = %d, want 400", rec.Code)
	}
	if len(services.deleteCalls) != 1 {
		t.Fatalf("empty delete reached the port: %d calls", len(services.deleteCalls))
	}
}

func TestAdmin_RejectsTrailingAndMalformedDeleteBody(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	for _, body := range [][]byte{
		[]byte(`{"resource_ids":["r1"]} {}`),
		[]byte("{"),
	} {
		req := adminRequest(http.MethodPost, "/assets/admin/resources/delete", body)
		rec := httptest.NewRecorder()
		handler.ServeAdminHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400", body, rec.Code)
		}
	}
	if len(services.deleteCalls) != 0 {
		t.Fatalf("invalid body reached the port: %d calls", len(services.deleteCalls))
	}
}

func TestAdmin_RejectsWrongMethod(t *testing.T) {
	services := &fakeAdminServices{}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodPost, "/assets/admin/resources", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("wrong method status = %d, want 405", rec.Code)
	}
}
