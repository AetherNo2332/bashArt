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

	"bashart/backend/capability/mail/api"
	mailmodel "bashart/backend/foundation/mail"
)

type fakePorts struct {
	config    api.AdminConfig
	configErr error
	saveErr   error
	testErr   error
	logs      api.EmailLogPage
	logsErr   error
	lastActor string
	lastReq   api.AdminConfigRequest
	lastQuery api.EmailLogQuery
}

func (f *fakePorts) GetAdminConfig(_ context.Context) (api.AdminConfig, error) {
	return f.config, f.configErr
}

func (f *fakePorts) UpdateAdminConfig(_ context.Context, actorID string, req api.AdminConfigRequest) (api.AdminConfig, error) {
	f.lastActor = actorID
	f.lastReq = req
	return f.config, f.saveErr
}

func (f *fakePorts) SendTestEmail(_ context.Context, actorID, recipient string) error {
	f.lastActor = actorID
	_ = recipient
	return f.testErr
}

func (f *fakePorts) EmailLogs(_ context.Context, query api.EmailLogQuery) (api.EmailLogPage, error) {
	f.lastQuery = query
	return f.logs, f.logsErr
}

func denyAdmin(context.Context, *http.Request) (string, error) { return "", errors.New("forbidden") }

func allowAdmin(context.Context, *http.Request) (string, error) { return "admin", nil }

func newHandler(t *testing.T, ports Ports) *Handler {
	t.Helper()
	handler, err := New(Deps{Ports: ports, Authorize: allowAdmin})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func TestNew_RequiresPorts(t *testing.T) {
	if _, err := New(Deps{Authorize: allowAdmin}); err == nil {
		t.Fatal("nil ports accepted")
	}
}

func TestNew_RequiresAuthorize(t *testing.T) {
	if _, err := New(Deps{Ports: &fakePorts{}}); err == nil {
		t.Fatal("nil authorize port accepted")
	}
}

func TestGetAdminConfig_RequiresAdmin(t *testing.T) {
	handler, err := New(Deps{Ports: &fakePorts{}, Authorize: denyAdmin})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/admin/settings/email", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestGetAdminConfig_ProjectsWithoutPassword(t *testing.T) {
	ports := &fakePorts{config: api.AdminConfig{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Encryption: "starttls", FromEmail: "ops@example.com", FromName: "Ops", HasPassword: true,
		UpdatedBy: "admin", Revision: 3,
		CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
	}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/settings/email", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["has_password"] != true || body["host"] != "smtp.example.com" {
		t.Fatalf("body = %#v", body)
	}
	if body["revision"] != float64(3) {
		t.Fatalf("revision = %v, want 3", body["revision"])
	}
	if _, leaked := body["password"]; leaked {
		t.Fatal("password leaked onto the projection")
	}
}

func TestUpdateAdminConfig_EchoesPersistedRevision(t *testing.T) {
	ports := &fakePorts{config: api.AdminConfig{
		Enabled: true, Host: "smtp.example.com", Port: 587, FromEmail: "ops@example.com",
		Revision: 2, UpdatedBy: "admin",
	}}
	handler := newHandler(t, ports)
	body := `{"enabled": true, "host": "smtp.example.com", "port": 587, "from_email": "ops@example.com"}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/settings/email", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if decoded["revision"] != float64(2) {
		t.Fatalf("revision = %v, want 2", decoded["revision"])
	}
}

func TestUpdateAdminConfig_InvalidRequestIs400(t *testing.T) {
	ports := &fakePorts{saveErr: api.ErrInvalid}
	handler := newHandler(t, ports)
	body := `{"enabled": true, "host": "", "port": 587, "from_email": "ops@example.com"}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/settings/email", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if ports.lastActor != "admin" {
		t.Fatalf("actor = %q", ports.lastActor)
	}
}

