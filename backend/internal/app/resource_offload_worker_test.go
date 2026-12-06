package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	assetaccess "yingce/backend/internal/assets/access"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/storage"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

const (
	offloadPrivateSettingJSON = `{"provider":"aliyun","endpoint":"http://storage.internal","bucket":"private-bucket","accessKeyId":"ak-test","accessKeySecret":"sk-test"}`
	offloadCDNSettingJSON     = `{"provider":"aliyun","endpoint":"https://s3.amazonaws.com","bucket":"public-bucket","cdnBaseUrl":"https://media.example.com","delivery":{"cdnAuthMode":"public"},"accessKeyId":"ak-test","accessKeySecret":"sk-test"}`
)

type offloadUploadStub struct {
	count int
}

// stubOffloadUploads 替换对象写入，避免测试真的访问网络；返回计数器供“根本没上传”断言。
func stubOffloadUploads(t *testing.T) *offloadUploadStub {
	t.Helper()
	stub := &offloadUploadStub{}
	original := putOSSObjectContext
	t.Cleanup(func() { putOSSObjectContext = original })
	putOSSObjectContext = func(_ context.Context, _ storage.Settings, objectKey, _ string, _ int64, body io.Reader) (string, error) {
		stub.count++
		if _, err := io.Copy(io.Discard, body); err != nil {
			return "", err
		}
		return "etag-" + objectKey, nil
	}
	return stub
}

type offloadFixture struct {
	service  *Service
	db       *gorm.DB
	resource *model.Resource
	job      *model.ResourceOffloadJob
}

