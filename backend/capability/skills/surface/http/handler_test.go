package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/skills"
	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/api/contracttest"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/identity"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type seqID struct{ n int }

func (g *seqID) NewID() (string, error) {
	g.n++
	return fmt.Sprintf("id-%d", g.n), nil
}

type simpleAuthz struct{}

func (simpleAuthz) Authorize(_ context.Context, p identity.Principal, req identity.AccessRequest) error {
	if p.UserID == "" {
		return errors.New("unauthenticated")
	}
	if req.Capability == identity.CapAdmin && p.Role != "admin" {
		return errors.New("admin required")
	}
	for _, owner := range req.Owners {
		if owner != p.UserID {
			return errors.New("cross-owner denied")
		}
	}
	return nil
}

func newTestHandler(t *testing.T) *Handler {
	t.Helper()
	return newTestHandlerWith(t, nil)
}

func newTestHandlerWith(t *testing.T, configure func(*contracttest.Deps)) *Handler {
	t.Helper()
	deps := contracttest.Deps{
		Store:      contracttest.NewMemoryStore(),
		Clock:      fixedClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: simpleAuthz{},
	}
	if configure != nil {
		configure(&deps)
	}
	mod, err := skills.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	h, err := New(Deps{
		Catalog:  mod,
		Admin:    mod,
		Curation: mod,
		Defaults: mod,
		User: func(r *http.Request) (identity.Principal, bool) {
			uid := r.Header.Get("X-User-ID")
			if uid == "" {
				return identity.Principal{}, false
			}
			role := r.Header.Get("X-Role")
			if role == "" {
				role = "user"
			}
			return identity.Principal{UserID: uid, Role: role, Status: "active"}, true
		},
		AdminUser: func(r *http.Request) (identity.Principal, error) {
			uid := r.Header.Get("X-User-ID")
			if uid == "" {
				return identity.Principal{}, errclass.NewError(errclass.ClassUnauthenticated, "test.unauth", "unauthenticated")
			}
			if r.Header.Get("X-Role") != "admin" {
				return identity.Principal{}, errclass.NewError(errclass.ClassDenied, "test.denied", "forbidden")
			}
			return identity.Principal{UserID: uid, Role: "admin", Status: "active"}, nil
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return h
}

func doReq(h *Handler, method, path, userID, role, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if userID != "" {
		req.Header.Set("X-User-ID", userID)
	}
	if role != "" {
		req.Header.Set("X-Role", role)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHTTP_AuthFailClosed(t *testing.T) {
	h := newTestHandler(t)
	// Unauthenticated user route -> 401
	if rec := doReq(h, http.MethodGet, "/skills", "", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /skills unauth = %d, want 401", rec.Code)
	}
	// Unauthenticated admin route -> 401
	if rec := doReq(h, http.MethodGet, "/admin/skills", "", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /admin/skills unauth = %d, want 401", rec.Code)
	}
	// Non-admin on admin routes -> 403
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/admin/skills"},
		{http.MethodGet, "/admin/skill-curation"},
		{http.MethodPut, "/admin/skill-curation"},
		{http.MethodGet, "/admin/agent/skill-defaults"},
		{http.MethodPut, "/admin/agent/skill-defaults"},
	} {
		if rec := doReq(h, tc.method, tc.path, "u1", "user", `{}`); rec.Code != http.StatusForbidden {
			t.Fatalf("%s %s non-admin = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
}

func TestHTTP_MarketplaceFiltersFilesCASAndResolved(t *testing.T) {
	h := newTestHandler(t)

	// Install markdown skill as admin, then publish it.
	rec := doReq(h, http.MethodPost, "/skills/install", "admin-1", "admin",
		`{"source":"markdown","content":"---\nname: Camera Craft\nsummary: Shot framing\ntags: [camera]\n---\n# Camera Craft\nFrame tightly.\n"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("install = %d body=%s", rec.Code, rec.Body.String())
	}
	var installed api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &installed); err != nil {
		t.Fatal(err)
	}
	// Unsupported remote install without fetcher -> 501.
	if rec := doReq(h, http.MethodPost, "/skills/install", "u1", "user",
		`{"source":"github","url":"https://github.com/org/repo"}`); rec.Code != http.StatusNotImplemented {
		t.Fatalf("github install = %d, want 501 (body=%s)", rec.Code, rec.Body.String())
	}
	// Create a published marketplace skill via POST /skills (admin).
	rec = doReq(h, http.MethodPost, "/skills", "admin-1", "admin",
		`{"name":"Director Note","scope":"marketplace","status":"published","files":[{"path":"SKILL.md","content":"Direct clearly."}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create marketplace = %d body=%s", rec.Code, rec.Body.String())
	}
	var mkt api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &mkt); err != nil {
		t.Fatal(err)
	}
	// User favorites and adds the marketplace skill.
	if rec := doReq(h, http.MethodPost, "/skills/"+mkt.ID+"/favorite", "u1", "user", ""); rec.Code != http.StatusOK {
		t.Fatalf("favorite = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, http.MethodPost, "/skills/"+mkt.ID+"/add", "u1", "user", ""); rec.Code != http.StatusOK {
		t.Fatalf("add = %d body=%s", rec.Code, rec.Body.String())
	}
	// Filter with no matching keyword still reports independent counts.
	rec = doReq(h, http.MethodGet, "/skills?scope=marketplace&q=no-such-term", "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d body=%s", rec.Code, rec.Body.String())
	}
	var page api.SkillListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 0 || page.Counts.Marketplace != 1 || page.Counts.Favorites != 1 || page.Counts.Added != 1 {
		t.Fatalf("unexpected page/counts: %+v", page)
	}

	// File save requires base_version_id (400) and rejects stale base_version_id (409).
	if rec := doReq(h, http.MethodPut, "/skills/"+installed.ID+"/files", "admin-1", "admin",
		`{"files":[{"path":"SKILL.md","content":"x"}]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing base_version_id = %d, want 400", rec.Code)
	}
	if rec := doReq(h, http.MethodPut, "/skills/"+installed.ID+"/files", "admin-1", "admin",
		fmt.Sprintf(`{"base_version_id":%q,"files":[{"path":"SKILL.md","content":"v2"}]}`, installed.CurrentVersionID)); rec.Code != http.StatusOK {
		t.Fatalf("valid save = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, http.MethodPut, "/skills/"+installed.ID+"/files", "admin-1", "admin",
		fmt.Sprintf(`{"base_version_id":%q,"files":[{"path":"SKILL.md","content":"stale"}]}`, installed.CurrentVersionID)); rec.Code != http.StatusConflict {
		t.Fatalf("stale save = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}

	// Resolved endpoint returns effective enabled skills with instructions.
	rec = doReq(h, http.MethodGet, "/skills/resolved?scope=canvas", "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("resolved = %d body=%s", rec.Code, rec.Body.String())
	}
	var resolved api.ResolvedSkillsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &resolved); err != nil {
		t.Fatal(err)
	}
	if len(resolved.Items) != 1 || resolved.Items[0].Instructions != "Direct clearly." {
		t.Fatalf("unexpected resolved: %+v", resolved)
	}

	// Admin status patch + non-owner cannot delete.
	if rec := doReq(h, http.MethodDelete, "/skills/"+mkt.ID, "u1", "user", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("non-owner delete = %d, want 403", rec.Code)
	}
	if rec := doReq(h, http.MethodPatch, "/admin/skills/"+installed.ID+"/status", "admin-1", "admin", `{"status":"disabled"}`); rec.Code != http.StatusOK {
		t.Fatalf("admin status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestHTTP_CurationAndDefaultsCAS(t *testing.T) {
	h := newTestHandler(t)

	// Missing expected_revision -> 400.
	if rec := doReq(h, http.MethodPut, "/admin/skill-curation", "admin-1", "admin", `{"roots":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("curation missing rev = %d, want 400", rec.Code)
	}
	// First save succeeds (rev 0 -> 1), duplicate rev 0 -> 409.
	if rec := doReq(h, http.MethodPut, "/admin/skill-curation", "admin-1", "admin",
		`{"expected_revision":0,"roots":[{"root_tag":"drama","label":"Drama","enabled":true}]}`); rec.Code != http.StatusOK {
		t.Fatalf("curation save = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, http.MethodPut, "/admin/skill-curation", "admin-1", "admin",
		`{"expected_revision":0,"roots":[]}`); rec.Code != http.StatusConflict {
		t.Fatalf("curation stale = %d, want 409", rec.Code)
	}

	// Agent defaults CAS.
	if rec := doReq(h, http.MethodPut, "/admin/agent/skill-defaults", "admin-1", "admin",
		`{"scope":"drama","items":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("defaults missing rev = %d, want 400", rec.Code)
	}
	if rec := doReq(h, http.MethodPut, "/admin/agent/skill-defaults", "admin-1", "admin",
		`{"scope":"drama","expected_revision":0,"items":[{"skill_id":"missing","sort_order":1,"enabled":true}]}`); rec.Code != http.StatusOK {
		t.Fatalf("defaults save = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(h, http.MethodPut, "/admin/agent/skill-defaults", "admin-1", "admin",
		`{"scope":"drama","expected_revision":0,"items":[]}`); rec.Code != http.StatusConflict {
		t.Fatalf("defaults stale = %d, want 409", rec.Code)
	}
	rec := doReq(h, http.MethodGet, "/admin/agent/skill-defaults?scope=drama", "admin-1", "admin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("defaults get = %d body=%s", rec.Code, rec.Body.String())
	}
	var snap api.AgentSkillDefaultsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Revision != 1 || snap.DanglingCount != 1 {
		t.Fatalf("unexpected defaults snap: %+v", snap)
	}
}

func TestHTTP_LibraryCategoryAssignment(t *testing.T) {
	h := newTestHandler(t)
	// u1 installs a visible skill and creates a personal category.
	rec := doReq(h, http.MethodPost, "/skills/install", "u1", "user",
		`{"source":"markdown","content":"---\nname: Library Skill\n---\n# Library Skill\n"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("install = %d body=%s", rec.Code, rec.Body.String())
	}
	var skill api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &skill); err != nil {
		t.Fatal(err)
	}
	rec = doReq(h, http.MethodPost, "/skills/categories", "u1", "user", `{"name":"Scripts"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create category = %d body=%s", rec.Code, rec.Body.String())
	}
	var cat api.SkillLibraryCategory
	if err := json.Unmarshal(rec.Body.Bytes(), &cat); err != nil {
		t.Fatal(err)
	}
	// u2's category cannot be assigned to u1's skill.
	rec = doReq(h, http.MethodPost, "/skills/categories", "u2", "user", `{"name":"Foreign"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create foreign category = %d body=%s", rec.Code, rec.Body.String())
	}
	var foreignCat api.SkillLibraryCategory
	if err := json.Unmarshal(rec.Body.Bytes(), &foreignCat); err != nil {
		t.Fatal(err)
	}
	rec = doReq(h, http.MethodPut, "/skills/"+skill.ID+"/library-category", "u1", "user",
		fmt.Sprintf(`{"library_category_id":%q}`, foreignCat.ID))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("foreign library category = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}

	// Assigning writes the state and the skill read projects it back.
	rec = doReq(h, http.MethodPut, "/skills/"+skill.ID+"/library-category", "u1", "user",
		fmt.Sprintf(`{"library_category_id":%q}`, cat.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("assign = %d body=%s", rec.Code, rec.Body.String())
	}
	var state api.UserSkillState
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if state.LibraryCategoryID != cat.ID || state.UserID != "u1" || state.SkillID != skill.ID {
		t.Fatalf("assigned state = %+v", state)
	}
	rec = doReq(h, http.MethodGet, "/skills/"+skill.ID, "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get skill = %d body=%s", rec.Code, rec.Body.String())
	}
	var detail api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.LibraryCategoryID != cat.ID {
		t.Fatalf("skill library_category_id = %q, want %q", detail.LibraryCategoryID, cat.ID)
	}

	// Empty id clears; a later delete of the category also clears the assignment.
	rec = doReq(h, http.MethodPut, "/skills/"+skill.ID+"/library-category", "u1", "user", `{"library_category_id":""}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear = %d body=%s", rec.Code, rec.Body.String())
	}
	state = api.UserSkillState{}
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil || state.LibraryCategoryID != "" {
		t.Fatalf("cleared state = %+v err=%v", state, err)
	}
	rec = doReq(h, http.MethodPut, "/skills/"+skill.ID+"/library-category", "u1", "user",
		fmt.Sprintf(`{"library_category_id":%q}`, cat.ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("reassign = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodDelete, "/skills/categories/"+cat.ID, "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete category = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodGet, "/skills/"+skill.ID, "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get skill after delete = %d", rec.Code)
	}
	detail = api.SkillDetail{}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || detail.LibraryCategoryID != "" {
		t.Fatalf("library category after category delete = %q err=%v", detail.LibraryCategoryID, err)
	}

	// Only PUT is accepted on the route.
	if rec := doReq(h, http.MethodPost, "/skills/"+skill.ID+"/library-category", "u1", "user", `{}`); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST library-category = %d, want 405", rec.Code)
	}
}

type stubZipExtractor struct {
	pkg api.RemoteSkillPackage
}

func (s stubZipExtractor) ExtractZIP(_ []byte, _ api.ZIPExtractOptions) (api.RemoteSkillPackage, error) {
	return s.pkg, nil
}

func (s stubZipExtractor) ExtractZIPBundle(_ []byte, _, _ string) ([]api.ZipBundlePackage, error) {
	return nil, nil
}

func TestHTTP_InstallZipMultipart(t *testing.T) {
	mod, err := skills.New(contracttest.Deps{
		Store:      contracttest.NewMemoryStore(),
		Clock:      fixedClock{now: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: simpleAuthz{},
		PackageExtractor: stubZipExtractor{pkg: api.RemoteSkillPackage{
			Name:    "Local Zip Skill",
			Summary: "Uploaded locally",
			Files:   []api.SkillFileInput{{Path: "SKILL.md", Content: "# Local\n"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := New(Deps{
		Catalog:  mod,
		Admin:    mod,
		Curation: mod,
		Defaults: mod,
		User: func(r *http.Request) (identity.Principal, bool) {
			uid := r.Header.Get("X-User-ID")
			if uid == "" {
				return identity.Principal{}, false
			}
			return identity.Principal{UserID: uid, Role: "user", Status: "active"}, true
		},
		AdminUser: func(_ *http.Request) (identity.Principal, error) {
			return identity.Principal{}, errclass.NewError(errclass.ClassDenied, "test.denied", "forbidden")
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, fields := range [][][2]string{
		{{"collection", "1"}}, {{"collection", "yes"}}, {{"collection", "false"}, {"collection", "true"}},
	} {
		req := multipartZipRequest(t, "/skills/install/zip", []byte("PK"), "archive.zip", fields)
		req.Header.Set("X-User-ID", "user-1")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid collection %v returned %d", fields, rec.Code)
		}
	}

	// Unauthenticated -> 401
	if rec := doReq(h, http.MethodPost, "/skills/install/zip", "", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth POST /skills/install/zip = %d, want 401", rec.Code)
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", "local-skill.zip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte("PK\x03\x04dummy")); err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("category_id", "cat-9")
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/skills/install/zip", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-User-ID", "u1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /skills/install/zip = %d body=%s", rec.Code, rec.Body.String())
	}
	var detail api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Name != "Local Zip Skill" || detail.Status != api.StatusDraft || detail.CategoryID != "cat-9" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
}

type stubDirectory struct {
	names     map[string]string
	err       error
	calls     int
	requested [][]string
}

func (d *stubDirectory) DisplayNames(_ context.Context, userIDs []string) (map[string]string, error) {
	d.calls++
	d.requested = append(d.requested, append([]string(nil), userIDs...))
	return d.names, d.err
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return body.Code
}

func TestHTTP_UserSkillStatusTransitions(t *testing.T) {
	h := newTestHandler(t)

	rec := doReq(h, http.MethodPost, "/skills", "u1", "user",
		`{"name":"Owner Status","files":[{"path":"SKILL.md","content":"# draft"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d body=%s", rec.Code, rec.Body.String())
	}
	var created api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Status != api.StatusDraft || created.Revision != 1 {
		t.Fatalf("created = %+v, want draft rev 1", created)
	}

	// Owner publishes without expected_revision (0 means the current revision).
	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", "u1", "user", `{"status":"published"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("publish = %d body=%s", rec.Code, rec.Body.String())
	}
	var published api.SkillSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &published); err != nil {
		t.Fatal(err)
	}
	if published.ID != created.ID || published.Status != api.StatusPublished || published.Revision != 2 {
		t.Fatalf("published = %+v, want published rev 2", published)
	}

	// Owner unpublishes with the explicit current revision.
	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", "u1", "user",
		`{"status":"draft","expected_revision":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("unpublish = %d body=%s", rec.Code, rec.Body.String())
	}
	var drafted api.SkillSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &drafted); err != nil {
		t.Fatal(err)
	}
	if drafted.Status != api.StatusDraft || drafted.Revision != 3 {
		t.Fatalf("drafted = %+v, want draft rev 3", drafted)
	}

	// A stale explicit revision conflicts.
	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", "u1", "user",
		`{"status":"published","expected_revision":2}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("stale revision = %d body=%s, want 409", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "skills.revision_conflict" {
		t.Fatalf("stale error code = %q, want skills.revision_conflict", code)
	}

	// Owner cannot disable; non-owners and admin outsiders cannot use the owner route.
	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", "u1", "user", `{"status":"disabled"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("owner disable = %d body=%s, want 403", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "skills.forbidden" {
		t.Fatalf("owner disable error code = %q, want skills.forbidden", code)
	}
	for _, caller := range []struct{ uid, role string }{{"u2", "user"}, {"admin-1", "admin"}} {
		rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", caller.uid, caller.role, `{"status":"published"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("caller %s status = %d body=%s, want 403", caller.uid, rec.Code, rec.Body.String())
		}
	}

	// Admin disables through the admin route; the owner cannot re-enable it.
	rec = doReq(h, http.MethodPatch, "/admin/skills/"+created.ID+"/status", "admin-1", "admin", `{"status":"disabled"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin disable = %d body=%s", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", "u1", "user", `{"status":"published"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("owner re-enable disabled = %d body=%s, want 403", rec.Code, rec.Body.String())
	}
	rec = doReq(h, http.MethodGet, "/skills/"+created.ID, "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get after disabled = %d", rec.Code)
	}
	var after api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &after); err != nil || after.Status != api.StatusDisabled {
		t.Fatalf("status after denied re-enable = %q err=%v, want disabled", after.Status, err)
	}

	// Admin can re-enable through the admin route (admin path regression).
	rec = doReq(h, http.MethodPatch, "/admin/skills/"+created.ID+"/status", "admin-1", "admin", `{"status":"published"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin re-enable = %d body=%s", rec.Code, rec.Body.String())
	}
	var reenabled api.SkillSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &reenabled); err != nil || reenabled.Status != api.StatusPublished {
		t.Fatalf("admin re-enable body = %+v err=%v", reenabled, err)
	}
}

func TestHTTP_UserSkillStatusValidationAndMethods(t *testing.T) {
	h := newTestHandler(t)
	rec := doReq(h, http.MethodPost, "/skills", "u1", "user", `{"name":"Validate Status"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d body=%s", rec.Code, rec.Body.String())
	}
	var created api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id := created.ID
	statusPath := "/skills/" + id + "/status"

	for _, tc := range []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"invalid status", `{"status":"archived"}`, http.StatusBadRequest, "skills.invalid"},
		{"zero expected revision", `{"status":"published","expected_revision":0}`, http.StatusBadRequest, "skills.revision"},
		{"negative expected revision", `{"status":"published","expected_revision":-1}`, http.StatusBadRequest, "skills.revision"},
		{"non-integer expected revision", `{"status":"published","expected_revision":"abc"}`, http.StatusBadRequest, "skills.body"},
		{"unknown field", `{"status":"published","unexpected":true}`, http.StatusBadRequest, "skills.body"},
		{"malformed json", `{"status":`, http.StatusBadRequest, "skills.body"},
	} {
		rec := doReq(h, http.MethodPut, statusPath, "u1", "user", tc.body)
		if rec.Code != tc.wantStatus {
			t.Fatalf("%s: status = %d body=%s, want %d", tc.name, rec.Code, rec.Body.String(), tc.wantStatus)
		}
		if code := errorCode(t, rec); code != tc.wantCode {
			t.Fatalf("%s: code = %q, want %q", tc.name, code, tc.wantCode)
		}
	}

	if rec := doReq(h, http.MethodPut, statusPath, "", "", `{"status":"published"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
	if rec := doReq(h, http.MethodPut, "/skills/missing/status", "u1", "user", `{"status":"published"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing skill status = %d, want 404", rec.Code)
	}

	// Method guards set Allow and never fall through to another route.
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete} {
		rec := doReq(h, method, statusPath, "u1", "user", "")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s status = %d, want 405", method, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "PUT" {
			t.Fatalf("%s status Allow = %q, want PUT", method, allow)
		}
	}
	if rec := doReq(h, http.MethodPut, "/admin/skills/"+id+"/status", "admin-1", "admin", `{"status":"disabled"}`); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "PATCH" {
		t.Fatalf("admin PUT status = %d allow=%q, want 405 Allow PATCH", rec.Code, rec.Header().Get("Allow"))
	}

	// Unknown paths stay 404 instead of being swallowed by the status route.
	for _, path := range []string{
		"/skills/" + id + "/status/extra",
		"/skills/" + id + "/unknown",
		"/skills/" + id + "/versions",
		"/skills/" + id + "/versions/missing",
		"/skills/" + id + "/versions/missing/other",
	} {
		if rec := doReq(h, http.MethodGet, path, "u1", "user", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestHTTP_ReadSkillVersionFilesAndRouteGuards(t *testing.T) {
	h := newTestHandler(t)

	rec := doReq(h, http.MethodPost, "/skills", "u1", "user",
		`{"name":"Versioned Skill","files":[{"path":"SKILL.md","content":"v1 body"},{"path":"notes.md","content":"v1 notes"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d body=%s", rec.Code, rec.Body.String())
	}
	var created api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	v1ID := created.CurrentVersionID

	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/files", "u1", "user",
		fmt.Sprintf(`{"base_version_id":%q,"version_label":"v2","files":[{"path":"SKILL.md","content":"v2 body"}]}`, v1ID))
	if rec.Code != http.StatusOK {
		t.Fatalf("save v2 = %d body=%s", rec.Code, rec.Body.String())
	}
	var saved api.SaveSkillFilesResult
	if err := json.Unmarshal(rec.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	v2ID := saved.VersionID

	// Owner reads the historical v1 snapshot.
	rec = doReq(h, http.MethodGet, "/skills/"+created.ID+"/versions/"+v1ID+"/files", "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("read v1 = %d body=%s", rec.Code, rec.Body.String())
	}
	var v1 api.SaveSkillFilesResult
	if err := json.Unmarshal(rec.Body.Bytes(), &v1); err != nil {
		t.Fatal(err)
	}
	if v1.SkillID != created.ID || v1.VersionID != v1ID || v1.VersionLabel != "v1" {
		t.Fatalf("v1 identity = %+v", v1)
	}
	if v1.Revision != 2 || v1.FileCount != 2 || v1.TotalBytes != int64(len("v1 body")+len("v1 notes")) {
		t.Fatalf("v1 metadata = %+v", v1)
	}
	if len(v1.Files) != 2 || v1.Files[0].Path != "SKILL.md" || v1.Files[0].Content != "v1 body" ||
		v1.Files[1].Path != "notes.md" || v1.Files[1].Content != "v1 notes" {
		t.Fatalf("v1 files = %+v", v1.Files)
	}

	// Owner reads the current v2 snapshot.
	rec = doReq(h, http.MethodGet, "/skills/"+created.ID+"/versions/"+v2ID+"/files", "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("read v2 = %d body=%s", rec.Code, rec.Body.String())
	}
	var v2 api.SaveSkillFilesResult
	if err := json.Unmarshal(rec.Body.Bytes(), &v2); err != nil {
		t.Fatal(err)
	}
	if v2.VersionID != v2ID || v2.VersionLabel != "v2" || v2.Revision != 2 || v2.FileCount != 1 || v2.TotalBytes != int64(len("v2 body")) {
		t.Fatalf("v2 result = %+v", v2)
	}
	if len(v2.Files) != 1 || v2.Files[0].Path != "SKILL.md" || v2.Files[0].Content != "v2 body" {
		t.Fatalf("v2 files = %+v", v2.Files)
	}

	// Reads created no version: the detail still holds two versions and v2 is current.
	rec = doReq(h, http.MethodGet, "/skills/"+created.ID, "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get detail = %d body=%s", rec.Code, rec.Body.String())
	}
	var detail api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if len(detail.Versions) != 2 || detail.CurrentVersionID != v2ID || detail.Revision != 2 {
		t.Fatalf("detail after reads = %+v, want two versions with v2 current", detail)
	}

	// Non-owner draft -> 404; admin draft -> 200.
	rec = doReq(h, http.MethodGet, "/skills/"+created.ID+"/versions/"+v1ID+"/files", "u2", "user", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("non-owner draft read = %d body=%s, want 404", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "skills.not_found" {
		t.Fatalf("non-owner draft code = %q, want skills.not_found", code)
	}
	rec = doReq(h, http.MethodGet, "/skills/"+created.ID+"/versions/"+v1ID+"/files", "admin-1", "admin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin draft read = %d body=%s", rec.Code, rec.Body.String())
	}
	var adminRead api.SaveSkillFilesResult
	if err := json.Unmarshal(rec.Body.Bytes(), &adminRead); err != nil || adminRead.Files[0].Content != "v1 body" {
		t.Fatalf("admin draft read = %+v err=%v", adminRead, err)
	}

	// A published marketplace skill is readable by another user.
	rec = doReq(h, http.MethodPost, "/skills", "admin-1", "admin",
		`{"name":"Public Pack","scope":"marketplace","status":"published","files":[{"path":"SKILL.md","content":"public body"}]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create public = %d body=%s", rec.Code, rec.Body.String())
	}
	var pub api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &pub); err != nil {
		t.Fatal(err)
	}
	rec = doReq(h, http.MethodGet, "/skills/"+pub.ID+"/versions/"+pub.CurrentVersionID+"/files", "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("public read = %d body=%s", rec.Code, rec.Body.String())
	}
	var pubRead api.SaveSkillFilesResult
	if err := json.Unmarshal(rec.Body.Bytes(), &pubRead); err != nil || len(pubRead.Files) != 1 || pubRead.Files[0].Content != "public body" {
		t.Fatalf("public read = %+v err=%v", pubRead, err)
	}

	// Cross-skill, missing and malformed version references -> 404.
	for _, path := range []string{
		"/skills/" + created.ID + "/versions/" + pub.CurrentVersionID + "/files",
		"/skills/" + created.ID + "/versions/missing-version/files",
		"/skills/missing-skill/versions/" + v1ID + "/files",
		"/skills/" + created.ID + "/versions//files",
		"/skills//versions/" + v1ID + "/files",
	} {
		if rec := doReq(h, http.MethodGet, path, "u1", "user", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d body=%s, want 404", path, rec.Code, rec.Body.String())
		}
	}

	if rec := doReq(h, http.MethodGet, "/skills/"+created.ID+"/versions/"+v1ID+"/files", "", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated version read = %d, want 401", rec.Code)
	}

	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		rec := doReq(h, method, "/skills/"+created.ID+"/versions/"+v1ID+"/files", "u1", "user", "")
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s version files = %d, want 405", method, rec.Code)
		}
		if allow := rec.Header().Get("Allow"); allow != "GET" {
			t.Fatalf("%s version files Allow = %q, want GET", method, allow)
		}
	}
	for _, path := range []string{
		"/skills/" + created.ID + "/versions",
		"/skills/" + created.ID + "/versions/" + v1ID,
		"/skills/" + created.ID + "/versions/" + v1ID + "/other",
		"/skills/" + created.ID + "/versions/" + v1ID + "/files/extra",
		"/skills/" + created.ID + "/files/extra",
	} {
		if rec := doReq(h, http.MethodGet, path, "u1", "user", ""); rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s = %d, want 404", path, rec.Code)
		}
	}
}

func TestHTTP_AuthorNamesProjectedThroughAuthorDirectory(t *testing.T) {
	dir := &stubDirectory{names: map[string]string{"u1": "Alice"}}
	h := newTestHandlerWith(t, func(deps *contracttest.Deps) {
		deps.AuthorDirectory = dir
	})

	rec := doReq(h, http.MethodPost, "/skills", "u1", "user", `{"name":"Authored Skill"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d body=%s", rec.Code, rec.Body.String())
	}
	var created api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.AuthorName != "Alice" {
		t.Fatalf("created author_name = %q, want Alice", created.AuthorName)
	}
	if dir.calls != 1 || len(dir.requested) != 1 || len(dir.requested[0]) != 1 || dir.requested[0][0] != "u1" {
		t.Fatalf("create directory calls=%d requested=%v, want one batch [u1]", dir.calls, dir.requested)
	}

	rec = doReq(h, http.MethodGet, "/skills?scope=created", "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d body=%s", rec.Code, rec.Body.String())
	}
	var page api.SkillListPage
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if dir.calls != 2 || len(page.Items) != 1 || page.Items[0].AuthorName != "Alice" {
		t.Fatalf("list author_name = %+v calls=%d", page.Items, dir.calls)
	}

	rec = doReq(h, http.MethodGet, "/skills/"+created.ID, "u1", "user", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("detail = %d body=%s", rec.Code, rec.Body.String())
	}
	var detail api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil || detail.AuthorName != "Alice" {
		t.Fatalf("detail author_name = %q err=%v", detail.AuthorName, err)
	}
	if dir.calls != 3 {
		t.Fatalf("detail directory calls = %d, want 3", dir.calls)
	}

	rec = doReq(h, http.MethodPut, "/skills/"+created.ID+"/status", "u1", "user", `{"status":"published"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var statusSummary api.SkillSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &statusSummary); err != nil || statusSummary.AuthorName != "Alice" {
		t.Fatalf("status author_name = %q err=%v", statusSummary.AuthorName, err)
	}
	if dir.calls != 4 {
		t.Fatalf("status directory calls = %d, want 4", dir.calls)
	}

	rec = doReq(h, http.MethodGet, "/admin/skills", "admin-1", "admin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin list = %d body=%s", rec.Code, rec.Body.String())
	}
	var adminPage api.AdminSkillPage
	if err := json.Unmarshal(rec.Body.Bytes(), &adminPage); err != nil {
		t.Fatal(err)
	}
	if len(adminPage.Items) != 1 || adminPage.Items[0].AuthorName != "Alice" {
		t.Fatalf("admin list items = %+v", adminPage.Items)
	}
	if dir.calls != 5 {
		t.Fatalf("admin list directory calls = %d, want 5", dir.calls)
	}

	rec = doReq(h, http.MethodGet, "/admin/skills/"+created.ID, "admin-1", "admin", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin detail = %d body=%s", rec.Code, rec.Body.String())
	}
	var adminDetail api.SkillDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &adminDetail); err != nil || adminDetail.AuthorName != "Alice" {
		t.Fatalf("admin detail author_name = %q err=%v", adminDetail.AuthorName, err)
	}
	if dir.calls != 6 {
		t.Fatalf("admin detail directory calls = %d, want 6", dir.calls)
	}

	rec = doReq(h, http.MethodPatch, "/admin/skills/"+created.ID+"/status", "admin-1", "admin", `{"status":"disabled"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status = %d body=%s", rec.Code, rec.Body.String())
	}
	var adminStatus api.SkillSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &adminStatus); err != nil || adminStatus.AuthorName != "Alice" {
		t.Fatalf("admin status author_name = %q err=%v", adminStatus.AuthorName, err)
	}
	if dir.calls != 7 {
		t.Fatalf("admin status directory calls = %d, want 7", dir.calls)
	}
}

// bundleHTTPExtractor records the extractor seam inputs for the bundle HTTP
// routes and returns a canned preview.
type bundleHTTPExtractor struct {
	bundle []api.ZipBundlePackage
	err    error

	calls       int
	gotArchive  []byte
	gotFilename string
	gotSubdir   string
}

func (e *bundleHTTPExtractor) ExtractZIP(_ []byte, _ api.ZIPExtractOptions) (api.RemoteSkillPackage, error) {
	return api.RemoteSkillPackage{}, errors.New("unused in bundle HTTP tests")
}

func (e *bundleHTTPExtractor) ExtractZIPBundle(archive []byte, filename, subdir string) ([]api.ZipBundlePackage, error) {
	e.calls++
	e.gotArchive = append([]byte(nil), archive...)
	e.gotFilename = filename
	e.gotSubdir = subdir
	return e.bundle, e.err
}

func bundleHTTPFixture() []api.ZipBundlePackage {
	return []api.ZipBundlePackage{
		{
			Path: "skills/alpha",
			Package: api.RemoteSkillPackage{
				Name: "Alpha Skill", Summary: "alpha summary", Slug: "alpha-skill", Tags: []string{"pkg-tag"},
				Files: []api.SkillFileInput{
					{Path: "SKILL.md", Content: "# Alpha\n"},
					{Path: "ref.md", Content: "alpha ref"},
				},
			},
		},
		{
			Path: "skills/beta",
			Package: api.RemoteSkillPackage{
				Name: "Beta Skill", Summary: "beta summary", Slug: "beta-skill",
				Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "# Beta\n"}},
			},
		},
		{
			Path: "skills/broken",
			Package: api.RemoteSkillPackage{
				Name: "Broken Skill", Summary: "over limit", Slug: "broken-skill",
				Files: []api.SkillFileInput{{Path: "SKILL.md", Content: "# Broken\n"}},
			},
			Error: "zip archive exceeds maximum of 256 files",
		},
	}
}

func newBundleTestHandler(t *testing.T, configure func(*contracttest.Deps)) (*Handler, *skills.Module) {
	t.Helper()
	deps := contracttest.Deps{
		Store:      contracttest.NewMemoryStore(),
		Clock:      fixedClock{now: time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: simpleAuthz{},
	}
	if configure != nil {
		configure(&deps)
	}
	mod, err := skills.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	h, err := New(Deps{
		Catalog:  mod,
		Admin:    mod,
		Curation: mod,
		Defaults: mod,
		User: func(r *http.Request) (identity.Principal, bool) {
			uid := r.Header.Get("X-User-ID")
			if uid == "" {
				return identity.Principal{}, false
			}
			role := r.Header.Get("X-Role")
			if role == "" {
				role = "user"
			}
			return identity.Principal{UserID: uid, Role: role, Status: "active"}, true
		},
		AdminUser: func(_ *http.Request) (identity.Principal, error) {
			return identity.Principal{}, errclass.NewError(errclass.ClassDenied, "test.denied", "forbidden")
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return h, mod
}

// multipartZipRequest builds a POST multipart request with one "file" part
// (when file != nil) and repeated form fields in submit order.
func multipartZipRequest(t *testing.T, target string, file []byte, filename string, fields [][2]string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if file != nil {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(file); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, target, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestHTTP_ZipBundleInspectAndInstallRoutes(t *testing.T) {
	ext := &bundleHTTPExtractor{bundle: bundleHTTPFixture()}
	h, mod := newBundleTestHandler(t, func(deps *contracttest.Deps) {
		deps.PackageExtractor = ext
	})

	// Both routes require an authenticated user.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, multipartZipRequest(t, "/skills/install/zip/bundle/inspect", []byte("PK-bundle"), "bundle.zip", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth inspect = %d body=%s, want 401", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, multipartZipRequest(t, "/skills/install/zip/bundle/install", []byte("PK-bundle"), "bundle.zip", [][2]string{{"paths", "skills/alpha"}}))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth install = %d body=%s, want 401", rec.Code, rec.Body.String())
	}
	if ext.calls != 0 {
		t.Fatalf("unauthenticated requests reached the extractor: calls=%d", ext.calls)
	}

	// GET is not allowed on either POST-only route.
	for _, route := range []string{"/skills/install/zip/bundle/inspect", "/skills/install/zip/bundle/install"} {
		if rec := doReq(h, http.MethodGet, route, "u1", "user", ""); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s = %d, want 405", route, rec.Code)
		}
	}

	// A missing "file" part is an invalid multipart payload.
	rec = httptest.NewRecorder()
	req := multipartZipRequest(t, "/skills/install/zip/bundle/inspect", nil, "bundle.zip", [][2]string{{"path", "skills"}})
	req.Header.Set("X-User-ID", "u1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "skills.invalid" {
		t.Fatalf("inspect without file = %d body=%s", rec.Code, rec.Body.String())
	}
	if ext.calls != 0 {
		t.Fatalf("missing-file request reached the extractor: calls=%d", ext.calls)
	}

	// Inspect returns 200 with the frozen preview JSON shape.
	rec = httptest.NewRecorder()
	req = multipartZipRequest(t, "/skills/install/zip/bundle/inspect", []byte("PK-bundle"), "my-bundle.zip", [][2]string{{"path", "skills"}})
	req.Header.Set("X-User-ID", "u1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("inspect = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("inspect content-type = %q, want JSON", ct)
	}
	var preview api.SkillZipBundlePreview
	if err := json.Unmarshal(rec.Body.Bytes(), &preview); err != nil {
		t.Fatalf("decode preview: %v body=%s", err, rec.Body.String())
	}
	if len(preview.Items) != 3 {
		t.Fatalf("preview items = %d, want 3: %+v", len(preview.Items), preview.Items)
	}
	alpha := preview.Items[0]
	if alpha.Path != "skills/alpha" || alpha.Name != "Alpha Skill" || alpha.Slug != "alpha-skill" || alpha.Summary != "alpha summary" ||
		alpha.FileCount != 2 || alpha.TotalBytes != int64(len("# Alpha\n")+len("alpha ref")) || !alpha.Valid || alpha.Error != "" {
		t.Fatalf("alpha preview item = %+v", alpha)
	}
	if broken := preview.Items[2]; broken.Valid || broken.Error != "zip archive exceeds maximum of 256 files" || broken.FileCount != 1 {
		t.Fatalf("broken preview item = %+v", broken)
	}
	if ext.calls != 1 || ext.gotFilename != "my-bundle.zip" || ext.gotSubdir != "skills" || string(ext.gotArchive) != "PK-bundle" {
		t.Fatalf("inspect extractor inputs = calls:%d file:%q subdir:%q archive:%q", ext.calls, ext.gotFilename, ext.gotSubdir, ext.gotArchive)
	}

	// Install returns 200 with per-item real outcomes; repeated paths/tags
	// arrive in submit order and the preview path values are the selectors.
	rec = httptest.NewRecorder()
	req = multipartZipRequest(t, "/skills/install/zip/bundle/install", []byte("PK-bundle"), "my-bundle.zip", [][2]string{
		{"paths", "skills/alpha"},
		{"paths", "skills/broken"},
		{"paths", "skills/beta"},
		{"paths", "skills/unknown"},
		{"paths", "skills/alpha"},
		{"tags", "tag-a"},
		{"tags", "tag-b"},
		{"path", "skills"},
		{"category_id", "cat-7"},
	})
	req.Header.Set("X-User-ID", "u1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("bundle install = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	var result api.InstallSkillZipBundleResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode result: %v body=%s", err, rec.Body.String())
	}
	if len(result.Items) != 5 || result.Succeeded != 2 || result.Failed != 3 {
		t.Fatalf("result = %d items, succeeded %d, failed %d; want 5/2/3: %s", len(result.Items), result.Succeeded, result.Failed, rec.Body.String())
	}
	wantPaths := []string{"skills/alpha", "skills/broken", "skills/beta", "skills/unknown", "skills/alpha"}
	for i, want := range wantPaths {
		if result.Items[i].Path != want {
			t.Errorf("result item %d path = %q, want %q", i, result.Items[i].Path, want)
		}
	}
	if !result.Items[0].Success || result.Items[0].SkillID == "" || !result.Items[2].Success || result.Items[2].SkillID == "" {
		t.Fatalf("alpha/beta outcomes = %+v / %+v", result.Items[0], result.Items[2])
	}
	if result.Items[1].Success || result.Items[1].SkillID != "" || result.Items[1].Error == "" {
		t.Fatalf("invalid root item = %+v, want failure with error", result.Items[1])
	}
	for _, idx := range []int{3, 4} {
		if result.Items[idx].Success || result.Items[idx].SkillID != "" || result.Items[idx].Error == "" {
			t.Errorf("failed item %d = %+v, want failure with error", idx, result.Items[idx])
		}
	}
	if !strings.Contains(result.Items[3].Error, "unknown") {
		t.Errorf("unknown path error = %q", result.Items[3].Error)
	}
	if !strings.Contains(result.Items[4].Error, "duplicate") {
		t.Errorf("duplicate path error = %q", result.Items[4].Error)
	}
	if ext.calls != 2 || ext.gotSubdir != "skills" || ext.gotFilename != "my-bundle.zip" || string(ext.gotArchive) != "PK-bundle" {
		t.Fatalf("install extractor inputs = calls:%d file:%q subdir:%q archive:%q", ext.calls, ext.gotFilename, ext.gotSubdir, ext.gotArchive)
	}

	// The succeeded roots were persisted with the multipart category/tags.
	ctx := context.Background()
	principal := identity.Principal{UserID: "u1", Role: "user", Status: "active"}
	installed, err := mod.GetSkill(ctx, principal, result.Items[0].SkillID)
	if err != nil {
		t.Fatalf("GetSkill(alpha): %v", err)
	}
	if installed.Name != "Alpha Skill" || installed.Slug != "alpha-skill" || installed.CategoryID != "cat-7" ||
		len(installed.Tags) != 2 || installed.Tags[0] != "tag-a" || installed.Tags[1] != "tag-b" || len(installed.Files) != 2 {
		t.Fatalf("installed alpha = %+v", installed)
	}
	beta, err := mod.GetSkill(ctx, principal, result.Items[2].SkillID)
	if err != nil {
		t.Fatalf("GetSkill(beta): %v", err)
	}
	if beta.Slug != "beta-skill" || beta.CategoryID != "cat-7" {
		t.Fatalf("installed beta = %+v", beta)
	}

	// Empty "paths" is invalid input (400), not a zero-item success.
	rec = httptest.NewRecorder()
	req = multipartZipRequest(t, "/skills/install/zip/bundle/install", []byte("PK-bundle"), "my-bundle.zip", [][2]string{{"path", "skills"}})
	req.Header.Set("X-User-ID", "u1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "skills.invalid" {
		t.Fatalf("bundle install without paths = %d body=%s, want 400 skills.invalid", rec.Code, rec.Body.String())
	}

	// The 10 MiB upload cap is enforced on the new routes (413 skills.too_large).
	oversized := bytes.Repeat([]byte("z"), api.MaxUploadedZipBytes+1)
	for _, route := range []string{"/skills/install/zip/bundle/inspect", "/skills/install/zip/bundle/install"} {
		rec = httptest.NewRecorder()
		req = multipartZipRequest(t, route, oversized, "huge.zip", [][2]string{{"paths", "skills/alpha"}})
		req.Header.Set("X-User-ID", "u1")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge || errorCode(t, rec) != "skills.too_large" {
			t.Fatalf("%s over 10 MiB = %d body=%s, want 413 skills.too_large", route, rec.Code, rec.Body.String())
		}
	}
	// The multipart envelope beyond 10 MiB + 1 MiB is also rejected.
	envelope := bytes.Repeat([]byte("z"), api.MaxUploadedZipBytes+(1<<20)+64)
	rec = httptest.NewRecorder()
	req = multipartZipRequest(t, "/skills/install/zip/bundle/inspect", envelope, "huge.zip", nil)
	req.Header.Set("X-User-ID", "u1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || errorCode(t, rec) != "skills.too_large" {
		t.Fatalf("inspect oversized envelope = %d body=%s, want 413 skills.too_large", rec.Code, rec.Body.String())
	}
	// The single-skill route keeps the same upload cap.
	rec = httptest.NewRecorder()
	req = multipartZipRequest(t, "/skills/install/zip", oversized, "huge.zip", nil)
	req.Header.Set("X-User-ID", "u1")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || errorCode(t, rec) != "skills.too_large" {
		t.Fatalf("single zip over 10 MiB = %d body=%s, want 413 skills.too_large", rec.Code, rec.Body.String())
	}
}

func TestHTTP_ZipBundleRouteErrorClassification(t *testing.T) {
	t.Run("unsupported when no extractor is wired", func(t *testing.T) {
		h := newTestHandler(t)
		for _, tc := range []struct {
			route  string
			fields [][2]string
		}{
			{route: "/skills/install/zip/bundle/inspect"},
			{route: "/skills/install/zip/bundle/install", fields: [][2]string{{"paths", "skills/alpha"}}},
		} {
			rec := httptest.NewRecorder()
			req := multipartZipRequest(t, tc.route, []byte("PK-bundle"), "bundle.zip", tc.fields)
			req.Header.Set("X-User-ID", "u1")
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusNotImplemented || errorCode(t, rec) != "skills.unsupported" {
				t.Fatalf("%s without extractor = %d body=%s, want 501 skills.unsupported", tc.route, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("invalid archive is 400 skills.invalid", func(t *testing.T) {
		ext := &bundleHTTPExtractor{err: fmt.Errorf("%w: zip archive is empty", api.ErrInvalidRequest)}
		h, _ := newBundleTestHandler(t, func(deps *contracttest.Deps) { deps.PackageExtractor = ext })
		for _, tc := range []struct {
			route  string
			fields [][2]string
		}{
			{route: "/skills/install/zip/bundle/inspect"},
			{route: "/skills/install/zip/bundle/install", fields: [][2]string{{"paths", "skills/alpha"}}},
		} {
			rec := httptest.NewRecorder()
			req := multipartZipRequest(t, tc.route, []byte("not-a-zip"), "bad.zip", tc.fields)
			req.Header.Set("X-User-ID", "u1")
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "skills.invalid" {
				t.Fatalf("%s bad archive = %d body=%s, want 400 skills.invalid", tc.route, rec.Code, rec.Body.String())
			}
		}
	})

	t.Run("unclassified extractor failure is classified invalid", func(t *testing.T) {
		ext := &bundleHTTPExtractor{err: errors.New("boom")}
		h, _ := newBundleTestHandler(t, func(deps *contracttest.Deps) { deps.PackageExtractor = ext })
		rec := httptest.NewRecorder()
		req := multipartZipRequest(t, "/skills/install/zip/bundle/inspect", []byte("PK-bundle"), "bundle.zip", nil)
		req.Header.Set("X-User-ID", "u1")
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest || errorCode(t, rec) != "skills.invalid" {
			t.Fatalf("unclassified error = %d body=%s, want 400 skills.invalid", rec.Code, rec.Body.String())
		}
	})
}

// readOnlyAuthz grants only identity.CapRead; bundle install needs CapWrite.
type readOnlyAuthz struct{}

func (readOnlyAuthz) Authorize(_ context.Context, p identity.Principal, req identity.AccessRequest) error {
	if p.UserID == "" {
		return errors.New("unauthenticated")
	}
	if req.Capability != identity.CapRead {
		return errors.New("write denied")
	}
	for _, owner := range req.Owners {
		if owner != p.UserID {
			return errors.New("cross-owner denied")
		}
	}
	return nil
}

func TestHTTP_ZipBundleInspectNeedsReadInstallNeedsWrite(t *testing.T) {
	ext := &bundleHTTPExtractor{bundle: bundleHTTPFixture()}
	h, _ := newBundleTestHandler(t, func(deps *contracttest.Deps) {
		deps.Authorizer = readOnlyAuthz{}
		deps.PackageExtractor = ext
	})

	// Inspect is authorized on the read axis.
	rec := httptest.NewRecorder()
	req := multipartZipRequest(t, "/skills/install/zip/bundle/inspect", []byte("PK-bundle"), "bundle.zip", nil)
	req.Header.Set("X-User-ID", "reader")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("read-only user inspect = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// Install is authorized on the write axis and fails closed before extraction.
	rec = httptest.NewRecorder()
	req = multipartZipRequest(t, "/skills/install/zip/bundle/install", []byte("PK-bundle"), "bundle.zip", [][2]string{{"paths", "skills/alpha"}})
	req.Header.Set("X-User-ID", "reader")
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || errorCode(t, rec) != "skills.forbidden" {
		t.Fatalf("read-only user bundle install = %d body=%s, want 403 skills.forbidden", rec.Code, rec.Body.String())
	}
	if ext.calls != 1 {
		t.Fatalf("forbidden install must not reach the extractor: calls=%d", ext.calls)
	}
	if rec := doReq(h, http.MethodGet, "/skills?scope=created", "reader", "user", ""); rec.Code != http.StatusOK {
		t.Fatalf("list after forbidden install = %d", rec.Code)
	} else {
		var page api.SkillListPage
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || page.Total != 0 {
			t.Fatalf("library after forbidden install = total %d err=%v, want 0", page.Total, err)
		}
	}
}
