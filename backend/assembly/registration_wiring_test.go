package assembly_test

// Composition-root tests for the registration closure. Every request goes
// through the real ServeMux built by BuildSlice1 over a migrated SQLite file,
// the real identity module and the real policysettings module. They pin the two
// integration seams the capability-level tests cannot see:
//
//   - Deps.RegistrationGate reads sms_email_registration from the live policy
//     store: unset (or unreadable) is closed after the bootstrap account, true
//     opens registration, and flipping the switch takes effect on the next
//     request;
//   - MailDeps.SenderFactory supplies the transport built from the persisted
//     mail_config row; the env bootstrap seeds that row once, and a nil factory
//     keeps the documented 503 contract.

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"bashart/backend/assembly"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	mailmodel "bashart/backend/foundation/mail"
	"bashart/backend/migrations"
)

var registrationSixDigitCode = regexp.MustCompile(`[0-9]{6}`)

type registrationMailMessage struct {
	To      string
	Subject string
	Body    string
}

// registrationMailCapture is the process mail transport for the composition-root
// test: it satisfies capability/mail's Sender port and keeps every message so
// the test can read the plaintext code out of the delivered message.
type registrationMailCapture struct {
	mu   sync.Mutex
	sent []registrationMailMessage
}

func (c *registrationMailCapture) Send(_ context.Context, to, subject, body string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, registrationMailMessage{To: to, Subject: subject, Body: body})
	return nil
}

func (c *registrationMailCapture) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.sent)
}

func (c *registrationMailCapture) lastTo(t *testing.T, to string) registrationMailMessage {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.sent) - 1; i >= 0; i-- {
		if c.sent[i].To == to {
			return c.sent[i]
		}
	}
	t.Fatalf("no mail delivered to %q (delivered: %d)", to, len(c.sent))
	return registrationMailMessage{}
}

type registrationProfile struct {
	UserID        string `json:"user_id"`
	Email         string `json:"email"`
	Role          string `json:"role"`
	EmailVerified bool   `json:"email_verified"`
}

type registrationWiringGraph struct {
	t     *testing.T
	graph *assembly.Slice1
	db    *sql.DB
	mail  *registrationMailCapture
	now   time.Time
}

// newRegistrationWiringGraph builds the real composition root over a temporary
// SQLite file migrated by the production migrations. A non-nil mail capture is
// wired as the transport factory and seeded as an enabled bootstrap config; a
// nil argument leaves MailDeps.SenderFactory unwired so the fail-closed
// transport path can be exercised too.
func newRegistrationWiringGraph(t *testing.T, mail *registrationMailCapture) *registrationWiringGraph {
	t.Helper()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "registration-wiring.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	deps := testDeps(t)
	deps.SkipPolicySeed = false
	deps.DB = db
	deps.SQLDialect = "sqlite"
	deps.Now = func() time.Time { return now }
	nextID := 0
	deps.NewID = func() (string, error) {
		nextID++
		return fmt.Sprintf("00000000-0000-7000-8000-%012d", nextID), nil
	}
	if mail != nil {
		deps.Mail.SenderFactory = func(mailmodel.TransportConfig) (mailmodel.Sender, error) {
			return mail, nil
		}
		deps.Mail.Bootstrap = &assembly.MailBootstrapConfig{
			Host: "smtp.example.com",
			Port: 587,
			From: "noreply@example.com",
		}
	}
	graph, err := assembly.BuildSlice1(deps)
	if err != nil {
		t.Fatalf("build slice1: %v", err)
	}
	return &registrationWiringGraph{t: t, graph: graph, db: db, mail: mail, now: now}
}

