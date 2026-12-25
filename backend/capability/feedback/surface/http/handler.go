// Package http is the HTTP surface of capability/feedback. It projects the
// caller's submission axis, the administrator triage axis and the triage read
// onto wire JSON and maps classified errors to statuses. It holds no feedback
// rule: the caller is always the resolved session, never a request field.
package http

import (
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const (
	// userRoute is the caller's own submission endpoint: POST submits, GET pages
	// the caller's own items. The mount follows the identity/assets root family:
	// the frontend runtime sends /api/feedback and the dev proxy strips /api, so
	// the backend serves the bare root path.
	userRoute = "/feedback"
	// adminRoute is the administrator listing.
	adminRoute = "/admin/feedback"
	// adminRoutePrefix addresses one feedback row for triage.
	adminRoutePrefix = adminRoute + "/"
	// maxJSONBody caps one submission or triage payload.
	maxJSONBody = 1 << 20
)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Submitter api.FeedbackSubmitter
	Reader    api.FeedbackReader
	Admin     api.FeedbackAdmin
	// UserID resolves the live session caller; ok=false fails closed with 401.
	UserID func(*http.Request) (string, bool)
	// AdminActor resolves a live administrator actor; any error fails closed.
	AdminActor func(*http.Request) (string, error)
}

// Handler serves the feedback routes.
type Handler struct {
	submitter  api.FeedbackSubmitter
	reader     api.FeedbackReader
	admin      api.FeedbackAdmin
	userID     func(*http.Request) (string, bool)
	adminActor func(*http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Submitter == nil || deps.Reader == nil || deps.Admin == nil {
		return nil, errors.New("feedback/http: the submitter, reader and admin ports are required")
	}
	if deps.UserID == nil || deps.AdminActor == nil {
		return nil, errors.New("feedback/http: Deps.UserID and Deps.AdminActor are required")
	}
	return &Handler{
		submitter: deps.Submitter, reader: deps.Reader, admin: deps.Admin,
		userID: deps.UserID, adminActor: deps.AdminActor,
	}, nil
}

// ServeHTTP routes the feedback endpoints.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == userRoute:
		h.userFeedback(w, r)
	case r.URL.Path == adminRoute:
		h.adminFeedback(w, r)
	case strings.HasPrefix(r.URL.Path, adminRoutePrefix):
		h.adminFeedbackByID(w, r)
	default:
		httpx.WriteError(w, http.StatusNotFound, "feedback.route", "unknown feedback route")
	}
}

// ---------------------------------------------------------------------------
// Caller submission axis
// ---------------------------------------------------------------------------

func (h *Handler) userFeedback(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.userID(r)
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "feedback.unauthenticated", "authentication is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.myFeedbacks(w, r, caller)
	case http.MethodPost:
		h.submit(w, r, caller)
	default:
		methodNotAllowed(w, "GET, POST")
	}
}

