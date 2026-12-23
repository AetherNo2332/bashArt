// Package http is the HTTP surface of capability/feedback. It projects the
// user feedback submission/listing axis and the administrator triage axis onto
// JSON endpoints, enforces fail-closed authentication/authorization, and maps
// classified errors with foundation/errclass and foundation/httpx.
package http

import (
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const maxJSONBody = 1 << 20

// Deps is the HTTP surface's complete dependency statement.
type Deps struct {
	UserFeedback  api.UserFeedback
	AdminFeedback api.AdminFeedback
	// UserID resolves the authenticated session caller; ok=false or empty fails closed with 401.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves an authenticated administrator actor; errors fail closed (401/403).
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the user and administrator feedback routes.
type Handler struct {
	user       api.UserFeedback
	admin      api.AdminFeedback
	userID     func(*http.Request) (string, bool)
	adminActor func(*http.Request) (string, error)
}

// New validates all required ports.
func New(deps Deps) (*Handler, error) {
	if deps.UserFeedback == nil || deps.AdminFeedback == nil {
		return nil, errors.New("feedback/http: UserFeedback and AdminFeedback ports are required")
	}
	if deps.UserID == nil || deps.AdminActor == nil {
		return nil, errors.New("feedback/http: Deps.UserID and Deps.AdminActor are required")
	}
	return &Handler{
		user:       deps.UserFeedback,
		admin:      deps.AdminFeedback,
		userID:     deps.UserID,
		adminActor: deps.AdminActor,
	}, nil
}

// ServeHTTP dispatches the feedback endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/feedbacks":
		h.userSubmit(w, r)
	case r.URL.Path == "/feedbacks/mine":
		h.userListMine(w, r)
	case r.URL.Path == "/admin/feedbacks":
		h.adminCollection(w, r)
	case strings.HasPrefix(r.URL.Path, "/admin/feedbacks/"):
		h.adminByID(w, r)
	default:
		httpx.WriteError(w, http.StatusNotFound, "feedback.route", "unknown feedback route")
	}
}

func (h *Handler) userSubmit(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	var req api.SubmitRequest
	if err := httpx.DecodeJSON(w, r, &req, maxJSONBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.body", "request body must be a JSON feedback object")
		return
	}
	created, err := h.user.Submit(r.Context(), caller, req)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, created)
}