func newResourceOffloadFixture(t *testing.T, settingJSON, endpoint, bucket string, withLocalFile bool) *offloadFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:"+newID()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(
		&model.SystemSetting{},
		&model.UserOSSSetting{},
		&model.StorageLocation{},
		&model.Resource{},
		&model.ResourceOffloadJob{},
		&model.ApiCallLog{},
	); err != nil {
		t.Fatal(err)
	}
	service := &Service{repo: repository.New(db), dataDir: t.TempDir()}
	setting := model.UserOSSSetting{ID: newID(), UserID: "user-1", Enabled: true, ValueJSON: settingJSON}
	if err := db.Create(&setting).Error; err != nil {
		t.Fatal(err)
	}
	payload := []byte("generated-image-bytes")
	localKey := "users/user-1/generated/local.png"
	localPath := filepath.Join(service.dataDir, "resources", filepath.FromSlash(localKey))
	if withLocalFile {
		if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(localPath, payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	resource := &model.Resource{
		ID: newID(), UserID: "user-1", Kind: "image", Status: model.ResourceStatusReady,
		Provider: "local", ObjectKey: localKey, MimeType: "image/png", Size: int64(len(payload)),
	}
	if err := db.Create(resource).Error; err != nil {
		t.Fatal(err)
	}
	job := &model.ResourceOffloadJob{
		ID: newID(), UserID: "user-1", ResourceID: resource.ID, Size: int64(len(payload)),
		LocalObjectKey: localKey, TargetProvider: "aliyun", TargetEndpoint: endpoint, TargetBucket: bucket,
		TargetStorageSettingID: setting.ID, TargetObjectKey: "users/user-1/generated/remote.png",
		Status: model.ResourceOffloadStatusPending, NextAttemptAt: time.Now().Add(-time.Minute),
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	if err := db.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	return &offloadFixture{service: service, db: db, resource: resource, job: job}
}

func (f *offloadFixture) process(t *testing.T) {
	t.Helper()
	job, err := f.service.repo.ClaimNextResourceOffloadJob("owner", 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if job == nil {
		t.Fatal("offload job was not claimable")
	}
	f.service.processResourceOffloadJob(context.Background(), job, "owner", map[string]bool{})
}

func (f *offloadFixture) reload(t *testing.T) (*model.Resource, *model.ResourceOffloadJob) {
	t.Helper()
	var resource model.Resource
	if err := f.db.First(&resource, "id = ?", f.resource.ID).Error; err != nil {
		t.Fatal(err)
	}
	var job model.ResourceOffloadJob
	if err := f.db.First(&job, "id = ?", f.job.ID).Error; err != nil {
		t.Fatal(err)
	}
	return &resource, &job
}

// TestResourceOffloadKeepsLocalWhenTargetCannotBeDisplayed 目标存储不能由浏览器分发时，
// 不能把本地仍可读的作品切换过去；保留 provider=local，并把原因记到补传任务上等待配置修正。
func TestResourceOffloadKeepsLocalWhenTargetCannotBeDisplayed(t *testing.T) {
	fixture := newResourceOffloadFixture(t, offloadPrivateSettingJSON, "http://storage.internal", "private-bucket", true)
	uploads := stubOffloadUploads(t)

	fixture.process(t)

	if uploads.count != 0 {
		t.Fatalf("target storage uploads = %d, want 0: a private origin cannot be displayed after the switch", uploads.count)
	}
	resource, job := fixture.reload(t)
	if resource.Provider != "local" || resource.ObjectKey != fixture.resource.ObjectKey || resource.Status != model.ResourceStatusReady {
		t.Fatalf("resource = %#v, want unchanged ready local object", resource)
	}
	if job.Status != model.ResourceOffloadStatusPending || job.LastErrorCode != "resource_origin_private" {
		t.Fatalf("job = %#v, want pending with resource_origin_private", job)
	}
	if _, err := os.Stat(filepath.Join(fixture.service.dataDir, "resources", filepath.FromSlash(fixture.resource.ObjectKey))); err != nil {
		t.Fatalf("local fallback file must survive the refused switch: %v", err)
	}
	// 浏览器仍应拿到平台受控地址，而不是 503。
	access, err := assetaccess.ResolveAccess(resource, storage.Settings{}, assetaccess.AccessOptions{Purpose: assetaccess.PurposeDisplay}, time.Now(), func(assetaccess.ResourceVariant, time.Time) (string, error) {
		return "https://canvas.example/api/resources/" + resource.ID + "/file", nil
	})
	if err != nil || access.Delivery != assetaccess.DeliveryLocal {
		t.Fatalf("ResolveAccess() = %#v, %v, want platform-local delivery", access, err)
	}
}

// TestResourceOffloadRequiresCDNConfiguration 目标配置要求 CDN 但鉴权未就绪时同样不切换。
func TestResourceOffloadRequiresCDNConfiguration(t *testing.T) {
	settingJSON := `{"provider":"aliyun","endpoint":"https://s3.amazonaws.com","bucket":"private-bucket","cdnBaseUrl":"https://media.example.com","delivery":{"requireCDN":true},"accessKeyId":"ak-test","accessKeySecret":"sk-test"}`
	fixture := newResourceOffloadFixture(t, settingJSON, "https://s3.amazonaws.com", "private-bucket", true)
	uploads := stubOffloadUploads(t)

	fixture.process(t)

	resource, job := fixture.reload(t)
	if uploads.count != 0 || resource.Provider != "local" {
		t.Fatalf("uploads = %d, resource.Provider = %q, want neither switch nor upload", uploads.count, resource.Provider)
	}
	if job.Status != model.ResourceOffloadStatusPending || job.LastErrorCode != "resource_cdn_unconfigured" {
		t.Fatalf("job = %#v, want pending with resource_cdn_unconfigured", job)
	}
}

// TestResourceOffloadSwitchesWhenTargetIsDisplayable CDN 配置可用时正常切换资源位置。
func TestResourceOffloadSwitchesWhenTargetIsDisplayable(t *testing.T) {
	fixture := newResourceOffloadFixture(t, offloadCDNSettingJSON, "https://s3.amazonaws.com", "public-bucket", true)
	uploads := stubOffloadUploads(t)

	fixture.process(t)

	resource, job := fixture.reload(t)
	if uploads.count != 1 {
		t.Fatalf("uploads = %d, want 1", uploads.count)
	}
	if resource.Provider != "aliyun" || resource.Endpoint != "https://s3.amazonaws.com" || resource.Bucket != "public-bucket" || resource.ObjectKey != fixture.job.TargetObjectKey {
		t.Fatalf("resource = %#v, want switched to the displayable target", resource)
	}
	if resource.ETag != "etag-"+fixture.job.TargetObjectKey || resource.PlaybackStatus != model.PlaybackStatusNone {
		t.Fatalf("resource = %#v, want target etag and no local playback variant", resource)
	}
	if job.Status != model.ResourceOffloadStatusDone {
		t.Fatalf("job.Status = %q, want done", job.Status)
	}
}

// TestResourceOffloadMarksResourceFailedWhenLocalFileMissing 本地唯一副本丢失时资源行必须
// 同步失活，访问接口不能再签出必然 404 的地址。
func TestResourceOffloadMarksResourceFailedWhenLocalFileMissing(t *testing.T) {
	fixture := newResourceOffloadFixture(t, offloadPrivateSettingJSON, "http://storage.internal", "private-bucket", false)
	uploads := stubOffloadUploads(t)

	fixture.process(t)

	resource, job := fixture.reload(t)
	if uploads.count != 0 {
		t.Fatalf("uploads = %d, want 0 when the local file is gone", uploads.count)
	}
	if resource.Status != model.ResourceStatusFailed || resource.Error != "本地兜底文件不存在" {
		t.Fatalf("resource = %#v, want failed with the local_missing reason", resource)
	}
	if job.Status != model.ResourceOffloadStatusFailed || job.LastErrorCode != "local_missing" {
		t.Fatalf("job = %#v, want failed local_missing", job)
	}
	_, err := assetaccess.ResolveAccess(resource, storage.Settings{}, assetaccess.AccessOptions{Purpose: assetaccess.PurposeDisplay}, time.Now(), func(assetaccess.ResourceVariant, time.Time) (string, error) {
		return "https://canvas.example/api/resources/" + resource.ID + "/file", nil
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("ResolveAccess() error = %v, want *kernel.AppError", err)
	}
	if appErr.Code != 410 || string(appErr.Reason) != "resource_failed" {
		t.Fatalf("ResolveAccess() error = %d %q, want 410 resource_failed", appErr.Code, appErr.Reason)
	}
}
