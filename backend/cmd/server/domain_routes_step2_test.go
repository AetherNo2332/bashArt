package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func assertPoseLibraryDomainRoutes(t *testing.T, db *gorm.DB, dataDir string, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	call(http.MethodGet, "/api/pose-library/poses", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/admin/pose-library/items", "", "user", http.StatusForbidden)
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	item := model.PoseLibraryItem{
		ID: "port-pose", SourceKey: "custom", ExternalKey: "port-pose", GroupKey: "port-pose",
		Name: "测试姿势", Angle: "front", Category: "standing", System: "custom",
		Enabled: true, Status: model.PoseLibraryStatusReady,
		ImageFile: "port-pose/image.png", ImageMime: "image/png", ImageSHA256: "pose-image-identity",
		Width: 2, Height: 3,
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(dataDir, "pose-library", item.ID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "image.png"), imageData.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, "/api/pose-library/use", `{"ids":["port-pose"]}`, "", http.StatusUnauthorized)
	call(http.MethodPost, "/api/pose-library/use", `{"ids":["missing"]}`, "user", http.StatusNotFound)
	call(http.MethodPost, "/api/pose-library/use", `{"ids":["port-pose"]}`, "user", http.StatusOK)
	call(http.MethodPost, "/api/pose-library/use", `{"ids":["port-pose","port-pose"]}`, "user", http.StatusOK)
	call(http.MethodPost, "/api/pose-library/use", `{"ids":["port-pose"]}`, "admin", http.StatusOK)
	var resources []model.Resource
	if err := db.Find(&resources).Error; err != nil {
		t.Fatal(err)
	}
	if len(resources) != 2 {
		t.Fatalf("repeated pose import created %d resources, want one per user", len(resources))
	}
	for _, resource := range resources {
		if resource.UserID != "user" && resource.UserID != "admin" {
			t.Fatalf("unexpected resource owner %q", resource.UserID)
		}
		stored, err := repository.New(db).UserStoredFileBytes(resource.UserID)
		if err != nil {
			t.Fatal(err)
		}
		if stored != int64(imageData.Len()) || resource.Width != 2 || resource.Height != 3 {
			t.Fatalf("pose import quota or dimensions changed: stored=%d resource=%+v", stored, resource)
		}
	}
}

func assertNotificationDomainRoutes(t *testing.T, db *gorm.DB, call func(string, string, string, string, int) *httptest.ResponseRecorder) {
	t.Helper()
	call(http.MethodGet, "/api/admin/settings/auth-policy", "", "", http.StatusUnauthorized)
	call(http.MethodGet, "/api/admin/settings/auth-policy", "", "user", http.StatusForbidden)
	call(http.MethodGet, "/api/admin/sms/channels", "", "user", http.StatusForbidden)
	call(http.MethodGet, "/api/admin/sms/channels", "", "admin", http.StatusOK)
	call(http.MethodGet, "/api/admin/sms/records", "", "admin", http.StatusOK)
	call(http.MethodPut, "/api/admin/settings/auth-policy", `{}`, "admin", http.StatusOK)
	call(http.MethodPost, "/api/auth/verification", `{"purpose":"bind","method":"sms","phone":"13800138000"}`, "", http.StatusUnauthorized)
	call(http.MethodPost, "/api/auth/verification/login", `{`, "", http.StatusBadRequest)
	var auditCount int64
	if err := db.Model(&model.AdminAuditEvent{}).Where("actor_user_id = ? AND action = ?", "admin", "auth.policy.update").Count(&auditCount).Error; err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("verification policy audit count = %d, want 1", auditCount)
	}
}
