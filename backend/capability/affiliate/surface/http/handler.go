// Package http is the HTTP surface of capability/affiliate. It projects the
// api.Binder / api.SettingsReader / api.CommissionReader contracts onto wire
// JSON and maps classified errors to statuses. It holds no affiliate rule: the
// referred user is always the resolved session, never a request field.
package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/errclass"
)

const maxJSONBody = 1 << 20

// Deps is the surface's complete dependency statement.
type Deps struct {
	Binder      api.Binder
	Settings    api.SettingsReader
	Commissions api.CommissionReader
	// UserID resolves the live session caller; ok=false fails closed with 401.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator actor; any error fails closed.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the /affiliate routes.
type Handler struct {
	binder      api.Binder
	settings    api.SettingsReader
	commissions api.CommissionReader
	userID      func(*http.Request) (string, bool)
	adminActor  func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Binder == nil || deps.Settings == nil || deps.Commissions == nil {
		return nil, errors.New("affiliate/http: Deps.Binder, Deps.Settings and Deps.Commissions are required")
	}
	if deps.UserID == nil || deps.AdminActor == nil {
		return nil, errors.New("affiliate/http: Deps.UserID and Deps.AdminActor are required")
	}
	return &Handler{
		binder: deps.Binder, settings: deps.Settings, commissions: deps.Commissions,
		userID: deps.UserID, adminActor: deps.AdminActor,
	}, nil
}

// ServeHTTP routes the affiliate endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/affiliate/bind":
		h.bind(w, r)
	case "/affiliate/settings":
		h.readSettings(w, r)
	case "/affiliate/admin/commissions":
		h.adminCommissions(w, r)
	default:
		writeError(w, http.StatusNotFound, "affiliate.route", "unknown affiliate route")
	}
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
		writeError(w, http.StatusUnauthorized, "affiliate.unauthenticated", "authentication is required")
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var body bindRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "affiliate.body", "request body must be a JSON object with code")
		return
	}
	promoter, err := h.binder.Bind(r.Context(), api.BindRequest{Code: body.Code, ReferredUserID: caller})
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"promoter_user_id": promoter})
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
	writeJSON(w, http.StatusOK, settings)
}

// adminCommissions pages commission records for administrators.
func (h *Handler) adminCommissions(w http.ResponseWriter, r *http.Request) {
	if _, err := h.adminActor(r); err != nil {
		writeError(w, http.StatusForbidden, "affiliate.forbidden", "administrator authorization is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	query := api.CommissionQuery{}
	if raw := strings.TrimSpace(params.Get("page")); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil || page < 1 {
			writeError(w, http.StatusBadRequest, "affiliate.page", "page must be a positive integer")
			return
		}
		query.Page = page
	}
	if raw := strings.TrimSpace(params.Get("page_size")); raw != "" {
		pageSize, err := strconv.Atoi(raw)
		if err != nil || pageSize < 1 || pageSize > api.MaxPageSize {
			writeError(w, http.StatusBadRequest, "affiliate.page_size", "page_size must be between 1 and "+strconv.Itoa(api.MaxPageSize))
			return
		}
		query.PageSize = pageSize
	}
	page, err := h.commissions.ListCommissions(r.Context(), query)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxJSONBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing data after JSON body")
	}
	return nil
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "affiliate.method", "method not allowed")
}

// writeClassified maps the capability's sentinels onto errclass classes and
// then onto statuses through Class.HTTPStatus.
func writeClassified(w http.ResponseWriter, err error) {
	class, code, message := classify(err)
	writeError(w, class.HTTPStatus(), code, message)
}

func classify(err error) (errclass.Class, string, string) {
	switch {
	case errors.Is(err, api.ErrInvalidRequest):
		return errclass.ClassInvalid, "affiliate.invalid", err.Error()
	case errors.Is(err, api.ErrNotFound):
		return errclass.ClassNotFound, "affiliate.not_found", "affiliate code does not exist"
	case errors.Is(err, api.ErrStoreUnavailable):
		return errclass.ClassUnavailable, "affiliate.unavailable", "affiliate store unavailable"
	}
	if code := errclass.Code(err); code != "" {
		return errclass.ClassOf(err), code, "affiliate request failed"
	}
	return errclass.ClassOf(err), "affiliate.internal", "affiliate request failed"
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}