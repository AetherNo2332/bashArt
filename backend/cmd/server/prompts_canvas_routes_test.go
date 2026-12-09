package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func assertStep5DomainRoutes(t *testing.T, db *gorm.DB, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	call(http.MethodGet, "/api/admin/prompt-templates", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/admin/prompt-templates", "", "user", http.StatusForbidden)
	call(http.MethodGet, "/api/settings/prompt-templates", "", "user", http.StatusOK)
	response := call(http.MethodPost, "/api/admin/prompt-templates", `{"operation":"skill_draft","name":"draft","content":"Create a reusable skill.","enabled":false}`, "admin", http.StatusOK)
	var created struct {
		Data struct {
			Template model.PromptTemplate `json:"template"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.Data.Template.ID == "" {
		t.Fatalf("template creation failed: %s (%v)", response.Body.String(), err)
	}
	id := created.Data.Template.ID
	call(http.MethodPatch, "/api/admin/prompt-templates/"+id, `{"name":"edited","content":"Create an edited reusable skill."}`, "admin", http.StatusOK)
	call(http.MethodDelete, "/api/admin/prompt-templates/"+id, "", "admin", http.StatusOK)
	var events []model.AdminAuditEvent
	if err := db.Where("target_id = ?", id).Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("prompt audit count %d, want 3", len(events))
	}
	actions := map[string]bool{}
	for _, event := range events {
		if event.ActorUserID != "admin" || event.TargetType != "prompt_template" {
			t.Fatalf("prompt audit lost actor/target: %+v", event)
		}
		actions[event.Action] = true
	}
	for _, action := range []string{"prompt_template.create", "prompt_template.update", "prompt_template.delete"} {
		if !actions[action] {
			t.Fatalf("prompt audit missing %s", action)
		}
	}
	call(http.MethodGet, "/api/canvas-projects", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/canvas-projects", "", "user", http.StatusOK)
	call(http.MethodGet, "/api/canvas-projects/missing/history", "", "user", http.StatusNotFound)
	call(http.MethodGet, "/api/canvas-projects/missing/realtime", "", "user", http.StatusNotFound)
	call(http.MethodGet, "/api/public/canvas-shares/missing", "", "", http.StatusNotFound)
}
