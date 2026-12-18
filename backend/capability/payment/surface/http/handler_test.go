package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bashart/backend/capability/payment/api"
)

// fakePay is the narrow Pay seam the handler projects onto HTTP. It records
// the callback it received and returns the scripted order/report/CSV.
type fakePay struct {
	order    api.PaymentOrder
	report   api.ReconcileReport
	csv      []byte
	notify   api.Notification
	notifyErr error
	exportErr error
}

func (f *fakePay) CreateOrder(_ context.Context, _, _, _ string) (api.PaymentOrder, error) {
	return f.order, nil
}

func (f *fakePay) HandleNotify(_ context.Context, notification api.Notification) (api.PaymentOrder, error) {
	f.notify = notification
	return f.order, f.notifyErr
}

func (f *fakePay) Reconcile(_ context.Context, _ string) (api.ReconcileReport, error) {
	return f.report, nil
}

func (f *fakePay) ExportCSV(_ context.Context, _ string) ([]byte, error) {
	return f.csv, f.exportErr
}

func newHandler(t *testing.T, pay api.Pay, adminActor func(*http.Request) (string, error)) *Handler {
	t.Helper()
	handler, err := New(Deps{
		Pay:        pay,
		UserID:     func(*http.Request) (string, bool) { return "u1", true },
		AdminActor: adminActor,
	})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return handler
}

func serve(handler *Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestHTTP_NotifyAcceptsTheRawCallback(t *testing.T) {
	pay := &fakePay{order: api.PaymentOrder{ID: "order-1", Status: "paid"}}
	handler := newHandler(t, pay, func(*http.Request) (string, error) { return "admin-1", nil })

	req := httptest.NewRequest(http.MethodPost, "/billing/pay/notify?provider_order_id=prov-1", strings.NewReader(`{"paid":true}`))
	req.Header.Set("X-Pay-Provider", "testpay")
	req.Header.Set("X-Pay-Event", "evt-1")
	req.Header.Set("X-Pay-Signature", "sig-1")
	rec := serve(handler, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if pay.notify.ProviderOrderID != "prov-1" || pay.notify.EventID != "evt-1" || pay.notify.Signature != "sig-1" {
		t.Fatalf("notify = %+v", pay.notify)
	}
	if !strings.Contains(rec.Body.String(), `"ID":"order-1"`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestHTTP_NotifyRejectsWrongMethodAndOversizeBody(t *testing.T) {
	pay := &fakePay{}
	handler := newHandler(t, pay, func(*http.Request) (string, error) { return "admin-1", nil })

	if rec := serve(handler, httptest.NewRequest(http.MethodGet, "/billing/pay/notify", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}

	oversize := make([]byte, api.MaxNotifyBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/billing/pay/notify", strings.NewReader(string(oversize)))
	if rec := serve(handler, req); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d, want 413", rec.Code)
	}
}

func TestHTTP_NotifyMapsClassifiedErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{"invalid", api.ErrInvalidRequest, http.StatusBadRequest},
		{"signature", api.ErrSignatureInvalid, http.StatusBadRequest},
		{"not found", api.ErrNotFound, http.StatusNotFound},
		{"limit", api.ErrLimitExceeded, http.StatusTooManyRequests},
		{"unavailable", api.ErrStoreUnavailable, http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pay := &fakePay{notifyErr: tc.err}
			handler := newHandler(t, pay, func(*http.Request) (string, error) { return "admin-1", nil })
			req := httptest.NewRequest(http.MethodPost, "/billing/pay/notify?provider_order_id=prov-1", nil)
			rec := serve(handler, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestHTTP_ExportRequiresAdminAndStreamsCSV(t *testing.T) {
	pay := &fakePay{csv: []byte("day,kind,payment_order_id,detail\n2026-12-17,matched,order-1,100 cents\n")}
	anonymous := newHandler(t, pay, func(*http.Request) (string, error) { return "", errors.New("forbidden") })
	if rec := serve(anonymous, httptest.NewRequest(http.MethodGet, "/billing/recon/export?day=2026-12-17", nil)); rec.Code != http.StatusForbidden {
		t.Fatalf("anonymous status = %d, want 403", rec.Code)
	}

	admin := newHandler(t, pay, func(*http.Request) (string, error) { return "admin-1", nil })
	if rec := serve(admin, httptest.NewRequest(http.MethodPost, "/billing/recon/export?day=2026-12-17", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d, want 405", rec.Code)
	}
	if rec := serve(admin, httptest.NewRequest(http.MethodGet, "/billing/recon/export", nil)); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing day status = %d, want 400", rec.Code)
	}

	rec := serve(admin, httptest.NewRequest(http.MethodGet, "/billing/recon/export?day=2026-12-17", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("admin status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("content type = %q", ct)
	}
	if !strings.Contains(rec.Body.String(), "matched,order-1") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}
