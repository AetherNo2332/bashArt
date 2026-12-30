package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/assets/access"
	"bashart/backend/capability/assets/api"
)

// fakeAdminServices satisfies every handler Deps interface used by the admin
// routes. The other ports are zero stubs: the admin surface only forwards the
// management calls, it never re-implements the capability rules.
type fakeAdminServices struct {
	page         api.AdminResourcePage
	stats        api.AdminStorageStats
	result       api.DeleteResult
	err          error
	fileResource api.Resource
	fileData     []byte
	fileErr      error
	resolvedURL  api.ResolvedURL
	listCalls    []api.AdminResourceFilter
	deleteCalls  [][]string
	offloadJobs  api.OffloadJobPage
	deletionJobs api.DeletionJobPage
	jobFilters   []api.JobFilter

	migrationPage      api.MigrationPage
	migrationEnqueued int
	migrationSkipped  int
	migrationFilter    api.MigrationFilter
	retryCalls         []string
	backfillTarget     string
	backfillLimit      int

	policy    api.AssetsPolicy
	policyRev int64
	policyErr error
	saveRev   int64
	saveErr   error
	resetRev  int64
	resetErr  error
	lastSave  policySaveCall
	lastReset policyResetCall
}

// policySaveCall / policyResetCall record the actor, document and expected
// revision the admin policy routes forward to the capability.
type policySaveCall struct {
	actor    string
	policy   api.AssetsPolicy
	expected int64
}

type policyResetCall struct {
	actor    string
	expected int64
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
	if f.fileErr != nil {
		return api.Resource{}, nil, f.fileErr
	}
	return f.fileResource, f.fileData, nil
}

func (f *fakeAdminServices) AdminSalvage(_ context.Context, _ string, req api.SalvageRequest) (api.SalvageResult, error) {
	if f.err != nil {
		return api.SalvageResult{}, f.err
	}
	return api.SalvageResult{Resource: f.fileResource}, nil
}

func (f *fakeAdminServices) ReadResourceStreamAsAdmin(_ context.Context, resourceID, _ string, start, length int64) (api.Resource, io.ReadCloser, int64, error) {
	if f.err != nil {
		return api.Resource{}, nil, 0, f.err
	}
	if f.fileErr != nil {
		return api.Resource{}, nil, 0, f.fileErr
	}
	data := f.fileData
	if start > 0 && int(start) < len(data) {
		data = data[start:]
	}
	if length > 0 && int(length) < len(data) {
		data = data[:length]
	}
	return f.fileResource, io.NopCloser(bytes.NewReader(data)), int64(len(f.fileData)), nil
}

// MigrationAdmin.

func (f *fakeAdminServices) ListMigrationJobs(_ context.Context, filter api.MigrationFilter) (api.MigrationPage, error) {
	f.migrationFilter = filter
	return f.migrationPage, nil
}
func (f *fakeAdminServices) BackfillMigration(_ context.Context, target string, limit int) (int, int, error) {
	f.backfillTarget = target
	f.backfillLimit = limit
	return f.migrationEnqueued, f.migrationSkipped, nil
}
func (f *fakeAdminServices) RetryMigration(_ context.Context, id string) error {
	f.retryCalls = append(f.retryCalls, id)
	return nil
}

func (f *fakeAdminServices) ListOffloadJobs(_ context.Context, filter api.JobFilter) (api.OffloadJobPage, error) {
	f.jobFilters = append(f.jobFilters, filter)
	if f.err != nil {
		return api.OffloadJobPage{}, f.err
	}
	return f.offloadJobs, nil
}

func (f *fakeAdminServices) ListDeletionJobs(_ context.Context, filter api.JobFilter) (api.DeletionJobPage, error) {
	f.jobFilters = append(f.jobFilters, filter)
	if f.err != nil {
		return api.DeletionJobPage{}, f.err
	}
	return f.deletionJobs, nil
}

// AssetsPolicyAdmin.

func (f *fakeAdminServices) GetPolicy(_ context.Context) (api.AssetsPolicy, int64, error) {
	if f.policyErr != nil {
		return api.AssetsPolicy{}, 0, f.policyErr
	}
	return f.policy, f.policyRev, nil
}

