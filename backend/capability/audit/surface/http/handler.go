// Package http is the administrative HTTP surface of the audit capability. It
// projects api.Recorder onto wire JSON and maps classified errors to statuses;
// it holds no business rule of its own.
package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/errclass"
)

const maxRequestBody = 1 << 20

// Deps is the surface's complete dependency statement.
type Deps struct {
	Recorder api.Recorder
}

// Handler serves GET and POST on /admin/audit.
type Handler struct {
	recorder api.Recorder
}

// New validates the port.
func New(deps Deps) (*Handler, error) {
	if deps.Recorder == nil {
		return nil, errors.New("audit/http: Deps.Recorder is required")
	}
	return &Handler{recorder: deps.Recorder}, nil
}

// ServeHTTP routes the two supported methods.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		h.list(w, r)
	case http.MethodPost:
		h.append(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeError(w, http.StatusMethodNotAllowed, "audit.method", "method not allowed")
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := api.Filter{
		ActorUserID: query.Get("actor_user_id"),
		Action:      query.Get("action"),
		TargetType:  query.Get("target_type"),
		TargetID:    query.Get("target_id"),
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "audit.limit", "limit must be an integer")
			return
		}
		filter.Limit = limit
	}
	if raw := query.Get("offset"); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "audit.offset", "offset must be an integer")
			return
		}
		filter.Offset = offset
	}
	entries, total, err := h.recorder.Query(r.Context(), filter)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "total": total})
}

func (h *Handler) append(w http.ResponseWriter, r *http.Request) {
	var entry api.Entry
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&entry); err != nil {
		writeError(w, http.StatusBadRequest, "audit.body", "invalid JSON body")
		return
	}
	if err := dec.Decode(new(struct{})); err != io.EOF {
		writeError(w, http.StatusBadRequest, "audit.body", "trailing content after JSON body")
		return
	}
	if err := h.recorder.Append(r.Context(), entry); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "recorded"})
}

func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidEntry), errors.Is(err, api.ErrLimitOutOfRange):
		writeError(w, http.StatusBadRequest, errclass.Code(err), err.Error())
	case errors.Is(err, api.ErrStoreUnavailable):
		writeError(w, http.StatusServiceUnavailable, "audit.unavailable", "audit store unavailable")
	default:
		writeError(w, errclass.ClassOf(err).HTTPStatus(), errclass.Code(err), "audit request failed")
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
