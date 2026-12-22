// Package http is the HTTP surface of the billing capability. It projects
// api.Wallet and api.OrderManager onto wire JSON and maps classified
// errors onto statuses; it owns no business rule of its own.
package http

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const (
	maxRequestBody = 1 << 20
)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Wallet api.Wallet
	Orders api.OrderManager
	// Admin is the administrator read contract (cross-user ledger, redeem
	// batches, single codes). It is required: a nil port fails closed in New.
	Admin api.AdminRead
	// AdminAccounts projects billing-owned account snapshots for a bounded
	// set of user IDs. It is required: a nil port fails closed in New.
	AdminAccounts api.AdminAccountsReader
	// CreditPolicy is the optional administrator read/write port for
	// /billing/admin/credit-policy and /billing/admin/credit-policy/reset.
	// Nil keeps existing callers mountable and serves 503 billing.unavailable
	// on those routes.
	CreditPolicy api.CreditPolicyManager
	// UserID resolves the authenticated caller from the request (session
	// cookie or bearer token). It is required: a nil port fails closed in New.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator session and returns its account
	// id. It is required: a nil port fails closed in New. A request field can
	// never name the administrator actor.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the billing routes.
type Handler struct {
	wallet              api.Wallet
	orders              api.OrderManager
	admin               api.AdminRead
	adminAccountsReader api.AdminAccountsReader
	creditPolicy        api.CreditPolicyManager
	userID              func(*http.Request) (string, bool)
	adminActor          func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Wallet == nil || deps.Orders == nil {
		return nil, errors.New("billing/http: Deps.Wallet and Deps.Orders are required")
	}
	if deps.Admin == nil {
		return nil, errors.New("billing/http: Deps.Admin is required")
	}
	if deps.AdminAccounts == nil {
		return nil, errors.New("billing/http: Deps.AdminAccounts is required")
	}
	if deps.UserID == nil {
		return nil, errors.New("billing/http: Deps.UserID is required")
	}
	if deps.AdminActor == nil {
		return nil, errors.New("billing/http: Deps.AdminActor is required")
	}
	return &Handler{
		wallet:              deps.Wallet,
		orders:              deps.Orders,
		admin:               deps.Admin,
		adminAccountsReader: deps.AdminAccounts,
		creditPolicy:        deps.CreditPolicy,
		userID:              deps.UserID,
		adminActor:          deps.AdminActor,
	}, nil
}

// ServeHTTP routes the billing endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/billing/ledger":
		h.ledger(w, r)
	case "/billing/account":
		h.account(w, r)
	case "/billing/redeem":
		h.redeem(w, r)
	case "/billing/admin/grant":
		h.adminGrant(w, r)
	case "/billing/admin/ledger":
		h.adminLedger(w, r)
	case "/billing/admin/redeem-batches":
		h.adminRedeemBatches(w, r)
	case "/billing/admin/accounts":
		h.adminAccounts(w, r)
	case "/billing/admin/orders":
		h.adminOrders(w, r)
	case "/billing/admin/orders/resolve-batch":
		h.adminResolveBatch(w, r)
	case "/billing/admin/credit-policy":
		h.adminCreditPolicy(w, r)
	case "/billing/admin/credit-policy/reset":
		h.adminResetCreditPolicy(w, r)
	case "/billing/orders":
		h.order(w, r)
	default:
		if strings.HasPrefix(r.URL.Path, "/billing/orders/") {
			h.orderByID(w, r)
			return
		}
		if batchID, ok := redeemBatchCodesPath(r.URL.Path); ok {
			h.adminRedeemBatchCodes(w, r, batchID)
			return
		}
		if batchID, ok := redeemBatchDisablePath(r.URL.Path); ok {
			h.adminDisableBatch(w, r, batchID)
			return
		}
		if codeID, ok := redeemCodeDetailPath(r.URL.Path); ok {
			h.adminRedeemCode(w, r, codeID)
			return
		}
		if codeID, ok := redeemCodeDisablePath(r.URL.Path); ok {
			h.adminDisableCode(w, r, codeID)
			return
		}
		writeError(w, http.StatusNotFound, "billing.route", "unknown billing route")
	}
}

