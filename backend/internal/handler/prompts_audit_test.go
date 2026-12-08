package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/prompts"
	"yingce/backend/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type promptAuditGate struct{ audit *channeladmin.Service }

func (g promptAuditGate) RequireAdmin(actor *model.User) error {
	return channeladmin.RequireAdmin(actor)
}

func (g promptAuditGate) AppendAudit(actor *model.User, action, targetType, targetID, summary string, metadata any) error {
	return g.audit.AppendAdminAudit(actor, action, targetType, targetID, summary, metadata)
}

func TestAdminPromptRoutesPersistAudit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.PromptTemplate{}, &model.AdminAuditEvent{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.New(db)
	catalog := prompts.New(repo, promptAuditGate{audit: channeladmin.New(repo, channeladmin.Deps{})})
	for _, actor := range []*model.User{
		{ID: "member", Role: model.UserRoleUser},
		{ID: "admin", Role: model.UserRoleAdmin},
	} {
		router := gin.New()
		RegisterAdminPromptRoutes(router.Group("/api"), promptRouteUsers{user: actor}, catalog)
		call := func(method, path, body string, status int) *httptest.ResponseRecorder {
			t.Helper()
			req := httptest.NewRequest(method, "/api/admin/prompt-templates"+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != status {
				t.Fatalf("%s %s status=%d want=%d body=%s", method, path, response.Code, status, response.Body.String())
			}
			return response
		}
		body := `{"operation":"skill_draft","name":"draft","content":"Create a reusable skill.","enabled":false}`
		if actor.Role != model.UserRoleAdmin {
			call(http.MethodPost, "", body, http.StatusForbidden)
			var count int64
			if err := db.Model(&model.PromptTemplate{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatalf("rejected request wrote a template: count=%d err=%v", count, err)
			}
			continue
		}
		response := call(http.MethodPost, "", body, http.StatusOK)
		var created struct {
			Data struct {
				Template model.PromptTemplate `json:"template"`
			} `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.Data.Template.ID == "" {
			t.Fatalf("create response=%s err=%v", response.Body.String(), err)
		}
		id := created.Data.Template.ID
		call(http.MethodPatch, "/"+id, `{"name":"edited","content":"Create an edited reusable skill."}`, http.StatusOK)
		call(http.MethodDelete, "/"+id, "", http.StatusOK)
		var events []model.AdminAuditEvent
		if err := db.Where("target_id = ?", id).Find(&events).Error; err != nil {
			t.Fatal(err)
		}
		if len(events) != 3 {
			t.Fatalf("audit count=%d want=3", len(events))
		}
		actions := make(map[string]bool)
		for _, event := range events {
			if event.ActorUserID != actor.ID || event.TargetType != "prompt_template" || !strings.Contains(event.MetadataJSON, "skill_draft") {
				t.Fatalf("invalid audit event: %+v", event)
			}
			actions[event.Action] = true
		}
		for _, action := range []string{"prompt_template.create", "prompt_template.update", "prompt_template.delete"} {
			if !actions[action] {
				t.Fatalf("missing audit action %q", action)
			}
		}
	}
}
