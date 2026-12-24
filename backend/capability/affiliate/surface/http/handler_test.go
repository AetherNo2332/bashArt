package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/affiliate/api"
)

type fakeSurface struct {
	bindPromoter string
	bindCode     string
	bindUser     string
	bindErr      error
	settings     api.Settings
	settingsErr  error
	page         api.CommissionPage
	pageErr      error
	lastQuery    api.CommissionQuery

	overview    api.ReferralOverview
	overviewErr error
	invitees    api.ReferralInviteePage
	inviteesErr error
	own         api.CommissionPage
	ownErr      error
	lastInvitee api.ReferralInviteeQuery
	lastOwn     api.CommissionQuery
	lastUser    string

	adminSummary  api.AdminPromoterSummary
	adminErr      error
	adminLastUser string

	eligibility  api.EligibilityView
	eligibilityErr error
	bonusStatus  api.BonusStatus
	bonusStatusErr error
	checkin      api.CheckinGrant
	checkinErr   error
	bonusPolicy  api.BonusPolicy
	bonusPolicyErr error
	savedPolicy  api.BonusPolicy
	savedRevision int64
	lastActor    string
}

func (f *fakeSurface) Bind(_ context.Context, req api.BindRequest) (string, error) {
	f.bindCode = req.Code
	f.bindUser = req.ReferredUserID
	return f.bindPromoter, f.bindErr
}

func (f *fakeSurface) Settings(_ context.Context) (api.Settings, error) {
	return f.settings, f.settingsErr
}

func (f *fakeSurface) ListCommissions(_ context.Context, query api.CommissionQuery) (api.CommissionPage, error) {
	f.lastQuery = query
	return f.page, f.pageErr
}

func (f *fakeSurface) Overview(_ context.Context, userID string) (api.ReferralOverview, error) {
	f.lastUser = userID
	return f.overview, f.overviewErr
}

func (f *fakeSurface) Invitees(_ context.Context, userID string, query api.ReferralInviteeQuery) (api.ReferralInviteePage, error) {
	f.lastUser = userID
	f.lastInvitee = query
	return f.invitees, f.inviteesErr
}

func (f *fakeSurface) OwnCommissions(_ context.Context, userID string, query api.CommissionQuery) (api.CommissionPage, error) {
	f.lastUser = userID
	f.lastOwn = query
	return f.own, f.ownErr
}

func (f *fakeSurface) AdminPromoter(_ context.Context, userID string) (api.AdminPromoterSummary, error) {
	f.adminLastUser = userID
	return f.adminSummary, f.adminErr
}

func (f *fakeSurface) Eligibility(_ context.Context, _ string) (api.EligibilityView, error) {
	return f.eligibility, f.eligibilityErr
}

func (f *fakeSurface) BonusStatus(_ context.Context, _ string) (api.BonusStatus, error) {
	return f.bonusStatus, f.bonusStatusErr
}

func (f *fakeSurface) Checkin(_ context.Context, _ string) (api.CheckinGrant, error) {
	return f.checkin, f.checkinErr
}

func (f *fakeSurface) GetBonusPolicy(_ context.Context) (api.BonusPolicy, error) {
	return f.bonusPolicy, f.bonusPolicyErr
}

func (f *fakeSurface) SaveBonusPolicy(_ context.Context, actorID string, policy api.BonusPolicy, _ int64) (int64, error) {
	f.lastActor = actorID
	f.savedPolicy = policy
	return f.savedRevision, f.bonusPolicyErr
}

func (f *fakeSurface) ResetBonusPolicy(_ context.Context, actorID string, _ int64) (int64, error) {
	f.lastActor = actorID
	return f.savedRevision, f.bonusPolicyErr
}

func newHandler(t *testing.T, fake *fakeSurface, caller string, admin bool) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Binder:        fake,
		Settings:      fake,
		Commissions:   fake,
		Overview:      fake,
		AdminPromoter: fake,
		Eligibility:   fake,
		Bonus:         fake,
		BonusAdmin:    fake,
		UserID: func(*http.Request) (string, bool) {
			if caller == "" {
				return "", false
			}
			return caller, true
		},
		AdminActor: func(*http.Request) (string, error) {
			if !admin {
				return "", errors.New("not an administrator")
			}
			return "admin-1", nil
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return handler
}

