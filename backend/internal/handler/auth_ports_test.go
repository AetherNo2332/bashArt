package handler

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/model"
)

func TestAuthPortsSessionDisplayAndLogout(t *testing.T) {
	router, db, cookie := profileHandlerFixture(t)
	rec := profileRequest(router, http.MethodGet, "/api/auth/session", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("session status %d: %s", rec.Code, rec.Body.String())
	}
	var session struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &session); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"user", "userGroup", "runtimeLimits", "drawingEngine", "features", "referralAvailable"} {
		if _, exists := session.Data[field]; !exists {
			t.Errorf("session display missing %s", field)
		}
	}
	var user auth.AuthUser
	if err := json.Unmarshal(session.Data["user"], &user); err != nil || user.ID != "profile-user" {
		t.Fatalf("session user %s: %v", session.Data["user"], err)
	}
	forbidden := profileRequest(router, http.MethodGet, "/api/channels/system", "", cookie)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("non-admin channel display status %d: %s", forbidden.Code, forbidden.Body.String())
	}
	logout := profileRequest(router, http.MethodPost, "/api/auth/logout", "", cookie)
	if logout.Code != http.StatusOK {
		t.Fatalf("logout status %d: %s", logout.Code, logout.Body.String())
	}
	cleared := false
	for _, value := range logout.Result().Cookies() {
		if value.Name == auth.SessionCookieName && value.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("logout did not clear the session cookie")
	}
	var remaining int64
	if err := db.Model(&model.AuthSession{}).Where("id = ?", "profile-session").Count(&remaining).Error; err != nil || remaining != 0 {
		t.Fatalf("logged-out session count %d: %v", remaining, err)
	}
	anonymous := profileRequest(router, http.MethodGet, "/api/auth/session", "", cookie)
	if err := json.Unmarshal(anonymous.Body.Bytes(), &session); err != nil || anonymous.Code != http.StatusOK || string(session.Data["user"]) != "null" {
		t.Fatalf("logged-out session response %d: %s (%v)", anonymous.Code, anonymous.Body.String(), err)
	}
}

func TestAuthPortsOAuthCallbacksRejectUnboundStateAndAudit(t *testing.T) {
	router, db, _ := profileHandlerFixture(t)
	for _, route := range []struct {
		path   string
		method string
		status int
	}{
		{"/api/auth/oidc/callback?state=unbound&code=unused", "oidc", http.StatusBadRequest},
		{"/api/auth/linuxdo/callback?state=unbound&code=unused", "linuxdo", http.StatusFound},
		{"/oauth/linuxdo/callback?state=unbound&code=unused", "linuxdo", http.StatusFound},
	} {
		rec := profileRequest(router, http.MethodGet, route.path, "", "")
		if rec.Code != route.status {
			t.Fatalf("%s status %d: %s", route.path, rec.Code, rec.Body.String())
		}
		if route.method == "linuxdo" && !strings.HasPrefix(rec.Header().Get("Location"), "/login?oauth_error=") {
			t.Fatalf("%s missing login error redirect: %s", route.path, rec.Header().Get("Location"))
		}
		for _, cookie := range rec.Result().Cookies() {
			if cookie.Name == auth.SessionCookieName && cookie.Value != "" {
				t.Fatalf("%s issued a session for unbound OAuth state", route.path)
			}
		}
		var event model.LoginLog
		if err := db.Order("created_at DESC").First(&event, "method = ?", route.method).Error; err != nil {
			t.Fatal(err)
		}
		if event.Result != "failed" {
			t.Fatalf("%s audit result %q", route.path, event.Result)
		}
	}
	var linuxDOEvents int64
	if err := db.Model(&model.LoginLog{}).Where("method = ?", "linuxdo").Count(&linuxDOEvents).Error; err != nil || linuxDOEvents != 2 {
		t.Fatalf("Linux.do callback audit count %d: %v", linuxDOEvents, err)
	}
}
