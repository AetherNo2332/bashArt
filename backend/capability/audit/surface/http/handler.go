// Package http is the administrative HTTP surface of the audit capability. It
// projects api.Recorder onto wire JSON and maps classified errors to statuses;
// it holds no business rule of its own.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/audit/api"
	"bashart/backend/foundation/errclass"
)

const maxRequestBody = 1 << 20

// Deps is the surface's complete dependency statement.
type Deps struct {
	Recorder api.Recorder
	// Authorize resolves the live administrator session. A nil port fails
	// closed so an unguarded handler cannot be mounted by accident.
	Authorize func(context.Context, *http.Request) (string, error)
}

// Handler serves GET and POST on /admin/audit.
type Handler struct {
	recorder  api.Recorder
	authorize func(context.Context, *http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Recorder == nil {
		return nil, errors.New("audit/http: Deps.Recorder is required")
	}
	if deps.Authorize == nil {
		return nil, errors.New("audit/http: Deps.Authorize is required")
	}
	return &Handler{recorder: deps.Recorder, authorize: deps.Authorize}, nil
}

// ServeHTTP routes the two supported methods.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	actor = strings.TrimSpace(actor)
	if err != nil || actor == "" {
		writeError(w, http.StatusForbidden, "audit.forbidden", "administrator authorization is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.list(w, r)
	case http.MethodPost:
		h.append(w, r, actor)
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
		Reason:      query.Get("reason"),
		Result:      query.Get("result"),
		IP:          query.Get("ip"),
		UserAgent:   query.Get("user_agent"),
		SessionRef:  query.Get("session_ref"),
	}
	if raw := query.Get("from"); raw != "" {
		from, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "audit.from", "from must be RFC3339")
			return
		}
		filter.From = from
	}
	if raw := query.Get("to"); raw != "" {
		to, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "audit.to", "to must be RFC3339")
			return
		}
		filter.To = to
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

func (h *Handler) append(w http.ResponseWriter, r *http.Request, actor string) {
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
	// The authorized administrator is the only actor this endpoint can attest;
	// a caller-supplied actor id is overwritten rather than trusted.
	entry.ActorUserID = actor
	// The journal stamps CreatedAt from its own clock. Keeping the field in the
	// wire shape but resetting it here means a caller cannot backdate an entry.
	entry.CreatedAt = time.Time{}
	if err := h.recorder.Append(r.Context(), entry); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "recorded"})
}

// writeClassified maps a classified error onto its status code and a fixed,
// redacted message. The validation detail stays server-side: an error message
// may name columns, ids or other internals and is never echoed to the caller.
func writeClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidEntry), errors.Is(err, api.ErrLimitOutOfRange):
		writeError(w, http.StatusBadRequest, classifiedCode(err, "audit.invalid_request"), "audit request rejected")
	case errors.Is(err, api.ErrStoreUnavailable):
		writeError(w, http.StatusServiceUnavailable, classifiedCode(err, "audit.unavailable"), "audit store unavailable")
	default:
		writeError(w, errclass.ClassOf(err).HTTPStatus(), classifiedCode(err, "audit.internal"), "audit request failed")
	}
}

// classifiedCode keeps the stable code of a classified error and falls back to
// the capability's own code when the error carries none.
func classifiedCode(err error, fallback string) string {
	if code := errclass.Code(err); code != "" {
		return code
	}
	return fallback
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