// adminCreditPolicy serves GET and PUT /billing/admin/credit-policy behind the
// administrator authorization gate.
func (h *Handler) adminCreditPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		if h.creditPolicy == nil {
			writeError(w, http.StatusServiceUnavailable, "billing.unavailable", "credit policy service unavailable")
			return
		}
		p, rev, err := h.creditPolicy.CreditPolicy(r.Context())
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"policy": &p, "revision": rev})
	case http.MethodPut:
		if h.creditPolicy == nil {
			writeError(w, http.StatusServiceUnavailable, "billing.unavailable", "credit policy service unavailable")
			return
		}
		var body struct {
			Policy           api.CreditPolicy `json:"policy"`
			ExpectedRevision int64            `json:"expected_revision"`
		}
		if !decode(w, r, &body) {
			return
		}
		rev, err := h.creditPolicy.SaveCreditPolicy(r.Context(), actor, body.Policy, body.ExpectedRevision)
		if err != nil {
			writeClassified(w, err)
			return
		}
		p, _, err := h.creditPolicy.CreditPolicy(r.Context())
		if err != nil {
			writeClassified(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"policy": &p, "revision": rev})
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// adminResetCreditPolicy serves POST /billing/admin/credit-policy/reset behind
// the administrator authorization gate.
func (h *Handler) adminResetCreditPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if h.creditPolicy == nil {
		writeError(w, http.StatusServiceUnavailable, "billing.unavailable", "credit policy service unavailable")
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decodeOptional(w, r, &body) {
		return
	}
	rev, err := h.creditPolicy.ResetCreditPolicy(r.Context(), actor, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	p, _, err := h.creditPolicy.CreditPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": &p, "revision": rev})
}

// adminOrders pages the administrator billing order list.
func (h *Handler) adminOrders(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	page, pageSize, err := pageParams(params)
	if err != nil {
		writeClassified(w, err)
		return
	}
	result, err := h.admin.ListBillingOrders(r.Context(), api.OrderQuery{
		UserID:     params.Get("user_id"),
		Capability: params.Get("capability"),
		Status:     params.Get("status"),
		Keyword:    params.Get("keyword"),
		From:       params.Get("from"),
		To:         params.Get("to"),
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &result)
}

// adminAccounts projects balance snapshots for a comma-separated set of user
// IDs. It is administrator-gated, read-only, and reads only billing-owned
// account rows through the injected AdminAccountsReader.
func (h *Handler) adminAccounts(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	parts := strings.Split(r.URL.Query().Get("user_ids"), ",")
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		if id := strings.TrimSpace(part); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, "billing.admin.accounts", "user_ids is required")
		return
	}
	accounts, err := h.adminAccountsReader.AdminAccounts(r.Context(), ids)
	if err != nil {
		writeClassified(w, err)
		return
	}
	// Encode through pointers so the pointer-receiver big.Int MarshalText
	// methods are used (a map-held value encodes those fields as {}).
	projected := make(map[string]*api.Account, len(accounts))
	for id, account := range accounts {
		value := account
		projected[id] = &value
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": projected})
}

// resolveBatchItem is one wire item of a batch resolve request.
type resolveBatchItem struct {
	OrderID            string `json:"order_id"`
	Action             string `json:"action"`
	AmountMicrocredits int64  `json:"amount_microcredits"`
	Note               string `json:"note"`
}

// adminResolveBatch applies AdminResolve to a batch of orders, one outcome per
// item. The actor is always the resolved administrator session.
func (h *Handler) adminResolveBatch(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body struct {
		Items []resolveBatchItem `json:"items"`
	}
	if !decode(w, r, &body) {
		return
	}
	items := make([]api.ResolveItem, 0, len(body.Items))
	for _, item := range body.Items {
		items = append(items, api.ResolveItem{
			OrderID:            strings.TrimSpace(item.OrderID),
			Action:             strings.TrimSpace(item.Action),
			AmountMicrocredits: amountOf(item.AmountMicrocredits),
			Note:               item.Note,
		})
	}
	result, err := h.orders.AdminResolveBatch(r.Context(), actor, items)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &result)
}

