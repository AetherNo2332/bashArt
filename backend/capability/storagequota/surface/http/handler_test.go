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

	"bashart/backend/capability/storagequota/api"
)

type fakePorts struct {
	status      api.QuotaStatus
	grants      []api.StorageGrant
	overview    api.AdminStorageOverview
	issue       api.StorageGrant
	statusErr   error
	grantsErr   error
	overviewErr error
	issueErr    error
	revokeErr   error
	lastActor   string
	lastReq     api.IssueGrantRequest
	lastRevoke  struct {
		userID, grantID, actor, reason string
	}
	policy    api.StorageQuotaPolicy
	policyRev int64
	policyErr error
	saveRev   int64
	saveErr   error
	resetRev  int64
	resetErr  error
	lastSave  struct {
		actor    string
		policy   api.StorageQuotaPolicy
		expected int64
	}
	lastReset struct {
		actor    string
		expected int64
	}
}

func (f *fakePorts) Status(_ context.Context, userID string) (api.QuotaStatus, error) {
	return f.status, f.statusErr
}

func (f *fakePorts) ListMyGrants(_ context.Context, _ string) ([]api.StorageGrant, error) {
	return f.grants, f.grantsErr
}

func (f *fakePorts) StorageOverview(_ context.Context, userID string) (api.AdminStorageOverview, error) {
	return f.overview, f.overviewErr
}

func (f *fakePorts) IssueGrant(_ context.Context, req api.IssueGrantRequest) (api.StorageGrant, error) {
	f.lastReq = req
	f.lastActor = req.CreatedBy
	return f.issue, f.issueErr
}

func (f *fakePorts) RevokeGrant(_ context.Context, userID, grantID, actor, reason string) error {
	f.lastRevoke.userID, f.lastRevoke.grantID, f.lastRevoke.actor, f.lastRevoke.reason = userID, grantID, actor, reason
	return f.revokeErr
}

func (f *fakePorts) GetPolicy(_ context.Context) (api.StorageQuotaPolicy, int64, error) {
	return f.policy, f.policyRev, f.policyErr
}

func (f *fakePorts) SavePolicy(_ context.Context, actor string, policy api.StorageQuotaPolicy, expected int64) (int64, error) {
	f.lastSave.actor, f.lastSave.policy, f.lastSave.expected = actor, policy, expected
	return f.saveRev, f.saveErr
}

func (f *fakePorts) ResetPolicy(_ context.Context, actor string, expected int64) (int64, error) {
	f.lastReset.actor, f.lastReset.expected = actor, expected
	return f.resetRev, f.resetErr
}

func allowUser(_ *http.Request) (string, bool) { return "u1", true }
func denyUser(_ *http.Request) (string, bool) { return "", false }
func allowAdmin(_ *http.Request) (string, error) { return "admin", nil }
func denyAdmin(_ *http.Request) (string, error) { return "", errors.New("forbidden") }

func newTestHandler(t *testing.T, ports Ports, userID func(*http.Request) (string, bool), admin func(*http.Request) (string, error)) *Handler {
	t.Helper()
	h, err := New(Deps{Ports: ports, UserID: userID, AdminActor: admin})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return h
}

func TestNew_RequiresAllPorts(t *testing.T) {
	if _, err := New(Deps{UserID: allowUser, AdminActor: allowAdmin}); err == nil {
		t.Fatal("nil ports accepted")
	}
	if _, err := New(Deps{Ports: &fakePorts{}, AdminActor: allowAdmin}); err == nil {
		t.Fatal("nil UserID accepted")
	}
	if _, err := New(Deps{Ports: &fakePorts{}, UserID: allowUser}); err == nil {
		t.Fatal("nil AdminActor accepted")
	}
}

func TestListMyGrants_RequiresCaller(t *testing.T) {
	h := newTestHandler(t, &fakePorts{}, denyUser, allowAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/grants", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestListMyGrants_ProjectsLedger(t *testing.T) {
	ports := &fakePorts{grants: []api.StorageGrant{
		{ID: "g1", UserID: "u1", Source: api.GrantSourceAdmin, Bytes: 5 << 30, CreatedBy: "admin", CreatedAt: time.Now()},
	}}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/grants", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Grants []map[string]any `json:"grants"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Grants) != 1 || body.Grants[0]["id"] != "g1" {
		t.Fatalf("grants = %+v", body.Grants)
	}
}