func (h *Handler) myFeedbacks(w http.ResponseWriter, r *http.Request, caller string) {
	page, pageSize := parsePageParams(w, r)
	if page == 0 {
		return
	}
	result, err := h.reader.MyFeedbacks(r.Context(), caller, api.MyFeedbackQuery{Page: page, PageSize: pageSize})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, callerProjection(result))
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request, caller string) {
	var body struct {
		Title                 string   `json:"title"`
		Content               string   `json:"content"`
		Kind                  string   `json:"kind"`
		Contact               string   `json:"contact"`
		AttachmentResourceIDs []string `json:"attachment_resource_ids"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.body", "request body must be a JSON feedback object")
		return
	}
	// The payload carries no user id, user name or user email: those facts are
	// snapshotted server-side from the resolved session.
	created, err := h.submitter.SubmitFeedback(r.Context(), caller, api.SubmitFeedbackInput{
		Title: body.Title, Content: body.Content, Kind: body.Kind, Contact: body.Contact,
		AttachmentResourceIDs: body.AttachmentResourceIDs,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, callerFeedbackProjection(created))
}

// ---------------------------------------------------------------------------
// Administrator triage axis
// ---------------------------------------------------------------------------

func (h *Handler) adminFeedback(w http.ResponseWriter, r *http.Request) {
	if _, err := h.adminActor(r); err != nil {
		httpx.WriteError(w, http.StatusForbidden, "feedback.forbidden", "administrator authorization is required")
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	page, pageSize := parsePageParams(w, r)
	if page == 0 {
		return
	}
	params := r.URL.Query()
	result, err := h.admin.PageFeedbacks(r.Context(), api.AdminFeedbackQuery{
		Page: page, PageSize: pageSize,
		Status:  strings.TrimSpace(params.Get("status")),
		Kind:    strings.TrimSpace(params.Get("kind")),
		Keyword: strings.TrimSpace(params.Get("q")),
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) adminFeedbackByID(w http.ResponseWriter, r *http.Request) {
	actor, err := h.adminActor(r)
	if err != nil {
		httpx.WriteError(w, http.StatusForbidden, "feedback.forbidden", "administrator authorization is required")
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, adminRoutePrefix), "/")
	if id == "" || strings.Contains(id, "/") {
		httpx.WriteError(w, http.StatusNotFound, "feedback.route", "unknown feedback route")
		return
	}
	switch r.Method {
	case http.MethodPatch:
		h.handleByID(w, r, actor, id)
	case http.MethodDelete:
		if err := h.admin.DeleteFeedback(r.Context(), actor, id); err != nil {
			writeClassified(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(w, "PATCH, DELETE")
	}
}

// handleByID applies one triage decision. The optional reply is the
// user-visible answer: nil leaves it unchanged, an empty string clears it.
func (h *Handler) handleByID(w http.ResponseWriter, r *http.Request, actor, id string) {
	var body struct {
		Status    string  `json:"status"`
		AdminNote *string `json:"admin_note"`
		Reply     *string `json:"reply"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.body", "request body must be a JSON feedback handling object")
		return
	}
	updated, err := h.admin.HandleFeedback(r.Context(), actor, id, api.HandleFeedbackInput{
		Status: body.Status, AdminNote: body.AdminNote, Reply: body.Reply,
	})
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

// ---------------------------------------------------------------------------
// Caller-facing projection
// ---------------------------------------------------------------------------

// callerFeedbackProjection blanks the internal administrator note of one row
// before it is written to the submitter. admin_note is the administrator's
// private working note; reply is the answer the submitter is meant to read, so
// the shared api.Feedback JSON shape must be scrubbed on this side only.
func callerFeedbackProjection(feedback api.Feedback) api.Feedback {
	feedback.AdminNote = ""
	return feedback
}

// callerProjection applies the submitter projection to one page.
func callerProjection(page api.FeedbackPage) api.FeedbackPage {
	items := make([]api.Feedback, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, callerFeedbackProjection(item))
	}
	page.Items = items
	return page
}

// ---------------------------------------------------------------------------
// Query and decode helpers
// ---------------------------------------------------------------------------

// parsePageParams returns the caller's pagination or writes a 400 and returns a
// zero page. A malformed value is refused instead of silently using the
// default, so a broken client query stays visible.
func parsePageParams(w http.ResponseWriter, r *http.Request) (int, int) {
	params := r.URL.Query()
	page, pageSize, ok := httpx.ParsePageParams(params.Get("page"), params.Get("page_size"), 1, api.DefaultPageSize)
	if !ok {
		httpx.WriteError(w, http.StatusBadRequest, "feedback.pagination", "page and page_size must be integers")
		return 0, 0
	}
	return page, pageSize
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return httpx.DecodeJSON(w, r, dst, maxJSONBody)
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
	case errors.Is(err, api.ErrInvalidRequest):
		return errclass.ClassInvalid, "feedback.invalid", err.Error()
	case errors.Is(err, api.ErrNotFound):
		return errclass.ClassNotFound, "feedback.not_found", "feedback does not exist"
	case errors.Is(err, api.ErrForbidden):
		return errclass.ClassDenied, "feedback.forbidden", "feedback action is not permitted"
	case errors.Is(err, api.ErrStoreUnavailable):
		return errclass.ClassUnavailable, "feedback.unavailable", "feedback store unavailable"
	}
	if code := errclass.Code(err); code != "" {
		return errclass.ClassOf(err), code, "feedback request failed"
	}
	return errclass.ClassOf(err), "feedback.internal", "feedback request failed"
}
