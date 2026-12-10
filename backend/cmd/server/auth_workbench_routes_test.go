package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func assertStep4DomainRoutes(t *testing.T, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	call(http.MethodGet, "/api/auth/settings", "", "", http.StatusOK)
	call(http.MethodGet, "/api/auth/profile", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/auth/profile", "", "user", http.StatusOK)
	response := call(http.MethodGet, "/api/auth/session", "", "user", http.StatusOK)
	var session struct {
		Data struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
			RuntimeLimits json.RawMessage `json:"runtimeLimits"`
			DrawingEngine json.RawMessage `json:"drawingEngine"`
			Features      json.RawMessage `json:"features"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	if session.Data.User.ID != "user" || len(session.Data.RuntimeLimits) == 0 || len(session.Data.DrawingEngine) == 0 || len(session.Data.Features) == 0 {
		t.Fatalf("session lost identity or runtime data: %s", response.Body.String())
	}
	call(http.MethodGet, "/api/workbench/tools?kind=image", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/workbench/tools?kind=image", "", "user", http.StatusForbidden)
	call(http.MethodGet, "/api/workbench/tools?kind=invalid", "", "user", http.StatusBadRequest)
	call(http.MethodGet, "/api/admin/workbench/tools?kind=image", "", "user", http.StatusForbidden)
	call(http.MethodGet, "/api/admin/workbench/tools?kind=image", "", "admin", http.StatusOK)
	call(http.MethodGet, "/api/workbench/tasks?kind=image", "", "user", http.StatusOK)
	call(http.MethodPost, "/api/workbench/tasks", `{"kind":"image","prompt":"test"}`, "user", http.StatusForbidden)
}