func (g *registrationWiringGraph) postJSON(path string, payload any, cookie *http.Cookie) *httptest.ResponseRecorder {
	g.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		g.t.Fatalf("marshal %s: %v", path, err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serveSlice1(g.graph, req)
}

func (g *registrationWiringGraph) putSetting(key, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	g.t.Helper()
	expected := int64(0)
	if current, ok, err := g.graph.Policy.Get(context.Background(), key); err == nil && ok {
		expected = current.Revision
	}
	req := httptest.NewRequest(http.MethodPut, fmt.Sprintf("/admin/settings/%s?expected_revision=%d", key, expected), strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	return serveSlice1(g.graph, req)
}

func (g *registrationWiringGraph) profile(cookie *http.Cookie) registrationProfile {
	g.t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/identity/profile", nil)
	req.AddCookie(cookie)
	rec := serveSlice1(g.graph, req)
	registrationExpectStatus(g.t, rec, http.StatusOK)
	var profile registrationProfile
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		g.t.Fatalf("decode profile: %v (body=%s)", err, rec.Body.String())
	}
	return profile
}

func registrationExpectStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, want, rec.Body.String())
	}
}

func registrationExpectError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	registrationExpectStatus(t, rec, wantStatus)
	var body struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %q", rec.Body.String())
	}
	if body.Code != wantCode {
		t.Fatalf("error code = %q, want %q (body %s)", body.Code, wantCode, rec.Body.String())
	}
}

func registrationSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == identity.SessionCookieName && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatalf("no %s cookie in response (Set-Cookie: %v)", identity.SessionCookieName, rec.Result().Header.Values("Set-Cookie"))
	return nil
}

// registrationBootstrapAdmin registers the first account through the public HTTP surface.
// The first account is always admitted (no switch, no code); it becomes admin.
func (g *registrationWiringGraph) registrationBootstrapAdmin() (*http.Cookie, registrationProfile) {
	g.t.Helper()
	rec := g.postJSON("/identity/register", map[string]any{
		"username": "root", "email": "root@example.com", "password": "root-password-1",
		"display_name": "Root", "accepted_terms": true,
	}, nil)
	registrationExpectStatus(g.t, rec, http.StatusCreated)
	cookie := registrationSessionCookie(g.t, rec)
	profile := g.profile(cookie)
	if profile.Role != "admin" || profile.UserID == "" {
		g.t.Fatalf("bootstrap profile = %+v, want an admin with a user id", profile)
	}
	return cookie, profile
}

