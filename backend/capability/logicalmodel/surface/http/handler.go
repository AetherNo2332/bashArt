// Package http projects the public /api/models read catalog and the admin
// routing/group write surface. The public read never requires a principal;
// every /admin/ path is authorized before any capability method is reached.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/httpx"
)

const maxBody = 1 << 20

// Deps is the surface dependency statement.
type Deps struct {
	Directory api.Directory
	Admin     api.Admin
	Groups    api.Groups
	Authorize func(context.Context, *http.Request) (string, error)
	// Defaults is the injected model-default invariant. It is reached only
	// through the api.Defaults contract; no implementation is imported here.
	Defaults api.Defaults
	// Principal resolves the signed-in user id for /api/model-defaults. It is
	// nil-safe at construction: the user endpoints fail closed when absent.
	Principal func(r *http.Request) (userID string, err error)
	// Simulator is the admin route-simulation port. It is nil-safe at
	// construction: /simulate fails closed with 503 when not wired.
	Simulator api.Simulator
}

// Handler serves the public catalog, the user model defaults and the admin
// routing/configuration surface.
type Handler struct {
	directory api.Directory
	admin     api.Admin
	groups    api.Groups
	authorize func(context.Context, *http.Request) (string, error)
	defaults  api.Defaults
	principal func(r *http.Request) (userID string, err error)
	simulator api.Simulator
}

// New validates every dependency. Defaults, Principal and Simulator are
// optional: the catalog/admin routes stay usable when they are not wired,
// while the corresponding routes fail closed instead of panicking.
func New(deps Deps) (*Handler, error) {
	if deps.Directory == nil || deps.Admin == nil || deps.Groups == nil || deps.Authorize == nil {
		return nil, errors.New("logicalmodel/http: Directory, Admin, Groups and Authorize are required")
	}
	return &Handler{directory: deps.Directory, admin: deps.Admin, groups: deps.Groups,
		authorize: deps.Authorize, defaults: deps.Defaults, principal: deps.Principal, simulator: deps.Simulator}, nil
}

// ServeHTTP dispatches public reads and authorized admin writes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if path == "/api/models" && r.Method == http.MethodGet {
		models, err := h.directory.Models(r.Context(), false)
		writeResultStatus(w, http.StatusOK, models, err)
		return
	}
	if strings.HasPrefix(path, "/api/models/") && r.Method == http.MethodGet {
		code := strings.TrimPrefix(path, "/api/models/")
		if code == "" || strings.Contains(code, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		model, err := h.directory.ModelByCode(r.Context(), code)
		if err != nil {
			writeResultStatus(w, http.StatusOK, nil, err)
			return
		}
		body := map[string]any{"model": model}
		if model.ActiveRevisionID != "" {
			if revision, revErr := h.directory.Revision(r.Context(), model.ActiveRevisionID); revErr == nil {
				body["revision"] = revision
				if routes, routeErr := h.directory.Routes(r.Context(), revision.ID); routeErr == nil {
					body["routes"] = routes
				}
			}
		}
		writeResultStatus(w, http.StatusOK, body, nil)
		return
	}
	if path == "/api/model-defaults" {
		h.userDefaults(w, r)
		return
	}
	if !strings.HasPrefix(path, "/admin/") {
		writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
		return
	}
	actor, err := h.authorize(r.Context(), r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "logicalmodel.forbidden", "administrator authorization is required")
		return
	}
	h.adminRequest(w, r, path, actor)
}

// defaultResolveDTO is the wire shape of a resolved default. An unset default
// is reported with found=false and an empty model_id, never as an error.
// Revision is the stored row's CAS watermark so a client can write on the next
// request after a reload without colliding at revision 0.
type defaultResolveDTO struct {
	ModelID  string `json:"model_id"`
	Scope    string `json:"scope"`
	Found    bool   `json:"found"`
	Revision int64  `json:"revision,omitempty"`
}