func TestBindUsesSessionCallerAndReturnsPromoter(t *testing.T) {
	fake := &fakeSurface{bindPromoter: "promoter-1"}
	handler := newHandler(t, fake, "u1", false)
	req := httptest.NewRequest(http.MethodPost, "/affiliate/bind", strings.NewReader(`{"code":" PROMO "}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"promoter_user_id":"promoter-1"`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.bindCode != " PROMO " || fake.bindUser != "u1" {
		t.Fatalf("bind got code=%q user=%q", fake.bindCode, fake.bindUser)
	}
}

func TestBindRequiresAuthAndRejectsUnknownField(t *testing.T) {
	fake := &fakeSurface{}
	handler := newHandler(t, fake, "", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/bind", strings.NewReader(`{"code":"promo"}`)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	handler = newHandler(t, &fakeSurface{}, "u1", false)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/bind", strings.NewReader(`{"code":"promo","referred_user_id":"u2"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", rec.Code)
	}
}

func TestBindRejectsTrailingAndMalformedBody(t *testing.T) {
	for _, body := range []string{
		`{"code":"promo"} {}`,
		"{",
		`{"code":"promo"}`,
	} {
		handler := newHandler(t, &fakeSurface{}, "u1", false)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/bind", strings.NewReader(body)))
		if body == `{"code":"promo"}` {
			if rec.Code != http.StatusOK {
				t.Fatalf("well-formed body status = %d, want 200", rec.Code)
			}
			continue
		}
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q status = %d, want 400", body, rec.Code)
		}
	}
}

func TestBindMapsNotFoundAndInvalid(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{api.ErrNotFound, http.StatusNotFound},
		{api.ErrInvalidRequest, http.StatusBadRequest},
		{api.ErrStoreUnavailable, http.StatusServiceUnavailable},
	} {
		handler := newHandler(t, &fakeSurface{bindErr: tc.err}, "u1", false)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/bind", strings.NewReader(`{"code":"promo"}`)))
		if rec.Code != tc.want {
			t.Fatalf("err %v status = %d, want %d", tc.err, rec.Code, tc.want)
		}
	}
}

func TestSettingsEndpoint(t *testing.T) {
	fake := &fakeSurface{settings: api.Settings{Enabled: true, Mode: api.ModeAll, RateBPS: 1000}}
	handler := newHandler(t, fake, "", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/settings", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rate_bps":1000`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminCommissionsRequiresAdminAndPages(t *testing.T) {
	fake := &fakeSurface{page: api.CommissionPage{Total: 3, Page: 2, PageSize: 1}}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/commissions", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}

	handler = newHandler(t, fake, "admin-1", true)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/commissions?page=2&page_size=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status = %d body=%s", rec.Code, rec.Body.String())
	}
	if fake.lastQuery.Page != 2 || fake.lastQuery.PageSize != 1 {
		t.Fatalf("query = %+v, want page=2 size=1", fake.lastQuery)
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/commissions?page_size=999", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad page_size status = %d, want 400", rec.Code)
	}
}

func TestOverviewUsesSessionCaller(t *testing.T) {
	fake := &fakeSurface{overview: api.ReferralOverview{
		Code: "promo", RateBPS: 1000,
		Stats: api.ReferralStats{ReferredCount: 2, PaidInviteeCount: 1, CommissionCount: 1},
	}}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/overview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.lastUser != "u1" {
		t.Fatalf("overview user = %q, want u1", fake.lastUser)
	}
	if !strings.Contains(rec.Body.String(), `"code":"promo"`) || !strings.Contains(rec.Body.String(), `"referred_count":2`) {
		t.Fatalf("overview body = %s", rec.Body.String())
	}
}

func TestOverviewRequiresAuth(t *testing.T) {
	handler := newHandler(t, &fakeSurface{}, "", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/overview", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
}

func TestInviteesPagesAndForwardsCaller(t *testing.T) {
	fake := &fakeSurface{invitees: api.ReferralInviteePage{Total: 3, Page: 2, PageSize: 1}}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/invitees?page=2&page_size=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.lastUser != "u1" || fake.lastInvitee.Page != 2 || fake.lastInvitee.PageSize != 1 {
		t.Fatalf("invitees = user=%q query=%+v, want u1 page=2 size=1", fake.lastUser, fake.lastInvitee)
	}

	handler = newHandler(t, fake, "u1", false)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/invitees?page_size=999", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad page_size status = %d, want 400", rec.Code)
	}
}

func TestOwnCommissionsRequiresAuthAndPages(t *testing.T) {
	fake := &fakeSurface{own: api.CommissionPage{Total: 3, Page: 2, PageSize: 1}}
	handler := newHandler(t, fake, "", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/commissions", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}

	handler = newHandler(t, fake, "u1", false)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/commissions?page=2&page_size=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.lastUser != "u1" || fake.lastOwn.Page != 2 || fake.lastOwn.PageSize != 1 {
		t.Fatalf("own commissions = user=%q query=%+v", fake.lastUser, fake.lastOwn)
	}
}

func TestUserReadsMapStoreUnavailable(t *testing.T) {
	routes := []string{"/affiliate/overview", "/affiliate/invitees", "/affiliate/commissions"}
	for _, route := range routes {
		fake := &fakeSurface{overviewErr: api.ErrStoreUnavailable, inviteesErr: api.ErrStoreUnavailable, ownErr: api.ErrStoreUnavailable}
		handler := newHandler(t, fake, "u1", false)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 503", route, rec.Code)
		}
	}
}

func TestAdminPromoterRouteRequiresAdminAndForwardsSingleUserID(t *testing.T) {
	fake := &fakeSurface{adminSummary: api.AdminPromoterSummary{
		UserID: "p1", Code: "promo", RateBPS: 1500, Enabled: true, Mode: api.ModeAll,
	}}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/promoters/p1", nil))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"affiliate.forbidden"`) {
		t.Fatalf("non-admin status=%d body=%s", rec.Code, rec.Body.String())
	}

	handler = newHandler(t, fake, "admin-1", true)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/promoters/p1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status=%d body=%s", rec.Code, rec.Body.String())
	}
	if fake.adminLastUser != "p1" {
		t.Fatalf("forwarded user = %q, want p1", fake.adminLastUser)
	}
	body := rec.Body.String()
	for _, fragment := range []string{`"user_id":"p1"`, `"code":"promo"`, `"rate_bps":1500`, `"enabled":true`, `"stats":{`} {
		if !strings.Contains(body, fragment) {
			t.Fatalf("body %s missing %s", body, fragment)
		}
	}
}

