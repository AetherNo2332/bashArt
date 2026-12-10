package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"yingce/backend/internal/storage"

	"github.com/aws/aws-sdk-go/aws/awserr"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound/outboundtest"
)

func TestVolcengineTOSSettingFromRequestNormalizesEndpointAndDropsS3Options(t *testing.T) {
	outboundtest.PublicDNS(t, "tos-s3-cn-beijing.volces.com")
	current := storage.Settings{Provider: aliyunOSSProvider, AccessKeyID: "aliyun-id", AccessKeySecret: "aliyun-secret"}
	next, err := ossSettingFromRequest(storage.SettingsRequest{
		Enabled: true, Provider: volcengineTOSProvider, Endpoint: "tos-cn-beijing.volces.com", Bucket: "canvas-assets",
		AccessKeyID: "access-id", AccessKeySecret: "secret-value", SessionToken: "drop-me", PathStyle: true,
	}, current)
	if err != nil {
		t.Fatal(err)
	}
	if next.Region != "cn-beijing" || next.Endpoint != "https://tos-s3-cn-beijing.volces.com" || next.SessionToken != "" || next.PathStyle {
		t.Fatalf("next = %#v", next)
	}
	if _, err := validateActiveOSSSetting(next, "disabled", "incomplete"); err != nil {
		t.Fatalf("validateActiveOSSSetting() error = %v", err)
	}
	if !resourceStorageMatches(next, &model.Resource{Provider: volcengineTOSProvider, Endpoint: next.Endpoint, Bucket: "canvas-assets"}) {
		t.Fatal("resource written with the normalized endpoint must match the setting")
	}
	archived := archiveOSSProviderCredentials(next, current)
	if archived.ArchivedCredentials[aliyunOSSProvider].AccessKeySecret != "aliyun-secret" {
		t.Fatalf("previous provider credentials were not archived: %#v", archived.ArchivedCredentials)
	}
	if _, err := ossSettingFromRequest(storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Region: "cn-beijing", Bucket: "b", AccessKeyID: "id"}, current); err == nil || !strings.Contains(err.Error(), "SecretKey") {
		t.Fatalf("switching provider must not reuse another provider secret, error = %v", err)
	}
}

func TestVolcengineTOSSettingFromRequestRejectsInconsistentLocation(t *testing.T) {
	outboundtest.PublicDNS(t, "tos-s3-cn-beijing.volces.com")
	for name, item := range map[string]struct {
		req  storage.SettingsRequest
		want string
	}{
		"missing location": {storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Bucket: "b", AccessKeyID: "id", AccessKeySecret: "s"}, "Region 或 Endpoint"},
		"region mismatch":  {storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Region: "cn-shanghai", Endpoint: "https://tos-s3-cn-beijing.volces.com", Bucket: "b", AccessKeyID: "id", AccessKeySecret: "s"}, "地域不一致"},
		"bucket mismatch":  {storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Endpoint: "https://other.tos-cn-beijing.volces.com", Bucket: "b", AccessKeyID: "id", AccessKeySecret: "s"}, "Bucket 与配置不一致"},
		"public http":      {storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Endpoint: "http://tos-s3-cn-beijing.volces.com", Bucket: "b", AccessKeyID: "id", AccessKeySecret: "s"}, "HTTP Endpoint"},
		"custom endpoint":  {storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Region: "cn-beijing", Endpoint: "https://minio.example.com", Bucket: "b", AccessKeyID: "id", AccessKeySecret: "s"}, "仅支持官方 Endpoint"},
		"bad region":       {storage.SettingsRequest{Enabled: true, Provider: volcengineTOSProvider, Region: "x.evil", Bucket: "b", AccessKeyID: "id", AccessKeySecret: "s"}, "Region"},
	} {
		if _, err := ossSettingFromRequest(item.req, storage.Settings{}); err == nil || !strings.Contains(err.Error(), item.want) {
			t.Errorf("%s: error = %v, want %q", name, err, item.want)
		}
	}
	if !supportedResourceDeleteProvider(volcengineTOSProvider) {
		t.Fatal("volcengine resources must be deletable")
	}
	if _, _, _, err := normalizeAdminResourceQuery(AdminResourceQuery{Provider: volcengineTOSProvider}); err != nil {
		t.Fatalf("admin resource filter rejected volcengine: %v", err)
	}
}

func TestVolcengineTOSConnectionTestErrorsAreActionable(t *testing.T) {
	for status, want := range map[int]string{http.StatusForbidden: "鉴权失败", http.StatusNotFound: "未找到 Bucket", http.StatusBadRequest: "请求被拒绝"} {
		cause := fmt.Errorf("火山引擎 TOS 上传失败：%w", awserr.NewRequestFailure(awserr.New("Code", "upstream detail", nil), status, "request-id"))
		err := storage.ConnectionTestError(volcengineTOSProvider, "写入", cause)
		var appErr *AppError
		if !errors.As(err, &appErr) || appErr.Status != http.StatusBadGateway || !strings.Contains(appErr.Message, "火山引擎 TOS 写入"+want) {
			t.Errorf("%d: error = %#v", status, err)
		}
		if strings.Contains(appErr.Message, "upstream detail") {
			t.Errorf("%d: upstream detail leaked into the user message", status)
		}
	}
}

// 平台 TOS 换地域后，旧资源仍按自身域名里的地域签名；资源只记录 Endpoint 与 Bucket，不记录 Region。
func TestVolcengineTOSHistoricalResourceKeepsItsOwnRegion(t *testing.T) {
	svc := newResourceTestService(t)
	injectStorageTestRuntime(t, svc)
	if err := os.WriteFile(filepath.Join(svc.dataDir, ".settings-key"), make([]byte, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	setting := storage.Settings{Enabled: true, Provider: volcengineTOSProvider, Region: "cn-shanghai", Endpoint: "https://tos-s3-cn-shanghai.volces.com", Bucket: "assets", AccessKeyID: "id", AccessKeySecret: "secret"}
	encoded, _ := json.Marshal(setting)
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: ossSettingKey, ValueJSON: string(encoded)}); err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "tos-beijing", UserID: "owner", Kind: "image", Provider: volcengineTOSProvider, Endpoint: "https://tos-s3-cn-beijing.volces.com", Bucket: "assets", Status: model.ResourceStatusReady, ObjectKey: "users/owner/a.png", MimeType: "image/png", Size: 1}
	if err := svc.repo.CreateResource(&resource); err != nil {
		t.Fatal(err)
	}
	resolved, err := svc.ossSettingForResource("owner", &resource)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Region != "cn-beijing" || resolved.Endpoint != resource.Endpoint {
		t.Fatalf("historical resource signed with region %q endpoint %q", resolved.Region, resolved.Endpoint)
	}
}
