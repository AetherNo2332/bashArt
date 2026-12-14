// Package http is the HTTP surface of the billing capability. It projects
// api.Wallet, api.OrderManager and api.Pay onto wire JSON and maps classified
// errors onto statuses; it owns no business rule of its own.
package http

import (
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/errclass"
)

const (
	maxRequestBody = 1 << 20
	maxNotifyBody  = 1 << 20
)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Wallet api.Wallet
	Orders api.OrderManager
	Pay    api.Pay
	// UserID resolves the authenticated caller for self-service account routes.
	// Assembly injects the identity adapter; a nil hook fails closed.
	UserID func(r *http.Request) (string, bool)
	// AdminActor resolves an administrator for credit administration routes.
	AdminActor func(r *http.Request) (string, error)
}

// Handler serves the billing routes.
type Handler struct {
	wallet     api.Wallet
	orders     api.OrderManager
	pay        api.Pay
	userID     func(r *http.Request) (string, bool)
	adminActor func(r *http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Wallet == nil || deps.Orders == nil || deps.Pay == nil {
		return nil, errors.New("billing/http: Deps.Wallet, Deps.Orders and Deps.Pay are required")
	}
	return &Handler{wallet: deps.Wallet, orders: deps.Orders, pay: deps.Pay,
		userID: deps.UserID, adminActor: deps.AdminActor}, nil
}

// ServeHTTP routes the billing endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/billing/ledger":
		h.ledger(w, r)
	case "/billing/orders":
		h.order(w, r)
	case "/billing/pay/notify":
		h.notify(w, r)
	case "/billing/recon/export":
		h.export(w, r)
	case "/billing/account":
		h.account(w, r)
	case "/billing/redeem":
		h.redeem(w, r)
	case "/billing/admin/grant":
		h.adminGrant(w, r)
	case "/billing/admin/redeem-batches":
		h.adminBatches(w, r)
	default:
		writeError(w, http.StatusNotFound, "billing.route", "unknown billing route")
	}
}

func (h *Handler) account(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	userID, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	account, err := h.wallet.Account(r.Context(), userID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}

func (h *Handler) redeem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	userID, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	var body struct {
		Code     string `json:"code"`
		ClientIP string `json:"client_ip"`
	}
	if !decode(w, r, &body) {
		return
	}
	account, err := h.wallet.Redeem(r.Context(), userID, body.Code, body.ClientIP)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}

func (h *Handler) adminGrant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	actor, ok := h.admin(r)
	if !ok {
		writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
		return
	}
	var body struct {
		UserID       string `json:"user_id"`
		Microcredits int64  `json:"microcredits"`
		Memo         string `json:"memo"`
	}
	if !decode(w, r, &body) {
		return
	}
	account, err := h.wallet.AdminGrant(r.Context(), actor, body.UserID, amountOf(body.Microcredits), body.Memo)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, account)
}

func (h *Handler) adminBatches(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	actor, ok := h.admin(r)
	if !ok {
		writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
		return
	}
	var body struct {
		Microcredits int64  `json:"microcredits"`
		Count        int    `json:"count"`
		Note         string `json:"note"`
	}
	if !decode(w, r, &body) {
		return
	}
	batch, err := h.wallet.CreateRedeemBatch(r.Context(), actor, amountOf(body.Microcredits), body.Count, body.Note)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, batch)
}

func (h *Handler) caller(r *http.Request) (string, bool) {
	if h.userID == nil {
		return "", false
	}
	userID, ok := h.userID(r)
	return userID, ok && userID != ""
}

func (h *Handler) admin(r *http.Request) (string, bool) {
	if h.adminActor == nil {
		return "", false
	}
	actor, err := h.adminActor(r)
	return actor, err == nil && actor != ""
}

// ledger pages one user's ledger.
func (h *Handler) ledger(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	params := r.URL.Query()
	userID := strings.TrimSpace(params.Get("user_id"))
	if userID == "" {
		writeError(w, http.StatusBadRequest, "billing.user_id", "user_id is required")
		return
	}
	if userID != "" && userID != caller {
		writeError(w, http.StatusForbidden, "billing.forbidden", "a user may only read their own ledger")
		return
	}
	userID = caller
	limit, offset, err := pagination(params.Get("limit"), params.Get("offset"))
	if err != nil {
		writeClassified(w, err)
		return
	}
	entries, total, err := h.wallet.Ledger(r.Context(), userID, params.Get("entry_type"), limit, offset)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "total": total})
}

// orderRequest is the wire shape of one order command.
type orderRequest struct {
	Action         string `json:"action"`
	OrderID        string `json:"order_id"`
	UserID         string `json:"user_id"`
	Capability     string `json:"capability"`
	IdempotencyKey string `json:"idempotency_key"`
	Microcredits   int64  `json:"microcredits"`
	ProviderReqID  string `json:"provider_req_id"`
	Reason         string `json:"reason"`
	AdminAction    string `json:"admin_action"`
	Note           string `json:"note"`
	ActorUserID    string `json:"actor_user_id"`
}

