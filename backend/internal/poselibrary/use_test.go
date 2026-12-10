package poselibrary

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type useTestAdminGate struct{}

func (useTestAdminGate) RequireAdmin(actor *model.User) error {
	if actor == nil {
		return kernel.Unauthorized("请先登录")
	}
	if actor.Role != model.UserRoleAdmin {
		return kernel.Forbidden("需要管理员权限")
	}
	return nil
}

func (useTestAdminGate) AppendAudit(*model.User, string, string, string, string, any) error {
	return nil
}

func newUseTestService(t *testing.T, importer ResourceImporter) (*Service, *gorm.DB, []byte) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "poses.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&model.PoseLibraryItem{}); err != nil {
		t.Fatal(err)
	}
	svc := New(repository.New(db), t.TempDir(), useTestAdminGate{}, importer)
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	data := encoded.Bytes()
	for _, id := range []string{"first", "second"} {
		item := model.PoseLibraryItem{
			ID: id, SourceKey: SourceCustom, ExternalKey: id, GroupKey: id,
			Name: "Pose " + id, Angle: "front", Category: "standing",
			Enabled: true, Status: model.PoseLibraryStatusReady,
			ImageFile: id + "/image.png", ImageMime: "image/png", ImageSHA256: "digest-" + id,
			Width: 2, Height: 3,
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(svc.libraryRoot(), id)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "image.png"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return svc, db, data
}

func TestUseItemsPassesActorBytesDimensionsAndStableIdentity(t *testing.T) {
	var owners []string
	var requests []ResourceImportRequest
	var resources []*model.Resource
	svc, _, data := newUseTestService(t, func(userID string, req ResourceImportRequest) (*model.Resource, error) {
		owners = append(owners, userID)
		requests = append(requests, req)
		resource := &model.Resource{ID: req.UploadIdentity, UserID: userID, Status: model.ResourceStatusReady}
		resources = append(resources, resource)
		return resource, nil
	})
	actor := &model.User{ID: "user-a", Role: model.UserRoleUser}
	results, err := svc.UseItems(actor, []string{"second", "first", "second"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || len(requests) != 2 {
		t.Fatalf("results=%d imports=%d, want two unique items", len(results), len(requests))
	}
	for index, id := range []string{"second", "first"} {
		req, result := requests[index], results[index]
		if req.UploadIdentity != "pose-library:"+id+":digest-"+id {
			t.Fatalf("upload identity = %q", req.UploadIdentity)
		}
		if !bytes.Equal(req.Data, data) || req.Width != 2 || req.Height != 3 {
			t.Fatalf("wrong image payload or dimensions for %s", id)
		}
		if !strings.HasSuffix(req.FileName, ".png") {
			t.Fatalf("filename = %q", req.FileName)
		}
		if result.ItemID != id || result.Name != "Pose "+id || result.Angle != "front" || result.Category != "standing" || result.Resource != resources[index] {
			t.Fatalf("result metadata or resource changed: %+v", result)
		}
	}
	if _, err := svc.UseItems(actor, []string{"second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UseItems(&model.User{ID: "user-b"}, []string{"second"}); err != nil {
		t.Fatal(err)
	}
	if requests[0].UploadIdentity != requests[2].UploadIdentity || requests[0].UploadIdentity != requests[3].UploadIdentity {
		t.Fatal("repeat selection changed the upload identity")
	}
	if !reflect.DeepEqual(owners, []string{"user-a", "user-a", "user-a", "user-b"}) {
		t.Fatalf("resource owners = %v", owners)
	}
}

func TestUseItemsRejectsInvalidSelectionBeforeImport(t *testing.T) {
	cases := []struct {
		name   string
		actor  *model.User
		ids    []string
		status int
	}{
		{name: "anonymous", ids: []string{"first"}, status: http.StatusUnauthorized},
		{name: "empty", actor: &model.User{ID: "user"}, status: http.StatusBadRequest},
		{name: "too many", actor: &model.User{ID: "user"}, ids: make([]string, MaxUseItems+1), status: http.StatusBadRequest},
		{name: "disabled", actor: &model.User{ID: "user"}, ids: []string{"first", "second"}, status: http.StatusNotFound},
		{name: "missing", actor: &model.User{ID: "user"}, ids: []string{"first", "missing"}, status: http.StatusNotFound},
		{name: "path", actor: &model.User{ID: "user"}, ids: []string{"first", "../second"}, status: http.StatusNotFound},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			svc, db, _ := newUseTestService(t, func(string, ResourceImportRequest) (*model.Resource, error) {
				calls++
				return nil, errors.New("unexpected import")
			})
			if err := db.Model(&model.PoseLibraryItem{}).Where("id = ?", "second").Update("enabled", false).Error; err != nil {
				t.Fatal(err)
			}
			results, err := svc.UseItems(test.actor, test.ids)
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != test.status {
				t.Fatalf("error = %v, want status %d", err, test.status)
			}
			if calls != 0 || results != nil {
				t.Fatalf("invalid selection imported %d resources or returned partial results", calls)
			}
		})
	}
}

func TestUseItemsPreservesResourceErrorsAndStopsImporting(t *testing.T) {
	pending := kernel.NewAppError(http.StatusConflict, "upload pending")
	pending.Retryable = true
	for _, want := range []error{pending, kernel.QuotaExceeded("quota exceeded"), errors.New("storage failed")} {
		t.Run(want.Error(), func(t *testing.T) {
			calls := 0
			svc, _, _ := newUseTestService(t, func(string, ResourceImportRequest) (*model.Resource, error) {
				calls++
				return nil, want
			})
			results, err := svc.UseItems(&model.User{ID: "user"}, []string{"first", "second"})
			if err != want || results != nil || calls != 1 {
				t.Fatalf("results=%v error=%v imports=%d, want original error and one import", results, err, calls)
			}
		})
	}
}

func TestUseItemsRequiresResourceImporter(t *testing.T) {
	svc, _, _ := newUseTestService(t, nil)
	results, err := svc.UseItems(&model.User{ID: "user"}, []string{"first"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusServiceUnavailable || results != nil {
		t.Fatalf("results=%v error=%v, want unavailable", results, err)
	}
}

func TestUseItemsRetainsIdentitiesAfterPartialImportFailure(t *testing.T) {
	want := errors.New("second resource failed")
	var identities []string
	svc, _, _ := newUseTestService(t, func(userID string, req ResourceImportRequest) (*model.Resource, error) {
		identities = append(identities, req.UploadIdentity)
		if len(identities) == 2 {
			return nil, want
		}
		return &model.Resource{UserID: userID, Status: model.ResourceStatusReady}, nil
	})
	actor := &model.User{ID: "user"}
	results, err := svc.UseItems(actor, []string{"first", "second"})
	if err != want || results != nil || len(identities) != 2 {
		t.Fatalf("results=%v error=%v imports=%d, want failure after first import", results, err, len(identities))
	}
	results, err = svc.UseItems(actor, []string{"first", "second"})
	if err != nil || len(results) != 2 || len(identities) != 4 {
		t.Fatalf("results=%v error=%v imports=%d, want successful retry", results, err, len(identities))
	}
	if !reflect.DeepEqual(identities[:2], identities[2:]) {
		t.Fatalf("partial retry changed upload identities: %v", identities)
	}
}

func TestUseItemsRecoversMissingImageDimensions(t *testing.T) {
	var imported ResourceImportRequest
	svc, db, _ := newUseTestService(t, func(userID string, req ResourceImportRequest) (*model.Resource, error) {
		imported = req
		return &model.Resource{UserID: userID}, nil
	})
	if err := db.Model(&model.PoseLibraryItem{}).Where("id = ?", "first").Updates(map[string]any{"width": 0, "height": 0}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UseItems(&model.User{ID: "user"}, []string{"first"}); err != nil {
		t.Fatal(err)
	}
	if imported.Width != 2 || imported.Height != 3 {
		t.Fatalf("dimensions = %dx%d, want 2x3", imported.Width, imported.Height)
	}
}

func TestUseItemsEnforcesImageByteLimitBeforeImport(t *testing.T) {
	calls := 0
	svc, _, _ := newUseTestService(t, func(string, ResourceImportRequest) (*model.Resource, error) {
		calls++
		return nil, errors.New("unexpected import")
	})
	if err := os.Truncate(filepath.Join(svc.libraryRoot(), "second", "image.png"), MaxImageBytes+1); err != nil {
		t.Fatal(err)
	}
	results, err := svc.UseItems(&model.User{ID: "user"}, []string{"first", "second"})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != http.StatusBadRequest || results != nil || calls != 0 {
		t.Fatalf("results=%v error=%v imports=%d, want byte limit error before import", results, err, calls)
	}
}
