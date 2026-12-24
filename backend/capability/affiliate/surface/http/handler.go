// Package http is the HTTP surface of capability/affiliate. It projects the
// api.Binder / api.SettingsReader / api.CommissionReader contracts onto wire
// JSON and maps classified errors to statuses. It holds no affiliate rule: the
// referred user is always the resolved session, never a request field.
package http

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const maxJSONBody = 1 << 20

// Deps is the surface's complete dependency statement.
type Deps struct {
	Binder        api.Binder
	Settings      api.SettingsReader
	Commissions   api.CommissionReader
	Overview      api.OverviewReader
	AdminPromoter api.AdminPromoterReader
	Eligibility   api.EligibilityReader
	Bonus         api.BonusReader
	BonusAdmin    api.BonusAdmin
	// UserID resolves the live session caller; ok=false fails closed with 401.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator actor; any error fails closed.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the /affiliate routes.
type Handler struct {
	binder         api.Binder
	settings       api.SettingsReader
	commissions    api.CommissionReader
	overviewReader api.OverviewReader
	adminPromoter  api.AdminPromoterReader
	eligibilityReader api.EligibilityReader
	bonus             api.BonusReader
	bonusAdmin        api.BonusAdmin
	userID         func(*http.Request) (string, bool)
	adminActor     func(*http.Request) (string, error)
}

// New validates the ports. Eligibility, Bonus and BonusAdmin are optional: a
// missing feature port answers 501 on its own route instead of failing the
// whole surface construction.
func New(deps Deps) (*Handler, error) {
	if deps.Binder == nil || deps.Settings == nil || deps.Commissions == nil || deps.Overview == nil || deps.AdminPromoter == nil {
		return nil, errors.New("affiliate/http: Deps.Binder, Deps.Settings, Deps.Commissions, Deps.Overview and Deps.AdminPromoter are required")
	}
	if deps.UserID == nil || deps.AdminActor == nil {
		return nil, errors.New("affiliate/http: Deps.UserID and Deps.AdminActor are required")
	}
	return &Handler{
		binder: deps.Binder, settings: deps.Settings, commissions: deps.Commissions,
		overviewReader: deps.Overview, adminPromoter: deps.AdminPromoter,
		eligibilityReader: deps.Eligibility, bonus: deps.Bonus, bonusAdmin: deps.BonusAdmin,
		userID: deps.UserID, adminActor: deps.AdminActor,
	}, nil
}

// featureUnavailable answers 501 when the corresponding feature port is not
// injected yet; the route stays mapped but the axis is off until wiring lands.
func featureUnavailable(w http.ResponseWriter, feature string) {
	httpx.WriteError(w, http.StatusNotImplemented, "affiliate.feature", feature+" is not available")
}

// ServeHTTP routes the affiliate endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/affiliate/bind":
		h.bind(w, r)
	case r.URL.Path == "/affiliate/settings":
		h.readSettings(w, r)
	case r.URL.Path == "/affiliate/overview":
		h.overview(w, r)
	case r.URL.Path == "/affiliate/invitees":
		h.invitees(w, r)
	case r.URL.Path == "/affiliate/commissions":
		h.ownCommissions(w, r)
	case r.URL.Path == "/affiliate/admin/commissions":
		h.adminCommissions(w, r)
	case r.URL.Path == "/affiliate/eligibility":
		h.eligibility(w, r)
	case r.URL.Path == "/affiliate/bonus":
		h.bonusStatus(w, r)
	case r.URL.Path == "/affiliate/checkin":
		h.checkin(w, r)
	case r.URL.Path == "/affiliate/admin/policy":
		h.adminPolicy(w, r)
	case r.URL.Path == "/affiliate/admin/policy/reset":
		h.resetPolicy(w, r)
	case strings.HasPrefix(r.URL.Path, "/affiliate/admin/promoters/"):
		h.adminPromoterRead(w, r)
	default:
		httpx.WriteError(w, http.StatusNotFound, "affiliate.route", "unknown affiliate route")
	}
}