func (h *Handler) userListMine(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.requireUser(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	page, pageSize, ok := httpx.ParsePageParams(params.Get("page"), params.Get("page_size"), 1, api.DefaultPageSize)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.invalid", "page and page_size must be integers")
		return
	}
	res, err := h.user.ListMine(r.Context(), caller, api.ListMineQuery{
		Page:     page,
		PageSize: pageSize,
		Status:   strings.TrimSpace(params.Get("status")),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) adminCollection(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.requireAdmin(w, r); !ok {
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	params := r.URL.Query()
	page, pageSize, ok := httpx.ParsePageParams(params.Get("page"), params.Get("page_size"), 1, api.DefaultPageSize)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.invalid", "page and page_size must be integers")
		return
	}
	res, err := h.admin.AdminList(r.Context(), api.AdminListQuery{
		Page:     page,
		PageSize: pageSize,
		Status:   strings.TrimSpace(params.Get("status")),
		Category: strings.TrimSpace(params.Get("category")),
		UserID:   strings.TrimSpace(params.Get("user_id")),
		Keyword:  strings.TrimSpace(params.Get("keyword")),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (h *Handler) adminByID(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	rest := strings.TrimPrefix(r.URL.Path, "/admin/feedbacks/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) == 1 && parts[0] != "" {
		switch r.Method {
		case http.MethodGet:
			h.adminGet(w, r, parts[0])
		case http.MethodPatch:
			h.adminUpdate(w, r, actor, parts[0])
		case http.MethodDelete:
			h.adminDelete(w, r, actor, parts[0])
		default:
			methodNotAllowed(w, "GET, PATCH, DELETE")
		}
		return
	}
	if len(parts) == 2 && parts[0] != "" && parts[1] == "archive" {
		if r.Method != http.MethodPost {
			methodNotAllowed(w, "POST")
			return
		}
		h.adminArchive(w, r, actor, parts[0])
		return
	}
	httpx.WriteError(w, http.StatusNotFound, "feedback.route", "unknown feedback route")
}

func (h *Handler) adminGet(w http.ResponseWriter, r *http.Request, id string) {
	fb, err := h.admin.AdminGet(r.Context(), id)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, fb)
}

func (h *Handler) adminUpdate(w http.ResponseWriter, r *http.Request, actor, id string) {
	var body struct {
		Status           *string `json:"status"`
		AdminReply       *string `json:"admin_reply"`
		ExpectedRevision *int64  `json:"expected_revision"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.body", "request body must be a JSON feedback patch")
		return
	}
	expectedRevision, ok := parseExpectedRevision(w, body.ExpectedRevision)
	if !ok {
		return
	}
	updated, err := h.admin.AdminUpdate(r.Context(), actor, id, api.AdminUpdateRequest{
		Status:           body.Status,
		AdminReply:       body.AdminReply,
		ExpectedRevision: expectedRevision,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) adminArchive(w http.ResponseWriter, r *http.Request, actor, id string) {
	var body struct {
		ExpectedRevision *int64 `json:"expected_revision"`
	}
	if err := httpx.DecodeJSON(w, r, &body, maxJSONBody); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.body", "request body must be a JSON feedback archive request")
		return
	}
	expectedRevision, ok := parseExpectedRevision(w, body.ExpectedRevision)
	if !ok {
		return
	}
	archived, err := h.admin.AdminArchive(r.Context(), actor, id, expectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, archived)
}

func (h *Handler) adminDelete(w http.ResponseWriter, r *http.Request, actor, id string) {
	if err := h.admin.AdminDelete(r.Context(), actor, id); err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *Handler) requireUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	caller, ok := h.userID(r)
	if !ok || strings.TrimSpace(caller) == "" {
		httpx.WriteError(w, http.StatusUnauthorized, "feedback.unauthenticated", "authentication is required")
		return "", false
	}
	return caller, true
}

func (h *Handler) requireAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, err := h.adminActor(r)
	if err != nil {
		if errclass.ClassOf(err) == errclass.ClassUnauthenticated {
			httpx.WriteError(w, http.StatusUnauthorized, "feedback.unauthenticated", "authentication is required")
			return "", false
		}
		httpx.WriteError(w, http.StatusForbidden, "feedback.forbidden", "administrator authorization is required")
		return "", false
	}
	if strings.TrimSpace(actor) == "" {
		httpx.WriteError(w, http.StatusUnauthorized, "feedback.unauthenticated", "authentication is required")
		return "", false
	}
	return actor, true
}

func parseExpectedRevision(w http.ResponseWriter, raw *int64) (int64, bool) {
	if raw == nil {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.revision", "expected_revision is required")
		return 0, false
	}
	if *raw < 1 {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.revision", "expected_revision must be a positive integer")
		return 0, false
	}
	return *raw, true
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	httpx.WriteError(w, http.StatusMethodNotAllowed, "feedback.method", "method not allowed")
}

func writeClassified(w http.ResponseWriter, err error) {
	class, code, message := classify(err)
	httpx.WriteError(w, class.HTTPStatus(), code, message)
}

func classify(err error) (errclass.Class, string, string) {
	switch {
	case errors.Is(err, api.ErrInvalid):
		return errclass.ClassInvalid, "feedback.invalid", err.Error()
	case errors.Is(err, api.ErrUnauthenticated):
		return errclass.ClassUnauthenticated, "feedback.unauthenticated", "authentication is required"
	case errors.Is(err, api.ErrForbidden):
		return errclass.ClassDenied, "feedback.forbidden", "administrator authorization is required"
	case errors.Is(err, api.ErrNotFound):
		return errclass.ClassNotFound, "feedback.not_found", "feedback does not exist"
	case errors.Is(err, api.ErrConflict):
		return errclass.ClassConflict, "feedback.conflict", err.Error()
	case errors.Is(err, api.ErrUnavailable):
		return errclass.ClassUnavailable, "feedback.unavailable", "feedback service unavailable"
	}
	return errclass.ClassOf(err), httpx.ClassifiedCode(err, "feedback.internal"), "feedback request failed"
}
