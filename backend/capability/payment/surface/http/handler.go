// Package http is the HTTP surface of the payment capability: the provider
// callback, the administrator read routes (orders, reconciliation runs, items
// and the product catalogue), the administrator export routes (orders,
// reconciliation runs, reconciliation items), the administrator write routes
// (manual reconciliation, order query, order close), the channel configuration
// management routes (catalog, masked config, enable, probe), the singleton
// settings routes, the product write routes and their error mapping. It owns
// no business rule of its own.
//
// Canonical routes:
//
//	POST /payment/notify
//	GET  /payment/admin/orders
//	GET  /payment/admin/orders/export.csv
//	POST /payment/admin/orders/{id}/query
//	POST /payment/admin/orders/{id}/close
//	POST /payment/admin/orders/{id}/refund
//	GET  /payment/admin/reconciliations
//	POST /payment/admin/reconciliations
//	GET  /payment/admin/reconciliations/{run_id}/items
//	GET  /payment/admin/reconciliations/{run_id}/items/export.csv
//	GET  /payment/admin/reconciliations/export.csv
//	GET  /payment/admin/channels/catalog
//	GET  /payment/admin/channels
//	GET  /payment/admin/channels/{id}
//	PUT  /payment/admin/channels/{id}/config
//	POST /payment/admin/channels/{id}/enable
//	POST /payment/admin/channels/{id}/probe
//	GET  /payment/admin/settings
//	PUT  /payment/admin/settings
//	GET  /payment/admin/products
//	POST /payment/admin/products
//	PUT  /payment/admin/products/{id}
//	POST /payment/admin/products/{id}/active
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
// reconciliation write body is one business day; a channel config carries a
// larger field map, so it uses its own cap below.
const maxAdminWriteBodyBytes = 1 << 10

// maxChannelConfigBodyBytes bounds the JSON body of a channel config, settings
// or product write. A channel manifest's field map is small; 64 KiB is ample
// and keeps a malformed body from allocating without bound.
const maxChannelConfigBodyBytes = 64 << 10

