package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"context"
	"github.com/gin-gonic/gin"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

func TestCanvasAPIDomainPorts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := database.Open(database.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "domains.db")})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	for _, role := range []model.UserRole{model.UserRoleAdmin, model.UserRoleUser} {
		for _, row := range []any{
			&model.User{ID: string(role), Username: string(role), Role: role, Status: model.UserStatusActive},
			&model.AuthSession{ID: string(role), UserID: string(role), TokenHash: auth.HashToken("token"), ExpiresAt: time.Now().Add(time.Hour)},
		} {
			if err := db.Create(row).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	repo := repository.New(db)
	dataDir := t.TempDir()
	svc := bootstrap.New(repo, dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	if err := prepareTaskServices(svc, repo, dataDir); err != nil {
		t.Fatal(err)
	}
	handler.ConfigureRuntime(svc.Platform())
	t.Cleanup(func() { handler.ConfigureRuntime(nil) })
	router := gin.New()
	worker := &platform.Worker{}
	worker.Start()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := worker.Stop(ctx); err != nil {
			t.Errorf("inspiration worker did not stop: %v", err)
		}
	})
	handler.RegisterCanvasAPI(router.Group("/api"), newCanvasAPIPorts(repo, dataDir, svc, platform.NewCoordinatorWithRedis(nil, "domain-test"), worker))
	call := func(method, path, body, userID string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if userID != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: userID + ".token"})
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		if out.Code != status {
			t.Fatalf("%s %s as %q = %d, want %d: %s", method, path, userID, out.Code, status, out.Body.String())
		}
		return out
	}
	call(http.MethodGet, "/api/public/inspirations/feed", "", "", http.StatusOK)
	call(http.MethodGet, "/api/admin/settings/inspiration-feed", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/admin/settings/inspiration-feed", "", "user", http.StatusForbidden)
	call(http.MethodPatch, "/api/admin/settings/inspiration-feed", `{"enabled":false}`, "admin", http.StatusOK)
	feed := call(http.MethodGet, "/api/public/inspirations/feed", "", "", http.StatusOK)
	var feedResponse struct {
		Data struct {
			Enabled bool `json:"enabled"`
		} `json:"data"`
	}
	if err := json.Unmarshal(feed.Body.Bytes(), &feedResponse); err != nil {
		t.Fatal(err)
	}
	if feedResponse.Data.Enabled {
		t.Fatal("disabled inspiration feed remains enabled")
	}
	var auditCount int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("actor_user_id = ? AND action = ?", "admin", "inspiration_feed.update").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("inspiration settings audit count = %d, want 1", auditCount)
	}
	assertPoseLibraryDomainRoutes(t, db, dataDir, call)
	assertNotificationDomainRoutes(t, db, call)
	assertStep3DomainRoutes(t, db, call)
	assertStep4DomainRoutes(t, call)
	assertStep5DomainRoutes(t, db, call)
	assertPlatformPolicyRoutes(t, svc.Platform(), call)
	assertAgentDomainRoutes(t, call)
	call(http.MethodGet, "/api/skills/curation", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/skills/curation", "", "user", http.StatusOK)
	call(http.MethodGet, "/api/admin/skill-curation", "", "user", http.StatusForbidden)
	call(http.MethodPut, "/api/admin/skill-curation", `{"expectedRevision":0,"enabled":true}`, "admin", http.StatusOK)
	call(http.MethodPut, "/api/admin/skill-curation", `{"expectedRevision":0,"enabled":false}`, "admin", http.StatusConflict)

	body, err := json.Marshal(map[string]string{"manifestJson": `{"version":1,"title":"组合根预设","nodes":[{"localId":"text","type":"text","title":"正文"}]}`})
	if err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, "/api/user-submap-presets", string(body), "", http.StatusUnauthorized)
	out := call(http.MethodPost, "/api/user-submap-presets", string(body), "user", http.StatusOK)
	var created struct {
		Data struct {
			Preset model.UserSubmapPreset `json:"preset"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.Preset.ID == "" || created.Data.Preset.UserID != "user" {
		t.Fatalf("invalid owner or preset identity: %+v", created.Data.Preset)
	}
	path := "/api/user-submap-presets/" + created.Data.Preset.ID
	call(http.MethodPatch, path, string(body), "admin", http.StatusNotFound)
	call(http.MethodDelete, path, "", "admin", http.StatusNotFound)
	call(http.MethodPatch, path, string(body), "user", http.StatusOK)
	call(http.MethodDelete, path, "", "user", http.StatusOK)
}
