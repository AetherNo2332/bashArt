package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type agentCurrentUserStub struct {
	user   *model.User
	err    error
	cookie string
	calls  int
}

func (stub *agentCurrentUserStub) CurrentUser(cookie string) (*model.User, error) {
	stub.cookie = cookie
	stub.calls++
	return stub.user, stub.err
}

func TestAgentPortsAuthenticationFailureStopsBeforeBusiness(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &agentCurrentUserStub{err: kernel.NewAppError(http.StatusUnauthorized, "agent identity denied")}
	router := gin.New()
	api := router.Group("/api")
	RegisterAgentSchedulerAdminRoutes(api, users, nil, 17)
	RegisterAgentWebSearchAdminRoutes(api, users, nil)
	RegisterAgentWorkspaceRoutes(api, users, nil)
	RegisterAgentMemoryRoutes(api, users, nil, nil)
	RegisterAgentMemoryAdminRoutes(api, users, nil)
	for _, route := range router.Routes() {
		t.Run(route.Method+" "+route.Path, func(t *testing.T) {
			path := strings.ReplaceAll(route.Path, ":canvasId", "foreign")
			path = strings.ReplaceAll(path, ":revisionId", "foreign")
			req := httptest.NewRequest(route.Method, path, strings.NewReader(`{"broken"`))
			req.Header.Set("Content-Type", "application/json")
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "identity-cookie"})
			before := users.calls
			result := httptest.NewRecorder()
			router.ServeHTTP(result, req)
			if result.Code != http.StatusUnauthorized || !strings.Contains(result.Body.String(), "agent identity denied") {
				t.Fatalf("identity error changed: %d %s", result.Code, result.Body)
			}
			if users.calls != before+1 {
				t.Fatalf("identity calls: got %d, want %d", users.calls, before+1)
			}
			if users.cookie != "identity-cookie" {
				t.Fatalf("identity cookie: got %q", users.cookie)
			}
		})
	}
}

func TestAgentPortsInjectedIdentityPreservesOwnership(t *testing.T) {
	_, svc, _ := workspaceHTTPFixture(t)
	if _, err := svc.UpdateAgentMemoryDocument("workspace-user", service.AgentMemoryDocUpdateRequest{
		Revision: 1, Entries: []service.AgentMemoryEntryInput{{Section: "user", Text: "owner-only-memory"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateAgentSharedPreferences("workspace-user", service.AgentSharedPreferences{Revision: 0, Language: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	users := &agentCurrentUserStub{user: &model.User{ID: "other", Status: model.UserStatusActive}}
	router := gin.New()
	api := router.Group("/api")
	RegisterAgentWorkspaceRoutes(api, users, svc)
	RegisterAgentMemoryRoutes(api, users, svc, svc)
	for _, method := range []string{http.MethodGet, http.MethodPatch} {
		req := httptest.NewRequest(method, "/api/agent/workspaces/own", strings.NewReader(`{"revision":0,"agentsMd":"foreign write"}`))
		req.Header.Set("Content-Type", "application/json")
		// The injected identity must take precedence over a valid cookie for the canvas owner.
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "workspace-session.token"})
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		if result.Code != http.StatusNotFound {
			t.Fatalf("foreign %s: %d %s", method, result.Code, result.Body)
		}
	}
	for _, path := range []string{"/api/agent/memory?userId=workspace-user", "/api/agent/settings/shared-preferences?userId=workspace-user"} {
		result := httptest.NewRecorder()
		router.ServeHTTP(result, httptest.NewRequest(http.MethodGet, path, nil))
		if result.Code != http.StatusOK || strings.Contains(result.Body.String(), "owner-only-memory") || strings.Contains(result.Body.String(), "zh-CN") {
			t.Fatalf("injected user read %s: %d %s", path, result.Code, result.Body)
		}
	}
	if users.calls != 4 {
		t.Fatalf("identity reader bypassed: calls=%d", users.calls)
	}
}

func TestAgentAdminPortsRejectNonAdminAndPreserveToolCount(t *testing.T) {
	_, svc, _ := workspaceHTTPFixture(t)
	users := &agentCurrentUserStub{user: &model.User{ID: "workspace-user", Status: model.UserStatusActive}}
	router := gin.New()
	api := router.Group("/api")
	RegisterAgentSchedulerAdminRoutes(api, users, svc, 17)
	RegisterAgentWebSearchAdminRoutes(api, users, svc)
	RegisterAgentMemoryAdminRoutes(api, users, svc)
	for _, route := range router.Routes() {
		req := httptest.NewRequest(route.Method, route.Path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		if result.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s %s: %d %s", route.Method, route.Path, result.Code, result.Body)
		}
	}
	users.user = &model.User{ID: "injected-admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	result := httptest.NewRecorder()
	router.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/api/admin/settings/agent-scheduler", nil))
	var envelope struct {
		Code int `json:"code"`
		Data struct {
			ToolCount int `json:"toolCount"`
		} `json:"data"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &envelope); err != nil || result.Code != http.StatusOK || envelope.Code != 0 || envelope.Data.ToolCount != 17 {
		t.Fatalf("scheduler envelope: %d %s, error=%v", result.Code, result.Body, err)
	}
	for _, path := range []string{"/api/admin/settings/agent-scheduler", "/api/admin/settings/agent-web-search"} {
		for _, body := range []string{`{"broken"`, `{"padding":"` + strings.Repeat("x", 8<<10) + `"}`} {
			req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			result := httptest.NewRecorder()
			router.ServeHTTP(result, req)
			if result.Code != http.StatusBadRequest {
				t.Fatalf("invalid admin body %s: %d %s", path, result.Code, result.Body)
			}
		}
	}
}

type agentMemoryAdminDeniedStub struct {
	actor *model.User
	reads int
}

func (stub *agentMemoryAdminDeniedStub) RequireAdmin(actor *model.User) error {
	stub.actor = actor
	return kernel.NewAppError(http.StatusForbidden, "memory admin denied")
}

func (stub *agentMemoryAdminDeniedStub) AdminAgentMemoryDocuments(string, int) ([]service.AgentMemoryDocumentAdminView, error) {
	stub.reads++
	return nil, nil
}

func TestAgentMemoryAdminPortDenialStopsDocumentRead(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users := &agentCurrentUserStub{user: &model.User{ID: "reader"}}
	memory := &agentMemoryAdminDeniedStub{}
	router := gin.New()
	RegisterAgentMemoryAdminRoutes(router.Group("/api"), users, memory)
	result := httptest.NewRecorder()
	router.ServeHTTP(result, httptest.NewRequest(http.MethodGet, "/api/admin/agent-memory-documents?userId=foreign", nil))
	if result.Code != http.StatusForbidden || !strings.Contains(result.Body.String(), "memory admin denied") || memory.reads != 0 || memory.actor != users.user {
		t.Fatalf("admin denial bypassed: %d %s, reads=%d actor=%v", result.Code, result.Body, memory.reads, memory.actor)
	}
}
