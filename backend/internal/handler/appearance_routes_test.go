package handler

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"yingce/backend/internal/appearance"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/database"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type testAppearanceStore struct{ *repository.Repository }
type testAppearanceMissing struct{ error }

func (e testAppearanceMissing) Unwrap() error        { return e.error }
func (e testAppearanceMissing) Is(target error) bool { return target == appearance.ErrRecordNotFound }
func (s testAppearanceStore) SystemSetting(key string) (*model.SystemSetting, error) {
	row, err := s.Repository.SystemSetting(key)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = testAppearanceMissing{err}
	}
	return row, err
}

type testAppearanceMedia struct{ dataDir string }

func (testAppearanceMedia) UploadResource(string, *multipart.FileHeader, string, int, int, int64, ...string) (*model.Resource, error) {
	return nil, kernel.NewAppError(503, "test upload unavailable")
}
func (testAppearanceMedia) UploadLocalResource(string, *multipart.FileHeader, string, int, int, int64, ...string) (*model.Resource, error) {
	return nil, kernel.NewAppError(503, "test upload unavailable")
}
func (testAppearanceMedia) OpenResource(string, string) (*model.Resource, io.ReadCloser, error) {
	return nil, nil, kernel.NewAppError(503, "test resource open unavailable")
}
func (m testAppearanceMedia) OpenStoredResourceRange(_ string, row *model.Resource, _ string) (*assets.ResourceStream, error) {
	if row == nil {
		return nil, kernel.NotFound("资源不存在")
	}
	body, err := os.Open(filepath.Join(m.dataDir, "resources", filepath.FromSlash(row.ObjectKey)))
	if err != nil {
		return nil, err
	}
	return &assets.ResourceStream{Resource: row, Body: body, StatusCode: http.StatusOK, ContentLength: row.Size, AcceptRanges: "bytes"}, nil
}
func (m testAppearanceMedia) PrepareStoredResourceDelivery(userID string, row *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	stream, err := m.OpenStoredResourceRange(userID, row, rangeHeader)
	if err != nil {
		return nil, err
	}
	return &assets.ResourceDelivery{Resource: row, Stream: stream, Access: &assets.ResourceAccess{ResourceID: row.ID, URL: "/api/resources/" + row.ID, Delivery: assets.DeliveryLocal, RequestedVariant: options.Variant, ActualVariant: options.Variant}}, nil
}
func injectTestAppearanceRuntime(t *testing.T, repo *repository.Repository, svc *service.Service, dataDir string) {
	t.Helper()
	value, err := appearance.New(appearance.Dependencies{Store: testAppearanceStore{repo}, Media: testAppearanceMedia{dataDir}, Admin: svc, Locker: svc.ResourceStorageLocker(), DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	svc.AppearanceRuntime = value
}

func TestAppearanceRoutesAreRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterAppearanceRoutes(router.Group("/api"), testStep15HTTPPorts(&service.Service{}).Appearance, nil)
	wanted := map[string]bool{
		"GET /api/public/appearance/updates/:id":              false,
		"GET /api/admin/settings/appearance/updates/:id":      false,
		"POST /api/admin/settings/appearance/live2d":          false,
		"GET /api/admin/settings/appearance/live2d/:id/*file": false,
		"GET /api/public/appearance/live2d/:id/*file":         false,
		"POST /api/admin/settings/appearance/avatar-bundles":  false,
		"GET /api/admin/settings/appearance/avatar/:id/*file": false,
		"GET /api/public/appearance/avatar/:id/*file":         false,
		"GET /api/public/appearance":                          false,
		"GET /api/public/appearance/assets/:slot":             false,
		"GET /api/admin/settings/appearance":                  false,
		"PATCH /api/admin/settings/appearance":                false,
		"DELETE /api/admin/settings/appearance":               false,
		"POST /api/admin/settings/appearance/assets/:slot":    false,
	}
	for _, route := range router.Routes() {
		key := route.Method + " " + route.Path
		if _, exists := wanted[key]; exists {
			wanted[key] = true
		}
	}
	for route, found := range wanted {
		if !found {
			t.Errorf("route %s is not registered", route)
		}
	}
}

func TestAppearanceUpdateAnnouncementMediaRangeAndDisabledAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file:appearance-handler-range?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources"), 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "fixture.mp4"), []byte("video-data"), 0640); err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "fixture-video", UserID: "admin", Kind: "video", Status: model.ResourceStatusReady, Provider: "local", ObjectKey: "fixture.mp4", MimeType: "video/mp4", Size: 10}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	svc := service.New(repository.New(db), dir)
	injectTestAppearanceRuntime(t, repository.New(db), svc, dir)
	admin := &model.User{ID: "admin", Role: model.UserRoleAdmin, Status: model.UserStatusActive}
	setting, err := svc.AppearanceRuntime.AdminAppearance(admin)
	if err != nil {
		t.Fatal(err)
	}
	setting.Updates = appearance.UpdateAnnouncement{Enabled: true, CurrentVersion: "v2", Releases: []appearance.UpdateRelease{{ID: "r1", Version: "v2", Blocks: []appearance.UpdateBlock{{ID: "b1", Type: "video", ResourceID: resource.ID, Layout: "full"}}}}}
	if _, err := svc.AppearanceRuntime.UpdateAppearance(admin, setting.AppearanceSetting); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	RegisterAppearanceRoutes(router.Group("/api"), testStep15HTTPPorts(svc).Appearance, svc.Platform())
	req := httptest.NewRequest(http.MethodGet, "/api/public/appearance/updates/fixture-video", nil)
	req.Header.Set("Range", "bytes=0-3")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != 206 || rec.Body.String() != "vide" || rec.Header().Get("Content-Range") != "bytes 0-3/10" {
		t.Fatalf("Range HTTP response: %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	preview := httptest.NewRecorder()
	router.ServeHTTP(preview, httptest.NewRequest(http.MethodGet, "/api/admin/settings/appearance/updates/fixture-video", nil))
	if preview.Code != 401 {
		t.Fatalf("anonymous admin preview: %d", preview.Code)
	}
	setting.Updates.Enabled = false
	if _, err := svc.AppearanceRuntime.UpdateAppearance(admin, setting.AppearanceSetting); err != nil {
		t.Fatal(err)
	}
	disabled := httptest.NewRecorder()
	router.ServeHTTP(disabled, req)
	if disabled.Code != 404 {
		t.Fatalf("disabled public media: %d", disabled.Code)
	}
}