func TestStatus_ProjectsReadOnly(t *testing.T) {
	ports := &fakePorts{status: api.QuotaStatus{
		UserID: "u1", UsedBytes: 3, EffectiveBytes: 2, OverLimit: true, GraceExpired: true, ReadOnly: true,
	}}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/status", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["read_only"] != true || body["grace_expired"] != true {
		t.Fatalf("status body = %+v", body)
	}
}

func TestOverview_RequiresAdmin(t *testing.T) {
	// Anonymous caller: authentication first, 401 even on the admin axis.
	anon := newTestHandler(t, &fakePorts{}, denyUser, allowAdmin)
	anonReq := httptest.NewRequest(http.MethodGet, "/storage-quota/admin/users/u1/storage", nil)
	anonRec := httptest.NewRecorder()
	anon.ServeHTTP(anonRec, anonReq)
	if anonRec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous admin status = %d, want 401", anonRec.Code)
	}

	h := newTestHandler(t, &fakePorts{}, allowUser, denyAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/admin/users/u1/storage", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestOverview_ProjectsUsageAndGrants(t *testing.T) {
	expiry := time.Date(2027, 1, 21, 12, 0, 0, 0, time.UTC)
	since := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ports := &fakePorts{overview: api.AdminStorageOverview{
		UserID: "u1", UsedBytes: 10, ReservedBytes: 2, EffectiveBytes: 100, BaseBytes: 20,
		OverLimit: true, OverLimitSince: since, GraceExpired: true, ReadOnly: true,
		PurchasedBytes: 80, NextExpiresAt: expiry,
		Grants: []api.StorageGrant{{ID: "g1", Bytes: 80, Source: api.GrantSourcePayment}},
	}}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/admin/users/u1/storage", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["used_bytes"].(float64) != 10 || body["effective_bytes"].(float64) != 100 {
		t.Fatalf("overview body = %+v", body)
	}
	if body["over_limit"] != true || body["grace_expired"] != true || body["read_only"] != true {
		t.Fatalf("state flags = %+v", body)
	}
	if body["over_limit_since"] != since.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("over_limit_since = %v", body["over_limit_since"])
	}
	if body["purchased_bytes"].(float64) != 80 {
		t.Fatalf("purchased_bytes = %v", body["purchased_bytes"])
	}
	if body["next_expires_at"] != expiry.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("next_expires_at = %v", body["next_expires_at"])
	}
}