// order applies one order command.
func (h *Handler) order(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body orderRequest
	if !decode(w, r, &body) {
		return
	}
	amount := amountOf(body.Microcredits)
	var (
		order api.Order
		err   error
	)
	switch body.Action {
	case "reserve":
		caller, ok := h.caller(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
			return
		}
		if strings.TrimSpace(body.UserID) == "" {
			body.UserID = caller
		}
		if body.UserID != caller {
			if _, ok := h.admin(r); !ok {
				writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
				return
			}
		}
		order, err = h.orders.Reserve(r.Context(), api.ReserveRequest{
			UserID:         body.UserID,
			Capability:     body.Capability,
			IdempotencyKey: body.IdempotencyKey,
			Microcredits:   amount,
		})
	case "running":
		if _, ok := h.admin(r); !ok {
			writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
			return
		}
		order, err = h.orders.MarkRunning(r.Context(), body.OrderID, body.ProviderReqID)
	case "settle":
		if _, ok := h.admin(r); !ok {
			writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
			return
		}
		order, err = h.orders.Settle(r.Context(), body.OrderID, amount)
	case "refund":
		actor, ok := h.admin(r)
		if !ok {
			writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
			return
		}
		order, err = h.orders.Refund(r.Context(), body.OrderID, amount, actor, body.Reason)
	case "uncertain":
		if _, ok := h.admin(r); !ok {
			writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
			return
		}
		order, err = h.orders.MarkUncertain(r.Context(), body.OrderID, body.Reason)
	case "resolve":
		actor, ok := h.admin(r)
		if !ok {
			writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
			return
		}
		order, err = h.orders.AdminResolve(r.Context(), actor, body.OrderID, body.AdminAction, amount, body.Note)
	default:
		writeError(w, http.StatusBadRequest, "billing.action", "unknown order action")
		return
	}
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, order)
}

// notify accepts one provider callback. The raw body is forwarded untouched so
// the gateway adapter can verify the signature over the exact bytes.
func (h *Handler) notify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxNotifyBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "billing.body", "unreadable request body")
		return
	}
	if len(raw) > maxNotifyBody {
		writeError(w, http.StatusRequestEntityTooLarge, "billing.body", "notification body is too large")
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
	writeJSON(w, http.StatusOK, order)
}

// export streams the reconciliation CSV of one day.
func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if _, ok := h.admin(r); !ok {
		writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
		return
	}
	day := r.URL.Query().Get("day")
	if day == "" {
		writeError(w, http.StatusBadRequest, "billing.day", "day is required")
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

// decode reads one bounded JSON body and rejects trailing content.
func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "billing.body", "invalid JSON body")
		return false
	}
	if err := decoder.Decode(new(struct{})); err != io.EOF {
		writeError(w, http.StatusBadRequest, "billing.body", "trailing content after JSON body")
		return false
	}
	return true
}

// pagination parses the two page parameters.
func pagination(rawLimit, rawOffset string) (int, int, error) {
	limit := 0
	if rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil {
			return 0, 0, api.ErrInvalidRequest
		}
		limit = parsed
	}
	offset := 0
	if rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil {
			return 0, 0, api.ErrInvalidRequest
		}
		offset = parsed
	}
	return limit, offset, nil
}

// writeClassified maps a classified error onto its status code.
func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidRequest), errors.Is(err, api.ErrSignatureInvalid):
		writeError(w, http.StatusBadRequest, errclass.Code(err), "billing request rejected")
	case errors.Is(err, api.ErrInsufficientCredits):
		writeError(w, http.StatusPaymentRequired, errclass.Code(err), "insufficient credits")
	case errors.Is(err, api.ErrRefundExceeds), errors.Is(err, api.ErrIllegalTransition):
		writeError(w, http.StatusConflict, errclass.Code(err), "billing state conflict")
	case errors.Is(err, api.ErrNotFound):
		writeError(w, http.StatusNotFound, errclass.Code(err), "billing object not found")
	case errors.Is(err, api.ErrLimitExceeded):
		writeError(w, http.StatusTooManyRequests, errclass.Code(err), "billing limit reached")
	case errors.Is(err, api.ErrStoreUnavailable):
		writeError(w, http.StatusServiceUnavailable, "billing.unavailable", "billing store unavailable")
	default:
		writeError(w, errclass.ClassOf(err).HTTPStatus(), errclass.Code(err), "billing request failed")
	}
}

// amountOf converts a wire integer into the capability money type.
func amountOf(value int64) big.Int {
	var amount big.Int
	amount.SetInt64(value)
	return amount
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "billing.method", "method not allowed")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
