package handler

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

var (
	_ SkillsPort        = (*skills.Service)(nil)
	_ SkillCurationPort = (*skills.Service)(nil)
	_ AdminSkillsPort   = (*skills.AdminService)(nil)
)

type skillRouteUsers struct {
	actor  *model.User
	cookie string
}

func (u *skillRouteUsers) CurrentUser(cookie string) (*model.User, error) {
	u.cookie = cookie
	if u.actor == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	return u.actor, nil
}

type skillRouteCatalog struct {
	SkillsPort
	userID       string
	skillID      string
	filePath     string
	listRequest  skills.SkillListRequest
	editRequest  skills.SkillPackageEditRequest
	builtinErr   error
	builtinCalls int
	deleteCalls  int
}

func (p *skillRouteCatalog) Skills(userID string, req skills.SkillListRequest) (*skills.SkillList, error) {
	p.userID, p.listRequest = userID, req
	return &skills.SkillList{Skills: []skills.SkillItem{}, Page: req.Page, PageSize: req.PageSize}, nil
}

func (p *skillRouteCatalog) SkillPresets() ([]skills.SkillPreset, error) {
	return []skills.SkillPreset{{PresetID: "test-preset"}}, nil
}

func (p *skillRouteCatalog) SkillPackageRawFile(userID, skillID, filePath string) ([]byte, string, string, error) {
	p.userID, p.skillID, p.filePath = userID, skillID, filePath
	return []byte("<script>test</script>"), "text/html", "preview.html", nil
}

func (p *skillRouteCatalog) EditSkillPackageFiles(userID, skillID string, req skills.SkillPackageEditRequest) (*skills.SkillPackageEditResult, error) {
	p.userID, p.skillID, p.editRequest = userID, skillID, req
	err := kernel.NewAppError(http.StatusConflict, "技能版本已变化")
	err.Reason = kernel.ReasonSkillVersionConflict
	return nil, err
}

func (p *skillRouteCatalog) DeleteBuiltinSkill(_ *model.User, skillID string) error {
	p.skillID = skillID
	p.builtinCalls++
	return p.builtinErr
}

func (p *skillRouteCatalog) DeleteSkill(userID, skillID string) error {
	p.userID, p.skillID = userID, skillID
	p.deleteCalls++
	return nil
}

func newSkillPortRouter(users CurrentUserReader, catalog SkillsPort, admin AdminSkillsPort) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterSkillRoutes(router.Group("/api"), users, catalog, nil)
	RegisterAdminSkillRoutes(router.Group("/api"), users, admin)
	return router
}

func skillPortRequest(router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestSkillPortsEveryAuthenticatedRouteRejectsAnonymous(t *testing.T) {
	router := newSkillPortRouter(&skillRouteUsers{}, nil, nil)
	for _, route := range []struct{ method, path string }{
		{"POST", "/skills/install/preview"}, {"POST", "/skills/install"}, {"POST", "/skills/install/github"},
		{"GET", "/skills"}, {"GET", "/skills/library-categories"}, {"POST", "/skills/library-categories"},
		{"DELETE", "/skills/library-categories/category"}, {"GET", "/skills/recommendations"},
		{"POST", "/skills/recommendations/drama/install"}, {"GET", "/skills/added"}, {"GET", "/skills/skill"},
		{"PATCH", "/skills/skill/library-category"}, {"GET", "/skills/skill/files"}, {"PUT", "/skills/skill/files"},
		{"GET", "/skills/skill/file"}, {"GET", "/skills/skill/file/raw"}, {"GET", "/skills/skill/bundle"},
		{"GET", "/skills/skill/search"}, {"POST", "/skills/skill/sync"}, {"POST", "/skills"},
		{"PUT", "/skills/skill"}, {"DELETE", "/skills/skill"}, {"POST", "/skills/skill/add"},
		{"DELETE", "/skills/skill/add"}, {"POST", "/skills/skill/like"}, {"DELETE", "/skills/skill/like"},
		{"PATCH", "/skills/skill/agent-mode"}, {"GET", "/skills/curation"}, {"GET", "/admin/skill-curation"},
		{"PUT", "/admin/skill-curation"}, {"GET", "/admin/skills"}, {"GET", "/admin/skills/skill"},
		{"PUT", "/admin/skills/skill"}, {"PATCH", "/admin/skills/skill/status"}, {"DELETE", "/admin/skills/skill"},
		{"GET", "/admin/skills/skill/files"}, {"PUT", "/admin/skills/skill/files"},
		{"GET", "/admin/skills/skill/file"}, {"GET", "/admin/skills/skill/file/raw"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			response := skillPortRequest(router, route.method, "/api"+route.path, "{}")
			if response.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body)
			}
		})
	}
}