// Deps is the surface's complete dependency statement.
type Deps struct {
	Pay api.Pay
	// Admin is the administrator read model. Every /payment/admin/* GET route
	// requires it; New refuses a nil port.
	Admin api.PaymentAdminRead
	// AdminWrite is the audited administrator write axis: the manual
	// reconciliation, the order query and the order close. New refuses a nil
	// port, so a write route can never be mounted without its audited
	// implementation.
	AdminWrite api.AdminWrite
	// AdminExport is the unbounded CSV export axis (orders, runs, items). New
	// refuses a nil port so an export route cannot be mounted without it.
	AdminExport api.AdminExport
	// AdminChannelRead is the channel-configuration read axis (catalog, masked
	// config, settings). Optional: a wiring that does not mount the management
	// plane may leave it nil and the routes fail closed.
	AdminChannelRead api.AdminChannelRead
	// AdminChannelWrite is the channel-configuration write axis. Optional, like
	// AdminChannelRead; a nil port makes the write routes fail closed.
	AdminChannelWrite api.AdminChannelWrite
	// AdminProductWrite is the product write axis. Optional; a nil port makes
	// the product write routes fail closed.
	AdminProductWrite api.AdminProductWrite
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
	pay               api.Pay
	admin             api.PaymentAdminRead
	adminWrite        api.AdminWrite
	adminExport       api.AdminExport
	adminChannelRead  api.AdminChannelRead
	adminChannelWrite api.AdminChannelWrite
	adminProductWrite api.AdminProductWrite
	userID            func(*http.Request) (string, bool)
	adminActor        func(*http.Request) (string, error)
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
		pay:               deps.Pay,
		admin:             deps.Admin,
		adminWrite:        deps.AdminWrite,
		adminExport:       deps.AdminExport,
		adminChannelRead:  deps.AdminChannelRead,
		adminChannelWrite: deps.AdminChannelWrite,
		adminProductWrite: deps.AdminProductWrite,
		userID:            deps.UserID,
		adminActor:        deps.AdminActor,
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
	case "/payment/admin/channels/catalog":
		h.listChannelCatalog(w, r)
		return
	case "/payment/admin/channels":
		h.listChannelConfigs(w, r)
		return
	case "/payment/admin/settings":
		h.settings(w, r)
		return
	case "/payment/admin/products":
		h.products(w, r)
		return
	}
	if orderID, action, ok := orderActionPath(r.URL.Path); ok {
		switch action {
		case orderActionQuery:
			h.queryOrder(w, r, orderID)
		case orderActionRefund:
			h.refundOrder(w, r, orderID)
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
	if channelID, action, ok := channelConfigPath(r.URL.Path); ok {
		switch action {
		case "":
			h.getChannelConfig(w, r, channelID)
		case channelActionConfig:
			h.saveChannelConfig(w, r, channelID)
		case channelActionEnable:
			h.enableChannel(w, r, channelID)
		default:
			h.probeChannel(w, r, channelID)
		}
		return
	}
	if productID, action, ok := productActionPath(r.URL.Path); ok {
		switch action {
		case productActionActive:
			h.setProductActive(w, r, productID)
		default:
			h.updateProduct(w, r, productID)
		}
		return
	}
	writeError(w, http.StatusNotFound, "payment.route", "unknown payment route")
}

// The channel actions carried by /payment/admin/channels/{id}/{action}.
const (
	channelActionConfig = "config"
	channelActionEnable = "enable"
	channelActionProbe  = "probe"
)

// channelConfigPath extracts the channel id and action from
// /payment/admin/channels/{id}[/{config|enable|probe}]. The bare form is the
// masked single-channel read handled by GET; an id is one non-empty path
// segment with no control characters, quotes or backslashes.
func channelConfigPath(path string) (channelID, action string, ok bool) {
	const prefix = "/payment/admin/channels/"
	if !strings.HasPrefix(path, prefix) {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) == 1 {
		if validPathID(parts[0]) {
			return parts[0], "", true
		}
		return "", "", false
	}
	if len(parts) == 2 && validPathID(parts[0]) {
		switch parts[1] {
		case channelActionConfig, channelActionEnable, channelActionProbe:
			return parts[0], parts[1], true
		}
	}
	return "", "", false
}

// The product actions carried by /payment/admin/products/{id}[/active].
const (
	productActionActive = "active"
)

func productActionPath(path string) (productID, action string, ok bool) {
	const prefix = "/payment/admin/products/"
	if !strings.HasPrefix(path, prefix) {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(path, prefix), "/")
	if len(parts) == 1 && validPathID(parts[0]) {
		return parts[0], "", true
	}
	if len(parts) == 2 && parts[1] == productActionActive && validPathID(parts[0]) {
		return parts[0], productActionActive, true
	}
	return "", "", false
}

func validPathID(id string) bool {
	return id != "" && !strings.ContainsAny(id, "/\"\\") && !hasControl(id)
}

// The administrator order actions carried by the path.
const (
	orderActionQuery = "query"
	orderActionClose = "close"
	orderActionRefund = "refund"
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
	case orderActionQuery, orderActionClose, orderActionRefund:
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
	pageResult, err := h.admin.ListOrders(r.Context(), api.PaymentOrderQuery{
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
	// Wire lists are always arrays, never null: a nil page slice serializes as
	// [] at the surface boundary.
	if pageResult.Orders == nil {
		pageResult.Orders = []api.PaymentOrder{}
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
		Provider: query.Get("provider"),
		From:     query.Get("from"),
		To:       query.Get("to"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	if pageResult.Runs == nil {
		pageResult.Runs = []api.ReconciliationRun{}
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
	if pageResult.Items == nil {
		pageResult.Items = []api.ReconciliationItem{}
	}
	writeJSON(w, http.StatusOK, pageResult)
}

// runReconciliation serves POST /payment/admin/reconciliations. The body names
// the business day and optionally the provider; the actor comes from the live
// session, never from the request.
func (h *Handler) runReconciliation(w http.ResponseWriter, r *http.Request, actor string) {
	day, provider, ok := decodeReconciliationBody(w, r)
	if !ok {
		return
	}
	report, err := h.adminWrite.RunReconciliation(r.Context(), actor, day, provider)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if report.Items == nil {
		report.Items = []string{}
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

// refundOrder serves POST /payment/admin/orders/{id}/refund.
func (h *Handler) refundOrder(w http.ResponseWriter, r *http.Request, orderID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	body, ok := decodeRefundBody(w, r)
	if !ok {
		return
	}
	order, err := h.adminWrite.RefundOrder(r.Context(), actor, orderID, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &order)
}

// decodeRefundBody reads the optional refund body: only a free-form reason, so an
// empty body is acceptable. A non-JSON, trailing-data or unknown-field body is
// refused here; the reason's business validation stays in the capability.
func decodeRefundBody(w http.ResponseWriter, r *http.Request) (api.RefundOrderRequest, bool) {
	var body api.RefundOrderRequest
	if err := httpx.DecodeJSON(w, r, &body, maxAdminWriteBodyBytes); err != nil {
		if errors.Is(err, io.EOF) {
			return api.RefundOrderRequest{}, true
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "payment.body", "body must carry exactly one JSON value")
		} else {
			writeError(w, http.StatusBadRequest, "payment.body", `body must be JSON {"reason":""} or empty`)
		}
		return api.RefundOrderRequest{}, false
	}
	return body, true
}

// decodeReconciliationBody reads the business day of a manual reconciliation
// and its optional provider. An unreadable, oversized, non-JSON, unknown-field
// or second-value body is refused here; the day's calendar shape is the
// capability's own check, so a syntactically fine but impossible day still
// reaches ValidateDay. An empty provider falls back to the configured channel.
func decodeReconciliationBody(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var body api.ReconciliationRunRequest
	if err := httpx.DecodeJSON(w, r, &body, maxAdminWriteBodyBytes); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "payment.body", "body must carry exactly one JSON value")
		} else {
			writeError(w, http.StatusBadRequest, "payment.body", `body must be JSON {"day":"YYYY-MM-DD","provider":""}`)
		}
		return "", "", false
	}
	day := strings.TrimSpace(body.Day)
	if day == "" {
		writeError(w, http.StatusBadRequest, "payment.body", "day is required")
		return "", "", false
	}
	return day, strings.TrimSpace(body.Provider), true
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
	body, err := h.adminExport.ExportOrdersCSV(r.Context(), api.PaymentOrderQuery{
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

// exportReconciliations streams the matching stored reconciliation runs as CSV.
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
		Status:   query.Get("status"),
		Provider: query.Get("provider"),
		From:     query.Get("from"),
		To:       query.Get("to"),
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

// listChannelCatalog serves GET /payment/admin/channels/catalog.
func (h *Handler) listChannelCatalog(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if h.adminChannelRead == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "channel catalog is not wired")
		return
	}
	catalog, err := h.adminChannelRead.ListChannelCatalog(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	if catalog == nil {
		catalog = []api.ChannelCatalogView{}
	}
	writeJSON(w, http.StatusOK, catalog)
}

// listChannelConfigs serves GET /payment/admin/channels.
func (h *Handler) listChannelConfigs(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if h.adminChannelRead == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "channel configs are not wired")
		return
	}
	configs, err := h.adminChannelRead.ListChannelConfigs(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	if configs == nil {
		configs = []api.ChannelConfigView{}
	}
	writeJSON(w, http.StatusOK, configs)
}

// getChannelConfig serves GET /payment/admin/channels/{id}.
func (h *Handler) getChannelConfig(w http.ResponseWriter, r *http.Request, channelID string) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if h.adminChannelRead == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "channel configs are not wired")
		return
	}
	view, err := h.adminChannelRead.GetChannelConfig(r.Context(), channelID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &view)
}

// saveChannelConfig serves PUT /payment/admin/channels/{id}/config. The channel
// id comes only from the path segment; the body never carries a channel id, so
// a caller cannot retarget a write by editing the payload.
func (h *Handler) saveChannelConfig(w http.ResponseWriter, r *http.Request, channelID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPut {
		methodNotAllowed(w, "PUT")
		return
	}
	if h.adminChannelWrite == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "channel writes are not wired")
		return
	}
	body, ok := decodeConfigBody(w, r)
	if !ok {
		return
	}
	view, err := h.adminChannelWrite.SaveChannelConfig(r.Context(), actor, channelID, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &view)
}

