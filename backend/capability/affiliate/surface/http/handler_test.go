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

func newHandler(t *testing.T, fake *fakeSurface, caller string, admin bool) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Binder:      fake,
		Settings:    fake,
		Commissions: fake,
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