// adminPromoterRead projects one promoter's affiliate facts for
// administrators. The tail of the route is exactly one userID segment; empty
// or extra segments are 404 instead of being passed through to the capability.
func (h *Handler) adminPromoterRead(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimPrefix(r.URL.Path, "/affiliate/admin/promoters/")
	if userID == "" || strings.Contains(userID, "/") {
		httpx.WriteError(w, http.StatusNotFound, "affiliate.route", "unknown affiliate route")
		return
	}
	if _, err := h.adminActor(r); err != nil {
		httpx.WriteError(w, http.StatusForbidden, "affiliate.forbidden", "administrator authorization is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	summary, err := h.adminPromoter.AdminPromoter(r.Context(), userID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
}

// bindRequest is the wire shape of an affiliate binding.
type bindRequest struct {
	Code string `json:"code"`
}

// bind binds the authenticated caller to an affiliate code. The referred user
// is always the caller, never a body field; self-bind and a conflicting rebind
// are classified refusals from the capability.
func (h *Handler) bind(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body bindRequest
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "affiliate.body", "request body must be a JSON object with code")
		return
	}
	promoter, err := h.binder.Bind(r.Context(), api.BindRequest{Code: body.Code, ReferredUserID: caller})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"promoter_user_id": promoter})
}

// readSettings returns the policysettings-backed affiliate policy snapshot.
func (h *Handler) readSettings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	settings, err := h.settings.Settings(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, settings)
}

// adminCommissions pages commission records for administrators.
func (h *Handler) adminCommissions(w http.ResponseWriter, r *http.Request) {
	if _, err := h.adminActor(r); err != nil {
		httpx.WriteError(w, http.StatusForbidden, "affiliate.forbidden", "administrator authorization is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	page, pageSize, ok := h.parsePaging(w, r.URL.Query())
	if !ok {
		return
	}
	query := api.CommissionQuery{Page: page, PageSize: pageSize}
	result, err := h.commissions.ListCommissions(r.Context(), query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// overview returns the caller's promoter profile, policy snapshot and stats.
func (h *Handler) overview(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	overview, err := h.overviewReader.Overview(r.Context(), caller)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, overview)
}

// invitees pages the users bound under the caller's code.
func (h *Handler) invitees(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	page, pageSize, ok := h.parsePaging(w, r.URL.Query())
	if !ok {
		return
	}
	result, err := h.overviewReader.Invitees(r.Context(), caller, api.ReferralInviteeQuery{Page: page, PageSize: pageSize})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// ownCommissions pages the caller's own commission records.
func (h *Handler) ownCommissions(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	page, pageSize, ok := h.parsePaging(w, r.URL.Query())
	if !ok {
		return
	}
	result, err := h.overviewReader.OwnCommissions(r.Context(), caller, api.CommissionQuery{Page: page, PageSize: pageSize})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// eligibility returns the caller's eligibility verdict and the policy snapshot.
func (h *Handler) eligibility(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if h.eligibilityReader == nil {
		featureUnavailable(w, "affiliate eligibility")
		return
	}
	view, err := h.eligibilityReader.Eligibility(r.Context(), caller)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

// bonusStatus returns the caller's bonus grant state and current policy amounts.
func (h *Handler) bonusStatus(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	if h.bonus == nil {
		featureUnavailable(w, "affiliate bonus")
		return
	}
	status, err := h.bonus.BonusStatus(r.Context(), caller)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, status)
}

// checkin applies today's check-in bonus. Repeating the same day returns the
// already-claimed state without a second credit.
func (h *Handler) checkin(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	if h.bonus == nil {
		featureUnavailable(w, "affiliate check-in")
		return
	}
	grant, err := h.bonus.Checkin(r.Context(), caller)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, grant)
}

// adminPolicy serves the bonus policy read (GET) and CAS write (PUT).
func (h *Handler) adminPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	if h.bonusAdmin == nil {
		featureUnavailable(w, "affiliate policy")
		return
	}
	switch r.Method {
	case http.MethodGet:
		policy, err := h.bonusAdmin.GetBonusPolicy(r.Context())
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"policy": policy, "revision": policy.Revision})
	case http.MethodPut:
		var body struct {
			Policy           api.BonusPolicy `json:"policy"`
			ExpectedRevision int64           `json:"expected_revision"`
		}
		if !decodeOptional(w, r, &body) {
			return
		}
		revision, err := h.bonusAdmin.SaveBonusPolicy(r.Context(), actor, body.Policy, body.ExpectedRevision)
		if err != nil {
			writeClassified(w, err)
			return
		}
		policy, err := h.bonusAdmin.GetBonusPolicy(r.Context())
		if err != nil {
			writeClassified(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"policy": policy, "revision": revision})
	default:
		methodNotAllowed(w, "GET, PUT")
	}
}

// resetPolicy restores the built-in default bonus policy under CAS.
func (h *Handler) resetPolicy(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.admin(w, r)
	if !ok {
		return
	}
	if h.bonusAdmin == nil {
		featureUnavailable(w, "affiliate policy reset")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body struct {
		ExpectedRevision int64 `json:"expected_revision"`
	}
	if !decodeOptional(w, r, &body) {
		return
	}
	revision, err := h.bonusAdmin.ResetBonusPolicy(r.Context(), actor, body.ExpectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	policy, err := h.bonusAdmin.GetBonusPolicy(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"policy": policy, "revision": revision})
}

// admin resolves the administrator actor; a failure writes 403 and returns false.
func (h *Handler) admin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "affiliate.forbidden", "administrator authorization is required")
		return "", false
	}
	return actor, true
}