// defaultRowDTO is the wire shape of a stored model-default row. api.ModelDefault
// carries no JSON tags, so the surface projects it explicitly.
type defaultRowDTO struct {
	ModelID    string `json:"model_id"`
	Scope      string `json:"scope"`
	ScopeID    string `json:"scope_id"`
	Capability string `json:"capability"`
	Revision   int64  `json:"revision"`
}

func defaultRow(row api.ModelDefault) defaultRowDTO {
	return defaultRowDTO{ModelID: row.ModelID, Scope: row.Scope, ScopeID: row.ScopeID,
		Capability: row.Capability, Revision: row.Revision}
}

// userDefaults serves the signed-in user's read/write surface. The scope is
// always forced to "user" with the resolved principal as its id; a client
// supplied scope is never trusted.
func (h *Handler) userDefaults(w http.ResponseWriter, r *http.Request) {
	if h.principal == nil || h.defaults == nil {
		writeError(w, http.StatusUnauthorized, "logicalmodel.unauthenticated", "sign-in is required")
		return
	}
	userID, err := h.principal(r)
	if err != nil || strings.TrimSpace(userID) == "" {
		writeError(w, http.StatusUnauthorized, "logicalmodel.unauthenticated", "sign-in is required")
		return
	}
	switch r.Method {
	case http.MethodGet:
		row, found, err := h.defaults.Resolve(r.Context(), r.URL.Query().Get("capability"), userID)
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		out := defaultResolveDTO{}
		if found {
			out.ModelID, out.Scope, out.Found, out.Revision = row.ModelID, row.Scope, true, row.Revision
		}
		writeResult(w, out, nil)
	case http.MethodPut:
		var body struct {
			Scope            string `json:"scope,omitempty"` // accepted for wire compatibility, never used
			Capability       string `json:"capability"`
			ModelID          string `json:"model_id"`
			ExpectedRevision int64  `json:"expected_revision"`
		}
		if !decode(w, r, &body) {
			return
		}
		row, err := h.defaults.Set(r.Context(), userID, api.ScopeUser, userID, body.Capability, body.ModelID, body.ExpectedRevision)
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		writeResult(w, defaultRow(row), nil)
	default:
		writeError(w, http.StatusMethodNotAllowed, "logicalmodel.method", "method not allowed")
	}
}