// adminDisableBatch disables one unredeemed batch and its unredeemed codes.
func (h *Handler) adminDisableBatch(w http.ResponseWriter, r *http.Request, batchID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &body) {
		return
	}
	batch, err := h.orders.DisableRedeemBatch(r.Context(), actor, batchID, body.Note)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": &batch})
}

// adminRedeemCode reads one code detail for the administrator surface.
func (h *Handler) adminRedeemCode(w http.ResponseWriter, r *http.Request, codeID string) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	code, err := h.admin.GetRedeemCode(r.Context(), codeID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": &code})
}

// adminDisableCode disables one unredeemed code.
func (h *Handler) adminDisableCode(w http.ResponseWriter, r *http.Request, codeID string) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &body) {
		return
	}
	code, err := h.orders.DisableRedeemCode(r.Context(), actor, codeID, body.Note)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": &code})
}

// redeemBatchDisablePath extracts {id} from
// /billing/admin/redeem-batches/{id}/disable.
func redeemBatchDisablePath(path string) (string, bool) {
	const prefix = "/billing/admin/redeem-batches/"
	const suffix = "/disable"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// redeemCodeDetailPath extracts {id} from /billing/admin/redeem-codes/{id}.
func redeemCodeDetailPath(path string) (string, bool) {
	const prefix = "/billing/admin/redeem-codes/"
	if !strings.HasPrefix(path, prefix) {
		return "", false
	}
	id := strings.Trim(strings.TrimPrefix(path, prefix), "/")
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// redeemCodeDisablePath extracts {id} from /billing/admin/redeem-codes/{id}/disable.
func redeemCodeDisablePath(path string) (string, bool) {
	const prefix = "/billing/admin/redeem-codes/"
	const suffix = "/disable"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// account returns the authenticated caller's own balance snapshot. A
// user_id query naming another account is refused even for an administrator:
// this route is the self view; operator reads go through the admin surface.
func (h *Handler) account(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if userID := r.URL.Query().Get("user_id"); userID != "" && userID != caller {
		writeError(w, http.StatusForbidden, "billing.forbidden", "a caller may only read its own account")
		return
	}
	account, err := h.wallet.Account(r.Context(), caller)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": &account})
}

// redeemRequest is the wire shape of a redeem-code claim. The account is
// always the authenticated caller; there is no user_id field.
type redeemRequest struct {
	Code string `json:"code"`
}

// redeem claims one redeem code for the authenticated caller.
func (h *Handler) redeem(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body redeemRequest
	if !decode(w, r, &body) {
		return
	}
	account, err := h.wallet.Redeem(r.Context(), caller, body.Code, clientIP(r))
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": &account})
}

// adminGrantRequest is the wire shape of an administrator adjustment.
type adminGrantRequest struct {
	UserID       string `json:"user_id"`
	Microcredits int64  `json:"microcredits"`
	Memo         string `json:"memo"`
	Note         string `json:"note"`
}

// adminGrant credits (or docks) an administrator adjustment for one account.
// The actor is always the resolved administrator session.
func (h *Handler) adminGrant(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body adminGrantRequest
	if !decode(w, r, &body) {
		return
	}
	memo := body.Memo
	if memo == "" {
		memo = body.Note
	}
	account, err := h.wallet.AdminGrant(r.Context(), actor, strings.TrimSpace(body.UserID), amountOf(body.Microcredits), memo)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": &account})
}

// redeemBatchRequest is the wire shape of one generated redeem batch.
type redeemBatchRequest struct {
	Microcredits int64  `json:"microcredits"`
	Count        int    `json:"count"`
	Note         string `json:"note"`
	// ExpiresAt is optional: an RFC3339 timestamp in UTC; omitted or empty
	// means the batch never expires. A past instant is refused by the wallet.
	ExpiresAt *string `json:"expires_at"`
}

// parseRedeemExpiry parses the optional expires_at wire field. Missing/blank
// is no expiry (zero time). The value must be RFC3339 in UTC; a non-UTC offset
// is rejected rather than silently reinterpreted.
func parseRedeemExpiry(raw *string) (time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: expires_at must be an RFC3339 UTC timestamp", api.ErrInvalidRequest)
	}
	if _, offset := parsed.Zone(); offset != 0 {
		return time.Time{}, fmt.Errorf("%w: expires_at must be in UTC", api.ErrInvalidRequest)
	}
	return parsed.UTC(), nil
}

// adminRedeemBatches serves the administrator redeem batch collection:
// GET lists the batches (status derived from redeemed counts), POST generates
// one new batch. The actor is always the live administrator session.
func (h *Handler) adminRedeemBatches(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	switch r.Method {
	case http.MethodGet:
		params := r.URL.Query()
		page, pageSize, err := pageParams(params)
		if err != nil {
			writeClassified(w, err)
			return
		}
		result, err := h.admin.ListRedeemBatches(r.Context(), api.RedeemBatchQuery{
			Status:   params.Get("status"),
			Page:     page,
			PageSize: pageSize,
		})
		if err != nil {
			writeClassified(w, err)
			return
		}
		// Encode through a pointer so the value-receiver big.Int fields use
		// their pointer MarshalText implementation.
		writeJSON(w, http.StatusOK, &result)
	case http.MethodPost:
		var body redeemBatchRequest
		if !decode(w, r, &body) {
			return
		}
		expiresAt, err := parseRedeemExpiry(body.ExpiresAt)
		if err != nil {
			writeClassified(w, err)
			return
		}
		batch, err := h.wallet.CreateRedeemBatch(r.Context(), actor, amountOf(body.Microcredits), body.Count, body.Note, expiresAt)
		if err != nil {
			writeClassified(w, err)
			return
		}
		// 明文码仅在本次创建响应一次性返回：禁止中间层 / 浏览器缓存，不落日志与列表回显。
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"batch": &batch})
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

// adminLedger pages the cross-user ledger for a live administrator.
func (h *Handler) adminLedger(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	page, pageSize, err := pageParams(params)
	if err != nil {
		writeClassified(w, err)
		return
	}
	result, err := h.admin.AdminLedger(r.Context(), api.LedgerQuery{
		UserID:    params.Get("user_id"),
		EntryType: params.Get("entry_type"),
		From:      params.Get("from"),
		To:        params.Get("to"),
		Page:      page,
		PageSize:  pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &result)
}

// adminRedeemBatchCodes pages the codes of one redeem batch for a live
// administrator.
func (h *Handler) adminRedeemBatchCodes(w http.ResponseWriter, r *http.Request, batchID string) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	page, pageSize, err := pageParams(params)
	if err != nil {
		writeClassified(w, err)
		return
	}
	result, err := h.admin.ListRedeemCodes(r.Context(), batchID, api.RedeemCodeQuery{
		Status:   params.Get("status"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, &result)
}

// redeemBatchCodesPath extracts {id} from
// /billing/admin/redeem-batches/{id}/codes. A blank or nested id is not a
// route.
func redeemBatchCodesPath(path string) (string, bool) {
	const prefix = "/billing/admin/redeem-batches/"
	const suffix = "/codes"
	if !strings.HasPrefix(path, prefix) || !strings.HasSuffix(path, suffix) {
		return "", false
	}
	id := strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
	if id == "" || strings.Contains(id, "/") {
		return "", false
	}
	return id, true
}

// ledger pages one user's ledger. The caller is always the authenticated
// account: an omitted user_id defaults to the caller and any other account in
// the query is refused, so the ledger cannot be read cross-account.
func (h *Handler) ledger(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	userID := params.Get("user_id")
	if userID == "" {
		userID = caller
	}
	if userID != caller {
		writeError(w, http.StatusForbidden, "billing.forbidden", "a caller may only read its own ledger")
		return
	}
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
	Action     string `json:"action"`
	OrderID    string `json:"order_id"`
	UserID     string `json:"user_id"`
	Capability string `json:"capability"`
	// IdempotencyKey is the reserve key or, for action "refund", the caller's
	// whole-refund idempotency key (empty derives a stable key from the
	// operator request).
	IdempotencyKey string `json:"idempotency_key"`
	Microcredits   int64  `json:"microcredits"`
	ProviderReqID  string `json:"provider_req_id"`
	Reason         string `json:"reason"`
	AdminAction    string `json:"admin_action"`
	Note           string `json:"note"`
	// ActorUserID stays in the wire shape for compatibility and is ignored:
	// refund and resolve attribute the movement to the resolved administrator.
	ActorUserID string `json:"actor_user_id"`

	// Reserve price snapshot. These fields are the quote result the caller
	// froze when asking for the hold: billing never re-prices from config.
	BillingMode                      string `json:"billing_mode"`
	ChargeLimitSet                   bool   `json:"charge_limit_set"`
	ChargeLimitMicrocredits          int64  `json:"charge_limit_microcredits"`
	MultiplierBPS                    int64  `json:"multiplier_bps"`
	PriceTierID                      string `json:"price_tier_id"`
	PriceTierVersion                 int64  `json:"price_tier_version"`
	UserGroup                        string `json:"user_group"`
	PriceCurrency                    string `json:"price_currency"`
	CurrencyRateMicrocredits         int64  `json:"currency_rate_microcredits"`
	VideoFormulaTokens               int64  `json:"video_formula_tokens"`
	ReferenceVideoDurationMillis     int64  `json:"reference_video_duration_ms"`
	ReferenceVideoPixels             int64  `json:"reference_video_pixels"`
	InputTokenPriceMicrocredits      int64  `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64  `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64  `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64  `json:"cache_write_token_price_microcredits"`
	UnitPriceMicrocredits            int64  `json:"unit_price_microcredits"`

	// Measured usage for action "usage_settle" / "restore". action "settle"
	// keeps the operator-declared amount semantics and ignores these.
	InputTokens          int64 `json:"input_tokens"`
	OutputTokens         int64 `json:"output_tokens"`
	CachedTokens         int64 `json:"cached_tokens"`
	CacheWriteTokens     int64 `json:"cache_write_tokens"`
	ActualDurationMillis int64 `json:"actual_duration_ms"`
}

// reserveRequest projects the wire body onto the capability's ReserveRequest,
// including the frozen price snapshot the settlement later computes from.
func (b orderRequest) reserveRequest(userID string) api.ReserveRequest {
	return api.ReserveRequest{
		UserID:                           userID,
		Capability:                       b.Capability,
		IdempotencyKey:                   b.IdempotencyKey,
		Microcredits:                     amountOf(b.Microcredits),
		ChargeLimitSet:                   b.ChargeLimitSet,
		ChargeLimitMicrocredits:          amountOf(b.ChargeLimitMicrocredits),
		MultiplierBPS:                    b.MultiplierBPS,
		BillingMode:                      b.BillingMode,
		PriceTierID:                      b.PriceTierID,
		PriceTierVersion:                 b.PriceTierVersion,
		UserGroup:                        b.UserGroup,
		PriceCurrency:                    b.PriceCurrency,
		CurrencyRateMicrocredits:         amountOf(b.CurrencyRateMicrocredits),
		VideoFormulaTokens:               b.VideoFormulaTokens,
		ReferenceVideoDurationMillis:     b.ReferenceVideoDurationMillis,
		ReferenceVideoPixels:             b.ReferenceVideoPixels,
		InputTokenPriceMicrocredits:      amountOf(b.InputTokenPriceMicrocredits),
		OutputTokenPriceMicrocredits:     amountOf(b.OutputTokenPriceMicrocredits),
		CachedTokenPriceMicrocredits:     amountOf(b.CachedTokenPriceMicrocredits),
		CacheWriteTokenPriceMicrocredits: amountOf(b.CacheWriteTokenPriceMicrocredits),
		UnitPriceMicrocredits:            amountOf(b.UnitPriceMicrocredits),
	}
}

// settleRequest projects the measured usage fields of the wire body.
func (b orderRequest) settleRequest() api.SettleRequest {
	return api.SettleRequest{
		OrderID:              b.OrderID,
		InputTokens:          b.InputTokens,
		OutputTokens:         b.OutputTokens,
		CachedTokens:         b.CachedTokens,
		CacheWriteTokens:     b.CacheWriteTokens,
		ActualDurationMillis: b.ActualDurationMillis,
	}
}

// order applies one order command.
func (h *Handler) order(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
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
		// HTTP Reserve is the administrator/operations surface, not a
		// self-service user endpoint: the body carries the frozen price/usage
		// snapshot that later prices the settlement, so the billed party must
		// never be allowed to supply it. Self-reserve with a caller-supplied
		// snapshot would hand pricing authority to the user (a zero-priced
		// hold, a forged multiplier or charge limit). Task wiring calls Reserve
		// internally with a trusted Quote snapshot; this route stays admin-only.
		// The target account is the named user_id or, when omitted, the live
		// administrator's own account.
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		userID := strings.TrimSpace(body.UserID)
		if userID == "" {
			userID = caller
		}
		order, err = h.orders.AdminReserve(r.Context(), actor, body.reserveRequest(userID))
	case "running":
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		order, err = h.orders.AdminMarkRunning(r.Context(), actor, body.OrderID, body.ProviderReqID)
	case "settle":
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		// The legacy settle action carries a declared microcredit amount, not measured usage
		// or a price snapshot; measured usage goes through usage_settle with
		// the price snapshot captured at Reserve. Keep the admin amount semantics by
		// routing HTTP settle through the operator-declared AdminResolve path:
		// it enforces the hold and charge-limit ceilings, marks the order's
		// usage as untrusted (UsageAvailable=false) and leaves it settled.
		order, err = h.orders.AdminResolve(r.Context(), actor, body.OrderID, "settle", amount, body.Reason)
	case "usage_settle":
		// Usage-based settlement: the order's stored price snapshot prices the
		// measured token/duration usage. This is the normal settle path; the
		// legacy "settle" action above stays the operator-declared override.
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		order, err = h.orders.AdminSettle(r.Context(), actor, body.settleRequest())
	case "restore":
		// Restore is the administrator-only reversal of a whole refund. The
		// actor comes from the live admin session and the measured usage in the
		// body is required for token/per_second orders.
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		order, err = h.orders.Restore(r.Context(), actor, body.settleRequest())
	case "refund":
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		// The caller's idempotency_key names the whole refund; when the
		// wire omits it, derive a stable key from the operator request (actor,
		// order, amount, reason) so retrying the same HTTP body is idempotent
		// instead of a second movement. The actor is always the session admin,
		// never the body's actor_user_id.
		key := strings.TrimSpace(body.IdempotencyKey)
		if key == "" {
			key = syntheticRefundKey(actor, body.OrderID, amount, body.Reason)
		}
		order, err = h.orders.Refund(r.Context(), body.OrderID, amount, actor, body.Reason, key)
	case "uncertain":
		actor, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}
		order, err = h.orders.AdminMarkUncertain(r.Context(), actor, body.OrderID, body.Reason)
	case "resolve":
		actor, ok := h.requireAdmin(w, r)
		if !ok {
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
	// Encode through a pointer so the value-receiver big.Int fields use their
	// pointer MarshalText implementation (a bare interface-held struct encodes
	// them as {}).
	writeJSON(w, http.StatusOK, &order)
}

// orderByID serves GET /billing/orders/{id}: the owner reads its own order and
// a live administrator reads any order; any other signed-in caller is
// forbidden. Authentication comes first, then the method.
func (h *Handler) orderByID(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "billing.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/billing/orders/"), "/")
	if id == "" || strings.Contains(id, "/") {
		writeError(w, http.StatusNotFound, "billing.route", "unknown billing route")
		return
	}
	order, err := h.orders.Order(r.Context(), id)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if order.UserID != caller {
		if _, ok := h.requireAdmin(w, r); !ok {
			return
		}
	}
	writeJSON(w, http.StatusOK, &order)
}

// decode reads one bounded JSON body and rejects trailing content.
func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxRequestBody); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "billing.body", "trailing content after JSON body")
		} else {
			writeError(w, http.StatusBadRequest, "billing.body", "invalid JSON body")
		}
		return false
	}
	return true
}

// decodeOptional decodes an optional JSON body: an empty body (io.EOF) leaves
// target at its zero value and counts as success.
func decodeOptional(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxRequestBody); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "billing.body", "trailing content after JSON body")
		} else {
			writeError(w, http.StatusBadRequest, "billing.body", "invalid JSON body")
		}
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

// pageParams parses the administrator read page/page_size query parameters. A
// non-integer value is api.ErrInvalidRequest; range checks belong to the
// capability's records subpackage.
func pageParams(params url.Values) (int, int, error) {
	page, err := queryIntParam(params.Get("page"))
	if err != nil {
		return 0, 0, err
	}
	pageSize, err := queryIntParam(params.Get("page_size"))
	if err != nil {
		return 0, 0, err
	}
	return page, pageSize, nil
}

func queryIntParam(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return 0, api.ErrInvalidRequest
	}
	return parsed, nil
}

// caller returns the authenticated account for the request. A blank id is
// never an identity, even when the resolver reports success.
func (h *Handler) caller(r *http.Request) (string, bool) {
	userID, ok := h.userID(r)
	userID = strings.TrimSpace(userID)
	if !ok || userID == "" {
		return "", false
	}
	return userID, true
}

// requireAdmin resolves the live administrator actor. Any failure, including
// an empty actor, is a refusal: the actor can only come from the injected
// resolver, never from a header or a body field.
func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, err := h.adminActor(r)
	actor = strings.TrimSpace(actor)
	if err != nil || actor == "" {
		writeError(w, http.StatusForbidden, "billing.forbidden", "administrator authorization is required")
		return "", false
	}
	return actor, true
}

// writeClassified maps a classified error onto its status code.
func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidRequest):
		writeError(w, http.StatusBadRequest, errclass.Code(err), "billing request rejected")
	case errors.Is(err, api.ErrInsufficientCredits):
		writeError(w, http.StatusPaymentRequired, errclass.Code(err), "insufficient credits")
	case errors.Is(err, api.ErrRefundExceeds), errors.Is(err, api.ErrIllegalTransition), errors.Is(err, api.ErrRetryNotAllowed), errors.Is(err, api.ErrRedeemCodeExpired):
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

// clientIP extracts the remote host of a request for the redeem audit column.
// Forwarded headers are not trusted here.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil {
		return host
	}
	return strings.TrimSpace(r.RemoteAddr)
}

// syntheticRefundKey derives the whole-refund idempotency key of a refund
// request that did not carry idempotency_key. It is deterministic for the
// same operator request, so a timeout retry of the same body replays the same
// refund rather than refunding twice.
func syntheticRefundKey(actorUserID, orderID string, amount big.Int, reason string) string {
	digest := sha256.Sum256([]byte(reason))
	return "http:" + actorUserID + ":" + orderID + ":" + amount.String() + ":" + hex.EncodeToString(digest[:8])
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "billing.method", "method not allowed")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