// enableChannel serves POST /payment/admin/channels/{id}/enable.
func (h *Handler) enableChannel(w http.ResponseWriter, r *http.Request, channelID string) {
	h.channelFlag(w, r, channelID, true)
}

// probeChannel serves POST /payment/admin/channels/{id}/probe.
func (h *Handler) probeChannel(w http.ResponseWriter, r *http.Request, channelID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if h.adminChannelWrite == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "channel writes are not wired")
		return
	}
	result, err := h.adminChannelWrite.ProbeChannel(r.Context(), actor, channelID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &result)
}

// channelFlag serves the enable action; the disable route uses the config
// write body's enabled flag, so this helper only handles the explicit enable
// action exposed on its own route.
func (h *Handler) channelFlag(w http.ResponseWriter, r *http.Request, channelID string, enabled bool) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if h.adminChannelWrite == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "channel writes are not wired")
		return
	}
	view, err := h.adminChannelWrite.EnableChannel(r.Context(), actor, channelID, enabled)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &view)
}

// settings serves GET/PUT /payment/admin/settings: read the singleton or
// update it with a validated currency/rate body.
func (h *Handler) settings(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		if h.adminChannelRead == nil {
			writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "settings are not wired")
			return
		}
		settings, err := h.adminChannelRead.GetPaymentSettings(r.Context())
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, &settings)
	case http.MethodPut:
		if h.adminChannelWrite == nil {
			writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "settings writes are not wired")
			return
		}
		body, ok := decodeSettingsBody(w, r)
		if !ok {
			return
		}
		settings, err := h.adminChannelWrite.UpdatePaymentSettings(r.Context(), actor, body)
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, &settings)
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// products serves /payment/admin/products: GET lists the stored catalogue,
// POST creates one.
func (h *Handler) products(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.listProducts(w, r)
	case http.MethodPost:
		h.createProduct(w, r, actor)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

// listProducts serves GET /payment/admin/products. The optional active filter
// is an exact flag match; keyword is a literal substring over id and name.
func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	page, ok := queryInt(w, query.Get("page"), "page")
	if !ok {
		return
	}
	pageSize, ok := queryInt(w, query.Get("page_size"), "page_size")
	if !ok {
		return
	}
	var active *bool
	if raw := strings.TrimSpace(query.Get("active")); raw != "" {
		flag, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "payment.query", "active must be true or false")
			return
		}
		active = &flag
	}
	pageResult, err := h.admin.ListProducts(r.Context(), api.ProductQuery{
		Keyword:  query.Get("keyword"),
		Active:   active,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	if pageResult.Products == nil {
		pageResult.Products = []api.Product{}
	}
	writeJSON(w, http.StatusOK, pageResult)
}

// createProduct serves POST /payment/admin/products.
func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request, actor string) {
	if h.adminProductWrite == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "product writes are not wired")
		return
	}
	body, ok := decodeProductBody(w, r)
	if !ok {
		return
	}
	product, err := h.adminProductWrite.CreateProduct(r.Context(), actor, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &product)
}

