package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/kernel"
)

func connectedSetting() Settings {
	return Settings{
		Enabled: true, Provider: aliyunOSSProvider, Bucket: "bucket",
		Endpoint: "https://oss-cn-hangzhou.aliyuncs.com", AccessKeyID: "id", AccessKeySecret: "secret",
	}
}

func TestValidateActiveSettingEndpointBoundaries(t *testing.T) {
	supported := func(provider string) bool { return provider == aliyunOSSProvider }
	if _, err := ValidateActiveSetting(connectedSetting(), supported, "disabled", "unsupported", "incomplete"); err != nil {
		t.Fatalf("ValidateActiveSetting() error = %v", err)
	}

	disabled := connectedSetting()
	disabled.Enabled = false
	if _, err := ValidateActiveSetting(disabled, supported, "disabled", "unsupported", "incomplete"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Fatalf("ValidateActiveSetting(disabled) = %v, want disabled message", err)
	}

	unsupported := connectedSetting()
	unsupported.Provider = "unknown"
	if _, err := ValidateActiveSetting(unsupported, supported, "disabled", "unsupported", "incomplete"); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("ValidateActiveSetting(unknown provider) = %v, want unsupported message", err)
	}

	missingEndpoint := connectedSetting()
	missingEndpoint.Endpoint = ""
	if _, err := ValidateActiveSetting(missingEndpoint, supported, "disabled", "unsupported", "incomplete"); err == nil || !strings.Contains(err.Error(), "incomplete") {
		t.Fatalf("ValidateActiveSetting(empty endpoint) = %v, want incomplete message", err)
	}

	if _, err := ValidateActiveSetting(connectedSetting(), nil, "disabled", "unsupported", "incomplete"); err == nil {
		t.Fatal("ValidateActiveSetting(nil support predicate) error = nil, want fail closed")
	}
}

func TestStorageLocationMatches(t *testing.T) {
	setting := connectedSetting()
	if !StorageLocationMatches(setting, "ALIYUN", "https://oss-cn-hangzhou.aliyuncs.com/", " bucket ") {
		t.Fatal("StorageLocationMatches() = false, want true for normalized values")
	}
	if StorageLocationMatches(setting, aliyunOSSProvider, "https://other.example.com", "bucket") {
		t.Fatal("StorageLocationMatches(endpoint mismatch) = true")
	}
	if StorageLocationMatches(setting, aliyunOSSProvider, setting.Endpoint, "other") {
		t.Fatal("StorageLocationMatches(bucket mismatch) = true")
	}
}

func TestSettingForProviderUsesArchivedCredentials(t *testing.T) {
	setting := connectedSetting()
	setting.Provider = qiniuKodoProvider
	setting.ArchivedCredentials = map[string]Credentials{aliyunOSSProvider: {AccessKeyID: "old-id", AccessKeySecret: "old-secret"}}
	restored, err := SettingForProvider(setting, aliyunOSSProvider)
	if err != nil {
		t.Fatalf("SettingForProvider() error = %v", err)
	}
	if restored.Provider != aliyunOSSProvider || restored.AccessKeyID != "old-id" {
		t.Fatalf("SettingForProvider() = %#v, want archived credentials", restored)
	}
	if _, err := SettingForProvider(setting, tencentCOSProvider); err == nil {
		t.Fatal("SettingForProvider(missing credentials) error = nil")
	}
}

func TestVerifyConnectionReadAcceptsPartialAndFullResponses(t *testing.T) {
	payload := []byte("yingce-storage-test")
	partial := &ObjectStream{Body: io.NopCloser(bytes.NewReader(payload[:4])), StatusCode: 206}
	if err := VerifyConnectionRead(partial, payload); err != nil {
		t.Fatalf("VerifyConnectionRead(206) error = %v", err)
	}
	full := &ObjectStream{Body: io.NopCloser(bytes.NewReader(payload)), StatusCode: 200}
	if err := VerifyConnectionRead(full, payload); err != nil {
		t.Fatalf("VerifyConnectionRead(200) error = %v", err)
	}
	mismatch := &ObjectStream{Body: io.NopCloser(bytes.NewReader([]byte("nope"))), StatusCode: 206}
	err := VerifyConnectionRead(mismatch, payload)
	if !errors.Is(err, ErrConnectionReadMismatch) {
		t.Fatalf("VerifyConnectionRead(mismatch) = %v, want ErrConnectionReadMismatch", err)
	}
	if err := VerifyConnectionRead(nil, payload); !errors.Is(err, ErrConnectionReadMismatch) {
		t.Fatalf("VerifyConnectionRead(nil) = %v, want ErrConnectionReadMismatch", err)
	}
}