func TestIssueGrant_CreatedByActorAndValidates(t *testing.T) {
	ports := &fakePorts{issue: api.StorageGrant{ID: "g-new", UserID: "u1", Bytes: 1 << 30}}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	body := `{"bytes": 1073741824, "duration_days": 30, "note": "welcome"}`
	req := httptest.NewRequest(http.MethodPost, "/storage-quota/admin/users/u1/storage-grants", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if ports.lastActor != "admin" {
		t.Fatalf("created by = %q, want admin", ports.lastActor)
	}
	if ports.lastReq.UserID != "u1" || ports.lastReq.Bytes != 1<<30 {
		t.Fatalf("last req = %+v", ports.lastReq)
	}
}

func TestIssueGrant_InvalidInputMaps400(t *testing.T) {
	ports := &fakePorts{issueErr: api.ErrInvalidInput}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	body := `{"bytes": 0}`
	req := httptest.NewRequest(http.MethodPost, "/storage-quota/admin/users/u1/storage-grants", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestRevokeGrant_RequiresReasonAndMapsNotFound(t *testing.T) {
	ports := &fakePorts{}
	h := newTestHandler(t, ports, allowUser, allowAdmin)

	// Missing reason: 400 before any port call.
	req := httptest.NewRequest(http.MethodPost, "/storage-quota/admin/users/u1/storage-grants/g1/revoke", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing reason status = %d, want 400", rec.Code)
	}

	ports.revokeErr = api.ErrNotFound
	req = httptest.NewRequest(http.MethodPost, "/storage-quota/admin/users/u1/storage-grants/g1/revoke", strings.NewReader(`{"reason": "reclaimed"}`))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("not found status = %d, body %s", rec.Code, rec.Body.String())
	}
	if ports.lastRevoke.grantID != "g1" || ports.lastRevoke.reason != "reclaimed" {
		t.Fatalf("last revoke = %+v", ports.lastRevoke)
	}
}

func TestAdminPolicy_RequiresAdmin(t *testing.T) {
	anon := newTestHandler(t, &fakePorts{}, denyUser, allowAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/admin/policy", nil)
	rec := httptest.NewRecorder()
	anon.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous admin status = %d, want 401", rec.Code)
	}

	h := newTestHandler(t, &fakePorts{}, allowUser, denyAdmin)
	req = httptest.NewRequest(http.MethodGet, "/storage-quota/admin/policy", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}
}

func TestAdminPolicy_GetProjects(t *testing.T) {
	base := int64(30 << 30)
	ports := &fakePorts{policy: api.StorageQuotaPolicy{
		DefaultBaseBytes: base,
		GracePeriodDays:  14,
		DailyUploadBytes: 25 << 30,
		MaxUploadBytes:   api.DefaultMaxUploadBytes,
		MaxUserBytes:     api.DefaultMaxUserBytes,
		Plans:            []api.PlanCapacity{{PlanCode: "pro", BaseBytes: 50 << 30}},
		Overrides:        []api.UserCapacityOverride{{UserID: "u1", BaseBytes: &base}},
	}, policyRev: 3}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	req := httptest.NewRequest(http.MethodGet, "/storage-quota/admin/policy", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Policy   map[string]any `json:"policy"`
		Revision int64          `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Revision != 3 {
		t.Fatalf("revision = %d, want 3", body.Revision)
	}
	if body.Policy["default_base_bytes"].(float64) != float64(base) {
		t.Fatalf("policy body = %+v", body.Policy)
	}
	plans, _ := body.Policy["plans"].([]any)
	if len(plans) != 1 {
		t.Fatalf("plans = %+v", body.Policy["plans"])
	}
}

func TestAdminPolicy_PutValidationConflict(t *testing.T) {
	// Invalid document: 400 before persistence.
	ports := &fakePorts{saveErr: api.ErrInvalidPolicy}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	body := `{"policy": {"default_base_bytes": -1}, "expected_revision": 3}`
	req := httptest.NewRequest(http.MethodPut, "/storage-quota/admin/policy", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid = %d, want 400", rec.Code)
	}

	// Stale CAS: 409.
	ports.saveErr = api.ErrRevisionConflict
	req = httptest.NewRequest(http.MethodPut, "/storage-quota/admin/policy", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict = %d, want 409", rec.Code)
	}

	// Success: 200 with the new revision projected back.
	ports.saveErr = nil
	ports.saveRev = 4
	ports.policy = api.StorageQuotaPolicy{
		DefaultBaseBytes: 30 << 30, GracePeriodDays: 14,
		DailyUploadBytes: 25 << 30, MaxUploadBytes: api.DefaultMaxUploadBytes, MaxUserBytes: 1 << 50,
	}
	body = `{"policy": {"default_base_bytes": 32212254720, "grace_period_days": 14, "daily_upload_bytes": 26843545600}, "expected_revision": 3}`
	req = httptest.NewRequest(http.MethodPut, "/storage-quota/admin/policy", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("success = %d, body %s", rec.Code, rec.Body.String())
	}
	if ports.lastSave.expected != 3 || ports.lastSave.actor != "admin" {
		t.Fatalf("last save = %+v", ports.lastSave)
	}
	var resp struct {
		Revision int64 `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Revision != 4 {
		t.Fatalf("revision = %d, want 4", resp.Revision)
	}
}

func TestAdminPolicy_Reset(t *testing.T) {
	// Stale CAS: 409.
	ports := &fakePorts{resetErr: api.ErrRevisionConflict}
	h := newTestHandler(t, ports, allowUser, allowAdmin)
	req := httptest.NewRequest(http.MethodPost, "/storage-quota/admin/policy/reset", strings.NewReader(`{"expected_revision": 2}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("conflict = %d, want 409", rec.Code)
	}

	// Empty body: 200, expected revision defaults to 0.
	ports.resetErr = nil
	ports.resetRev = 5
	ports.policy = api.StorageQuotaPolicy{
		DefaultBaseBytes: api.DefaultBaseBytes, GracePeriodDays: api.DefaultGracePeriodDays,
		DailyUploadBytes: api.DefaultDailyUploadBytes, MaxUploadBytes: api.DefaultMaxUploadBytes, MaxUserBytes: api.DefaultMaxUserBytes,
	}
	req = httptest.NewRequest(http.MethodPost, "/storage-quota/admin/policy/reset", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset = %d, body %s", rec.Code, rec.Body.String())
	}
	if ports.lastReset.expected != 0 || ports.lastReset.actor != "admin" {
		t.Fatalf("last reset = %+v", ports.lastReset)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	h := newTestHandler(t, &fakePorts{}, allowUser, allowAdmin)
	req := httptest.NewRequest(http.MethodDelete, "/storage-quota/grants", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