func (h *Handler) adminRequest(w http.ResponseWriter, r *http.Request, path, actor string) {
	switch {
	case path == "/admin/logical-models" && r.Method == http.MethodGet:
		items, err := h.directory.AdminModels(r.Context())
		writeResultStatus(w, http.StatusOK, items, err)
	case path == "/admin/logical-models" && r.Method == http.MethodPost:
		var body api.LogicalModel
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.CreateModel(r.Context(), actor, body)
		writeResultStatus(w, http.StatusCreated, item, err)
	case strings.HasPrefix(path, "/admin/logical-models/") && strings.HasSuffix(path, "/detail") && r.Method == http.MethodGet:
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/logical-models/"), "/detail")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		model, err := h.directory.Model(r.Context(), id)
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		body := map[string]any{"model": model, "routes": []api.Route{}, "price_skus": []api.PriceSKU{}}
		if model.ActiveRevisionID != "" {
			if revision, revErr := h.directory.Revision(r.Context(), model.ActiveRevisionID); revErr == nil {
				body["revision"] = revision
				if routes, routeErr := h.directory.Routes(r.Context(), revision.ID); routeErr == nil && routes != nil {
					body["routes"] = routes
				}
				if skus, skuErr := h.directory.PriceSKUs(r.Context(), revision.ID); skuErr == nil && skus != nil {
					body["price_skus"] = skus
				}
			}
		}
		writeResult(w, body, nil)
	case strings.HasPrefix(path, "/admin/logical-models/") && strings.HasSuffix(path, "/simulate"):
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/logical-models/"), "/simulate")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "logicalmodel.method", "method not allowed")
			return
		}
		h.simulate(w, r, actor, id)
	case strings.HasPrefix(path, "/admin/logical-models/") && strings.HasSuffix(path, "/revisions") && r.Method == http.MethodPost:
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/logical-models/"), "/revisions")
		var body struct {
			Spec     json.RawMessage `json:"capability_spec_json"`
			Defaults json.RawMessage `json:"default_options_json"`
		}
		if !decode(w, r, &body) {
			return
		}
		spec := string(body.Spec)
		if spec == "" {
			spec = "{}"
		}
		defaults := string(body.Defaults)
		if defaults == "" {
			defaults = "{}"
		}
		item, err := h.admin.PublishRevision(r.Context(), actor, id, spec, defaults)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/logical-models/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		id := strings.TrimPrefix(path, "/admin/logical-models/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		if r.Method == http.MethodDelete {
			writeResult(w, map[string]string{"status": "archived"}, h.admin.ArchiveModel(r.Context(), actor, id))
			return
		}
		var body api.LogicalModel
		if !decode(w, r, &body) {
			return
		}
		body.ID = id
		item, err := h.admin.UpdateModel(r.Context(), actor, body)
		writeResult(w, item, err)
	case path == "/admin/logical-routes" && r.Method == http.MethodPost:
		var body api.Route
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.SaveRoute(r.Context(), actor, body)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/logical-routes/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/admin/logical-routes/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		writeResult(w, map[string]string{"status": "deleted"}, h.admin.DeleteRoute(r.Context(), actor, id))
	case path == "/admin/logical-price-skus" && r.Method == http.MethodPost:
		var body api.PriceSKU
		if !decode(w, r, &body) {
			return
		}
		item, err := h.admin.SavePriceSKU(r.Context(), actor, body)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/logical-price-skus/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/admin/logical-price-skus/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		writeResult(w, map[string]string{"status": "deleted"}, h.admin.DeletePriceSKU(r.Context(), actor, id))
	case path == "/admin/user-groups" && r.Method == http.MethodGet:
		groups, err := h.groups.List(r.Context())
		writeResultStatus(w, http.StatusOK, groups, err)
	case path == "/admin/user-groups" && r.Method == http.MethodPost:
		var body api.UserGroup
		if !decode(w, r, &body) {
			return
		}
		item, err := h.groups.Create(r.Context(), actor, body)
		writeResultStatus(w, http.StatusCreated, item, err)
	case strings.HasPrefix(path, "/admin/user-groups/") && strings.HasSuffix(path, "/channels") && r.Method == http.MethodGet:
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/user-groups/"), "/channels")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		channels, err := h.groups.GroupChannels(r.Context(), id)
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		if channels == nil {
			channels = []string{}
		}
		writeResult(w, map[string]any{"channel_ids": channels}, nil)
	case strings.HasPrefix(path, "/admin/user-groups/") && strings.HasSuffix(path, "/channels") && r.Method == http.MethodPut:
		id := strings.TrimSuffix(strings.TrimPrefix(path, "/admin/user-groups/"), "/channels")
		var body struct {
			ChannelIDs []string `json:"channel_ids"`
		}
		if !decode(w, r, &body) {
			return
		}
		item, err := h.groups.UpdateChannels(r.Context(), actor, id, body.ChannelIDs)
		writeResult(w, item, err)
	case strings.HasPrefix(path, "/admin/user-groups/") && (r.Method == http.MethodPut || r.Method == http.MethodDelete):
		id := strings.TrimPrefix(path, "/admin/user-groups/")
		if id == "" || strings.Contains(id, "/") {
			writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
			return
		}
		if r.Method == http.MethodDelete {
			writeResult(w, map[string]string{"status": "deleted"}, h.groups.Delete(r.Context(), actor, id))
			return
		}
		var body api.UserGroup
		if !decode(w, r, &body) {
			return
		}
		body.ID = id
		item, err := h.groups.Update(r.Context(), actor, body)
		writeResult(w, item, err)
	case path == "/admin/model-defaults" && r.Method == http.MethodGet:
		if h.defaults == nil {
			writeError(w, http.StatusInternalServerError, "logicalmodel.error", "model defaults are not configured")
			return
		}
		items, err := h.defaults.List(r.Context(), r.URL.Query().Get("scope"), r.URL.Query().Get("scope_id"))
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		rows := make([]defaultRowDTO, 0, len(items))
		for _, item := range items {
			rows = append(rows, defaultRow(item))
		}
		writeResult(w, rows, nil)
	case path == "/admin/model-defaults" && r.Method == http.MethodPut:
		if h.defaults == nil {
			writeError(w, http.StatusInternalServerError, "logicalmodel.error", "model defaults are not configured")
			return
		}
		var body struct {
			Scope            string `json:"scope"`
			ScopeID          string `json:"scope_id"`
			Capability       string `json:"capability"`
			ModelID          string `json:"model_id"`
			ExpectedRevision int64  `json:"expected_revision"`
		}
		if !decode(w, r, &body) {
			return
		}
		row, err := h.defaults.Set(r.Context(), actor, body.Scope, body.ScopeID,
			body.Capability, body.ModelID, body.ExpectedRevision)
		if err != nil {
			writeResult(w, nil, err)
			return
		}
		writeResult(w, defaultRow(row), nil)
	default:
		writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
	}
}

