// Package http projects the workbench service onto the workbench REST surface.
// It carries no business rule: principal resolution, catalog validation, batch
// semantics and governance all stay in the module/capability layers.
package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/foundation/httpx"
	"bashart/backend/modules/workbench/api"
)

const maxBody = 1 << 20

type service interface {
	Submit(ctx context.Context, principal api.Principal, request api.TaskRequest) (api.Result, error)
	ListTools(ctx context.Context, includeDisabled bool) ([]api.Tool, error)
	ListAdminTools(ctx context.Context, principal api.Principal) ([]api.Tool, error)
	ListPresets(ctx context.Context, toolID string, includeDisabled bool) ([]api.Preset, error)
	SaveTool(ctx context.Context, principal api.Principal, tool api.Tool) (api.Tool, error)
	DeleteTool(ctx context.Context, principal api.Principal, id string) error
	SavePreset(ctx context.Context, principal api.Principal, preset api.Preset) (api.Preset, error)
	DeletePreset(ctx context.Context, principal api.Principal, id string) error
	ListTasks(ctx context.Context, principal api.Principal, limit, offset int) ([]api.TaskItem, int, error)
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Service   service
	Principal func(r *http.Request) (api.Principal, error)
}

// Handler serves /api/workbench routes.
type Handler struct {
	service   service
	principal func(r *http.Request) (api.Principal, error)
}

// New validates the surface dependencies.
func New(deps Deps) (*Handler, error) {
	if deps.Service == nil || deps.Principal == nil {
		return nil, errors.New("workbench/http: Service and Principal are required")
	}
	return &Handler{service: deps.Service, principal: deps.Principal}, nil
}

// ServeHTTP routes one workbench REST request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/api/workbench/tools" && r.Method == http.MethodGet:
		h.listTools(w, r)
	case strings.HasPrefix(path, "/api/workbench/tools/") && strings.HasSuffix(path, "/presets") && r.Method == http.MethodGet:
		toolID := strings.TrimSuffix(strings.TrimPrefix(path, "/api/workbench/tools/"), "/presets")
		if toolID == "" || strings.Contains(toolID, "/") {
			writeError(w, http.StatusNotFound, "workbench.route", "not found")
			return
		}
		h.listPresets(w, r, toolID)
	case path == "/api/workbench/tasks" && r.Method == http.MethodPost:
		h.submit(w, r)
	case path == "/api/workbench/tasks" && r.Method == http.MethodGet:
		h.listTasks(w, r)
	case path == "/api/workbench/admin/tools" && r.Method == http.MethodGet:
		h.listAdminTools(w, r)
	case path == "/api/workbench/admin/tools" && r.Method == http.MethodPost:
		h.saveTool(w, r, "")
	case strings.HasPrefix(path, "/api/workbench/admin/tools/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		id := strings.TrimPrefix(path, "/api/workbench/admin/tools/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "workbench.route", "not found")
			return
		}
		if r.Method == http.MethodDelete {
			h.deleteTool(w, r, id)
			return
		}
		h.saveTool(w, r, id)
	case path == "/api/workbench/admin/presets" && r.Method == http.MethodPost:
		h.savePreset(w, r, "")
	case strings.HasPrefix(path, "/api/workbench/admin/presets/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		id := strings.TrimPrefix(path, "/api/workbench/admin/presets/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "workbench.route", "not found")
			return
		}
		if r.Method == http.MethodDelete {
			h.deletePreset(w, r, id)
			return
		}
		h.savePreset(w, r, id)
	default:
		writeError(w, http.StatusNotFound, "workbench.route", "not found")
	}
}

func (h *Handler) listTools(w http.ResponseWriter, r *http.Request) {
	tools, err := h.service.ListTools(r.Context(), false)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": tools})
}

// listAdminTools serves the administrator catalog read: every tool, including
// disabled rows. The handler only authenticates the caller; the module's admin
// gate decides whether the principal may read the complete catalog.
func (h *Handler) listAdminTools(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	tools, err := h.service.ListAdminTools(r.Context(), principal)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if tools == nil {
		tools = []api.Tool{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tools": tools})
}

func (h *Handler) listPresets(w http.ResponseWriter, r *http.Request, toolID string) {
	presets, err := h.service.ListPresets(r.Context(), toolID, false)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"presets": presets})
}

func (h *Handler) submit(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var request api.TaskRequest
	if !decode(w, r, &request) {
		return
	}
	result, err := h.service.Submit(r.Context(), principal, request)
	if err != nil {
		writeClassified(w, err)
		return
	}
	status := http.StatusCreated
	if result.Replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, result)
}

func (h *Handler) listTasks(w http.ResponseWriter, r *http.Request) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	limit, offset := 20, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "workbench.limit", "invalid limit")
			return
		}
		limit = parsed
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "workbench.offset", "invalid offset")
			return
		}
		offset = parsed
	}
	items, total, err := h.service.ListTasks(r.Context(), principal, limit, offset)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

func (h *Handler) saveTool(w http.ResponseWriter, r *http.Request, id string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var tool api.Tool
	if !decode(w, r, &tool) {
		return
	}
	if id != "" {
		tool.ID = id
	}
	saved, err := h.service.SaveTool(r.Context(), principal, tool)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (h *Handler) deleteTool(w http.ResponseWriter, r *http.Request, id string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteTool(r.Context(), principal, id); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) savePreset(w http.ResponseWriter, r *http.Request, id string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var preset api.Preset
	if !decode(w, r, &preset) {
		return
	}
	if id != "" {
		preset.ID = id
	}
	saved, err := h.service.SavePreset(r.Context(), principal, preset)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (h *Handler) deletePreset(w http.ResponseWriter, r *http.Request, id string) {
	principal, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	if err := h.service.DeletePreset(r.Context(), principal, id); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) authenticate(w http.ResponseWriter, r *http.Request) (api.Principal, bool) {
	principal, err := h.principal(r)
	if err != nil || strings.TrimSpace(principal.UserID) == "" {
		writeError(w, http.StatusUnauthorized, "workbench.unauthenticated", "authentication is required")
		return api.Principal{}, false
	}
	return principal, true
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxBody); err != nil {
		if errors.Is(err, httpx.ErrTrailingData) {
			writeError(w, http.StatusBadRequest, "workbench.json", "trailing content after JSON body")
		} else {
			writeError(w, http.StatusBadRequest, "workbench.json", "invalid JSON body")
		}
		return false
	}
	return true
}

func writeClassified(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "workbench.error"
	switch {
	case errors.Is(err, api.ErrInvalid):
		status, code = http.StatusBadRequest, "workbench.invalid"
	case errors.Is(err, api.ErrDenied):
		status, code = http.StatusForbidden, "workbench.denied"
	case errors.Is(err, api.ErrNotFound):
		status, code = http.StatusNotFound, "workbench.not_found"
	case errors.Is(err, api.ErrConflict):
		status, code = http.StatusConflict, "workbench.conflict"
	case errors.Is(err, api.ErrBatchConflict):
		status, code = http.StatusConflict, "workbench.batch_conflict"
	case errors.Is(err, api.ErrFingerprintMismatch):
		status, code = http.StatusConflict, "workbench.fingerprint_mismatch"
	case errors.Is(err, api.ErrChargeLimitExceeded):
		status, code = http.StatusConflict, "workbench.charge_limit_exceeded"
	case errors.Is(err, api.ErrDisabled):
		status, code = http.StatusConflict, "workbench.disabled"
	case errors.Is(err, api.ErrUnavailable):
		status, code = http.StatusServiceUnavailable, "workbench.unavailable"
	}
	writeError(w, status, code, "workbench request failed")
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
