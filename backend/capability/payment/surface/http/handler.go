// Package http is the HTTP surface of the payment capability: the provider
// callback, the administrator read routes (orders, reconciliation runs and
// items), the administrator export routes (orders, reconciliation runs,
// reconciliation items and the legacy daily reconciliation export), the
// administrator write routes (manual reconciliation, order query, order close)
// and their error mapping. It owns no business rule of its own.
//
// Canonical routes:
//
//	POST /payment/notify
//	GET  /payment/admin/orders
//	GET  /payment/admin/orders/export.csv
//	POST /payment/admin/orders/{id}/query
//	POST /payment/admin/orders/{id}/close
//	GET  /payment/admin/reconciliations
//	POST /payment/admin/reconciliations
//	GET  /payment/admin/reconciliations/{run_id}/items
//	GET  /payment/admin/reconciliations/{run_id}/items/export.csv
//	GET  /payment/admin/reconciliations/export.csv
//	GET  /payment/admin/reconciliations/export?day=YYYY-MM-DD
//
// Assembly mounts the /payment/ prefix; the handler dispatches within it.
package http

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/payment/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

// maxAdminWriteBodyBytes bounds the JSON body of an administrator write. The
// only body the write routes accept is one business day.
const maxAdminWriteBodyBytes = 1 << 10

// Deps is the surface's complete dependency statement.
type Deps struct {
	Pay api.Pay
	// Admin is the administrator read model. Every /payment/admin/* GET route
	// requires it; New refuses a nil port.
	Admin api.AdminRead
	// AdminWrite is the audited administrator write axis: the manual
	// reconciliation, the order query and the order close. New refuses a nil
	// port, so a write route can never be mounted without its audited
	// implementation.
	AdminWrite api.AdminWrite
	// AdminExport is the unbounded CSV export axis (orders, runs, items). New
	// refuses a nil port so an export route cannot be mounted without it.
	AdminExport api.AdminExport
	// UserID resolves the authenticated caller from the request. It is retained
	// for parity with the other capability surfaces; the callback itself is
	// signed by the provider, not by a session.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator session and returns its account
	// id. It is required for every admin route; a request field can never name
	// the administrator actor.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the payment endpoints.
type Handler struct {
	pay         api.Pay
	admin       api.AdminRead
	adminWrite  api.AdminWrite
	adminExport api.AdminExport
	userID      func(*http.Request) (string, bool)
	adminActor  func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Pay == nil {
		return nil, errors.New("payment/http: Deps.Pay is required")
	}
	if deps.Admin == nil {
		return nil, errors.New("payment/http: Deps.Admin is required")
	}
	if deps.AdminWrite == nil {
		return nil, errors.New("payment/http: Deps.AdminWrite is required")
	}
	if deps.AdminExport == nil {
		return nil, errors.New("payment/http: Deps.AdminExport is required")
	}
	if deps.AdminActor == nil {
		return nil, errors.New("payment/http: Deps.AdminActor is required")
	}
	return &Handler{
		pay:         deps.Pay,
		admin:       deps.Admin,
		adminWrite:  deps.AdminWrite,
		adminExport: deps.AdminExport,
		userID:      deps.UserID,
		adminActor:  deps.AdminActor,
	}, nil
}

// ServeHTTP routes the payment endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/payment/notify":
		h.notify(w, r)
		return
	case "/payment/admin/orders":
		h.listOrders(w, r)
		return
	case "/payment/admin/orders/export.csv":
		h.exportOrders(w, r)
		return
	case "/payment/admin/reconciliations":
		h.reconciliations(w, r)
		return
	case "/payment/admin/reconciliations/export.csv":
		h.exportReconciliations(w, r)
		return
	case "/payment/admin/reconciliations/export":
		h.export(w, r)
		return
	}
	if orderID, action, ok := orderActionPath(r.URL.Path); ok {
		switch action {
		case orderActionQuery:
			h.queryOrder(w, r, orderID)
		default:
			h.closeOrder(w, r, orderID)
		}
		return
	}
	if runID, export, ok := reconciliationItemPath(r.URL.Path); ok {
		if export {
			h.exportReconciliationItems(w, r, runID)
		} else {
			h.listItems(w, r, runID)
		}
		return
	}
	writeError(w, http.StatusNotFound, "payment.route", "unknown payment route")
}

