package http_test

// Real HTTP-flow tests for the registration, email-verification, change-email
// and reset-password loops. They run the actual capability (identity.New), the
// actual HTTP surface and the actual SQLite store created by migrations.Apply:
// no fakeAuth and no fake store here. Only the two external systems identity
// cannot own in a test process are substituted: the outbound mail transport
// (captured in memory and logged to email_logs) and the shared KV counters.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	identity "bashart/backend/capability/identity"
	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/api/contracttest"
	identitystore "bashart/backend/capability/identity/store"
	identityhttp "bashart/backend/capability/identity/surface/http"
	auditmodel "bashart/backend/foundation/audit"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/migrations"
)

var emailCodePattern = regexp.MustCompile(`[0-9]{6}`)

// flowPolicy projects the harness's registration policy. The zero value is the
// relaxed policysettings default; a test that pins strict admission sets
// h.policy (or h.policyErr) before building the module.
type flowPolicy struct{ harness *flowHarness }

func (p flowPolicy) RegistrationPolicy(context.Context) (api.RegistrationPolicy, error) {
	if p.harness != nil && p.harness.policyErr != nil {
		return api.RegistrationPolicy{}, p.harness.policyErr
	}
	if p.harness == nil {
		return api.RegistrationPolicy{}, nil
	}
	return p.harness.policy, nil
}

// flowAudit records identity events in memory for assertions.
type flowAudit struct {
	entries []auditmodel.Entry
}

func (a *flowAudit) Append(_ context.Context, entry auditmodel.Entry) error {
	a.entries = append(a.entries, entry)
	return nil
}

// flowHarness is one process wired like assembly.wireIdentity: the real module
// over a real SQLite store, a captured mail transport and in-memory KV counters.
type flowHarness struct {
	t       *testing.T
	module  *identity.Module
	handler http.Handler
	store   *identitystore.S
	audit   *flowAudit
	mail    *captureMail

	gateEnabled bool
	policy      api.RegistrationPolicy
	policyErr   error
	now         time.Time
	nextIDSeq   int
	counters    map[string]int64
	remembered  map[string]bool
	// fetch is the injected outbound egress for the OIDC flow tests; nil keeps
	// the default "no egress" behaviour every other flow test relies on.
	fetch func(ctx context.Context, request api.OutboundRequest) (*outbound.Response, error)
}

func newFlowHarness(t *testing.T) *flowHarness {
	return newFlowHarnessWith(t, flowProvider())
}

// newFlowHarnessWith builds the same real module + SQLite + HTTP graph with a
// caller-selected provider row (the OIDC tests add issuer/JWKS fields).
func newFlowHarnessWith(t *testing.T, provider api.OAuthProvider) *flowHarness {
	t.Helper()
	ctx := context.Background()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	conn.SetConnMaxLifetime(0)
	conn.SetConnMaxIdleTime(0)
	t.Cleanup(func() { _ = conn.Close() })
	if err := migrations.Apply(ctx, conn); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	handle, err := sqldb.Open(conn, "sqlite")
	if err != nil {
		t.Fatalf("open sqldb: %v", err)
	}
	st, err := identitystore.New(identitystore.Deps{
		DB: handle,
	})
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	h := &flowHarness{
		t:          t,
		store:      st,
		now:        time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		counters:   map[string]int64{},
		remembered: map[string]bool{},
	}
	h.mail = &captureMail{harness: h}
	h.wire(t, provider)
	return h
}