// simulate is the admin read-only route-simulation endpoint. Authorization has
// already been enforced in ServeHTTP before method or body handling.
func (h *Handler) simulate(w http.ResponseWriter, r *http.Request, actor, id string) {
	if h.simulator == nil {
		writeError(w, http.StatusServiceUnavailable, "logicalmodel.unavailable", "route simulation is not configured")
		return
	}
	var body api.SimulationIntent
	if !decode(w, r, &body) {
		return
	}
	result, err := h.simulator.Simulate(r.Context(), actor, id, body)
	writeResult(w, result, err)
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	if err := httpx.DecodeJSON(w, r, target, maxBody); err != nil {
		if httpx.IsTooLarge(err) {
			writeError(w, http.StatusRequestEntityTooLarge, "logicalmodel.body", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "logicalmodel.json", "invalid JSON body")
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, value any, err error) {
	writeResultStatus(w, http.StatusOK, value, err)
}

func writeResultStatus(w http.ResponseWriter, status int, value any, err error) {
	if err != nil {
		code := http.StatusInternalServerError
		switch {
		case errors.Is(err, api.ErrNotFound), errors.Is(err, api.ErrGroupNotFound), errors.Is(err, api.ErrNoRoute),
			errors.Is(err, api.ErrDefaultNotFound):
			code = http.StatusNotFound
		case errors.Is(err, api.ErrConflict), errors.Is(err, api.ErrDefaultGroupProtected),
			errors.Is(err, api.ErrDefaultRevisionConflict):
			code = http.StatusConflict
		case errors.Is(err, api.ErrInvalid), errors.Is(err, api.ErrInvalidState), errors.Is(err, api.ErrCurrencyUnsupported),
			errors.Is(err, api.ErrGroupRatioOutOfRange), errors.Is(err, api.ErrRevisionImmutable),
			errors.Is(err, api.ErrCapabilityMismatch), errors.Is(err, api.ErrDefaultModelInvalid):
			code = http.StatusBadRequest
		case errors.Is(err, api.ErrRouteDispatchUncertain):
			code = http.StatusConflict
		case errors.Is(err, api.ErrChannelDirectoryUnavailable):
			code = http.StatusServiceUnavailable
		}
		writeError(w, code, "logicalmodel.error", err.Error())
		return
	}
	httpx.WriteJSON(w, status, value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}