func TestAdminPromoterRouteRejectsExtraSegmentsAndNonGET(t *testing.T) {
	handler := newHandler(t, &fakeSurface{}, "admin-1", true)
	for _, path := range []string{
		"/affiliate/admin/promoters/",
		"/affiliate/admin/promoters/p1/extra",
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/admin/promoters/p1", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}
}

func TestAdminPromoterRouteMapsStoreUnavailable(t *testing.T) {
	fake := &fakeSurface{adminErr: api.ErrStoreUnavailable}
	handler := newHandler(t, fake, "admin-1", true)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/promoters/p1", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestNewRequiresAdminPromoter(t *testing.T) {
	_, err := New(Deps{
		Binder: &fakeSurface{}, Settings: &fakeSurface{}, Commissions: &fakeSurface{}, Overview: &fakeSurface{},
		Eligibility: &fakeSurface{}, Bonus: &fakeSurface{}, BonusAdmin: &fakeSurface{},
		UserID: func(*http.Request) (string, bool) { return "u1", true },
		AdminActor: func(*http.Request) (string, error) {
			return "admin-1", nil
		},
	})
	if err == nil {
		t.Fatal("New accepted a nil AdminPromoter")
	}
}

func TestEligibilityEndpoint(t *testing.T) {
	fake := &fakeSurface{eligibility: api.EligibilityView{Available: true, Enabled: true, Mode: api.ModeAll, RateBPS: 1000}}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/eligibility", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"available":true`) {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	handler = newHandler(t, &fakeSurface{}, "", false)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/eligibility", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
}

func TestBonusStatusAndCheckin(t *testing.T) {
	fake := &fakeSurface{
		bonusStatus: api.BonusStatus{SignupGranted: true, CheckinToday: false, CheckinClaimed: true},
		checkin:     api.CheckinGrant{Granted: true, CheckinDate: "2026-12-24"},
	}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/bonus", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"signup_granted":true`) {
		t.Fatalf("bonus status status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/checkin", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"granted":true`) {
		t.Fatalf("checkin status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestAdminPolicyRequiresAdminAndRoundTrips(t *testing.T) {
	fake := &fakeSurface{bonusPolicy: api.BonusPolicy{SignupBonusMicrocredits: 100, CheckinBonusMicrocredits: 20, Revision: 3}, savedRevision: 4}
	handler := newHandler(t, fake, "u1", false)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/policy", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin status = %d, want 403", rec.Code)
	}

	handler = newHandler(t, fake, "admin-1", true)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/affiliate/admin/policy", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"revision":3`) {
		t.Fatalf("admin policy GET status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/affiliate/admin/policy",
		strings.NewReader(`{"policy":{"signup_bonus_microcredits":120,"checkin_bonus_microcredits":30},"expected_revision":3}`)))
	if rec.Code != http.StatusOK || fake.lastActor != "admin-1" {
		t.Fatalf("PUT status=%d body=%s actor=%q", rec.Code, rec.Body.String(), fake.lastActor)
	}
	if fake.savedPolicy.SignupBonusMicrocredits != 120 || fake.savedPolicy.CheckinBonusMicrocredits != 30 {
		t.Fatalf("saved policy = %+v", fake.savedPolicy)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/affiliate/admin/policy/reset", strings.NewReader(`{"expected_revision":4}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("reset status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestForbiddenMapsTo403(t *testing.T) {
	for _, route := range []string{"/affiliate/overview", "/affiliate/invitees", "/affiliate/commissions"} {
		fake := &fakeSurface{overviewErr: api.ErrForbidden, inviteesErr: api.ErrForbidden, ownErr: api.ErrForbidden}
		handler := newHandler(t, fake, "u1", false)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, route, nil))
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"affiliate.forbidden"`) {
			t.Fatalf("%s status=%d body=%s, want 403 affiliate.forbidden", route, rec.Code, rec.Body.String())
		}
	}
}