func TestSkillPortsPublicPresetsAndListContract(t *testing.T) {
	users := &skillRouteUsers{}
	catalog := &skillRouteCatalog{}
	router := newSkillPortRouter(users, catalog, nil)
	presets := skillPortRequest(router, http.MethodGet, "/api/skills/presets", "")
	if presets.Code != http.StatusOK || !strings.Contains(presets.Body.String(), `"presetId":"test-preset"`) {
		t.Fatalf("presets = %d %s", presets.Code, presets.Body)
	}
	users.actor = &model.User{ID: "user", Role: model.UserRoleUser}
	request := httptest.NewRequest(http.MethodGet, "/api/skills?page=2&pageSize=3&scope=mine&search=term&tag=drama&sort=updated&libraryCategoryId=library&libraryUncategorized=true&platformRootId=root&platformCategoryId=category&platformUncategorized=true", nil)
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "test-cookie"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	want := skills.SkillListRequest{
		Page: 2, PageSize: 3, Scope: "mine", Search: "term", Tag: "drama", Sort: "updated",
		LibraryCategoryID: "library", LibraryUncategorized: true,
		PlatformRootID: "root", PlatformCategoryID: "category", PlatformUncategorized: true,
	}
	if response.Code != http.StatusOK || catalog.userID != "user" || !reflect.DeepEqual(catalog.listRequest, want) {
		t.Fatalf("list = %d %s, user = %s, request = %#v", response.Code, response.Body, catalog.userID, catalog.listRequest)
	}
	if users.cookie != "test-cookie" {
		t.Fatalf("identity cookie = %q", users.cookie)
	}
}

func TestSkillPortsInvalidInputDoesNotCallDomain(t *testing.T) {
	router := newSkillPortRouter(&skillRouteUsers{actor: &model.User{ID: "user"}}, nil, nil)
	for _, request := range []struct{ method, path, body string }{
		{"GET", "/skills?page=invalid", ""},
		{"GET", "/skills?libraryUncategorized=invalid", ""},
		{"POST", "/skills/install/preview", "{}"},
		{"POST", "/skills/install", "{}"},
		{"POST", "/skills/install/github", "{"},
		{"POST", "/skills/recommendations/drama/install", "{"},
		{"POST", "/skills/library-categories", "{"},
		{"PATCH", "/skills/skill/library-category", "{"},
		{"PUT", "/skills/skill/files", "{"},
		{"POST", "/skills", "{"},
		{"PUT", "/skills/skill", "{"},
		{"PATCH", "/skills/skill/agent-mode", "{"},
		{"PUT", "/admin/skills/skill", "{"},
		{"PATCH", "/admin/skills/skill/status", "{}"},
		{"PATCH", "/admin/skills/skill/status", `{"enabled":null}`},
		{"PATCH", "/admin/skills/skill/status", `{"enabled":"false"}`},
		{"PUT", "/admin/skills/skill/files", "{"},
	} {
		t.Run(request.method+" "+request.path+" "+request.body, func(t *testing.T) {
			response := skillPortRequest(router, request.method, "/api"+request.path, request.body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body)
			}
		})
	}
}

func TestSkillPortsBuiltinDeletionFallbackUsesSentinel(t *testing.T) {
	for _, tc := range []struct {
		name         string
		role         model.UserRole
		err          error
		status       int
		builtinCalls int
		deleteCalls  int
	}{
		{"builtin", model.UserRoleAdmin, nil, http.StatusOK, 1, 0},
		{"ordinary_skill", model.UserRoleAdmin, fmt.Errorf("wrapped: %w", skills.ErrNotBuiltinSkill), http.StatusOK, 1, 1},
		{"forbidden", model.UserRoleAdmin, kernel.Forbidden("禁止删除"), http.StatusForbidden, 1, 0},
		{"internal_error", model.UserRoleAdmin, errors.New("storage failed"), http.StatusInternalServerError, 1, 0},
		{"ordinary_user", model.UserRoleUser, nil, http.StatusOK, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog := &skillRouteCatalog{builtinErr: tc.err}
			router := newSkillPortRouter(&skillRouteUsers{actor: &model.User{ID: "user", Role: tc.role}}, catalog, nil)
			response := skillPortRequest(router, http.MethodDelete, "/api/skills/skill", "")
			if response.Code != tc.status || catalog.builtinCalls != tc.builtinCalls || catalog.deleteCalls != tc.deleteCalls {
				t.Fatalf("delete = %d %s, builtin = %d, ordinary = %d", response.Code, response.Body, catalog.builtinCalls, catalog.deleteCalls)
			}
		})
	}
}