// wire builds the module and HTTP surface over the harness's existing store and
// mail port. It can be called again after changing h.policy so one test can
// exercise more than one effective policy against the same database.
func (h *flowHarness) wire(t *testing.T, provider api.OAuthProvider) {
	t.Helper()
	h.audit = &flowAudit{}
	deps := contracttest.Deps{
		Directory:  h.store,
		Registrar:  h.store,
		Sessions:   h.store,
		Identities: h.store,
		Codes:      h.store,
		States:     h.store,
		KV:         h,
		Mail:       h.mail,
		Now:        h.clock,
		NewID:      h.newID,
		Fetch: func(ctx context.Context, request api.OutboundRequest) (*outbound.Response, error) {
			if h.fetch != nil {
				return h.fetch(ctx, request)
			}
			return nil, errors.New("flow test: no outbound egress")
		},
		Rand:      &flowRand{},
		Providers: []api.OAuthProvider{provider},
		Scopes:    []string{"run"},
		GrantKeys: [][]byte{flowGrantKey()},
		Policy:    flowPolicy{harness: h},
		Audit:     h.audit,
		Admin:     h.store,
		RegistrationGate: func(context.Context) (bool, error) {
			return h.gateEnabled, nil
		},
	}
	module, err := identity.New(deps)
	if err != nil {
		t.Fatalf("new module: %v", err)
	}
	h.module = module
	handler, err := identityhttp.New(identityhttp.Deps{
		Auth: module, Issuer: module, PublicSettings: module, Now: h.clock,
		Admin: module, Policy: module,
		Authorize: func(context.Context, *http.Request) (string, error) { return "admin-1", nil },
	})
	if err != nil {
		t.Fatalf("new surface: %v", err)
	}
	h.handler = handler
}

func (h *flowHarness) clock() time.Time { return h.now }

func (h *flowHarness) newID() (string, error) {
	h.nextIDSeq++
	return fmt.Sprintf("id-%d", h.nextIDSeq), nil
}

// Increment, Remember, Exists and TryAcquire implement the shared KV port.
func (h *flowHarness) Increment(_ context.Context, key string, _ time.Duration) (int64, error) {
	h.counters[key]++
	return h.counters[key], nil
}

func (h *flowHarness) Remember(_ context.Context, key string, _ time.Duration) (bool, error) {
	if h.remembered[key] {
		return false, nil
	}
	h.remembered[key] = true
	return true, nil
}

func (h *flowHarness) Exists(_ context.Context, key string) (bool, error) {
	return h.remembered[key], nil
}

func (h *flowHarness) TryAcquire(_ context.Context, _ string, _ time.Duration) (func() error, bool, error) {
	return func() error { return nil }, true, nil
}

// captureMail is the mail port: it remembers every delivery for the test to
// read the plaintext code from. Delivery-log storage and retention are the
// mail capability's invariants, tested there.
type captureMail struct {
	harness    *flowHarness
	mu         sync.Mutex
	deliveries []api.Delivery
	deliverErr error
}

func (m *captureMail) Deliver(_ context.Context, delivery api.Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.deliverErr != nil {
		return m.deliverErr
	}
	m.deliveries = append(m.deliveries, delivery)
	return nil
}

func (m *captureMail) EmailAllowed(context.Context, string) (bool, error) { return true, nil }

func (m *captureMail) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.deliveries)
}

func (m *captureMail) setDeliverErr(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deliverErr = err
}

func (m *captureMail) lastCode(t *testing.T, to, purpose string) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := len(m.deliveries) - 1; i >= 0; i-- {
		delivery := m.deliveries[i]
		if delivery.To != to || delivery.Template != purpose {
			continue
		}
		code := emailCodePattern.FindString(delivery.Body)
		if code == "" {
			t.Fatalf("delivery body has no six-digit code: %q", delivery.Body)
		}
		return code
	}
	t.Fatalf("no %q delivery for %q (deliveries: %d)", purpose, to, len(m.deliveries))
	return ""
}

// flowRand is a deterministic entropy source so codes and tokens never collide.
// It is an LCG over a 64-bit state: the earlier one-byte counter repeated every
// 256 bytes, which a flow with extra state/nonce reads could reach and turn into
// a duplicate session token hash.
type flowRand struct{ state uint64 }

func (r *flowRand) Read(p []byte) (int, error) {
	for i := range p {
		r.state = r.state*6364136223846793005 + 1442695040888963407
		p[i] = byte(r.state >> 33)
	}
	return len(p), nil
}

func flowProvider() api.OAuthProvider {
	return api.OAuthProvider{
		Name: "oidc", AuthorizeURL: "https://idp.example.com/authorize",
		TokenURL: "https://idp.example.com/token", UserInfoURL: "https://idp.example.com/userinfo",
		RedirectURL: "https://app.example.com/cb", ClientID: "client-1", Scopes: "openid email",
	}
}

func flowGrantKey() []byte {
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	return key
}

