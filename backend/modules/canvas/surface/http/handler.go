// Package http projects the canvas domain onto its REST surface
// (/api/canvases...). It carries no business rule: principal resolution,
// authorization, field validation, idempotency and id generation all stay in
// the domain / capability layers. This adapter only decodes wire JSON, stamps
// the path canvas id and the HTTP user surface, and maps classified errors to
// HTTP status + machine-readable reason.
package http

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"bashart/backend/modules/canvas/api"
)

const maxBody = 1 << 20

// Deps is the surface's complete dependency statement: the canvas facades plus
// the authenticating principal resolver.
type Deps struct {
	Reader    api.Read
	Writer    api.Write
	Lifecycle api.Lifecycle
	Subscribe api.Subscribe
	Principal func(r *http.Request) (api.Principal, error)
}

// Handler serves /api/canvases and /api/canvases/{id}/... routes.
type Handler struct {
	reader    api.Read
	writer    api.Write
	lifecycle api.Lifecycle
	subscribe api.Subscribe
	principal func(r *http.Request) (api.Principal, error)
}

// New validates the surface dependencies (fail-closed).
func New(deps Deps) (*Handler, error) {
	if deps.Reader == nil || deps.Writer == nil || deps.Lifecycle == nil || deps.Subscribe == nil || deps.Principal == nil {
		return nil, errors.New("canvas/http: Reader, Writer, Lifecycle, Subscribe and Principal are required")
	}
	return &Handler{
		reader:    deps.Reader,
		writer:    deps.Writer,
		lifecycle: deps.Lifecycle,
		subscribe: deps.Subscribe,
		principal: deps.Principal,
	}, nil
}

// ServeHTTP routes one canvas REST request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if path == "/api/canvases" {
		switch r.Method {
		case http.MethodGet:
			h.listCanvases(w, r)
		case http.MethodPost:
			h.createCanvas(w, r)
		default:
			writeError(w, http.StatusMethodNotAllowed, "canvas.method", string(api.ReasonNotSupported), "method not allowed")
		}
		return
	}
	if !strings.HasPrefix(path, "/api/canvases/") {
		writeError(w, http.StatusNotFound, "canvas.route", string(api.ReasonEntityDeleted), "not found")
		return
	}
	rest := strings.TrimPrefix(path, "/api/canvases/")
	parts := strings.Split(rest, "/")
	if len(parts) == 1 {
		id := parts[0]
		if id == "" {
			writeError(w, http.StatusNotFound, "canvas.route", string(api.ReasonEntityDeleted), "not found")
			return
		}
		switch r.Method {
		case http.MethodGet:
			h.readCanvas(w, r, id)
		case http.MethodPatch:
			h.renameCanvas(w, r, id)
		case http.MethodDelete:
			h.deleteCanvas(w, r, id)
		default:
			writeError(w, http.StatusMethodNotAllowed, "canvas.method", string(api.ReasonNotSupported), "method not allowed")
		}
		return
	}
	if len(parts) != 2 || parts[0] == "" {
		writeError(w, http.StatusNotFound, "canvas.route", string(api.ReasonEntityDeleted), "not found")
		return
	}
	id, action := parts[0], parts[1]
	switch {
	case action == "commands" && r.Method == http.MethodPost:
		h.applyCommand(w, r, id)
	case action == "head" && r.Method == http.MethodGet:
		h.head(w, r, id)
	case action == "history" && r.Method == http.MethodGet:
		h.history(w, r, id)
	case action == "changes" && r.Method == http.MethodGet:
		h.changes(w, r, id)
	case action == "submissions" && r.Method == http.MethodPost:
		// The submission endpoint needs the task control plane, which is wired by
		// the full composition root (see SubmitHandler on POST
		// /api/canvases/{id}/submissions). A graph without task answers honestly.
		if _, ok := h.authenticate(w, r); !ok {
			return
		}
		writeError(w, http.StatusNotImplemented, "canvas.not_supported", string(api.ReasonNotSupported), "submission endpoint requires a task-capable composition")
	default:
		writeError(w, http.StatusNotFound, "canvas.route", string(api.ReasonEntityDeleted), "not found")
	}
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (api.Principal, bool) {
	principal, err := h.principal(r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "canvas.unauthenticated", string(api.ReasonUnauthorized), "authentication is required")
		return api.Principal{}, false
	}
	return principal, true
}