type skillRouteAdmin struct {
	AdminSkillsPort
	actor       *model.User
	skillID     string
	filePath    string
	enabled     bool
	editRequest skills.SkillPackageEditRequest
}

func (p *skillRouteAdmin) AdminSetSkillEnabled(actor *model.User, id string, enabled bool) (*skills.AdminSkillItem, error) {
	p.actor, p.skillID, p.enabled = actor, id, enabled
	return &skills.AdminSkillItem{SkillItem: skills.SkillItem{SkillID: id}, Enabled: enabled}, nil
}

func (p *skillRouteAdmin) AdminSkillPackageRawFile(actor *model.User, id, filePath string) ([]byte, string, string, error) {
	p.actor, p.skillID, p.filePath = actor, id, filePath
	return []byte("<script>test</script>"), "text/html", "preview.html", nil
}

func (p *skillRouteAdmin) AdminEditSkillPackageFiles(actor *model.User, id string, req skills.SkillPackageEditRequest) (*skills.AdminSkillPackageEditResult, error) {
	p.actor, p.skillID, p.editRequest = actor, id, req
	return nil, kernel.Forbidden("权限已撤销")
}

func TestSkillPortsAdminStatusFalseAndEditDenial(t *testing.T) {
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	admin := &skillRouteAdmin{}
	router := newSkillPortRouter(&skillRouteUsers{actor: actor}, nil, admin)
	response := skillPortRequest(router, http.MethodPatch, "/api/admin/skills/skill/status", `{"enabled":false}`)
	if response.Code != http.StatusOK || admin.actor != actor || admin.skillID != "skill" || admin.enabled {
		t.Fatalf("disable = %d %s, port = %#v", response.Code, response.Body, admin)
	}
	body := `{"baseVersionId":"old","operations":[{"op":"delete","path":"notes.md"}]}`
	response = skillPortRequest(router, http.MethodPut, "/api/admin/skills/skill/files", body)
	if response.Code != http.StatusForbidden || admin.editRequest.BaseVersionID != "old" || len(admin.editRequest.Operations) != 1 {
		t.Fatalf("edit denial = %d %s, port = %#v", response.Code, response.Body, admin)
	}
}

func TestSkillPortsFileConflictKeepsReasonAndRequest(t *testing.T) {
	catalog := &skillRouteCatalog{}
	router := newSkillPortRouter(&skillRouteUsers{actor: &model.User{ID: "user"}}, catalog, nil)
	response := skillPortRequest(router, http.MethodPut, "/api/skills/skill/files", `{"baseVersionId":"old","operations":[{"op":"delete","path":"notes.md"}]}`)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), `"reason":"skill_version_conflict"`) {
		t.Fatalf("conflict = %d %s", response.Code, response.Body)
	}
	if catalog.userID != "user" || catalog.skillID != "skill" || catalog.editRequest.BaseVersionID != "old" || len(catalog.editRequest.Operations) != 1 {
		t.Fatalf("edit request = %#v", catalog)
	}
}

func TestSkillPortsRawFilesKeepSecurityHeaders(t *testing.T) {
	actor := &model.User{ID: "admin", Role: model.UserRoleAdmin}
	catalog := &skillRouteCatalog{}
	admin := &skillRouteAdmin{}
	router := newSkillPortRouter(&skillRouteUsers{actor: actor}, catalog, admin)
	for _, prefix := range []string{"/skills", "/admin/skills"} {
		response := skillPortRequest(router, http.MethodGet, "/api"+prefix+"/skill/file/raw?path=preview.html", "")
		if response.Code != http.StatusOK || response.Body.String() != "<script>test</script>" {
			t.Fatalf("raw = %d %s", response.Code, response.Body)
		}
		for header, want := range map[string]string{
			"Cache-Control":           "private, no-store",
			"X-Content-Type-Options":  "nosniff",
			"Content-Security-Policy": "default-src 'none'; sandbox",
			"Content-Type":            "text/html",
		} {
			if got := response.Header().Get(header); got != want {
				t.Errorf("%s = %q, want %q", header, got, want)
			}
		}
		disposition, params, err := mime.ParseMediaType(response.Header().Get("Content-Disposition"))
		if err != nil || disposition != "inline" || params["filename"] != "preview.html" {
			t.Fatalf("disposition = %s, %#v, %v", disposition, params, err)
		}
	}
	if catalog.userID != actor.ID || catalog.skillID != "skill" || catalog.filePath != "preview.html" {
		t.Fatalf("ordinary raw arguments = %#v", catalog)
	}
	if admin.actor != actor || admin.skillID != "skill" || admin.filePath != "preview.html" {
		t.Fatalf("admin raw arguments = %#v", admin)
	}
}
