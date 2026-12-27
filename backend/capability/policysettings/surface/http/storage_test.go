package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/policysettings"
	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/errclass"
)

// testCodec seals platform credentials through foundation/credential the same
// way the composition root wires it; the missing-codec fail-closed path is
// covered by the capability's own unit tests.
type testCodec struct {
	key []byte
}

func newTestCodec() *testCodec {
	return &testCodec{key: make([]byte, credential.KeySize)}
}

func (c *testCodec) Seal(association, plaintext string) (string, error) {
	return credential.Seal(c.key, association, plaintext)
}

func (c *testCodec) Open(association, sealed string) (string, error) {
	return credential.Open(c.key, association, sealed)
}

func newStorageModule(t *testing.T) (*policysettings.Module, *contracttest.Memory) {
	t.Helper()
	memory := contracttest.NewMemory()
	deps := memory.Deps()
	deps.CredentialCodec = newTestCodec()
	module, err := policysettings.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	return module, memory
}

// fakeProbe is the one-shot verify runner injected by the ProbeBuilder seam.
type fakeProbe struct {
	verifyErr     error
	classifyToken string
	ok            bool
	digest        string
	bytes         int64
	calls         int
}

func (p *fakeProbe) Verify(_ context.Context, _ string, _ []byte) (bool, string, int64, error) {
	p.calls++
	if p.verifyErr != nil {
		return false, "", 0, p.verifyErr
	}
	return p.ok, p.digest, p.bytes, nil
}

func (p *fakeProbe) ClassifyReason(error) string { return p.classifyToken }

// auth closures for the 401/403 split.
func authedAdmin(context.Context, *http.Request) (string, error) { return "admin-1", nil }

func unauthenticated(_ context.Context, _ *http.Request) (string, error) {
	return "", errclass.NewError(errclass.ClassUnauthenticated, "policysettings.unauthenticated", "authentication is required")
}

func forbidden(_ context.Context, _ *http.Request) (string, error) {
	return "", errclass.NewError(errclass.ClassDenied, "policysettings.forbidden", "administrator authorization is required")
}

func s3Input(secret string) api.PlatformStorageConfigInput {
	return api.PlatformStorageConfigInput{
		Driver:          api.DriverS3,
		Bucket:          "media-bucket",
		Endpoint:        "https://s3.example.com",
		Region:          "us-east-1",
		PathPrefix:      "media/",
		PublicBaseURL:   "https://pub.example.com",
		CDNBaseURL:      "https://cdn.example.com",
		CDNAuthMode:     api.CDNAuthPublic,
		RequireCDN:      true,
		PathStyle:       true,
		S3Preset:        api.PresetAWS,
		AccessKeyID:     "AKID-example",
		AccessKeySecret: secret,
	}
}

func s3Wire(secret string) string {
	return `{
		"driver":"s3",
		"bucket":"media-bucket",
		"endpoint":"https://s3.example.com",
		"region":"us-east-1",
		"path_prefix":"media/",
		"public_base_url":"https://pub.example.com",
		"cdn_base_url":"https://cdn.example.com",
		"cdn_auth_mode":"public",
		"require_cdn":true,
		"path_style":true,
		"s3_preset":"aws",
		"access_key_id":"AKID-example",
		"access_key_secret":"` + secret + `"
	}`
}

func newStorageHandler(t *testing.T, module *policysettings.Module, probe *fakeProbe, reconcile func(context.Context) error, now func() time.Time) *StorageHandler {
	t.Helper()
	builder := ProbeBuilder(nil)
	if probe != nil {
		builder = ProbeBuilder(func(api.PlatformStorageRuntime) (ProbeRunner, error) {
			return probe, nil
		})
	}
	handler, err := NewStorageHandler(StorageDeps{
		Service:      module,
		Authorize:    authedAdmin,
		ProbeBuilder: builder,
		Reconcile:    reconcile,
		NewID:        nil,
		Now:          now,
	})
	if err != nil {
		t.Fatalf("new storage handler: %v", err)
	}
	return handler
}

