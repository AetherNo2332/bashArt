package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func assertAgentDomainRoutes(t *testing.T, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	for _, path := range []string{
		"/api/admin/settings/agent-scheduler",
		"/api/admin/settings/agent-scheduler/status",
		"/api/admin/settings/agent-web-search",
		"/api/admin/agent-memory-documents",
	} {
		call(http.MethodGet, path, "", "", http.StatusUnauthorized)
		call(http.MethodGet, path, "", "user", http.StatusForbidden)
		call(http.MethodGet, path, "", "admin", http.StatusOK)
	}
	call(http.MethodPut, "/api/admin/settings/agent-web-search", `{"enabled":false,"expectedRevision":0}`, "user", http.StatusForbidden)
	call(http.MethodPut, "/api/admin/settings/agent-web-search", `{"enabled":false,"expectedRevision":0}`, "admin", http.StatusOK)
	call(http.MethodPut, "/api/admin/settings/agent-web-search", `{"enabled":false,"expectedRevision":0}`, "admin", http.StatusConflict)
	call(http.MethodGet, "/api/agent/memory", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/agent/memory", "", "user", http.StatusOK)
	call(http.MethodGet, "/api/agent/settings/shared-preferences", "", "user", http.StatusOK)
	call(http.MethodPut, "/api/agent/settings/shared-preferences", `{"revision":0,"language":"zh-CN","tone":"professional"}`, "user", http.StatusOK)
	stale := call(http.MethodPut, "/api/agent/settings/shared-preferences", `{"revision":0,"tone":"casual"}`, "user", http.StatusConflict)
	if !strings.Contains(stale.Body.String(), "agent_preferences_conflict") {
		t.Fatalf("preference conflict reason changed: %s", stale.Body.String())
	}
	call(http.MethodGet, "/api/agent/workspaces/missing-agent-canvas", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/agent/workspaces/missing-agent-canvas", "", "user", http.StatusNotFound)
	call(http.MethodGet, "/api/agent/ui-settings", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/agent/ui-settings", "", "user", http.StatusOK)
	call(http.MethodPatch, "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"queue"}`, "user", http.StatusOK)
	call(http.MethodPatch, "/api/agent/ui-settings", `{"revision":0,"defaultSendMode":"interject"}`, "user", http.StatusConflict)
	call(http.MethodGet, "/api/agent/conversations/missing/queue", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/agent/conversations/missing/queue", "", "user", http.StatusNotFound)
}