// The two administrator order actions carried by the path.
const (
	orderActionQuery = "query"
	orderActionClose = "close"
)

// orderActionPath extracts {id} and the action segment of
// /payment/admin/orders/{id}/{query|close}. An empty segment, an extra segment
// or an unknown action is not this route.
func orderActionPath(path string) (orderID, action string, ok bool) {
	const prefix = "/payment/admin/orders/"
	if !strings.HasPrefix(path, prefix) {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) != 2 || parts[0] == "" || strings.Contains(parts[0], "/") {
		return "", "", false
	}
	switch parts[1] {
	case orderActionQuery, orderActionClose:
		return parts[0], parts[1], true
	default:
		return "", "", false
	}
}

// reconciliationItemPath extracts {run_id} and whether the route is the CSV
// export from /payment/admin/reconciliations/{run_id}/items[/export.csv]. A
// run id is one non-empty path segment; a quote, backslash or control
// character is refused here so the id can never reach a response header.
func reconciliationItemPath(path string) (runID string, export bool, ok bool) {
	const prefix = "/payment/admin/reconciliations/"
	if !strings.HasPrefix(path, prefix) {
		return "", false, false
	}
	rest := strings.TrimPrefix(path, prefix)
	switch {
	case strings.HasSuffix(rest, "/items/export.csv"):
		runID, export = strings.TrimSuffix(rest, "/items/export.csv"), true
	case strings.HasSuffix(rest, "/items"):
		runID = strings.TrimSuffix(rest, "/items")
	default:
		return "", false, false
	}
	if runID == "" || strings.ContainsAny(runID, "/\"\\") || hasControl(runID) {
		return "", false, false
	}
	return runID, export, true
}

// hasControl reports whether a path segment carries a control character.
func hasControl(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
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

// listOrders serves GET /payment/admin/orders.
func (h *Handler) listOrders(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	page, ok := queryInt(w, query.Get("page"), "page")
	if !ok {
		return
	}
	pageSize, ok := queryInt(w, query.Get("page_size"), "page_size")
	if !ok {
		return
	}
	pageResult, err := h.admin.ListOrders(r.Context(), api.OrderQuery{
		Status:    query.Get("status"),
		Keyword:   query.Get("keyword"),
		Provider:  query.Get("provider"),
		TimeField: query.Get("time_field"),
		From:      query.Get("from"),
		To:        query.Get("to"),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResult)
}

// reconciliations serves /payment/admin/reconciliations: GET lists the stored
// runs, POST runs the audited manual reconciliation of one day.
func (h *Handler) reconciliations(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.listReconciliations(w, r)
	case http.MethodPost:
		h.runReconciliation(w, r, actor)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

// listReconciliations serves GET /payment/admin/reconciliations.
func (h *Handler) listReconciliations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	page, ok := queryInt(w, query.Get("page"), "page")
	if !ok {
		return
	}
	pageSize, ok := queryInt(w, query.Get("page_size"), "page_size")
	if !ok {
		return
	}
	pageResult, err := h.admin.ListReconciliations(r.Context(), api.ReconciliationQuery{
		Status:   query.Get("status"),
		From:     query.Get("from"),
		To:       query.Get("to"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResult)
}

// listItems serves GET /payment/admin/reconciliations/{run_id}/items.
func (h *Handler) listItems(w http.ResponseWriter, r *http.Request, runID string) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	page, ok := queryInt(w, query.Get("page"), "page")
	if !ok {
		return
	}
	pageSize, ok := queryInt(w, query.Get("page_size"), "page_size")
	if !ok {
		return
	}
	pageResult, err := h.admin.ListReconciliationItems(r.Context(), api.ReconciliationItemQuery{
		RunID:    runID,
		Result:   query.Get("result"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pageResult)
}

// runReconciliation serves POST /payment/admin/reconciliations. The body names
// the business day only: the actor comes from the live session, never from the
// request.
func (h *Handler) runReconciliation(w http.ResponseWriter, r *http.Request, actor string) {
	day, ok := decodeDayBody(w, r)
	if !ok {
		return
	}
	report, err := h.adminWrite.RunReconciliation(r.Context(), actor, day)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &report)
}

// queryOrder serves POST /payment/admin/orders/{id}/query.
func (h *Handler) queryOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	order, err := h.adminWrite.QueryOrder(r.Context(), actor, orderID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &order)
}

// closeOrder serves POST /payment/admin/orders/{id}/close.
func (h *Handler) closeOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	order, err := h.adminWrite.CloseOrder(r.Context(), actor, orderID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &order)
}

// dayBody is the whole request body of the manual reconciliation.
type dayBody struct {
	Day string `json:"day"`
}

// decodeDayBody reads the one business day of a manual reconciliation. An
// unreadable, oversized, non-JSON, unknown-field or second-value body is
// refused here; the day's calendar shape is the capability's own check, so a
// syntactically fine but impossible day still reaches ValidateDay.
func decodeDayBody(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body dayBody
	if err := httpx.DecodeJSON(w, r, &body, maxAdminWriteBodyBytes); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "payment.body", "body must carry exactly one JSON value")
		} else {
			writeError(w, http.StatusBadRequest, "payment.body", `body must be JSON {"day":"YYYY-MM-DD"}`)
		}
		return "", false
	}
	day := strings.TrimSpace(body.Day)
	if day == "" {
		writeError(w, http.StatusBadRequest, "payment.body", "day is required")
		return "", false
	}
	return day, true
}

