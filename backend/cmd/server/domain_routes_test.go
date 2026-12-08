package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/database"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/model"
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
	svc := newAppService(repo, dataDir)
	t.Cleanup(func() { _ = svc.Close() })
	router := gin.New()
	handler.RegisterCanvasAPI(router.Group("/api"), svc, newCanvasAPIPorts(repo, dataDir))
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
