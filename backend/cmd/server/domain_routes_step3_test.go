package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/skills"
)

func assertStep3DomainRoutes(t *testing.T, db *gorm.DB, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	assertCanvasEventDomainRoutes(t, db, call)
	assertSkillDomainRoutes(t, db, call)
	assertToolDomainRoutes(t, db, call)
}

func assertCanvasEventDomainRoutes(t *testing.T, db *gorm.DB, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	repo := repository.New(db)
	project := &model.CanvasProject{ID: "events-ports", UserID: "user"}
	if err := repo.UpsertCanvasDocument(project, map[string]any{"nodes": []any{}, "connections": []any{}}); err != nil {
		t.Fatal(err)
	}
	path := "/api/canvas-projects/events-ports/events"
	call(http.MethodGet, path, "", "", http.StatusUnauthorized)
	out := call(http.MethodGet, path, "", "user", http.StatusOK)
	if out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("canvas event projection is cacheable")
	}
	for _, query := range []string{"?after=bad", "?limit=bad", "?after=-1", "?limit=201", "?after=1"} {
		call(http.MethodGet, path+query, "", "user", http.StatusBadRequest)
	}
	out = call(http.MethodGet, path+"?after=1", "", "user", http.StatusBadRequest)
	if got := responseReason(t, out); got != "canvas_events_epoch_required" {
		t.Fatalf("epoch reason = %q", got)
	}
	call(http.MethodGet, path, "", "admin", http.StatusForbidden)
}

func assertSkillDomainRoutes(t *testing.T, db *gorm.DB, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	call(http.MethodGet, "/api/skills", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/skills", "", "user", http.StatusOK)
	call(http.MethodGet, "/api/admin/skills", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/admin/skills", "", "user", http.StatusForbidden)
	out := call(http.MethodPost, "/api/skills", `{"skillName":"port skill","description":"port skill","instruction":"# Port","tag":"others","isPrivate":true}`, "user", http.StatusOK)
	var created struct {
		Data struct {
			Skill skills.SkillItem `json:"skill"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &created); err != nil || created.Data.Skill.SkillID == "" {
		t.Fatalf("create skill = %s, %v", out.Body.String(), err)
	}
	path := "/api/admin/skills/" + created.Data.Skill.SkillID
	call(http.MethodPut, path, `{"skillName":"edited","description":"edited","tag":"others"}`, "user", http.StatusForbidden)
	call(http.MethodPut, path, `{"skillName":"edited","description":"edited","tag":"others"}`, "admin", http.StatusOK)
	var count int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("action = ? AND target_id = ?", "skill.update_info", created.Data.Skill.SkillID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("skill update audit count = %d", count)
	}
	call(http.MethodDelete, "/api/skills/"+created.Data.Skill.SkillID, "", "admin", http.StatusForbidden)
	call(http.MethodDelete, "/api/skills/"+created.Data.Skill.SkillID, "", "user", http.StatusOK)
}

func assertToolDomainRoutes(t *testing.T, db *gorm.DB, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	resource := &model.Resource{ID: "ports-preview", UserID: "user", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "preview.png"}
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	path := "/api/tools"
	body := `{"type":"style","label":"port tool","prompt":"film","cover":"/api/resources/ports-preview/file","visibility":"private"}`
	call(http.MethodPost, path, body, "", http.StatusUnauthorized)
	call(http.MethodPost, path, body, "admin", http.StatusInternalServerError)
	out := call(http.MethodPost, path, body, "user", http.StatusOK)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &created); err != nil || created.Data.ID == 0 {
		t.Fatalf("create tool = %s, %v", out.Body.String(), err)
	}
	item := fmt.Sprintf("/api/tools/%d", created.Data.ID)
	call(http.MethodDelete, item, "", "admin", http.StatusNotFound)
	call(http.MethodDelete, item, "", "user", http.StatusOK)
}

func responseReason(t *testing.T, out *httptest.ResponseRecorder) string {
	t.Helper()
	var envelope struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(out.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.Reason
}