// queryInt parses one optional integer query parameter; absent means 0 (the
// capability applies the default and rejects out-of-range values).
func queryInt(w http.ResponseWriter, raw, name string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "payment.query", name+" must be an integer")
		return 0, false
	}
	return value, true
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
	writeCSV(w, "reconciliation-"+day+".csv", body)
}

// exportOrders streams the matching payment orders as CSV. Filters mirror the
// paged order list; page/page_size are ignored and the row bound is the
// capability's MaxExportRows.
func (h *Handler) exportOrders(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	body, err := h.adminExport.ExportOrdersCSV(r.Context(), api.OrderQuery{
		Status:    query.Get("status"),
		Keyword:   query.Get("keyword"),
		Provider:  query.Get("provider"),
		TimeField: query.Get("time_field"),
		From:      query.Get("from"),
		To:        query.Get("to"),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeCSV(w, "payment-orders.csv", body)
}

// exportReconciliations streams the matching reconciliation runs as CSV. The
// dedicated .csv path keeps the legacy /reconciliations/export?day= route
// (which recomputes one day) distinct from the stored-run export.
func (h *Handler) exportReconciliations(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	body, err := h.adminExport.ExportReconciliationsCSV(r.Context(), api.ReconciliationQuery{
		Status: query.Get("status"),
		From:   query.Get("from"),
		To:     query.Get("to"),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeCSV(w, "payment-reconciliations.csv", body)
}

// exportReconciliationItems streams the item rows of one reconciliation run as
// CSV. run_id comes from the path; result is an exact kind filter. An unknown
// run is 404 and a run not in the done state is 409, both through the
// capability's classified errors.
func (h *Handler) exportReconciliationItems(w http.ResponseWriter, r *http.Request, runID string) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	query := r.URL.Query()
	body, err := h.adminExport.ExportReconciliationItemsCSV(r.Context(), api.ReconciliationItemQuery{
		RunID:  runID,
		Result: query.Get("result"),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeCSV(w, "payment-reconciliation-items-"+runID+".csv", body)
}

// writeCSV frames one CSV response with the header set shared by every payment
// export: no caching, no content sniffing, an attachment disposition with the
// caller's file name and the CSV content type.
func writeCSV(w http.ResponseWriter, filename string, body []byte) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	httpx.WriteCSV(w, filename, body)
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
	case errors.Is(err, api.ErrGatewayUnavailable):
		// A provider that cannot be asked is a bad gateway, not a broken payment
		// service: the caller may retry once the channel answers, and nothing was
		// charged or closed meanwhile.
		writeError(w, http.StatusBadGateway, errclass.Code(err), "payment provider unavailable")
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
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