func (h *Handler) listCanvases(w http.ResponseWriter, r *http.Request) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	items, err := h.lifecycle.List(r.Context(), p)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if items == nil {
		items = []api.CanvasSummary{}
	}
	writeJSON(w, http.StatusOK, struct {
		Items []api.CanvasSummary `json:"items"`
	}{Items: items})
}

type titleRequest struct {
	Title string `json:"title"`
}

func (h *Handler) createCanvas(w http.ResponseWriter, r *http.Request) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request titleRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), "invalid request body")
		return
	}
	created, err := h.lifecycle.Create(r.Context(), p, request.Title)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *Handler) renameCanvas(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request titleRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), "invalid request body")
		return
	}
	summary, err := h.lifecycle.Rename(r.Context(), p, canvasID, request.Title)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (h *Handler) deleteCanvas(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if err := h.lifecycle.Delete(r.Context(), p, canvasID); err != nil {
		writeClassified(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) readCanvas(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	view, err := h.reader.Canvas(r.Context(), p, canvasID)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) applyCommand(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var command api.Command
	if err := decodeJSON(w, r, &command); err != nil {
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), "invalid command body")
		return
	}
	// The path is authoritative for canvas location, and this HTTP surface only
	// accepts the user face: program/agent writes enter through their own wiring,
	// never by self-declaring a surface label on a user request.
	if command.Surface != "" && command.Surface != api.SurfaceUser {
		writeError(w, http.StatusBadRequest, "canvas.invalid_command", string(api.ReasonInvalidCommand), "http command surface must be user")
		return
	}
	command.CanvasID = canvasID
	command.Surface = api.SurfaceUser
	receipt, err := h.writer.Apply(r.Context(), p, command)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, receipt)
}

func (h *Handler) head(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	page, err := h.reader.History(r.Context(), p, canvasID, "")
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Revision int64 `json:"revision"`
	}{Revision: page.Head})
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request, canvasID string) {
	p, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	page, err := h.reader.History(r.Context(), p, canvasID, api.Cursor(r.URL.Query().Get("cursor")))
	if err != nil {
		writeClassified(w, err)
		return
	}
	if page.Items == nil {
		page.Items = []api.HistoryItem{}
	}
	writeJSON(w, http.StatusOK, page)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	// Reject trailing JSON instead of silently accepting the first document.
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("trailing JSON after body")
	}
	return nil
}

func statusFor(reason api.Reason) int {
	switch reason {
	case api.ReasonInvalidCommand:
		return http.StatusBadRequest
	case api.ReasonOperationIDReused, api.ReasonRevisionMismatch, api.ReasonConflict:
		return http.StatusConflict
	case api.ReasonEntityDeleted:
		return http.StatusNotFound
	case api.ReasonUnauthorized:
		return http.StatusForbidden
	case api.ReasonNotSupported:
		return http.StatusNotImplemented
	default:
		return http.StatusInternalServerError
	}
}

func writeClassified(w http.ResponseWriter, err error) {
	var classified *api.Error
	if !errors.As(err, &classified) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{
			"code":    "canvas.internal",
			"message": "internal error",
		})
		return
	}
	body := map[string]any{
		"code":    "canvas." + string(classified.Reason),
		"reason":  string(classified.Reason),
		"message": classified.Error(),
	}
	if classified.Subcode != "" {
		body["subcode"] = classified.Subcode
	}
	if conflicts := classified.Conflicts; len(conflicts) > 0 {
		body["conflicts"] = conflicts
	}
	writeJSON(w, statusFor(classified.Reason), body)
}

func writeError(w http.ResponseWriter, status int, code, reason, message string) {
	body := map[string]any{"code": code, "message": message}
	if reason != "" {
		body["reason"] = reason
	}
	writeJSON(w, status, body)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