// post sends one JSON POST through the real handler.
func (h *flowHarness) post(path string, payload any, cookie *http.Cookie) *httptest.ResponseRecorder {
	h.t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		h.t.Fatalf("marshal %s: %v", path, err)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func (h *flowHarness) get(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)
	return rec
}

func expectStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, want, rec.Body.String())
	}
}

func expectErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	expectStatus(t, rec, wantStatus)
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("error body is not JSON: %q", rec.Body.String())
	}
	if body["code"] != wantCode {
		t.Fatalf("error code = %q, want %q (body %s)", body["code"], wantCode, rec.Body.String())
	}
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == identity.SessionCookieName && cookie.Value != "" {
			return cookie
		}
	}
	t.Fatalf("no %s cookie in response (Set-Cookie: %v)", identity.SessionCookieName, rec.Result().Header.Values("Set-Cookie"))
	return nil
}

func flipEmailCode(code string) string {
	last := code[len(code)-1]
	if last == '9' {
		last = '0'
	} else {
		last++
	}
	return code[:len(code)-1] + string(last)
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("response body is not JSON: %q", rec.Body.String())
	}
	return out
}

// bootstrapAdmin registers the first account through the public HTTP surface.
// The first account is exempt from the switch and the email code but not from
// the terms agreement, and it starts with an unverified address.
func (h *flowHarness) bootstrapAdmin() *http.Cookie {
	h.t.Helper()
	rec := h.post("/identity/register", map[string]any{
		"username": "root", "email": "root@example.com", "password": "root-password-1",
		"display_name": "Root", "accepted_terms": true,
	}, nil)
	expectStatus(h.t, rec, http.StatusCreated)
	return sessionCookie(h.t, rec)
}

