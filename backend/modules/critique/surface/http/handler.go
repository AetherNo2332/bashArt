// Package http projects the critique service onto the non-canvas REST surface:
// start, progress, report, history, rereview, cancel and retry. It carries no
// business rule: principal resolution, scope authorization, state transitions
// and report validation stay in the module/review layer.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"bashart/backend/modules/critique/api"
)

const maxBody = 1 << 20

type service interface {
	StartReview(ctx context.Context, caller api.Caller, req api.StartReviewRequest) (api.ReviewView, error)
	GetReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	SyncReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	CancelReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	RetryReview(ctx context.Context, caller api.Caller, jobID string) (api.ReviewView, error)
	Rereview(ctx context.Context, caller api.Caller, reportID, idempotencyKey string) (api.ReviewView, error)
	ListReviews(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReviewJob, error)
	GetReport(ctx context.Context, caller api.Caller, reportID string) (api.ReportView, error)
	ListReports(ctx context.Context, caller api.Caller, source api.SourceRef) ([]api.ReportView, error)
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Service   service
	Principal func(r *http.Request) (api.Caller, error)
}

// Handler serves the /api/critique routes.
type Handler struct {
	service   service
	principal func(r *http.Request) (api.Caller, error)
}

// New validates the surface dependencies.
func New(deps Deps) (*Handler, error) {
	if deps.Service == nil || deps.Principal == nil {
		return nil, errors.New("critique/http: Service and Principal are required")
	}
	return &Handler{service: deps.Service, principal: deps.Principal}, nil
}

// ServeHTTP routes one critique REST request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	const prefix = "/api/critique/"
	if !strings.HasPrefix(path, prefix) {
		writeError(w, http.StatusNotFound, "critique.route", "not found")
		return
	}
	rest := strings.TrimPrefix(path, prefix)
	parts := strings.Split(rest, "/")
	switch {
	case rest == "reviews" && r.Method == http.MethodPost:
		h.startReview(w, r)
	case rest == "reviews" && r.Method == http.MethodGet:
		h.listReviews(w, r)
	case len(parts) == 2 && parts[0] == "reviews" && parts[1] != "" && r.Method == http.MethodGet:
		h.getReview(w, r, parts[1])
	case len(parts) == 3 && parts[0] == "reviews" && parts[1] != "" && parts[2] == "cancel" && r.Method == http.MethodPost:
		h.cancelReview(w, r, parts[1])
	case len(parts) == 3 && parts[0] == "reviews" && parts[1] != "" && parts[2] == "retry" && r.Method == http.MethodPost:
		h.retryReview(w, r, parts[1])
	case rest == "reports" && r.Method == http.MethodGet:
		h.listReports(w, r)
	case len(parts) == 2 && parts[0] == "reports" && parts[1] != "" && r.Method == http.MethodGet:
		h.getReport(w, r, parts[1])
	case len(parts) == 3 && parts[0] == "reports" && parts[1] != "" && parts[2] == "recheck" && r.Method == http.MethodPost:
		h.rereview(w, r, parts[1])
	default:
		writeError(w, http.StatusNotFound, "critique.route", "not found")
	}
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (api.Caller, bool) {
	caller, err := h.principal(r)
	if err != nil || strings.TrimSpace(caller.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "critique.unauthenticated", "authentication is required")
		return api.Caller{}, false
	}
	return caller, true
}

