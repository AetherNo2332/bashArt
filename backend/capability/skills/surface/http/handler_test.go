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
	mod, err := skills.New(contracttest.Deps{
		Store:      contracttest.NewMemoryStore(),
		Clock:      fixedClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)},
		IDGen:      &seqID{},
		Authorizer: simpleAuthz{},
	})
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

func (s stubZipExtractor) ExtractZIP(_ []byte, _, _ string) (api.RemoteSkillPackage, error) {
	return s.pkg, nil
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