// TestRegister_RequiresEmailCodeAndTerms is the HTTP-layer proof of the
// registration admission: the wire fields are accepted (no more 400 from
// DisallowUnknownFields), missing terms or a missing/wrong/reused code are
// rejected, and the right code creates the account with a verified address.
func TestRegister_RequiresEmailCodeAndTerms(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	// Strict admission: the address and the verify_email code are mandatory.
	h.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
	h.wire(t, flowProvider())
	// Seed the first administrator through the trusted in-process entry so the
	// HTTP surface exercises the strict non-bootstrap registration path.
	if _, err := h.module.Register(context.Background(), "root", "root@example.com", "root-password-1", "Root"); err != nil {
		t.Fatalf("seed admin: %v", err)
	}

	// The code is requested through the public surface for the new address.
	rec := h.post("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "alice@example.com", "verify_email")
	if code == "" {
		t.Fatal("no registration code delivered")
	}

	// Terms missing, even with the right code.
	rec = h.post("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": code,
	}, nil)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")

	// Terms accepted, no code.
	rec = h.post("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"accepted_terms": true,
	}, nil)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")

	// Terms accepted, wrong code.
	rec = h.post("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": flipEmailCode(code), "accepted_terms": true,
	}, nil)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")

	// Terms accepted and the delivered code: 201 with a session cookie.
	rec = h.post("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": code, "accepted_terms": true,
	}, nil)
	expectStatus(t, rec, http.StatusCreated)
	aliceCookie := sessionCookie(t, rec)

	// The profile projection says the address is verified.
	rec = h.get("/identity/profile", aliceCookie)
	expectStatus(t, rec, http.StatusOK)
	var profile struct {
		UserID        string `json:"user_id"`
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Role          string `json:"role"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		t.Fatalf("profile body: %v", err)
	}
	if profile.Email != "alice@example.com" || !profile.EmailVerified || profile.Role != "user" || profile.UserID == "" {
		t.Fatalf("profile after verified registration = %+v", profile)
	}

	// Password login works for the new account.
	rec = h.post("/identity/login", map[string]any{"login": "alice@example.com", "password": "alice-password-1"}, nil)
	expectStatus(t, rec, http.StatusOK)

	// The consumed code cannot register anything else.
	rec = h.post("/identity/register", map[string]any{
		"username": "alice2", "email": "alice@example.com", "password": "alice-password-2",
		"email_code": code, "accepted_terms": true,
	}, nil)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")
}

// TestRegister_RespectsRegistrationSwitch is the HTTP-layer proof of the
// sms_email_registration switch: the first account still bootstraps, a closed
// switch answers 403 for both the code request and the registration, and opening
// it restores the normal verify_email flow.
func TestRegister_RespectsRegistrationSwitch(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = false
	h.bootstrapAdmin() // first account still bootstraps with the switch closed

	rec := h.post("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	if h.mail.count() != 0 {
		t.Fatalf("closed registration switch delivered %d messages", h.mail.count())
	}

	rec = h.post("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": "123456", "accepted_terms": true,
	}, nil)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")

	h.gateEnabled = true
	// The registration verify_email code is issued only while the effective policy
	// requires verification; turn the verification-code switch on to restore the
	// normal code flow.
	h.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
	h.wire(t, flowProvider())
	rec = h.post("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "alice@example.com", "verify_email")
	rec = h.post("/identity/register", map[string]any{
		"username": "alice", "email": "alice@example.com", "password": "alice-password-1",
		"email_code": code, "accepted_terms": true,
	}, nil)
	expectStatus(t, rec, http.StatusCreated)
}

// TestRequestCode_RegistrationCodeDisabledByPolicy pins the HTTP answer when
// the verification-code switch is off (the default): even with self-registration
// open, the anonymous registration code is refused fail-closed and nothing is
// mailed, while password reset remains available.
func TestRequestCode_RegistrationCodeDisabledByPolicy(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	h.bootstrapAdmin()

	rec := h.post("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectErrorCode(t, rec, http.StatusForbidden, "identity.denied")
	if h.mail.count() != 0 {
		t.Fatalf("disabled verification code delivered %d messages", h.mail.count())
	}

	rec = h.post("/identity/codes", map[string]any{
		"target": "ghost@example.com", "channel": "email", "purpose": "reset_password",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
}

// TestChangeEmail_HTTPRequiresReauthAndBoundCode walks the wire contract of the
// change-email flow: the code request and the change both need the current
// password, the code is bound to the caller's session, and a successful change
// revokes the session and moves the login to the new address.
func TestChangeEmail_HTTPRequiresReauthAndBoundCode(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	cookie := h.bootstrapAdmin()

	// Anonymous change_email request: the route requires a session first.
	rec := h.post("/identity/codes", map[string]any{
		"target": "root2@example.com", "channel": "email", "purpose": "change_email",
	}, nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")

	// Signed in but without the current password / with a wrong one.
	rec = h.post("/identity/codes", map[string]any{
		"target": "root2@example.com", "channel": "email", "purpose": "change_email",
	}, cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	rec = h.post("/identity/codes", map[string]any{
		"target": "root2@example.com", "channel": "email", "purpose": "change_email",
		"current_password": "wrong-password",
	}, cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")

	// Re-authenticated request: 202 and a code delivered to the new address.
	rec = h.post("/identity/codes", map[string]any{
		"target": "root2@example.com", "channel": "email", "purpose": "change_email",
		"current_password": "root-password-1",
	}, cookie)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "root2@example.com", "change_email")

	// Redeeming the code without the password is still unauthorized.
	rec = h.post("/identity/email", map[string]any{"email": "root2@example.com", "code": code}, cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	rec = h.post("/identity/email", map[string]any{
		"email": "root2@example.com", "code": code, "current_password": "wrong-password",
	}, cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")

	// Right password + right session + right code: 204, cookie cleared.
	rec = h.post("/identity/email", map[string]any{
		"email": "root2@example.com", "code": code, "current_password": "root-password-1",
	}, cookie)
	expectStatus(t, rec, http.StatusNoContent)

	// The old session is dead and the old address no longer logs in.
	rec = h.get("/identity/profile", cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	rec = h.post("/identity/login", map[string]any{"login": "root@example.com", "password": "root-password-1"}, nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	// The new address does.
	rec = h.post("/identity/login", map[string]any{"login": "root2@example.com", "password": "root-password-1"}, nil)
	expectStatus(t, rec, http.StatusOK)
}

// TestResetPassword_NoAccountEnumeration is the HTTP-layer proof that the reset
// flow cannot enumerate accounts: request-code answers 202 for an unknown
// address without sending anything, and an unknown reset attempt returns the
// exact same status and body as a wrong code for a real account.
func TestResetPassword_NoAccountEnumeration(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	cookie := h.bootstrapAdmin()

	// Request-code for an unknown address: 202, challenge-shaped, no mail.
	before := h.mail.count()
	rec := h.post("/identity/codes", map[string]any{
		"target": "ghost@example.com", "channel": "email", "purpose": "reset_password",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	ghostChallenge := decodeBody(t, rec)
	if h.mail.count() != before {
		t.Fatalf("unknown reset target caused %d delivery(ies)", h.mail.count()-before)
	}

	// Request-code for the real account: same status, same response shape, one mail.
	rec = h.post("/identity/codes", map[string]any{
		"target": "root@example.com", "channel": "email", "purpose": "reset_password",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	realChallenge := decodeBody(t, rec)
	if h.mail.count() != before+1 {
		t.Fatalf("real reset target deliveries = %d, want %d", h.mail.count(), before+1)
	}
	if !sameKeys(ghostChallenge, realChallenge) {
		t.Fatalf("challenge shapes differ: unknown=%v real=%v", ghostChallenge, realChallenge)
	}

	// Unknown target vs wrong code on a real account: identical status and body.
	recUnknown := h.post("/identity/reset", map[string]any{
		"target": "ghost@example.com", "code": "123456", "new_password": "root-password-2",
	}, nil)
	recWrong := h.post("/identity/reset", map[string]any{
		"target": "root@example.com", "code": "123456", "new_password": "root-password-2",
	}, nil)
	expectErrorCode(t, recUnknown, http.StatusBadRequest, "identity.invalid")
	expectErrorCode(t, recWrong, http.StatusBadRequest, "identity.invalid")
	if recUnknown.Body.String() != recWrong.Body.String() {
		t.Fatalf("enumeration leak: unknown body %q vs wrong-code body %q", recUnknown.Body.String(), recWrong.Body.String())
	}

	// The real code resets the password, revokes the old session and lets the new
	// password log in.
	code := h.mail.lastCode(t, "root@example.com", "reset_password")
	rec = h.post("/identity/reset", map[string]any{
		"target": "root@example.com", "code": code, "new_password": "root-password-2",
	}, nil)
	expectStatus(t, rec, http.StatusNoContent)
	rec = h.get("/identity/profile", cookie)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	rec = h.post("/identity/login", map[string]any{"login": "root@example.com", "password": "root-password-1"}, nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	rec = h.post("/identity/login", map[string]any{"login": "root@example.com", "password": "root-password-2"}, nil)
	expectStatus(t, rec, http.StatusOK)
}

// TestResetPassword_HTTPUniformRateLimit covers the HTTP layer of the reset
// attempt budget: a real account with a wrong code and a target with no account
// both return the same 400 body for the first five attempts and the same 429
// body on the sixth. It pins status/body parity only; response timing is not
// asserted and is not a strong guarantee (see the I-3 note in the report).
func TestResetPassword_HTTPUniformRateLimit(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	h.bootstrapAdmin()

	rec := h.post("/identity/codes", map[string]any{
		"target": "root@example.com", "channel": "email", "purpose": "reset_password",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "root@example.com", "reset_password")
	wrong := flipEmailCode(code)

	for attempt := 1; attempt <= 5; attempt++ {
		real := h.post("/identity/reset", map[string]any{
			"target": "root@example.com", "code": wrong, "new_password": "root-password-2",
		}, nil)
		ghost := h.post("/identity/reset", map[string]any{
			"target": "ghost@example.com", "code": "123456", "new_password": "root-password-2",
		}, nil)
		expectErrorCode(t, real, http.StatusBadRequest, "identity.invalid")
		expectErrorCode(t, ghost, http.StatusBadRequest, "identity.invalid")
		if real.Body.String() != ghost.Body.String() {
			t.Fatalf("attempt %d enumeration leak: real body %q vs ghost body %q", attempt, real.Body.String(), ghost.Body.String())
		}
	}

	realLimited := h.post("/identity/reset", map[string]any{
		"target": "root@example.com", "code": wrong, "new_password": "root-password-2",
	}, nil)
	ghostLimited := h.post("/identity/reset", map[string]any{
		"target": "ghost@example.com", "code": "123456", "new_password": "root-password-2",
	}, nil)
	expectErrorCode(t, realLimited, http.StatusTooManyRequests, "identity.rate_limited")
	expectErrorCode(t, ghostLimited, http.StatusTooManyRequests, "identity.rate_limited")
	if realLimited.Body.String() != ghostLimited.Body.String() {
		t.Fatalf("429 enumeration leak: real body %q vs ghost body %q", realLimited.Body.String(), ghostLimited.Body.String())
	}

	// The failed attempts never changed the password.
	rec = h.post("/identity/login", map[string]any{"login": "root@example.com", "password": "root-password-1"}, nil)
	expectStatus(t, rec, http.StatusOK)
}

// TestVerifyEmail_HTTPCompletesTheLoop covers the signed-in verify_email flow:
// a cookie-bound code is requested through /identity/codes, redeemed through the
// new /identity/email/verify route and flips Profile.EmailVerified to true.
func TestVerifyEmail_HTTPCompletesTheLoop(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	cookie := h.bootstrapAdmin()

	// Bootstrap admin starts unverified.
	rec := h.get("/identity/profile", cookie)
	expectStatus(t, rec, http.StatusOK)
	if verified, _ := decodeBody(t, rec)["email_verified"].(bool); verified {
		t.Fatal("bootstrap admin without a code is already verified")
	}

	// With a session cookie, verify_email targets the signed-in account and is
	// bound to that session.
	rec = h.post("/identity/codes", map[string]any{"channel": "email", "purpose": "verify_email"}, cookie)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "root@example.com", "verify_email")

	// Without a session, the same purpose is the registration code and refuses an
	// address that already belongs to an account.
	rec = h.post("/identity/codes", map[string]any{
		"target": "root@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectErrorCode(t, rec, http.StatusConflict, "identity.conflict")

	// Anonymous redeem is unauthorized; wrong code is invalid.
	rec = h.post("/identity/email/verify", map[string]any{"code": code}, nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
	rec = h.post("/identity/email/verify", map[string]any{"code": flipEmailCode(code)}, cookie)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")

	// Right code: 204 and the profile flips to verified.
	rec = h.post("/identity/email/verify", map[string]any{"code": code}, cookie)
	expectStatus(t, rec, http.StatusNoContent)
	rec = h.get("/identity/profile", cookie)
	expectStatus(t, rec, http.StatusOK)
	if verified, _ := decodeBody(t, rec)["email_verified"].(bool); !verified {
		t.Fatal("Profile.EmailVerified is still false after VerifyEmail")
	}

	// The spent code cannot be replayed.
	rec = h.post("/identity/email/verify", map[string]any{"code": code}, cookie)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")
}

func sameKeys(a, b map[string]any) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if _, ok := b[key]; !ok {
			return false
		}
	}
	return true
}

// TestLoginWithCode_ThroughTheMailTransport walks RequestCode -> LoginWithCode
// end to end over the fake mail transport: the delivered message is the only
// place the plaintext code exists, so reading it from the captured delivery
// proves the whole code-login loop works over the single outbound axis.
func TestLoginWithCode_ThroughTheMailTransport(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	h.bootstrapAdmin()

	// Request a login code for the account.
	rec := h.post("/identity/codes", map[string]any{
		"target": "root@example.com", "channel": "email", "purpose": "login",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "root@example.com", "login")
	if code == "" {
		t.Fatal("no login code was delivered")
	}

	// A wrong code is the same uniform 401 as a bad password.
	rec = h.post("/identity/codes/login", map[string]any{
		"target": "root@example.com", "channel": "email", "code": flipEmailCode(code),
	}, nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")

	// The delivered code logs the account in and sets the session cookie.
	rec = h.post("/identity/codes/login", map[string]any{
		"target": "root@example.com", "channel": "email", "code": code,
	}, nil)
	expectStatus(t, rec, http.StatusOK)
	cookie := sessionCookie(t, rec)
	rec = h.get("/identity/profile", cookie)
	expectStatus(t, rec, http.StatusOK)
	if got := decodeBody(t, rec)["email"]; got != "root@example.com" {
		t.Fatalf("profile email after code login = %v", got)
	}

	// The code is one-shot: a replay is unauthorized.
	rec = h.post("/identity/codes/login", map[string]any{
		"target": "root@example.com", "channel": "email", "code": code,
	}, nil)
	expectErrorCode(t, rec, http.StatusUnauthorized, "identity.unauthenticated")
}

// TestRequestCode_UnwiredMailTransportIs503 proves the single outbound axis
// fails loudly: when capability/mail has no transport wired (Deliver answers
// api.ErrUnavailable, which identity maps to ErrUnavailable), the
// verification flow answers 503 identity.unavailable instead of pretending a
// code was sent. The registration switch and code requirements behind that
// decision are otherwise satisfied.
// TestRegister_HTTPRelaxedPolicy exercises the effective policy matrix through
// the real module + SQLite store + HTTP surface: the relaxed default (both
// flags false) admits password-only registrations, two accounts with empty
// emails coexist under the partial unique index, the public settings snapshot
// projects the same effective flags, and switching to strict admission makes
// the address and verify_email code mandatory for the next account.
func TestRegister_HTTPRelaxedPolicy(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true

	rec := h.get("/identity/settings", nil)
	expectStatus(t, rec, http.StatusOK)
	body := decodeBody(t, rec)
	if body["first_user"] != true || body["allow_register"] != true ||
		body["require_email_on_register"] != false || body["require_verification_on_register"] != false {
		t.Fatalf("first-user settings = %v", body)
	}

	for _, username := range []string{"root", "alice"} {
		rec = h.post("/identity/register", map[string]any{
			"username": username, "password": username + "-password-1", "accepted_terms": true,
		}, nil)
		expectStatus(t, rec, http.StatusCreated)
	}

	rec = h.get("/identity/settings", nil)
	expectStatus(t, rec, http.StatusOK)
	body = decodeBody(t, rec)
	if body["first_user"] != false || body["allow_register"] != true ||
		body["require_email_on_register"] != false || body["require_verification_on_register"] != false {
		t.Fatalf("post-bootstrap settings = %v", body)
	}

	h.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
	h.wire(t, flowProvider())
	rec = h.post("/identity/register", map[string]any{
		"username": "bob", "email": "bob@example.com", "password": "bob-password-1", "accepted_terms": true,
	}, nil)
	expectErrorCode(t, rec, http.StatusBadRequest, "identity.invalid")
	rec = h.post("/identity/codes", map[string]any{
		"target": "bob@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	code := h.mail.lastCode(t, "bob@example.com", "verify_email")
	rec = h.post("/identity/register", map[string]any{
		"username": "bob", "email": "bob@example.com", "password": "bob-password-1",
		"email_code": code, "accepted_terms": true,
	}, nil)
	expectStatus(t, rec, http.StatusCreated)
}

func TestRequestCode_UnwiredMailTransportIs503(t *testing.T) {
	h := newFlowHarness(t)
	h.gateEnabled = true
	h.bootstrapAdmin()
	// Registration codes exist only while the verification-code switch is on.
	h.policy = api.RegistrationPolicy{RequireEmail: true, RequireVerification: true}
	h.wire(t, flowProvider())

	h.mail.setDeliverErr(errors.New("no mail transport wired"))
	rec := h.post("/identity/codes", map[string]any{
		"target": "alice@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectErrorCode(t, rec, http.StatusServiceUnavailable, "identity.unavailable")
	if h.mail.count() != 0 {
		t.Fatalf("failed delivery was logged as a delivery: %d", h.mail.count())
	}
	// The pure password-reset fake ticket needs no transport and still answers 202.
	rec = h.post("/identity/codes", map[string]any{
		"target": "ghost@example.com", "channel": "email", "purpose": "reset_password",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)

	// Once a transport is available, a fresh address receives its code normally.
	h.mail.setDeliverErr(nil)
	rec = h.post("/identity/codes", map[string]any{
		"target": "bob@example.com", "channel": "email", "purpose": "verify_email",
	}, nil)
	expectStatus(t, rec, http.StatusAccepted)
	if code := h.mail.lastCode(t, "bob@example.com", "verify_email"); code == "" {
		t.Fatal("no code delivered after the transport recovered")
	}
}