func TestSendTestEmail_EmptyRecipientIs400(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodPost, "/admin/settings/email/test", strings.NewReader(`{"recipient": "  "}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestSendTestEmail_UnavailableIs503(t *testing.T) {
	ports := &fakePorts{testErr: api.ErrUnavailable}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodPost, "/admin/settings/email/test", strings.NewReader(`{"recipient": "ops@example.com"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestSendTestEmail_RateLimited(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	for i := 0; i < testLimitPerWindow; i++ {
		req := httptest.NewRequest(http.MethodPost, "/admin/settings/email/test", strings.NewReader(`{"recipient": "ops@example.com"}`))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d", i, rec.Code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/settings/email/test", strings.NewReader(`{"recipient": "ops@example.com"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", rec.Code)
	}
}

func TestListLogs_ReturnsPage(t *testing.T) {
	ports := &fakePorts{logs: api.EmailLogPage{
		Logs: []api.EmailLog{{
			ID: "log-1", ToAddress: "alice@example.com", Purpose: api.PurposeLogin, Status: api.StatusFailed,
			Error: "smtp: 535", Reason: "smtp: 535", Stage: mailmodel.StageAuth, DurationMS: 42, SMTPHost: "smtp.example.com",
		}},
		Total:    1,
		Page:     1,
		PageSize: 20,
		Last24h:  map[string]int64{api.StatusSent: 1},
	}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?status=sent&page=1", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body["total"] != float64(1) {
		t.Fatalf("body = %#v", body)
	}
	logs, ok := body["logs"].([]any)
	if !ok || len(logs) != 1 {
		t.Fatalf("logs = %#v", body["logs"])
	}
	entry, ok := logs[0].(map[string]any)
	if !ok {
		t.Fatalf("log row = %#v", logs[0])
	}
	if entry["stage"] != mailmodel.StageAuth || entry["duration_ms"] != float64(42) ||
		entry["smtp_host"] != "smtp.example.com" || entry["reason"] != "smtp: 535" {
		t.Fatalf("log row metadata = %#v", entry)
	}
}

func TestListLogs_RejectsBadTimestamp(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?from=not-a-time", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestListLogs_RejectsUnknownStatus(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?status=queued", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestListLogs_RejectsUnknownPurpose(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?purpose=newsletter", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestListLogs_AcceptsKnownPurposeAndStatus(t *testing.T) {
	ports := &fakePorts{logs: api.EmailLogPage{Total: 1, Page: 1, PageSize: 20}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?purpose=verify_email&status=sent", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s, want 200", rec.Code, rec.Body.String())
	}
	if ports.lastQuery.Purpose != api.PurposeVerifyEmail {
		t.Fatalf("query purpose = %q, want %q", ports.lastQuery.Purpose, api.PurposeVerifyEmail)
	}
	if ports.lastQuery.Status != api.StatusSent {
		t.Fatalf("query status = %q, want %q", ports.lastQuery.Status, api.StatusSent)
	}
}

func TestListLogs_PassesAllQueryFieldsToPort(t *testing.T) {
	ports := &fakePorts{logs: api.EmailLogPage{Total: 1, Page: 2, PageSize: 50}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet,
		"/admin/email-logs?keyword=alice&purpose=verify_email&status=sent"+
			"&from=2026-12-23T01:00:00Z&to=2026-12-24T02:00:00Z&page=2&page_size=50", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s, want 200", rec.Code, rec.Body.String())
	}
	if ports.lastQuery.Keyword != "alice" {
		t.Fatalf("keyword = %q", ports.lastQuery.Keyword)
	}
	if ports.lastQuery.Purpose != api.PurposeVerifyEmail {
		t.Fatalf("purpose = %q", ports.lastQuery.Purpose)
	}
	if ports.lastQuery.Status != api.StatusSent {
		t.Fatalf("status = %q", ports.lastQuery.Status)
	}
	wantFrom, _ := time.Parse(time.RFC3339, "2026-12-23T01:00:00Z")
	wantTo, _ := time.Parse(time.RFC3339, "2026-12-24T02:00:00Z")
	if !ports.lastQuery.From.Equal(wantFrom) || !ports.lastQuery.To.Equal(wantTo) {
		t.Fatalf("from/to = %v/%v", ports.lastQuery.From, ports.lastQuery.To)
	}
	if ports.lastQuery.Page != 2 || ports.lastQuery.PageSize != 50 {
		t.Fatalf("page/page_size = %d/%d", ports.lastQuery.Page, ports.lastQuery.PageSize)
	}
}

func TestMethodNotAllowed(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodDelete, "/admin/settings/email", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}