func (f *fakeAdminServices) SavePolicy(_ context.Context, actor string, policy api.AssetsPolicy, expected int64) (int64, error) {
	f.lastSave = policySaveCall{actor: actor, policy: policy, expected: expected}
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	return f.saveRev, nil
}

func (f *fakeAdminServices) ResetPolicy(_ context.Context, actor string, expected int64) (int64, error) {
	f.lastReset = policyResetCall{actor: actor, expected: expected}
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	return f.resetRev, nil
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
	return f.resolvedURL, nil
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

// UserOSS defaults: the OSS settings surface is exercised by its own test with a
// stubbed port; the shared fake returns empty values.
func (f *fakeAdminServices) CurrentUserOSS(_ context.Context, _ string) (api.UserOSSSettingsView, error) {
	return api.UserOSSSettingsView{}, nil
}
func (f *fakeAdminServices) SaveUserOSS(_ context.Context, _ string, _ api.SaveUserOSSRequest) (api.UserOSSConfig, error) {
	return api.UserOSSConfig{}, nil
}
func (f *fakeAdminServices) TestUserOSS(_ context.Context, _ string) (api.UserOSSTestResult, error) {
	return api.UserOSSTestResult{}, nil
}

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
		Catalog:     services,
		Media:       services,
		Maintenance: services,
		ReadTokens:  services,
		Admin:       services,
		Migration:   services,
		Policy:      services,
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
			Items: []api.AdminResourceItem{{Resource: api.Resource{ID: "r1", UserID: "u1"}}},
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

func TestAdmin_ResourceFileInlineAndDownload(t *testing.T) {
	services := &fakeAdminServices{
		fileResource: api.Resource{
			ID: "r1", Kind: "image", ObjectKey: "objects/u1/cover.png",
		},
		fileData: []byte("0123456789"),
	}
	handler := newAdminHandler(t, services)

	// Preview: inline, content type derived from the stored object key extension.
	req := adminRequest(http.MethodGet, "/assets/admin/resources/r1/file", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("content type = %q, want image/png", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `inline; filename="cover.png"; filename*=UTF-8''cover.png` {
		t.Fatalf("disposition = %q", got)
	}
	if rec.Body.String() != "0123456789" {
		t.Fatalf("body = %q", rec.Body.String())
	}

	// download=1 flips the disposition to an attachment.
	req = adminRequest(http.MethodGet, "/assets/admin/resources/r1/file?download=1", nil)
	rec = httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("download status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="cover.png"; filename*=UTF-8''cover.png` {
		t.Fatalf("download disposition = %q", got)
	}
}

func TestAdmin_ResourceFileRangePartialAndUnsatisfiable(t *testing.T) {
	services := &fakeAdminServices{
		fileResource: api.Resource{
			ID: "r1", Kind: "video", ObjectKey: "objects/u1/clip.mp4",
		},
		fileData: []byte("0123456789"),
	}
	handler := newAdminHandler(t, services)

	cases := []struct {
		name       string
		rangeHdr   string
		wantStatus int
		wantRange  string
		wantBody  string
	}{
		{"explicit interval", "bytes=0-3", http.StatusPartialContent, "bytes 0-3/10", "0123"},
		{"open-ended", "bytes=6-", http.StatusPartialContent, "bytes 6-9/10", "6789"},
		{"suffix", "bytes=-3", http.StatusPartialContent, "bytes 7-9/10", "789"},
		{"beyond end", "bytes=99-", http.StatusRequestedRangeNotSatisfiable, "bytes */10", ""},
		{"malformed", "bytes=abc", http.StatusRequestedRangeNotSatisfiable, "bytes */10", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := adminRequest(http.MethodGet, "/assets/admin/resources/r1/file", nil)
			req.Header.Set("Range", tc.rangeHdr)
			rec := httptest.NewRecorder()
			handler.ServeAdminHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body = %s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if got := rec.Header().Get("Accept-Ranges"); got != "bytes" {
				t.Fatalf("accept ranges = %q, want bytes", got)
			}
			if got := rec.Header().Get("Content-Range"); got != tc.wantRange {
				t.Fatalf("content range = %q, want %q", got, tc.wantRange)
			}
			if tc.wantStatus == http.StatusPartialContent {
				if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(tc.wantBody)) {
					t.Fatalf("content length = %q, want %d", got, len(tc.wantBody))
				}
			}
			if rec.Body.String() != tc.wantBody {
				t.Fatalf("body = %q, want %q", rec.Body.String(), tc.wantBody)
			}
		})
	}
}

func TestAdmin_ResourceFileUnknownTypeFallsBackToOctetStream(t *testing.T) {
	services := &fakeAdminServices{
		fileResource: api.Resource{
			ID: "r1", Kind: "document", ObjectKey: "objects/u1/archive.bin",
		},
		fileData: []byte("binary"),
	}
	handler := newAdminHandler(t, services)

	req := adminRequest(http.MethodGet, "/assets/admin/resources/r1/file", nil)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/octet-stream" {
		t.Fatalf("content type = %q, want application/octet-stream", got)
	}
}

