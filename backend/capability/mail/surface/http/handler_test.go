package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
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
	lastTestRecipient string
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
	f.lastTestRecipient = recipient
	return f.testErr
}

func (f *fakePorts) EmailLogs(_ context.Context, query api.EmailLogQuery) (api.EmailLogPage, error) {
	f.lastQuery = query
	if query.Purpose == "" || f.logs.Logs == nil {
		return f.logs, f.logsErr
	}
	filtered := f.logs
	filtered.Logs = make([]api.EmailLog, 0)
	for _, row := range f.logs.Logs {
		if row.Purpose == query.Purpose {
			filtered.Logs = append(filtered.Logs, row)
		}
	}
	filtered.Total = int64(len(filtered.Logs))
	return filtered, f.logsErr
}

func denyAdmin(context.Context, *http.Request) (string, error) { return "", errors.New("forbidden") }

func allowAdmin(context.Context, *http.Request) (string, error) { return "admin", nil }

func newHandler(t *testing.T, ports Ports, now ...func() time.Time) *Handler {
	t.Helper()
	var clock func() time.Time
	if len(now) > 0 {
		clock = now[0]
	}
	handler, err := New(Deps{Ports: ports, Authorize: allowAdmin, Now: clock})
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

func TestSendTestEmail_ReturnsSentReceipt(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodPost, "/admin/settings/email/test", strings.NewReader(`{"recipient":"ops@example.com"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	if ports.lastTestRecipient != "ops@example.com" {
		t.Fatalf("recipient forwarded = %q, want ops@example.com", ports.lastTestRecipient)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !reflect.DeepEqual(body, map[string]any{"sent": true}) {
		t.Fatalf("receipt body = %#v, want {sent: true}", body)
	}
	if len(body) != 1 {
		t.Fatalf("receipt keys = %v, want exactly sent", body)
	}
}

func TestSendTestEmail_MissingRecipientIs400(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodPost, "/admin/settings/email/test", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var envelope struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if envelope.Code != "mail.recipient" {
		t.Fatalf("code = %q, want mail.recipient", envelope.Code)
	}
	if ports.lastTestRecipient != "" {
		t.Fatalf("recipient = %q, want untouched empty", ports.lastTestRecipient)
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
	fixedNow := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	handler := newHandler(t, ports, func() time.Time { return fixedNow })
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
	var envelope struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if envelope.Code != "mail.query" {
		t.Fatalf("code = %q, want mail.query", envelope.Code)
	}
	wantMsg := "purpose must be one of login, change_email, reset_password, verify_email, test, email_changed, consumption_report"
	if envelope.Message != wantMsg {
		t.Fatalf("message = %q, want %q", envelope.Message, wantMsg)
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

func TestListLogs_AcceptsEmailChangedPurpose(t *testing.T) {
	ports := &fakePorts{logs: api.EmailLogPage{
		Logs: []api.EmailLog{
			{ID: "log-changed", Purpose: api.PurposeEmailChanged, Status: api.StatusSent},
			{ID: "log-login", Purpose: api.PurposeLogin, Status: api.StatusSent},
		},
		Total: 2, Page: 1, PageSize: 20,
	}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?purpose=email_changed", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s, want 200", rec.Code, rec.Body.String())
	}
	if ports.lastQuery.Purpose != api.PurposeEmailChanged {
		t.Fatalf("query purpose = %q, want %q", ports.lastQuery.Purpose, api.PurposeEmailChanged)
	}
	var body struct {
		Logs []struct {
			ID      string `json:"id"`
			Purpose string `json:"purpose"`
		} `json:"logs"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Total != 1 || len(body.Logs) != 1 || body.Logs[0].ID != "log-changed" ||
		body.Logs[0].Purpose != api.PurposeEmailChanged {
		t.Fatalf("filtered logs = %+v, want only email_changed row", body)
	}
}

func TestListLogs_AcceptsConsumptionReportPurpose(t *testing.T) {
	ports := &fakePorts{logs: api.EmailLogPage{
		Logs: []api.EmailLog{
			{ID: "log-report", Purpose: api.PurposeConsumptionReport, Status: api.StatusSent},
			{ID: "log-login", Purpose: api.PurposeLogin, Status: api.StatusSent},
		},
		Total: 2, Page: 1, PageSize: 20,
	}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs?purpose=consumption_report", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s, want 200", rec.Code, rec.Body.String())
	}
	if ports.lastQuery.Purpose != api.PurposeConsumptionReport {
		t.Fatalf("query purpose = %q, want %q", ports.lastQuery.Purpose, api.PurposeConsumptionReport)
	}
	var body struct {
		Logs []struct {
			ID      string `json:"id"`
			Purpose string `json:"purpose"`
		} `json:"logs"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Total != 1 || len(body.Logs) != 1 || body.Logs[0].ID != "log-report" ||
		body.Logs[0].Purpose != api.PurposeConsumptionReport {
		t.Fatalf("filtered logs = %+v, want only consumption_report row", body)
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

// wantConfigWireKeys is the exact GET/PATCH config projection key set. It pins
// the contract: the wire is this closed set, no password rides along, no key
// is omitted when its value is zero.
var wantConfigWireKeys = []string{
	"enabled", "host", "port", "username", "encryption", "from_email", "from_name",
	"has_password", "updated_by", "revision", "created_at", "updated_at",
}

func assertConfigWireKeys(t *testing.T, body map[string]any) {
	t.Helper()
	got := make([]string, 0, len(body))
	for k := range body {
		got = append(got, k)
	}
	sort.Strings(got)
	want := append([]string(nil), wantConfigWireKeys...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config wire keys = %v, want %v", got, want)
	}
	if _, leaked := body["password"]; leaked {
		t.Fatal("password leaked onto the projection")
	}
}

func TestGetAdminConfig_WireShapeMatchesContract(t *testing.T) {
	// Non-UTC location on the input: the surface must normalize to a UTC "Z"
	// RFC3339Nano instant, matching the previous hand-written projection.
	cst := time.FixedZone("CST", 8*3600)
	created := time.Date(2026, 12, 19, 18, 0, 0, 123456789, cst)
	updated := time.Date(2026, 12, 20, 0, 30, 0, 0, cst)
	ports := &fakePorts{config: api.AdminConfig{
		Enabled: true, Host: "smtp.example.com", Port: 587, Username: "relay",
		Encryption: "starttls", FromEmail: "ops@example.com", FromName: "Ops",
		HasPassword: true, UpdatedBy: "admin", Revision: 3,
		CreatedAt: created, UpdatedAt: updated,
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
	assertConfigWireKeys(t, body)
	if body["enabled"] != true || body["host"] != "smtp.example.com" || body["port"] != float64(587) ||
		body["username"] != "relay" || body["encryption"] != "starttls" ||
		body["from_email"] != "ops@example.com" || body["from_name"] != "Ops" ||
		body["has_password"] != true || body["updated_by"] != "admin" || body["revision"] != float64(3) {
		t.Fatalf("config scalars = %#v", body)
	}
	wantCreated := created.UTC().Format(time.RFC3339Nano)
	wantUpdated := updated.UTC().Format(time.RFC3339Nano)
	if body["created_at"] != wantCreated || body["updated_at"] != wantUpdated {
		t.Fatalf("timestamps = %q/%q, want %q/%q", body["created_at"], body["updated_at"], wantCreated, wantUpdated)
	}
	for _, raw := range []string{body["created_at"].(string), body["updated_at"].(string)} {
		if !strings.HasSuffix(raw, "Z") {
			t.Fatalf("timestamp %q is not UTC Z", raw)
		}
	}
	parsedCreated, err := time.Parse(time.RFC3339Nano, body["created_at"].(string))
	if err != nil || !parsedCreated.Equal(created.UTC()) {
		t.Fatalf("created_at %q does not round-trip to %v", body["created_at"], created.UTC())
	}
}

func TestGetAdminConfig_ZeroValueStillEmitsEveryKey(t *testing.T) {
	ports := &fakePorts{config: api.AdminConfig{}}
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
	assertConfigWireKeys(t, body)
	if body["enabled"] != false || body["host"] != "" || body["port"] != float64(0) ||
		body["username"] != "" || body["encryption"] != "" || body["from_email"] != "" ||
		body["from_name"] != "" || body["has_password"] != false || body["updated_by"] != "" ||
		body["revision"] != float64(0) {
		t.Fatalf("zero-value scalars = %#v", body)
	}
	if body["created_at"] != "0001-01-01T00:00:00Z" || body["updated_at"] != "0001-01-01T00:00:00Z" {
		t.Fatalf("zero timestamps = %q/%q", body["created_at"], body["updated_at"])
	}
}

func TestUpdateAdminConfig_DecodesRequestDTOAndKeepsWireShape(t *testing.T) {
	ports := &fakePorts{config: api.AdminConfig{
		Enabled: true, Host: "smtp.example.com", Port: 465, Username: "relay",
		Encryption: "tls", FromEmail: "ops@example.com", FromName: "Ops",
		HasPassword: true, UpdatedBy: "admin", Revision: 2,
		CreatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC),
	}}
	handler := newHandler(t, ports)
	body := `{"enabled": true, "host": "smtp.example.com", "port": 465, "username": "relay",` +
		`"password": "smtp-secret", "encryption": "tls", "from_email": "ops@example.com", "from_name": "Ops"}`
	req := httptest.NewRequest(http.MethodPatch, "/admin/settings/email", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	wantReq := api.AdminConfigRequest{
		Enabled: true, Host: "smtp.example.com", Port: 465, Username: "relay",
		Password: "smtp-secret", Encryption: "tls", FromEmail: "ops@example.com", FromName: "Ops",
	}
	if ports.lastReq != wantReq {
		t.Fatalf("lastReq = %+v, want %+v", ports.lastReq, wantReq)
	}
	var decoded map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
		t.Fatalf("decode: %v", err)
	}
	assertConfigWireKeys(t, decoded)
	if decoded["revision"] != float64(2) {
		t.Fatalf("revision = %v, want 2", decoded["revision"])
	}
}

func TestUpdateAdminConfig_PartialBodyDefaultsMissingFieldsToZero(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodPatch, "/admin/settings/email", strings.NewReader(`{"enabled": true}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	wantReq := api.AdminConfigRequest{Enabled: true}
	if ports.lastReq != wantReq {
		t.Fatalf("lastReq = %+v, want %+v", ports.lastReq, wantReq)
	}
}

func TestUpdateAdminConfig_UnknownFieldIsRejected(t *testing.T) {
	ports := &fakePorts{}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodPatch, "/admin/settings/email",
		strings.NewReader(`{"enabled": true, "password_hash": "x"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if ports.lastReq != (api.AdminConfigRequest{}) {
		t.Fatalf("lastReq = %+v, want untouched zero request", ports.lastReq)
	}
}

// wantLogWireKeys is the exact log-row key set in the order the contract pins.
var wantLogWireKeys = []string{
	"id", "user_id", "to_address", "template", "subject", "status", "error",
	"purpose", "stage", "reason", "duration_ms", "smtp_host", "created_at",
}

func TestListLogs_WireShapeMatchesContract(t *testing.T) {
	cst := time.FixedZone("CST", 8*3600)
	created := time.Date(2026, 12, 23, 9, 0, 0, 987654321, cst)
	ports := &fakePorts{logs: api.EmailLogPage{
		Logs: []api.EmailLog{{
			ID: "log-1", UserID: "user-1", ToAddress: "alice@example.com", Template: "login",
			Subject: "Your code", Status: api.StatusFailed, Error: "smtp: 535", Purpose: api.PurposeLogin,
			Stage: mailmodel.StageAuth, Reason: "smtp: 535", DurationMS: 42, SMTPHost: "smtp.example.com",
			CreatedAt: created,
		}},
		Total: 1, Page: 1, PageSize: 20,
		Last24h: map[string]int64{api.StatusSent: 1, api.StatusFailed: 2},
	}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	wantTopKeys := []string{"logs", "total", "page", "page_size", "last_24h"}
	gotTop := make([]string, 0, len(body))
	for k := range body {
		gotTop = append(gotTop, k)
	}
	sort.Strings(gotTop)
	wantTop := append([]string(nil), wantTopKeys...)
	sort.Strings(wantTop)
	if !reflect.DeepEqual(gotTop, wantTop) {
		t.Fatalf("page keys = %v, want %v", gotTop, wantTop)
	}
	if body["total"] != float64(1) || body["page"] != float64(1) || body["page_size"] != float64(20) {
		t.Fatalf("page scalars = %#v", body)
	}
	stats, ok := body["last_24h"].(map[string]any)
	if !ok || stats[api.StatusSent] != float64(1) || stats[api.StatusFailed] != float64(2) {
		t.Fatalf("last_24h = %#v", body["last_24h"])
	}
	logs, ok := body["logs"].([]any)
	if !ok || len(logs) != 1 {
		t.Fatalf("logs = %#v", body["logs"])
	}
	row, ok := logs[0].(map[string]any)
	if !ok {
		t.Fatalf("log row = %#v", logs[0])
	}
	gotRow := make([]string, 0, len(row))
	for k := range row {
		gotRow = append(gotRow, k)
	}
	sort.Strings(gotRow)
	wantRow := append([]string(nil), wantLogWireKeys...)
	sort.Strings(wantRow)
	if !reflect.DeepEqual(gotRow, wantRow) {
		t.Fatalf("log row keys = %v, want %v", gotRow, wantRow)
	}
	if row["id"] != "log-1" || row["user_id"] != "user-1" || row["to_address"] != "alice@example.com" ||
		row["template"] != "login" || row["subject"] != "Your code" || row["status"] != api.StatusFailed ||
		row["error"] != "smtp: 535" || row["purpose"] != api.PurposeLogin || row["stage"] != mailmodel.StageAuth ||
		row["reason"] != "smtp: 535" || row["duration_ms"] != float64(42) || row["smtp_host"] != "smtp.example.com" {
		t.Fatalf("log row scalars = %#v", row)
	}
	wantCreated := created.UTC().Format(time.RFC3339Nano)
	if row["created_at"] != wantCreated || !strings.HasSuffix(row["created_at"].(string), "Z") {
		t.Fatalf("created_at = %q, want %q (UTC Z)", row["created_at"], wantCreated)
	}
}

func TestListLogs_NilLogsEncodeEmptyArrayAndNilStatsEncodeNull(t *testing.T) {
	ports := &fakePorts{logs: api.EmailLogPage{Total: 0, Page: 1, PageSize: 20}}
	handler := newHandler(t, ports)
	req := httptest.NewRequest(http.MethodGet, "/admin/email-logs", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	logs, ok := body["logs"].([]any)
	if !ok || len(logs) != 0 {
		t.Fatalf("logs = %#v, want empty array", body["logs"])
	}
	if body["last_24h"] != nil {
		t.Fatalf("last_24h = %#v, want null", body["last_24h"])
	}
	if raw := rec.Body.String(); !strings.Contains(raw, `"logs":[]`) || !strings.Contains(raw, `"last_24h":null`) {
		t.Fatalf("body = %s, want empty logs array and null last_24h", raw)
	}
}
