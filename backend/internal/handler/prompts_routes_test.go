package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

type promptRouteUsers struct {
	user *model.User
	err  error
}

func (u promptRouteUsers) CurrentUser(string) (*model.User, error) { return u.user, u.err }

type promptRoutePort struct {
	called string
	owner  string
	id     string
	err    error
}

func (p *promptRoutePort) AdminPromptTemplates(user *model.User) ([]model.PromptTemplate, []service.PromptOperationDefinition, error) {
	p.called, p.owner = "admin.list", user.ID
	return []model.PromptTemplate{}, []service.PromptOperationDefinition{}, p.err
}

func (p *promptRoutePort) CreatePromptTemplate(user *model.User, req service.PromptTemplateRequest) (*model.PromptTemplate, error) {
	p.called, p.owner, p.id = "admin.create", user.ID, req.Operation
	return &model.PromptTemplate{Name: req.Name}, p.err
}

func (p *promptRoutePort) UpdatePromptTemplate(user *model.User, id string, req service.PromptTemplateRequest) (*model.PromptTemplate, error) {
	p.called, p.owner, p.id = "admin.update", user.ID, id
	return &model.PromptTemplate{ID: id, Name: req.Name}, p.err
}

func (p *promptRoutePort) DeletePromptTemplate(user *model.User, id string) error {
	p.called, p.owner, p.id = "admin.delete", user.ID, id
	return p.err
}

func (p *promptRoutePort) UserPromptPreferences(user *model.User) ([]service.UserPromptPreference, error) {
	p.called, p.owner = "user.list", user.ID
	return []service.UserPromptPreference{}, p.err
}

func (p *promptRoutePort) UpdateUserPromptCustomization(user *model.User, operation string, req service.UserPromptCustomizationRequest) (*model.UserPromptCustomization, error) {
	p.called, p.owner, p.id = "user.update", user.ID, operation
	return &model.UserPromptCustomization{Mode: req.Mode, Content: req.Content}, p.err
}

func (p *promptRoutePort) ResetUserPromptCustomization(user *model.User, operation string) error {
	p.called, p.owner, p.id = "user.reset", user.ID, operation
	return p.err
}

func (p *promptRoutePort) ListStyleProfiles(userID string) ([]model.StyleProfile, error) {
	p.called, p.owner = "style.list", userID
	return []model.StyleProfile{}, p.err
}

func (p *promptRoutePort) CreateStyleProfile(userID string, req service.StyleProfileRequest) (model.StyleProfile, error) {
	p.called, p.owner = "style.create", userID
	return model.StyleProfile{ProfileJSON: req.ProfileJSON}, p.err
}

func (p *promptRoutePort) UpdateStyleProfile(userID, id string, req service.StyleProfileRequest) (model.StyleProfile, error) {
	p.called, p.owner, p.id = "style.update", userID, id
	return model.StyleProfile{ID: id, ProfileJSON: req.ProfileJSON}, p.err
}

func (p *promptRoutePort) SetStyleProfileFavorite(userID, id string, favorite bool) error {
	p.called, p.owner, p.id = "style.favorite", userID, id
	if !favorite {
		panic("favorite request was not decoded")
	}
	return p.err
}

func (p *promptRoutePort) TouchStyleProfile(userID, id string) error {
	p.called, p.owner, p.id = "style.use", userID, id
	return p.err
}

func (p *promptRoutePort) DeleteStyleProfile(userID, id string) error {
	p.called, p.owner, p.id = "style.delete", userID, id
	return p.err
}

func TestPromptRoutesUseInjectedPorts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cases := []struct {
		method, path, body, called, id string
	}{
		{http.MethodGet, "/admin/prompt-templates", "", "admin.list", ""},
		{http.MethodPost, "/admin/prompt-templates", `{"operation":"skill_draft","name":"draft"}`, "admin.create", "skill_draft"},
		{http.MethodPatch, "/admin/prompt-templates/template-1", `{"name":"draft"}`, "admin.update", "template-1"},
		{http.MethodDelete, "/admin/prompt-templates/template-1", "", "admin.delete", "template-1"},
		{http.MethodGet, "/settings/prompt-templates", "", "user.list", ""},
		{http.MethodPatch, "/settings/prompt-templates/skill_draft", `{"mode":"append","content":"owner instruction"}`, "user.update", "skill_draft"},
		{http.MethodDelete, "/settings/prompt-templates/skill_draft", "", "user.reset", "skill_draft"},
		{http.MethodGet, "/style-profiles", "", "style.list", ""},
		{http.MethodPost, "/style-profiles", `{"profileJson":"{}"}`, "style.create", ""},
		{http.MethodPatch, "/style-profiles/profile-1", `{"profileJson":"{}"}`, "style.update", "profile-1"},
		{http.MethodPatch, "/style-profiles/profile-1/favorite", `{"favorite":true}`, "style.favorite", "profile-1"},
		{http.MethodPost, "/style-profiles/profile-1/use", "", "style.use", "profile-1"},
		{http.MethodDelete, "/style-profiles/profile-1", "", "style.delete", "profile-1"},
	}
	for _, tc := range cases {
		t.Run(tc.called, func(t *testing.T) {
			for _, status := range []int{http.StatusOK, http.StatusUnauthorized, http.StatusForbidden} {
				port := &promptRoutePort{}
				users := promptRouteUsers{user: &model.User{ID: "session-owner"}}
				if status == http.StatusUnauthorized {
					users.err = service.Unauthorized("请先登录")
				}
				if status == http.StatusForbidden {
					port.err = service.Forbidden("无权访问")
				}
				router := gin.New()
				api := router.Group("/api")
				RegisterAdminPromptRoutes(api, users, port)
				RegisterUserPromptRoutes(api, users, port)
				RegisterStyleProfileRoutes(api, users, port)
				req := httptest.NewRequest(tc.method, "/api"+tc.path, strings.NewReader(tc.body))
				req.Header.Set("Content-Type", "application/json")
				response := httptest.NewRecorder()
				router.ServeHTTP(response, req)
				if response.Code != status {
					t.Fatalf("status=%d want=%d body=%s", response.Code, status, response.Body.String())
				}
				if status == http.StatusUnauthorized {
					if port.called != "" {
						t.Fatalf("unauthenticated request called %s", port.called)
					}
					continue
				}
				if port.called != tc.called || port.owner != "session-owner" || port.id != tc.id {
					t.Fatalf("call=%q owner=%q id=%q", port.called, port.owner, port.id)
				}
			}
		})
	}
}
