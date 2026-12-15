// Package http is the administrative HTTP surface of capability/policysettings.
// It projects api.Store onto wire JSON and maps classified errors to statuses; it
// holds no policy of its own, so every rule it enforces is also enforced for
// in-process callers.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
)

const (
	// route is the mount point of the surface.
	route = "/admin/settings"
	// maxRequestBody caps one value: a setting is JSON, not an upload.
	maxRequestBody = 1 << 20
)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Store     api.Store
	Authorize func(context.Context, *http.Request) (string, error)
}

// Handler serves GET and PUT on /admin/settings.
type Handler struct {
	store     api.Store
	authorize func(context.Context, *http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Store == nil {
		return nil, errors.New("policysettings/http: Deps.Store is required")
	}
	if deps.Authorize == nil {
		return nil, errors.New("policysettings/http: Deps.Authorize is required")
	}
	return &Handler{store: deps.Store, authorize: deps.Authorize}, nil
}

// ServeHTTP routes the two supported verbs.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	actor = strings.TrimSpace(actor)
	if err != nil || actor == "" {
		writeError(w, http.StatusForbidden, "policysettings.forbidden", "administrator authorization is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.read(w, r)
	case http.MethodPut:
		h.write(w, r, actor)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
	}
}

// read serves GET /admin/settings?key=... (the key may also sit in the path).
func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" {
		key = keyFromPath(r.URL.Path)
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "policysettings.key", "a setting key is required")
		return
	}
	setting, ok, err := h.store.Get(r.Context(), key)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if !ok {
		writeClassified(w, api.ErrMissingKey)
		return
	}
	writeJSON(w, http.StatusOK, settingBody(setting))
}

// write serves PUT /admin/settings/{key}; the body is the raw JSON value.
func (h *Handler) write(w http.ResponseWriter, r *http.Request, actor string) {
	key := keyFromPath(r.URL.Path)
	if key == "" {
		writeError(w, http.StatusBadRequest, "policysettings.key", "the path must be "+route+"/{key}")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBody))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "policysettings.body", "request body is too large")
		return
	}
	expectedRevision := int64(0)
	if raw := r.URL.Query().Get("expected_revision"); raw != "" {
		parsed, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, "policysettings.revision", "expected_revision must be a non-negative integer")
			return
		}
		expectedRevision = parsed
	}
	setting, err := h.store.Set(r.Context(), actor, key, json.RawMessage(body), expectedRevision)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "stored", "key": key, "revision": setting.Revision})
}

// keyFromPath returns the trailing path segment of /admin/settings/{key}.
func keyFromPath(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	prefix := route + "/"
	if !strings.HasPrefix(trimmed, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
}

// settingBody is the wire projection of one row; the value stays raw so an
// operator sees exactly what is stored.
func settingBody(setting api.Setting) map[string]any {
	return map[string]any{
		"key":        setting.Key,
		"value":      setting.Value,
		"updated_by": setting.UpdatedBy,
		"created_at": setting.CreatedAt,
		"updated_at": setting.UpdatedAt,
		"revision":   setting.Revision,
	}
}

// writeClassified maps the capability's sentinels onto errclass classes and then
// onto statuses through Class.HTTPStatus, so the transport never invents a
// status code of its own. Codes are stable strings, never the driver's error.
func writeClassified(w http.ResponseWriter, err error) {
	class, code, message := classify(err)
	writeError(w, class.HTTPStatus(), code, message)
}

// classify is the one place that decides the wire shape of a failure.
func classify(err error) (errclass.Class, string, string) {
	switch {
	case errors.Is(err, api.ErrMissingKey):
		return errclass.ClassNotFound, "policysettings.missing", "setting is not configured"
	case errors.Is(err, api.ErrInvalidKey):
		return errclass.ClassInvalid, "policysettings.key", err.Error()
	case errors.Is(err, api.ErrUnknownKey):
		return errclass.ClassInvalid, "policysettings.unknown_key", err.Error()
	case errors.Is(err, api.ErrInvalidValue):
		return errclass.ClassInvalid, "policysettings.value", err.Error()
	case errors.Is(err, api.ErrInvalidActor):
		return errclass.ClassInvalid, "policysettings.actor", err.Error()
	case errors.Is(err, api.ErrRevisionConflict):
		return errclass.ClassConflict, "policysettings.conflict", "setting revision is stale"
	case errors.Is(err, api.ErrStoreUnavailable):
		return errclass.ClassUnavailable, "policysettings.unavailable", "settings store unavailable"
	}
	// Anything already classified keeps its class and code; everything else is
	// internal and its detail stays in the store, not on the wire.
	if code := errclass.Code(err); code != "" {
		return errclass.ClassOf(err), code, "settings request failed"
	}
	return errclass.ClassOf(err), "policysettings.internal", "settings request failed"
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