func TestAdmin_DeleteReferencesCappedAndTotaled(t *testing.T) {
	refs := make([]api.ResourceReference, 6)
	for i := range refs {
		refs[i] = api.ResourceReference{
			ResourceID: "r2", Kind: "asset:version", ID: "ref-" + string(rune('0'+i)), Title: "Asset",
		}
	}
	services := &fakeAdminServices{
		result: api.DeleteResult{
			Referenced: []string{"r2"}, References: refs, ReferenceTotal: len(refs),
		},
	}
	handler := newAdminHandler(t, services)

	body := []byte(`{"resource_ids":["r2"]}`)
	req := adminRequest(http.MethodPost, "/assets/admin/resources/delete", body)
	rec := httptest.NewRecorder()
	handler.ServeAdminHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var parsed struct {
		Result api.DeleteResult `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &parsed); err != nil {
		t.Fatalf("body is not JSON: %v", err)
	}
	if len(parsed.Result.References) != 4 {
		t.Fatalf("references = %d, want capped 4", len(parsed.Result.References))
	}
	if parsed.Result.ReferenceTotal != 6 {
		t.Fatalf("reference total = %d, want 6", parsed.Result.ReferenceTotal)
	}
}

// TestResolveURL_WireExpiresAt pins the serialize shape: the legacy direct
// link carries ExpiresAt null (a stored permanent address, never a zero time),
// while a signed URL carries the non-nil RFC3339 expiry timestamp.
func TestResolveURL_WireExpiresAt(t *testing.T) {
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

	// Permanent direct link: nil expiry encodes as null, not 0001-01-01T00:00:00Z.
	services := &fakeAdminServices{resolvedURL: api.ResolvedURL{URL: "https://cdn.example.com/permanent/r1"}}
	handler := newAdminHandler(t, services)
	req := httptest.NewRequest(http.MethodGet, "/assets/resolve?resource_id=r1", nil)
	req.Header.Set("X-User-ID", "u1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"expires_at":null`) {
		t.Fatalf("body = %s, want expires_at null", rec.Body.String())
	}

	// Signed URL: non-nil expiry encodes as its RFC3339 timestamp.
	expires := now.Add(time.Hour)
	services.resolvedURL = api.ResolvedURL{URL: "https://oss.example.com/objects/u1/r1?d=tok", ExpiresAt: &expires}
	req = httptest.NewRequest(http.MethodGet, "/assets/resolve?resource_id=r1", nil)
	req.Header.Set("X-User-ID", "u1")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("code = %d, body = %s", rec.Code, rec.Body.String())
	}
	var decoded api.ResolvedURL
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded.ExpiresAt == nil {
		t.Fatal("signed expiry = nil, want non-nil")
	}
	if !decoded.ExpiresAt.Equal(expires) {
		t.Fatalf("expiry = %v, want %v", decoded.ExpiresAt, expires)
	}
}