// decodeOptional decodes a JSON body that may be empty; an absent body leaves
// the zero-value request.
func decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.ContentLength == 0 {
		return true
	}
	if err := decodeJSON(w, r, dst); err != nil {
		return false
	}
	return true
}

// parsePaging reads the page and page_size query parameters, rejecting a
// missing/non-positive page and an out-of-range page_size.
func (h *Handler) parsePaging(w http.ResponseWriter, params url.Values) (int, int, bool) {
	page, pageSize, ok := httpx.ParsePageParams(params.Get("page"), params.Get("page_size"), 1, api.DefaultPageSize)
	if !ok {
		if _, err := strconv.Atoi(strings.TrimSpace(params.Get("page"))); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "affiliate.page", "page must be a positive integer")
		} else {
			httpx.WriteError(w, http.StatusBadRequest, "affiliate.page_size", "page_size must be between 1 and "+strconv.Itoa(api.MaxPageSize))
		}
		return 0, 0, false
	}
	if page < 1 {
		httpx.WriteError(w, http.StatusBadRequest, "affiliate.page", "page must be a positive integer")
		return 0, 0, false
	}
	if pageSize < 1 || pageSize > api.MaxPageSize {
		httpx.WriteError(w, http.StatusBadRequest, "affiliate.page_size", "page_size must be between 1 and "+strconv.Itoa(api.MaxPageSize))
		return 0, 0, false
	}
	return page, pageSize, true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return httpx.DecodeJSON(w, r, dst, maxJSONBody)
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	httpx.WriteError(w, http.StatusMethodNotAllowed, "affiliate.method", "method not allowed")
}

// writeClassified maps the capability's sentinels onto errclass classes and
// then onto statuses through Class.HTTPStatus.
func writeClassified(w http.ResponseWriter, err error) {
	class, code, message := classify(err)
	httpx.WriteError(w, class.HTTPStatus(), code, message)
}

func classify(err error) (errclass.Class, string, string) {
	switch {
	case errors.Is(err, api.ErrInvalidRequest):
		return errclass.ClassInvalid, "affiliate.invalid", err.Error()
	case errors.Is(err, api.ErrNotFound):
		return errclass.ClassNotFound, "affiliate.not_found", "affiliate code does not exist"
	case errors.Is(err, api.ErrForbidden):
		return errclass.ClassDenied, "affiliate.forbidden", "affiliate access forbidden"
	case errors.Is(err, api.ErrStoreUnavailable):
		return errclass.ClassUnavailable, "affiliate.unavailable", "affiliate store unavailable"
	}
	if code := errclass.Code(err); code != "" {
		return errclass.ClassOf(err), code, "affiliate request failed"
	}
	return errclass.ClassOf(err), "affiliate.internal", "affiliate request failed"
}