func (h *Handler) startReview(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.StartReviewRequest
	if !decode(w, r, &req) {
		return
	}
	view, err := h.service.StartReview(r.Context(), caller, req)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) listReviews(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	source, ok := sourceFromQuery(w, r.URL.Query())
	if !ok {
		return
	}
	items, err := h.service.ListReviews(r.Context(), caller, source)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) getReview(w http.ResponseWriter, r *http.Request, jobID string) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	// GET progress reconciles with the ordinary task store and advances the
	// state machine; refreshing the page recovers the same durable view.
	view, err := h.service.SyncReview(r.Context(), caller, jobID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) cancelReview(w http.ResponseWriter, r *http.Request, jobID string) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	view, err := h.service.CancelReview(r.Context(), caller, jobID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) retryReview(w http.ResponseWriter, r *http.Request, jobID string) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	view, err := h.service.RetryReview(r.Context(), caller, jobID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type recheckRequest struct {
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

func (h *Handler) rereview(w http.ResponseWriter, r *http.Request, reportID string) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req recheckRequest
	if !decodeOptional(w, r, &req) {
		return
	}
	view, err := h.service.Rereview(r.Context(), caller, reportID, req.IdempotencyKey)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, view)
}

func (h *Handler) getReport(w http.ResponseWriter, r *http.Request, reportID string) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	view, err := h.service.GetReport(r.Context(), caller, reportID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) listReports(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	source, ok := sourceFromQuery(w, r.URL.Query())
	if !ok {
		return
	}
	items, err := h.service.ListReports(r.Context(), caller, source)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func sourceFromQuery(w http.ResponseWriter, q url.Values) (api.SourceRef, bool) {
	source := api.SourceRef{
		Scope:    api.ScopeRef{Type: strings.TrimSpace(q.Get("scope_type")), ID: strings.TrimSpace(q.Get("scope_id"))},
		ObjectID: strings.TrimSpace(q.Get("object_id")),
		Version:  strings.TrimSpace(q.Get("version")),
		Kind:     strings.TrimSpace(q.Get("kind")),
	}
	if source.Kind == "" {
		source.Kind = api.SourceKindImage
	}
	if source.Scope.Type != api.ScopeTypeAsset || source.Scope.ID == "" || source.ObjectID == "" ||
		source.Kind != api.SourceKindImage {
		writeError(w, http.StatusBadRequest, "critique.source",
			"scope_type=asset, scope_id, object_id and kind=image are required")
		return api.SourceRef{}, false
	}
	return source, true
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "critique.json", "invalid JSON body")
		return false
	}
	if err := decoder.Decode(new(struct{})); err != io.EOF {
		writeError(w, http.StatusBadRequest, "critique.json", "trailing content after JSON body")
		return false
	}
	return true
}

func decodeOptional(w http.ResponseWriter, r *http.Request, target any) bool {
	if r.Body == nil {
		return true
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "critique.json", "body is too large or unreadable")
		return false
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return true
	}
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "critique.json", "invalid JSON body")
		return false
	}
	if err := decoder.Decode(new(struct{})); err != io.EOF {
		writeError(w, http.StatusBadRequest, "critique.json", "trailing content after JSON body")
		return false
	}
	return true
}

func writeClassified(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "critique.error"
	message := "critique request failed"
	switch {
	case errors.Is(err, api.ErrInvalidOutput):
		status, code, message = http.StatusUnprocessableEntity, "critique.invalid_output", err.Error()
	case errors.Is(err, api.ErrInvalid):
		status, code, message = http.StatusBadRequest, "critique.invalid", err.Error()
	case errors.Is(err, api.ErrDenied):
		status, code = http.StatusForbidden, "critique.denied"
	case errors.Is(err, api.ErrNotFound):
		status, code = http.StatusNotFound, "critique.not_found"
	case errors.Is(err, api.ErrSourceMissing):
		status, code, message = http.StatusNotFound, "critique.source_missing", err.Error()
	case errors.Is(err, api.ErrRubricMissing):
		status, code, message = http.StatusConflict, "critique.rubric_missing", err.Error()
	case errors.Is(err, api.ErrConflict):
		status, code, message = http.StatusConflict, "critique.conflict", err.Error()
	case errors.Is(err, api.ErrStale):
		status, code, message = http.StatusConflict, "critique.stale", err.Error()
	case errors.Is(err, api.ErrUnavailable):
		status, code, message = http.StatusServiceUnavailable, "critique.unavailable", err.Error()
	}
	writeError(w, status, code, message)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