// TestSlice1_RegistrationGateIsWiredThroughPolicy is the composition-root proof
// for C1: with no sms_email_registration row the second account is refused (403
// identity.denied) for both the verify_email code request and registration; the
// admin surface opening the switch makes the code request deliver through the
// injected MailDeps.SenderFactory and registration succeed; closing it again shuts both
// routes on the next request.
func TestSlice1_RegistrationGateIsWiredThroughPolicy(t *testing.T) {
	mail := &registrationMailCapture{}
	g := newRegistrationWiringGraph(t, mail)
	ctx := context.Background()
	const switchKey = policysettingsapi.KeySMSEmailRegistration

	// 1) BuildSlice1 seeded the switch with its fail-closed default (false);
	// the bootstrap account is still exempt from the gate, and the seeded row
	// means every later switch change is a revision-checked update.
	admin, adminProfile := g.registrationBootstrapAdmin()
	if setting, ok, err := g.graph.Policy.Get(ctx, switchKey); err != nil || !ok || setting.Revision != 1 {
		t.Fatalf("seeded sms_email_registration row = (%+v, ok=%v, err=%v), want ok with revision 1", setting, ok, err)
	}
	if enabled, err := g.graph.Policy.Feature(ctx, switchKey); err != nil || enabled {
		t.Fatalf("seeded sms_email_registration = (%v, %v), want (false, nil)", enabled, err)
	}

	// 2) Missing key => gate closed (fail-closed). Both self-registration routes
	// answer 403 identity.denied, and the closed gate never reaches the mail port.
	rec := g.postJSON("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectError(t, rec, http.StatusForbidden, "identity.denied")

	rec = g.postJSON("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": "123456", "accepted_terms": true,
	}, nil)
	registrationExpectError(t, rec, http.StatusForbidden, "identity.denied")
	if got := mail.count(); got != 0 {
		t.Fatalf("closed switch delivered %d message(s) before the switch was opened", got)
	}

	// 3) Open the switch through the real admin surface as the bootstrap admin:
	// the session resolves to the admin role and the write lands in the real
	// policysettings store.
	rec = g.putSetting(switchKey, "true", admin)
	registrationExpectStatus(t, rec, http.StatusOK)
	enabled, err := g.graph.Policy.Feature(ctx, switchKey)
	if err != nil || !enabled {
		t.Fatalf("Policy.Feature(%q) after admin PUT true = (%v, %v), want (true, nil)", switchKey, enabled, err)
	}

	// 3b) The registration switch alone is not enough: the verification-code
	// switch is seeded false (default off), so the anonymous registration code is
	// still refused fail-closed and no message leaves the process.
	if enabled, err := g.graph.Policy.Feature(ctx, identityapi.KeyVerificationCodeEnabled); err != nil || enabled {
		t.Fatalf("seeded verification_code_enabled = (%v, %v), want (false, nil)", enabled, err)
	}
	rec = g.postJSON("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectError(t, rec, http.StatusForbidden, "identity.denied")
	if got := mail.count(); got != 0 {
		t.Fatalf("verification-code switch off delivered %d message(s)", got)
	}

	// 3c) Turn on the verification-code switch through the same admin surface.
	rec = g.putSetting(identityapi.KeyVerificationCodeEnabled, "true", admin)
	registrationExpectStatus(t, rec, http.StatusOK)

	// 4) Both switches open: the verify_email code request goes through the injected
	// MailDeps.SenderFactory. The delivered message is the only place the plaintext code is.
	rec = g.postJSON("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectStatus(t, rec, http.StatusAccepted)
	msg := mail.lastTo(t, "alice@example.com")
	if msg.Subject == "" || !strings.Contains(msg.Subject, "Verify") {
		t.Fatalf("delivered subject = %q, want the verify-email subject", msg.Subject)
	}
	code := registrationSixDigitCode.FindString(msg.Body)
	if code == "" {
		t.Fatalf("delivered body has no six-digit code: %q", msg.Body)
	}

	// 5) Register with the delivered code: 201 + session, profile verified as a
	// plain user. This is exactly the HTTP flow the capability tests cannot run
	// through the composition root.
	rec = g.postJSON("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": code, "accepted_terms": true,
	}, nil)
	registrationExpectStatus(t, rec, http.StatusCreated)
	alice := registrationSessionCookie(t, rec)
	aliceProfile := g.profile(alice)
	if aliceProfile.Email != "alice@example.com" || aliceProfile.Role != "user" || !aliceProfile.EmailVerified {
		t.Fatalf("profile after code registration = %+v, want alice/user/verified", aliceProfile)
	}

	// 6) The gate reads the live row per request: closing the switch through the
	// admin surface immediately refuses the next code request (no cached value).
	rec = g.putSetting(switchKey, "false", admin)
	registrationExpectStatus(t, rec, http.StatusOK)
	if enabled, err := g.graph.Policy.Feature(ctx, switchKey); err != nil || enabled {
		t.Fatalf("Policy.Feature(%q) after admin PUT false = (%v, %v), want (false, nil)", switchKey, enabled, err)
	}
	rec = g.postJSON("/identity/codes", map[string]any{
		"target": "bob@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectError(t, rec, http.StatusForbidden, "identity.denied")
	if got := mail.count(); got != 1 {
		t.Fatalf("delivered %d messages after closing the switch, want only alice's (1)", got)
	}
	if adminProfile.UserID == aliceProfile.UserID {
		t.Fatal("the second account reused the bootstrap admin's user id")
	}
}

// TestSlice1_RegistrationGateFailsClosedWhenPolicyIsUnreadable covers the gate
// error branch through the real policy module: a row that is not a JSON boolean
// makes Feature return ErrInvalidValue, which the identity capability maps to
// 503 identity.unavailable (never "open"). Writing a valid true afterwards
// restores the flow.
func TestSlice1_RegistrationGateFailsClosedWhenPolicyIsUnreadable(t *testing.T) {
	mail := &registrationMailCapture{}
	g := newRegistrationWiringGraph(t, mail)
	ctx := context.Background()
	const switchKey = policysettingsapi.KeySMSEmailRegistration
	_, adminProfile := g.registrationBootstrapAdmin()

	// A syntactically valid JSON value that is not a boolean, written by
	// something that bypasses Set: Feature refuses to guess. BuildSlice1 seeded
	// this key, so corrupt the seeded row and advance its revision to 2.
	if _, err := g.db.ExecContext(ctx, `UPDATE system_settings
		SET value_json = '"not-a-boolean"', revision = revision + 1 WHERE key = ?`, switchKey); err != nil {
		t.Fatalf("seed unreadable switch: %v", err)
	}

	rec := g.postJSON("/identity/codes", map[string]any{
		"target": "carol@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectError(t, rec, http.StatusServiceUnavailable, "identity.unavailable")

	rec = g.postJSON("/identity/register", map[string]any{
		"username": "carol", "email": "carol@example.com", "password": "carol-password-1",
		"email_code": "123456", "accepted_terms": true,
	}, nil)
	registrationExpectError(t, rec, http.StatusServiceUnavailable, "identity.unavailable")
	if got := mail.count(); got != 0 {
		t.Fatalf("unreadable switch delivered %d message(s)", got)
	}

	// Repair the registration row and turn on the verification-code switch (seeded
	// false, revision 1): the same code request now proceeds normally.
	if _, err := g.graph.Policy.Set(ctx, adminProfile.UserID, switchKey, json.RawMessage(`true`), 2); err != nil {
		t.Fatalf("repair switch: %v", err)
	}
	if _, err := g.graph.Policy.Set(ctx, adminProfile.UserID, identityapi.KeyVerificationCodeEnabled, json.RawMessage(`true`), 1); err != nil {
		t.Fatalf("enable verification code: %v", err)
	}
	rec = g.postJSON("/identity/codes", map[string]any{
		"target": "carol@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectStatus(t, rec, http.StatusAccepted)
	if got := mail.count(); got != 1 {
		t.Fatalf("delivered %d message(s) after repairing the switch, want 1", got)
	}
}

// TestSlice1_UnwiredMailTransportKeepsThe503Contract is the other half of C1 through
// the composition root: with no MailDeps.SenderFactory wired, an open registration switch is
// not enough — the code request answers 503 identity.unavailable instead of
// pretending a message went out.
func TestSlice1_UnwiredMailTransportKeepsThe503Contract(t *testing.T) {
	g := newRegistrationWiringGraph(t, nil) // MailDeps.SenderFactory left nil
	ctx := context.Background()
	const switchKey = policysettingsapi.KeySMSEmailRegistration
	admin, adminProfile := g.registrationBootstrapAdmin()

	rec := g.putSetting(switchKey, "true", admin)
	registrationExpectStatus(t, rec, http.StatusOK)
	rec = g.putSetting(identityapi.KeyVerificationCodeEnabled, "true", admin)
	registrationExpectStatus(t, rec, http.StatusOK)

	rec = g.postJSON("/identity/codes", map[string]any{
		"target": "dave@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	registrationExpectError(t, rec, http.StatusServiceUnavailable, "identity.unavailable")

	// The registration attempt after the failed delivery is a plain invalid-code
	// answer (no code row was minted); it is not silently accepted.
	rec = g.postJSON("/identity/register", map[string]any{
		"username": "dave", "email": "dave@example.com", "password": "dave-password-1",
		"email_code": "123456", "accepted_terms": true,
	}, nil)
	registrationExpectError(t, rec, http.StatusBadRequest, "identity.invalid")

	// The switch row is still true and owned by the admin; the 503 came from the
	// capability's mail port, not from a policy failure.
	enabled, err := g.graph.Policy.Feature(ctx, switchKey)
	if err != nil || !enabled {
		t.Fatalf("switch after 503 = (%v, %v), want (true, nil)", enabled, err)
	}
	setting, ok, err := g.graph.Policy.Get(ctx, switchKey)
	if err != nil || !ok || setting.UpdatedBy != adminProfile.UserID {
		t.Fatalf("switch row = (%+v, ok=%v, err=%v), want updated_by %q", setting, ok, err, adminProfile.UserID)
	}
}
