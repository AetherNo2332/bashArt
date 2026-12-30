package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/billing"
	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/api/contracttest"
	"bashart/backend/foundation/errclass"
)

var errTestPolicyConflict = errclass.NewError(errclass.ClassConflict, "test.policy_conflict", "revision conflict")

type fakeCreditPolicy struct {
	policy    api.CreditPolicy
	rev       int64
	calls     int
	lastActor string
	saveErr   error
	resetErr  error
}

func (f *fakeCreditPolicy) CreditPolicy(context.Context) (api.CreditPolicy, int64, error) {
	f.calls++
	return f.policy, f.rev, nil
}

func (f *fakeCreditPolicy) SaveCreditPolicy(_ context.Context, actorUserID string, p api.CreditPolicy, expectedRevision int64) (int64, error) {
	f.calls++
	f.lastActor = actorUserID
	if f.saveErr != nil {
		return 0, f.saveErr
	}
	if p.SignupBonusMicrocredits < 0 || p.CheckinBonusMicrocredits < 0 {
		return 0, api.ErrInvalidRequest
	}
	if expectedRevision != f.rev {
		return 0, errTestPolicyConflict
	}
	f.policy = p
	f.rev++
	return f.rev, nil
}

func (f *fakeCreditPolicy) ResetCreditPolicy(_ context.Context, actorUserID string, expectedRevision int64) (int64, error) {
	f.calls++
	f.lastActor = actorUserID
	if f.resetErr != nil {
		return 0, f.resetErr
	}
	if expectedRevision != f.rev {
		return 0, errTestPolicyConflict
	}
	f.policy = api.CreditPolicy{Enabled: true}
	f.rev++
	return f.rev, nil
}

func newCreditPolicyHandler(t *testing.T, cp api.CreditPolicyManager) *Handler {
	t.Helper()
	h, err := New(Deps{
		Wallet:         &fakeWallet{},
		Orders:         &fakeOrders{},
		Admin:          &fakeAdmin{},
		AdminAccounts:  &fakeAdminAccounts{},
		OverviewReader: &fakeAdminOverview{},
		CreditPolicy:   cp,
		UserID: func(r *http.Request) (string, bool) {
			id, _ := r.Context().Value(callerKey{}).(string)
			return id, id != ""
		},
		AdminActor: func(r *http.Request) (string, error) {
			id, _ := r.Context().Value(adminKey{}).(string)
			if id == "" {
				return "", errors.New("administrator authorization is required")
			}
			return id, nil
		},
	})
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	return h
}