func TestVerifyConnectionDeletesTestObjectOnReadMismatch(t *testing.T) {
	setting := connectedSetting()
	deleted := false
	probe := ConnectionProbe{
		Put: func(Settings, string, string, int64, io.Reader) (string, error) { return "etag", nil },
		Get: func(Settings, string, string) (*ObjectStream, error) {
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader([]byte("bad!"))), StatusCode: 206}, nil
		},
		Delete: func(Settings, string) error { deleted = true; return nil },
	}
	err := VerifyConnection(probe, setting, "test-key")
	if err == nil {
		t.Fatal("VerifyConnection() error = nil, want read mismatch")
	}
	if !deleted {
		t.Fatal("VerifyConnection() did not delete the test object")
	}
}

func TestVerifyConnectionStopsOnWriteFailure(t *testing.T) {
	probe := ConnectionProbe{
		Put: func(Settings, string, string, int64, io.Reader) (string, error) { return "", errors.New("denied") },
		Get: func(Settings, string, string) (*ObjectStream, error) {
			t.Fatal("VerifyConnection() called Get after Put failure")
			return nil, nil
		},
		Delete: func(Settings, string) error {
			t.Fatal("VerifyConnection() called Delete after Put failure")
			return nil
		},
	}
	if err := VerifyConnection(probe, connectedSetting(), "test-key"); err == nil {
		t.Fatal("VerifyConnection() error = nil, want write failure")
	}
}

func TestConnectionTestErrorStatusMapping(t *testing.T) {
	timeoutErr := ConnectionTestError(aliyunOSSProvider, "写入", context.DeadlineExceeded)
	var appErr *kernel.AppError
	if !errors.As(timeoutErr, &appErr) || appErr.Status != 504 {
		t.Fatalf("ConnectionTestError(timeout) = %#v, want 504", timeoutErr)
	}
	genericErr := ConnectionTestError(aliyunOSSProvider, "写入", errors.New("boom"))
	if !errors.As(genericErr, &appErr) || appErr.Status != 502 {
		t.Fatalf("ConnectionTestError(generic) = %#v, want 502", genericErr)
	}
	rangeErr := ConnectionTestError(tencentCOSProvider, "Range 读取", ErrConnectionReadMismatch)
	if !errors.As(rangeErr, &appErr) || appErr.Status != 502 || !strings.Contains(appErr.Message, "Range") {
		t.Fatalf("ConnectionTestError(mismatch) = %#v, want range hint", rangeErr)
	}
}

func TestTestObjectKey(t *testing.T) {
	key := TestObjectKey("prefix/", "platform", "identity")
	if key != "prefix/.yingce-tests/platform/identity" {
		t.Fatalf("TestObjectKey() = %q", key)
	}
	if key := TestObjectKey("", "user", "id"); key != ".yingce-tests/user/id" {
		t.Fatalf("TestObjectKey(empty prefix) = %q", key)
	}
}

func TestBuildStorageMigrationPlan(t *testing.T) {
	now := time.Date(2026, 12, 7, 8, 9, 10, 0, time.UTC)
	plan := BuildStorageMigrationPlan("/data", now)
	if plan.MarkerPath != filepath.Join("/data", StorageMigrationMarker) {
		t.Fatalf("MarkerPath = %q", plan.MarkerPath)
	}
	if !strings.HasSuffix(plan.BackupPath, StorageMigrationBackupPrefix+"20261207-080910.db") {
		t.Fatalf("BackupPath = %q", plan.BackupPath)
	}
	if !MigrationSupported("sqlite") {
		t.Fatal("MigrationSupported(sqlite) = false")
	}
	if MigrationSupported("postgres") {
		t.Fatal("MigrationSupported(postgres) = true")
	}
}
