// Package http is the HTTP surface of the payment capability. It projects
// api.Pay onto the provider callback and the reconciliation CSV export and
// maps classified errors onto statuses; it owns no business rule of its own.
//
// The legacy wire paths are preserved: the provider callback is POST
// /billing/pay/notify and the administrator reconciliation export is GET
// /billing/recon/export. Assembly mounts these exact patterns; the capability
// itself owns the accounting behind them.
package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/errclass"
)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Pay api.Pay
	// UserID resolves the authenticated caller from the request. It is retained
	// for parity with the other capability surfaces; the callback itself is
	// signed by the provider, not by a session.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator session and returns its account
	// id. It is required for the reconciliation export; a request field can
	// never name the administrator actor.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the payment endpoints.
type Handler struct {
	pay        api.Pay
	userID     func(*http.Request) (string, bool)
	adminActor func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Pay == nil {
		return nil, errors.New("payment/http: Deps.Pay is required")
	}
	if deps.AdminActor == nil {
		return nil, errors.New("payment/http: Deps.AdminActor is required")
	}
	return &Handler{
		pay:        deps.Pay,
		userID:     deps.UserID,
		adminActor: deps.AdminActor,
	}, nil
}

// ServeHTTP routes the payment endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/billing/pay/notify":
		h.notify(w, r)
	case "/billing/recon/export":
		h.export(w, r)
	default:
		writeError(w, http.StatusNotFound, "payment.route", "unknown payment route")
	}
}

// notify accepts one provider callback. The raw body is forwarded untouched so
// the gateway adapter can verify the signature over the exact bytes.
func (h *Handler) notify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, api.MaxNotifyBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "payment.body", "unreadable request body")
		return
	}
	if len(raw) > api.MaxNotifyBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "payment.body", "notification body is too large")
		return
	}
	order, err := h.pay.HandleNotify(r.Context(), api.Notification{
		Provider:        r.Header.Get("X-Pay-Provider"),
		EventID:         r.Header.Get("X-Pay-Event"),
		Signature:       r.Header.Get("X-Pay-Signature"),
		ProviderOrderID: r.URL.Query().Get("provider_order_id"),
		Raw:             raw,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &order)
}

// export streams the reconciliation CSV of one day. It is an administrator
// read: both an anonymous request and a signed-in non-admin are refused.
func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	day := strings.TrimSpace(r.URL.Query().Get("day"))
	if day == "" {
		writeError(w, http.StatusBadRequest, "payment.day", "day is required")
		return
	}
	body, err := h.pay.ExportCSV(r.Context(), day)
	if err != nil {
		writeClassified(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="reconciliation-`+day+`.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// requireAdmin resolves the live administrator actor. Any failure, including
// an empty actor, is a refusal: the actor can only come from the injected
// resolver, never from a header or a body field.
func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, err := h.adminActor(r)
	actor = strings.TrimSpace(actor)
	if err != nil || actor == "" {
		writeError(w, http.StatusForbidden, "payment.forbidden", "administrator authorization is required")
		return "", false
	}
	return actor, true
}

// writeClassified maps a classified error onto its status code.
func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidRequest), errors.Is(err, api.ErrSignatureInvalid):
		writeError(w, http.StatusBadRequest, errclass.Code(err), "payment request rejected")
	case errors.Is(err, api.ErrIllegalTransition):
		writeError(w, http.StatusConflict, errclass.Code(err), "payment state conflict")
	case errors.Is(err, api.ErrNotFound):
		writeError(w, http.StatusNotFound, errclass.Code(err), "payment object not found")
	case errors.Is(err, api.ErrLimitExceeded):
		writeError(w, http.StatusTooManyRequests, errclass.Code(err), "payment limit reached")
	case errors.Is(err, api.ErrStoreUnavailable):
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "payment store unavailable")
	default:
		writeError(w, errclass.ClassOf(err).HTTPStatus(), errclass.Code(err), "payment request failed")
	}
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "payment.method", "method not allowed")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