func TestBillingHTTP_CreditPolicyRoutesAndAuth(t *testing.T) {
	cp := &fakeCreditPolicy{policy: api.CreditPolicy{Enabled: true}}
	h := newCreditPolicyHandler(t, cp)

	// Anonymous and non-admin callers fail closed before touching the port.
	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/billing/admin/credit-policy", ""},
		{http.MethodPut, "/billing/admin/credit-policy", `{"policy":{"signup_bonus_microcredits":10,"enabled":true},"expected_revision":0}`},
		{http.MethodPost, "/billing/admin/credit-policy/reset", `{"expected_revision":0}`},
	} {
		if rec := serve(h, httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))); rec.Code != http.StatusForbidden {
			t.Fatalf("anonymous %s %s status = %d, want 403", tc.method, tc.path, rec.Code)
		}
		if rec := serve(h, asUser(httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)), userOneID)); rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s %s status = %d, want 403", tc.method, tc.path, rec.Code)
		}
	}
	if cp.calls != 0 {
		t.Fatalf("refused requests touched CreditPolicy port: calls=%d", cp.calls)
	}

	// Wrong methods yield 405.
	if rec := serve(h, adminRequest(http.MethodPost, "/billing/admin/credit-policy", "")); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST credit-policy status = %d, want 405", rec.Code)
	}
	if rec := serve(h, adminRequest(http.MethodGet, "/billing/admin/credit-policy/reset", "")); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET credit-policy/reset status = %d, want 405", rec.Code)
	}

	// GET returns default policy at revision 0.
	rec := serve(h, adminRequest(http.MethodGet, "/billing/admin/credit-policy", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET credit-policy status = %d body=%s", rec.Code, rec.Body.String())
	}
	var got struct {
		Policy   api.CreditPolicy `json:"policy"`
		Revision int64            `json:"revision"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode GET: %v", err)
	}
	if got.Revision != 0 || !got.Policy.Enabled || got.Policy.SignupBonusMicrocredits != 0 || got.Policy.CheckinBonusMicrocredits != 0 || got.Policy.DailyCheckinEnabled {
		t.Fatalf("GET payload = %+v", got)
	}

	// PUT validates negative bonus (400) and CAS conflict (409).
	if rec := serve(h, adminRequest(http.MethodPut, "/billing/admin/credit-policy",
		`{"policy":{"signup_bonus_microcredits":-1,"enabled":true},"expected_revision":0}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT negative status = %d, want 400 body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(h, adminRequest(http.MethodPut, "/billing/admin/credit-policy",
		`{"policy":{"signup_bonus_microcredits":100,"enabled":true},"expected_revision":9}`)); rec.Code != http.StatusConflict {
		t.Fatalf("PUT stale rev status = %d, want 409 body=%s", rec.Code, rec.Body.String())
	}

	// PUT saves policy with explicit enabled=false and uses the live admin actor.
	rec = serve(h, adminRequest(http.MethodPut, "/billing/admin/credit-policy",
		`{"policy":{"signup_bonus_microcredits":500,"checkin_bonus_microcredits":50,"enabled":false,"daily_checkin_enabled":true},"expected_revision":0}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT valid status = %d body=%s", rec.Code, rec.Body.String())
	}
	if cp.lastActor != adminUserID {
		t.Fatalf("save actor = %q, want %q", cp.lastActor, adminUserID)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode PUT: %v", err)
	}
	if got.Revision != 1 || got.Policy.Enabled || !got.Policy.DailyCheckinEnabled || got.Policy.SignupBonusMicrocredits != 500 || got.Policy.CheckinBonusMicrocredits != 50 {
		t.Fatalf("PUT payload = %+v", got)
	}

	// POST reset with matching revision restores defaults; stale revision returns 409.
	if rec := serve(h, adminRequest(http.MethodPost, "/billing/admin/credit-policy/reset", `{"expected_revision":0}`)); rec.Code != http.StatusConflict {
		t.Fatalf("POST reset stale status = %d, want 409", rec.Code)
	}
	rec = serve(h, adminRequest(http.MethodPost, "/billing/admin/credit-policy/reset", `{"expected_revision":1}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST reset status = %d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode reset: %v", err)
	}
	if got.Revision != 2 || !got.Policy.Enabled || got.Policy.SignupBonusMicrocredits != 0 || got.Policy.CheckinBonusMicrocredits != 0 || got.Policy.DailyCheckinEnabled {
		t.Fatalf("reset payload = %+v", got)
	}

	// POST reset with empty body parses expected_revision=0 (conflicts at rev 2 instead of 400).
	if rec := serve(h, adminRequest(http.MethodPost, "/billing/admin/credit-policy/reset", "")); rec.Code != http.StatusConflict {
		t.Fatalf("POST reset empty body status = %d, want 409 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestBillingHTTP_CreditPolicyNilPortReturns503AndModuleWorks(t *testing.T) {
	// Nil CreditPolicy port keeps handler mountable and serves 503 after admin auth.
	nilHandler := newCreditPolicyHandler(t, nil)
	if rec := serve(nilHandler, httptest.NewRequest(http.MethodGet, "/billing/admin/credit-policy", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous nil-port GET status = %d, want 403", rec.Code)
	}
	if rec := serve(nilHandler, adminRequest(http.MethodGet, "/billing/admin/credit-policy", "")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("admin nil-port GET status = %d, want 503", rec.Code)
	}
	if rec := serve(nilHandler, adminRequest(http.MethodPut, "/billing/admin/credit-policy", `{}`)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("admin nil-port PUT status = %d, want 503", rec.Code)
	}
	if rec := serve(nilHandler, adminRequest(http.MethodPost, "/billing/admin/credit-policy/reset", "")); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("admin nil-port reset status = %d, want 503", rec.Code)
	}

	// Real billing.Module with nil CreditPolicyStore serves safe default 0/0 via HTTP and 503 on write.
	deps, _ := contracttest.NewDeps()
	module, err := billing.New(deps)
	if err != nil {
		t.Fatalf("billing.New: %v", err)
	}
	modHandler := newCreditPolicyHandler(t, module)
	rec := serve(modHandler, adminRequest(http.MethodGet, "/billing/admin/credit-policy", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"signup_bonus_microcredits":0`) {
		t.Fatalf("module GET status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := serve(modHandler, adminRequest(http.MethodPut, "/billing/admin/credit-policy",
		`{"policy":{"signup_bonus_microcredits":100,"enabled":true},"expected_revision":0}`)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("module PUT nil store status=%d, want 503 body=%s", rec.Code, rec.Body.String())
	}

	// ErrRetryNotAllowed maps to 409 Conflict.
	rw := httptest.NewRecorder()
	writeClassified(rw, api.ErrRetryNotAllowed)
	if rw.Code != http.StatusConflict {
		t.Fatalf("ErrRetryNotAllowed status = %d, want 409", rw.Code)
	}
}