// updateProduct serves PUT /payment/admin/products/{id}. The id comes from the
// path and overrides any body id.
func (h *Handler) updateProduct(w http.ResponseWriter, r *http.Request, productID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPut {
		methodNotAllowed(w, "PUT")
		return
	}
	if h.adminProductWrite == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "product writes are not wired")
		return
	}
	body, ok := decodeProductBody(w, r)
	if !ok {
		return
	}
	body.ID = productID
	product, err := h.adminProductWrite.UpdateProduct(r.Context(), actor, body)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &product)
}

// setProductActive serves POST /payment/admin/products/{id}/active.
func (h *Handler) setProductActive(w http.ResponseWriter, r *http.Request, productID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if h.adminProductWrite == nil {
		writeError(w, http.StatusServiceUnavailable, "payment.unavailable", "product writes are not wired")
		return
	}
	body, ok := decodeActiveBody(w, r)
	if !ok {
		return
	}
	product, err := h.adminProductWrite.ActivateProduct(r.Context(), actor, productID, body.Active)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &product)
}

func decodeConfigBody(w http.ResponseWriter, r *http.Request) (api.ChannelConfigWrite, bool) {
	var body api.ChannelConfigWrite
	if !decodeManagementJSON(w, r, &body, `body must be a JSON channel config`) {
		return api.ChannelConfigWrite{}, false
	}
	return body, true
}

func decodeSettingsBody(w http.ResponseWriter, r *http.Request) (api.PaymentSettingsWrite, bool) {
	var body api.PaymentSettingsWrite
	if !decodeManagementJSON(w, r, &body, `body must be JSON {"default_currency":"CNY","usd_cny_rate_micros":7000000}`) {
		return api.PaymentSettingsWrite{}, false
	}
	return body, true
}

func decodeProductBody(w http.ResponseWriter, r *http.Request) (api.Product, bool) {
	var body api.Product
	if !decodeManagementJSON(w, r, &body, `body must be a JSON product`) {
		return api.Product{}, false
	}
	return body, true
}

func decodeActiveBody(w http.ResponseWriter, r *http.Request) (api.ProductActiveRequest, bool) {
	var body api.ProductActiveRequest
	if !decodeManagementJSON(w, r, &body, `body must be JSON {"active":true}`) {
		return api.ProductActiveRequest{}, false
	}
	return body, true
}

// decodeManagementJSON reads one bounded, strict JSON value. A trailing value,
// an unknown field, an oversized body or malformed JSON is refused here so the
// capability only ever sees a single well-formed object.
func decodeManagementJSON(w http.ResponseWriter, r *http.Request, dst any, hint string) bool {
	if err := httpx.DecodeJSON(w, r, dst, maxChannelConfigBodyBytes); err != nil {
		code := "payment.body"
		message := hint
		if errors.Is(err, httpx.ErrTrailingData) {
			message = "body must carry exactly one JSON value"
		}
		writeError(w, http.StatusBadRequest, code, message)
		return false
	}
	return true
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
	case errors.Is(err, api.ErrInvalidRequest), errors.Is(err, api.ErrSignatureInvalid),
		errors.Is(err, api.ErrConfigInvalid), errors.Is(err, api.ErrUnsupportedOperation):
		writeError(w, http.StatusBadRequest, errclass.Code(err), "payment request rejected")
	case errors.Is(err, api.ErrIllegalTransition), errors.Is(err, api.ErrVersionConflict):
		writeError(w, http.StatusConflict, errclass.Code(err), "payment state conflict")
	case errors.Is(err, api.ErrNotFound), errors.Is(err, api.ErrChannelNotFound):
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
