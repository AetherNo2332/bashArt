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
	"bashart/backend/foundation/httpx"
)

const (
	// route is the mount point of the surface.
	route = "/admin/settings"
	// catalogPath is the read-only key catalogue endpoint under the mount point.
	catalogPath = route + "/catalog"
	// catalogKey is the setting key that would collide with catalogPath. A real
	// key with this name takes priority over the catalogue endpoint.
	catalogKey = "catalog"
	// maxRequestBody caps one value: a setting is JSON, not an upload.
	maxRequestBody = 1 << 20
)

// CatalogReader is the optional read-only key catalogue port. The capability's
// Module satisfies it; a Store that does not simply has no catalogue endpoint
// and GET /admin/settings/catalog falls through to a plain key read.
type CatalogReader interface {
	KeyCatalog() []api.KeyDescriptor
}

// AppearanceResetter is the optional reset axis the capability exposes for the
// site appearance package only: DELETE /admin/settings/site_appearance.
type AppearanceResetter interface {
	ResetAppearance(ctx context.Context, actorID string) error
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Store     api.Store
	Authorize func(context.Context, *http.Request) (string, error)
}

// Handler serves GET, PUT and DELETE on /admin/settings.
type Handler struct {
	store     api.Store
	authorize func(context.Context, *http.Request) (string, error)
	catalog   CatalogReader
	reset     AppearanceResetter
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Store == nil {
		return nil, errors.New("policysettings/http: Deps.Store is required")
	}
	if deps.Authorize == nil {
		return nil, errors.New("policysettings/http: Deps.Authorize is required")
	}
	// The capability Module implements CatalogReader and AppearanceResetter;
	// wiring needs no extra dependency for these optional endpoints.
	catalog, _ := deps.Store.(CatalogReader)
	reset, _ := deps.Store.(AppearanceResetter)
	return &Handler{store: deps.Store, authorize: deps.Authorize, catalog: catalog, reset: reset}, nil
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
	case http.MethodDelete:
		h.resetAppearance(w, r, actor)
	default:
		w.Header().Set("Allow", h.allowFor(r.URL.Path))
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
	}
}

// allowFor reports the verbs the path accepts: the catalogue endpoint is
// read-only, the appearance endpoint also accepts DELETE, and every other path
// keeps the GET, PUT surface.
func (h *Handler) allowFor(path string) string {
	if h.catalogActive(path) {
		return "GET"
	}
	if keyFromPath(path) == api.KeySiteAppearance {
		return "GET, PUT, DELETE"
	}
	return "GET, PUT"
}

// catalogActive reports whether the path addresses the read-only key catalogue
// endpoint. A registered key named "catalog" takes priority: the path stays an
// ordinary key read/write and the catalogue is not served on it, so reading a
// real key via GET /admin/settings/{key} never degrades.
func (h *Handler) catalogActive(path string) bool {
	if h.catalog == nil || strings.TrimSuffix(path, "/") != catalogPath {
		return false
	}
	for _, descriptor := range h.catalog.KeyCatalog() {
		if !descriptor.Prefix && descriptor.Key == catalogKey {
			return false
		}
	}
	return true
}

// read serves GET /admin/settings?key=... (the key may also sit in the path).
// GET /admin/settings/catalog serves the read-only key catalogue unless a real
// key named "catalog" is registered.
func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("key"))
	if key == "" && h.catalogActive(r.URL.Path) {
		writeJSON(w, http.StatusOK, map[string]any{"keys": h.catalog.KeyCatalog()})
		return
	}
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
	if h.catalogActive(r.URL.Path) {
		w.Header().Set("Allow", "GET")
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
		return
	}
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

// resetAppearance serves DELETE /admin/settings/site_appearance: it removes the
// appearance row so the public projection fails closed to the empty default.
// The reset axis exists for the appearance key only; any other DELETE path is
// method-not-allowed.
func (h *Handler) resetAppearance(w http.ResponseWriter, r *http.Request, actor string) {
	key := keyFromPath(r.URL.Path)
	if key != api.KeySiteAppearance {
		w.Header().Set("Allow", h.allowFor(r.URL.Path))
		writeError(w, http.StatusMethodNotAllowed, "policysettings.method", "method not allowed")
		return
	}
	if h.reset == nil {
		writeClassified(w, api.ErrStoreUnavailable)
		return
	}
	if err := h.reset.ResetAppearance(r.Context(), actor); err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "reset", "key": key})
}

// settingBody is the wire projection of one row. Every value stays raw so an
// operator sees exactly what is stored, except the Linux.do connection: its
// client secret is never echoed, only whether one is stored.
func settingBody(setting api.Setting) map[string]any {
	return map[string]any{
		"key":        setting.Key,
		"value":      redactSettingValue(setting.Key, setting.Value),
		"updated_by": setting.UpdatedBy,
		"created_at": setting.CreatedAt,
		"updated_at": setting.UpdatedAt,
		"revision":   setting.Revision,
	}
}

// redactSettingValue is the single redaction point of the admin read axis. The
// Linux.do row is projected field by field without client_secret, reporting
// only has_client_secret; every other row is returned verbatim. A value that is
// not a JSON object is dropped instead of being echoed, so a malformed row can
// never smuggle a secret back onto the wire.
func redactSettingValue(key string, value json.RawMessage) any {
	if key != api.KeyLinuxDOConfig {
		return value
	}
	out := map[string]any{"has_client_secret": false}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(value, &fields); err != nil {
		return out
	}
	hasSecret := false
	if raw, ok := fields["client_secret"]; ok {
		var secret string
		hasSecret = json.Unmarshal(raw, &secret) == nil && strings.TrimSpace(secret) != ""
	}
	delete(fields, "client_secret")
	delete(fields, "has_client_secret")
	for name, raw := range fields {
		out[name] = raw
	}
	out["has_client_secret"] = hasSecret
	return out
}

// writeClassified maps the capability's sentinels onto errclass classes and then
// onto statuses through Class.HTTPStatus, so the transport never invents a
// status code of its own. Class and code are the sentinel's own values
// (foundation/errclass), never the driver's error text.
func writeClassified(w http.ResponseWriter, err error) {
	class, code, message := classify(err)
	writeError(w, class.HTTPStatus(), code, message)
}

// classify is the one place that decides the wire shape of a failure: the
// matched sentinel supplies the class and stable code, and the surface supplies
// the message an operator sees.
func classify(err error) (errclass.Class, string, string) {
	class, code := errclass.ClassOf(err), errclass.Code(err)
	switch {
	case errors.Is(err, api.ErrMissingKey):
		return class, code, "setting is not configured"
	case errors.Is(err, api.ErrInvalidKey), errors.Is(err, api.ErrUnknownKey),
		errors.Is(err, api.ErrInvalidValue), errors.Is(err, api.ErrInvalidActor):
		return class, code, err.Error()
	case errors.Is(err, api.ErrRevisionConflict):
		return class, code, "setting revision is stale"
	case errors.Is(err, api.ErrStoreUnavailable):
		return class, code, "settings store unavailable"
	}
	// Anything already classified keeps its class and code; everything else is
	// internal and its detail stays in the store, not on the wire.
	if code != "" {
		return class, code, "settings request failed"
	}
	return class, "policysettings.internal", "settings request failed"
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	httpx.WriteJSON(w, status, body)
}
