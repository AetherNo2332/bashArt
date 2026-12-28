package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

// fakeUserOSS is the call-side stub for the OSS settings port; it records the
// forwarded request and replays canned read/probe results.
type fakeUserOSS struct {
	view     api.UserOSSSettingsView
	saveIn   api.SaveUserOSSRequest
	saveOut  api.UserOSSConfig
	saveErr  error
	testOut  api.UserOSSTestResult
	testErr  error
	saveCalls int
	testCalls int
}

func (f *fakeUserOSS) CurrentUserOSS(_ context.Context, _ string) (api.UserOSSSettingsView, error) {
	return f.view, nil
}

func (f *fakeUserOSS) SaveUserOSS(_ context.Context, _ string, req api.SaveUserOSSRequest) (api.UserOSSConfig, error) {
	f.saveCalls++
	f.saveIn = req
	return f.saveOut, f.saveErr
}

func (f *fakeUserOSS) TestUserOSS(_ context.Context, _ string) (api.UserOSSTestResult, error) {
	f.testCalls++
	return f.testOut, f.testErr
}

func TestUserOSS_GETReturnsMaskedConfigWithoutSecret(t *testing.T) {
	fake := &fakeUserOSS{
		view: api.UserOSSSettingsView{
			AllowUserS3: true,
			Config: &api.UserOSSConfig{
				Provider:             api.UserOSSProviderAliyun,
				Enabled:              true,
				Bucket:               "my-bucket",
				Endpoint:             "https://oss.example.com",
				Region:               "cn-hangzhou",
				PathPrefix:           "media/",
				PublicBaseURL:        "https://cdn.example.com",
				CredentialConfigured: true,
				LocationID:           "loc-1",
				Version:              2,
				CreatedAt:            time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC),
				TestedAt:             time.Date(2026, 12, 26, 8, 30, 0, 0, time.UTC),
				TestedDigest:         "abc123",
			},
			History: []api.UserOSSVersionMeta{
				{Version: 2, Provider: api.UserOSSProviderAliyun, Enabled: true, LocationID: "loc-1"},
				{Version: 1, Provider: api.UserOSSProviderTencent, Enabled: false, LocationID: "loc-0"},
			},
		},
	}
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.ossUserOSS = fake
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/settings/oss", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Settings api.UserOSSSettingsView `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Settings.Config == nil {
		t.Fatal("settings.config is nil")
	}
	if body.Settings.Config.Bucket != "my-bucket" || body.Settings.Config.LocationID != "loc-1" ||
		!body.Settings.Config.CredentialConfigured || body.Settings.Config.Version != 2 {
		t.Fatalf("config = %+v", body.Settings.Config)
	}
	if body.Settings.Config.TestedDigest != "abc123" || body.Settings.Config.TestedAt.IsZero() {
		t.Fatalf("tested facts = %+v", body.Settings.Config)
	}
	if len(body.Settings.History) != 2 {
		t.Fatalf("history = %+v", body.Settings.History)
	}
	if !body.Settings.AllowUserS3 {
		t.Fatalf("allow_user_s3 = false, want true: %+v", body.Settings)
	}
	if !strings.Contains(rec.Body.String(), `"allow_user_s3":true`) {
		t.Fatalf("wire field allow_user_s3 missing: %s", rec.Body.String())
	}
	// The secret access key never leaves the capability: the response carries no
	// plaintext secret field.
	if strings.Contains(rec.Body.String(), "SecretAccessKey") || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("response leaks a credential field: %s", rec.Body.String())
	}
}

func TestUserOSS_PUTPreservesBlankCredentials(t *testing.T) {
	fake := &fakeUserOSS{
		saveOut: api.UserOSSConfig{
			Provider:             api.UserOSSProviderAliyun,
			Enabled:              true,
			Bucket:               "new-bucket",
			Endpoint:             "https://oss.example.com",
			CredentialConfigured: true,
			LocationID:           "loc-2",
			Version:              3,
		},
	}
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.ossUserOSS = fake
	handler := newLibraryHandler(t, services)

	// A blank credential pair means "keep the previously sealed credential".
	body := `{"provider":"aliyun","enabled":true,"bucket":"new-bucket","endpoint":"https://oss.example.com","region":"","path_prefix":"","public_base_url":"","cdn_base_url":"","s3_preset":"","path_style":false,"access_key_id":"","secret_access_key":"","session_token":""}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPut, "/assets/settings/oss", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fake.saveCalls != 1 {
		t.Fatalf("save calls = %d, want 1", fake.saveCalls)
	}
	if fake.saveIn.Bucket != "new-bucket" || fake.saveIn.AccessKeyID != "" || fake.saveIn.SecretAccessKey != "" {
		t.Fatalf("forwarded request = %+v", fake.saveIn)
	}
	var out struct {
		Settings api.UserOSSConfig `json:"settings"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if out.Settings.Bucket != "new-bucket" || !out.Settings.CredentialConfigured {
		t.Fatalf("response config = %+v", out.Settings)
	}
	if strings.Contains(rec.Body.String(), "SecretAccessKey") || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("response leaks a credential field: %s", rec.Body.String())
	}
}

func TestUserOSS_POSTRunsSavedConfigProbe(t *testing.T) {
	fake := &fakeUserOSS{
		testOut: api.UserOSSTestResult{OK: true, Reason: api.StorageProbeOK, Message: "connected", Digest: "abc123", TestedAt: time.Date(2026, 12, 26, 8, 30, 0, 0, time.UTC)},
	}
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.ossUserOSS = fake
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPost, "/assets/settings/oss/test", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if fake.testCalls != 1 {
		t.Fatalf("test calls = %d, want 1", fake.testCalls)
	}
	var out struct {
		Probe api.UserOSSTestResult `json:"probe"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if !out.Probe.OK || out.Probe.Reason != api.StorageProbeOK {
		t.Fatalf("probe = %+v", out.Probe)
	}
	if out.Probe.Digest != "abc123" || out.Probe.TestedAt.IsZero() {
		t.Fatalf("probe digest/at = %+v", out.Probe)
	}
}

func TestUserOSS_SaveIncompleteFailsClosedWithoutFallback(t *testing.T) {
	fake := &fakeUserOSS{saveErr: api.ErrUserOSSIncomplete}
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.ossUserOSS = fake
	handler := newLibraryHandler(t, services)

	body := `{"provider":"aliyun","enabled":true,"bucket":"","endpoint":""}`
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodPut, "/assets/settings/oss", body))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "assets.user_oss_incomplete" {
		t.Fatalf("code = %q, want assets.user_oss_incomplete", code)
	}
}

func TestUserOSS_NotWiredFailsClosed(t *testing.T) {
	// Before the assembly batch (B8c) injects the port, the routes must return
	// unavailable instead of a fabricated config.
	services := &libraryServices{fakeAdminServices: &fakeAdminServices{}}
	services.ossUserOSS = nil
	handler := newLibraryHandler(t, services)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, libraryRequest(http.MethodGet, "/assets/settings/oss", ""))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if code := errorCode(t, rec); code != "assets.storage_unavailable" {
		t.Fatalf("code = %q, want assets.storage_unavailable", code)
	}
}