func TestStorageHandler_GETMaskedNeverEchoesSecret(t *testing.T) {
	module, _ := newStorageModule(t)
	if _, err := module.SavePlatformStorageConfig(context.Background(), "admin-1", s3Input("plain-s3-secret"), 0); err != nil {
		t.Fatalf("seed save: %v", err)
	}

	handler := newStorageHandler(t, module, nil, nil, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, StorageRoute, nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if strings.Contains(body, "plain-s3-secret") {
		t.Fatalf("response leaks plaintext secret: %s", body)
	}
	if strings.Contains(body, "enc:v1:") {
		t.Fatalf("response leaks sealed token: %s", body)
	}
	if !strings.Contains(body, `"bucket":"media-bucket"`) || !strings.Contains(body, `"has_access_key_secret":true`) {
		t.Fatalf("masked projection missing non-secret fields: %s", body)
	}
}

func TestStorageHandler_PUTFirstSaveTriggersReconcile(t *testing.T) {
	module, _ := newStorageModule(t)
	reconciled := false
	reconcile := func(context.Context) error { reconciled = true; return nil }

	handler := newStorageHandler(t, module, nil, reconcile, nil)
	request := httptest.NewRequest(http.MethodPut, StorageRoute, strings.NewReader(s3Wire("plain-secret")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	if !reconciled {
		t.Fatal("save did not trigger the platform location reconcile")
	}
	var masked api.MaskedPlatformStorageConfig
	if err := json.Unmarshal(response.Body.Bytes(), &masked); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if masked.Revision != 1 || !masked.HasAccessKeySecret {
		t.Fatalf("masked = %+v", masked)
	}
}

func TestStorageHandler_PUTBlankSecretKeepsStoredAndKeywordChangeClearsDigest(t *testing.T) {
	module, memory := newStorageModule(t)
	ctx := context.Background()
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3Input("stored-secret"), 0); err != nil {
		t.Fatalf("first save: %v", err)
	}
	if _, err := module.RecordPlatformStorageTest(ctx, "admin-1", "digest-1", 1); err != nil {
		t.Fatalf("record test: %v", err)
	}

	// Blank secret + blank access key id keep the stored sealed credential.
	body := s3Wire("")
	body = strings.Replace(body, `"access_key_id":"AKID-example"`, `"access_key_id":""`, 1)
	handler := newStorageHandler(t, module, nil, nil, nil)
	request := httptest.NewRequest(http.MethodPut, StorageRoute+"?expected_revision=2", strings.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	runtime, ok, err := module.GetPlatformStorageConfig(ctx)
	if err != nil || !ok {
		t.Fatalf("get runtime: ok=%v err=%v", ok, err)
	}
	if runtime.AccessKeySecretPlain != "stored-secret" {
		t.Fatalf("stored secret was not kept: %q", runtime.AccessKeySecretPlain)
	}

	// A keyword field change clears the recorded digest.
	body = strings.Replace(body, `"bucket":"media-bucket"`, `"bucket":"renamed-bucket"`, 1)
	request = httptest.NewRequest(http.MethodPut, StorageRoute+"?expected_revision=3", strings.NewReader(body))
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	stored, _, _ := memory.Get(ctx, "storage.system")
	var row api.PlatformStorageConfig
	if err := json.Unmarshal(stored.Value, &row); err != nil {
		t.Fatalf("decode stored: %v", err)
	}
	if row.TestedDigest != "" || row.TestedAt != "" {
		t.Fatalf("digest should be cleared after keyword change: %+v", row)
	}
}

func TestStorageHandler_PUTUnknownFieldIs400(t *testing.T) {
	module, _ := newStorageModule(t)
	handler := newStorageHandler(t, module, nil, nil, nil)
	body := strings.Replace(s3Wire("secret"), `"s3_preset":"aws"`, `"s3_preset":"aws","surprise":true`, 1)
	request := httptest.NewRequest(http.MethodPut, StorageRoute, strings.NewReader(body))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestStorageHandler_PUTRevisionConflictIs409(t *testing.T) {
	module, _ := newStorageModule(t)
	if _, err := module.SavePlatformStorageConfig(context.Background(), "admin-1", s3Input("secret"), 0); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	handler := newStorageHandler(t, module, nil, nil, nil)
	request := httptest.NewRequest(http.MethodPut, StorageRoute+"?expected_revision=99", strings.NewReader(s3Wire("secret-2")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
}

func TestStorageHandler_PUTReconcileFailureIs503(t *testing.T) {
	module, _ := newStorageModule(t)
	reconcileErr := errors.New("location snapshot unreachable")
	handler := newStorageHandler(t, module, nil, func(context.Context) error { return reconcileErr }, nil)
	request := httptest.NewRequest(http.MethodPut, StorageRoute, strings.NewReader(s3Wire("secret")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	// The row is persisted even though the reconcile step failed.
	masked, err := module.MaskedPlatformStorageConfig(context.Background())
	if err != nil {
		t.Fatalf("masked after reconcile failure: %v", err)
	}
	if masked.Revision != 1 {
		t.Fatalf("row revision = %d, want 1", masked.Revision)
	}
}

func TestStorageHandler_TESTLimiterThrottlesAfterSix(t *testing.T) {
	module, _ := newStorageModule(t)
	if _, err := module.SavePlatformStorageConfig(context.Background(), "admin-1", s3Input("probe-secret"), 0); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	probe := &fakeProbe{ok: true, digest: "d", bytes: 1}
	now := time.Now().UTC()
	handler := newStorageHandler(t, module, probe, nil, func() time.Time { return now })

	for i := 0; i < testLimitPerWindow; i++ {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, StorageTestRoute, strings.NewReader(s3Wire(""))))
		if response.Code != http.StatusOK {
			t.Fatalf("probe %d status = %d body=%s", i+1, response.Code, response.Body.String())
		}
	}
	throttled := httptest.NewRecorder()
	handler.ServeHTTP(throttled, httptest.NewRequest(http.MethodPost, StorageTestRoute, strings.NewReader(s3Wire(""))))
	if throttled.Code != http.StatusTooManyRequests {
		t.Fatalf("throttled probe status = %d body=%s", throttled.Code, throttled.Body.String())
	}
}

func TestStorageHandler_TESTSuccessRecordsDigest(t *testing.T) {
	module, _ := newStorageModule(t)
	ctx := context.Background()
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3Input("secret"), 0); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	probe := &fakeProbe{ok: true, digest: "probe-digest-1", bytes: 1024}
	handler := newStorageHandler(t, module, probe, nil, nil)

	request := httptest.NewRequest(http.MethodPost, StorageTestRoute, strings.NewReader(s3Wire("")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var verdict struct {
		OK       bool   `json:"ok"`
		Reason   string `json:"reason"`
		Digest   string `json:"digest"`
		Bytes    int64  `json:"bytes"`
		TestedAt string `json:"tested_at"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &verdict); err != nil {
		t.Fatalf("decode verdict: %v", err)
	}
	if !verdict.OK || verdict.Digest != "probe-digest-1" || verdict.Bytes != 1024 {
		t.Fatalf("verdict = %+v", verdict)
	}

	masked, err := module.MaskedPlatformStorageConfig(ctx)
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.TestedDigest != "probe-digest-1" || masked.TestedAt == "" {
		t.Fatalf("recorded digest/at not persisted: %+v", masked)
	}
}

func TestStorageHandler_TESTConnectionFailureKeepsDigest(t *testing.T) {
	module, _ := newStorageModule(t)
	ctx := context.Background()
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3Input("secret"), 0); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	if _, err := module.RecordPlatformStorageTest(ctx, "admin-1", "prior-digest", 1); err != nil {
		t.Fatalf("record prior digest: %v", err)
	}
	probeErr := errors.New("authentication failed")
	probe := &fakeProbe{verifyErr: probeErr, classifyToken: "credentials_invalid"}
	handler := newStorageHandler(t, module, probe, nil, nil)

	request := httptest.NewRequest(http.MethodPost, StorageTestRoute, strings.NewReader(s3Wire("")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}

	masked, err := module.MaskedPlatformStorageConfig(ctx)
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.TestedDigest != "prior-digest" {
		t.Fatalf("failed probe overwrote the digest: %+v", masked)
	}
}

func TestStorageHandler_TESTReadBackMismatchIs400AndKeepsDigest(t *testing.T) {
	module, _ := newStorageModule(t)
	ctx := context.Background()
	if _, err := module.SavePlatformStorageConfig(ctx, "admin-1", s3Input("secret"), 0); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	if _, err := module.RecordPlatformStorageTest(ctx, "admin-1", "prior-digest", 1); err != nil {
		t.Fatalf("record prior digest: %v", err)
	}
	probe := &fakeProbe{ok: false, classifyToken: "read_back_mismatch"}
	handler := newStorageHandler(t, module, probe, nil, nil)

	request := httptest.NewRequest(http.MethodPost, StorageTestRoute, strings.NewReader(s3Wire("")))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var verdict struct {
		OK     bool   `json:"ok"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &verdict); err != nil {
		t.Fatalf("decode verdict: %v", err)
	}
	if verdict.OK || verdict.Reason != "read_back_mismatch" {
		t.Fatalf("verdict = %+v", verdict)
	}
	masked, err := module.MaskedPlatformStorageConfig(ctx)
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.TestedDigest != "prior-digest" {
		t.Fatalf("mismatch probe overwrote the digest: %+v", masked)
	}
}

func TestStorageHandler_TESTLocalBackendSkipped(t *testing.T) {
	module, _ := newStorageModule(t)
	handler := newStorageHandler(t, module, nil, nil, nil)

	request := httptest.NewRequest(http.MethodPost, StorageTestRoute, strings.NewReader(
		`{"driver":"local","public_base_url":"https://pub.example.com"}`))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", response.Code, response.Body.String())
	}
	var verdict struct {
		OK     bool   `json:"ok"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &verdict); err != nil {
		t.Fatalf("decode verdict: %v", err)
	}
	if verdict.OK || verdict.Reason != "skipped" {
		t.Fatalf("verdict = %+v", verdict)
	}
	masked, err := module.MaskedPlatformStorageConfig(context.Background())
	if err != nil {
		t.Fatalf("masked: %v", err)
	}
	if masked.TestedDigest != "" {
		t.Fatalf("skipped probe recorded a digest: %+v", masked)
	}
}

func TestStorageHandler_AuthSplit(t *testing.T) {
	module, _ := newStorageModule(t)
	for _, tc := range []struct {
		name      string
		authorize func(context.Context, *http.Request) (string, error)
		status    int
	}{
		{"unauthenticated -> 401", unauthenticated, http.StatusUnauthorized},
		{"non-admin -> 403", forbidden, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler, err := NewStorageHandler(StorageDeps{Service: module, Authorize: tc.authorize})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, StorageRoute, nil))
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d (body=%s)", response.Code, tc.status, response.Body.String())
			}
		})
	}
}

func TestStorageHandler_NewRequiresServiceAndAuthorize(t *testing.T) {
	if _, err := NewStorageHandler(StorageDeps{}); err == nil {
		t.Fatal("nil service accepted")
	}
	module, _ := newStorageModule(t)
	if _, err := NewStorageHandler(StorageDeps{Service: module}); err == nil {
		t.Fatal("nil authorize accepted")
	}
}
