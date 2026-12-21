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
}

// Handler serves the public catalog and the admin routing configuration.
type Handler struct {
	directory api.Directory
	admin     api.Admin
	groups    api.Groups
	authorize func(context.Context, *http.Request) (string, error)
}

// New validates every dependency.
func New(deps Deps) (*Handler, error) {
	if deps.Directory == nil || deps.Admin == nil || deps.Groups == nil || deps.Authorize == nil {
		return nil, errors.New("logicalmodel/http: Directory, Admin, Groups and Authorize are required")
	}
	return &Handler{directory: deps.Directory, admin: deps.Admin, groups: deps.Groups, authorize: deps.Authorize}, nil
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
	default:
		writeError(w, http.StatusNotFound, "logicalmodel.not_found", "not found")
	}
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
		case errors.Is(err, api.ErrNotFound), errors.Is(err, api.ErrGroupNotFound), errors.Is(err, api.ErrNoRoute):
			code = http.StatusNotFound
		case errors.Is(err, api.ErrConflict), errors.Is(err, api.ErrDefaultGroupProtected):
			code = http.StatusConflict
		case errors.Is(err, api.ErrInvalid), errors.Is(err, api.ErrInvalidState), errors.Is(err, api.ErrCurrencyUnsupported),
			errors.Is(err, api.ErrGroupRatioOutOfRange), errors.Is(err, api.ErrRevisionImmutable),
			errors.Is(err, api.ErrCapabilityMismatch):
			code = http.StatusBadRequest
		case errors.Is(err, api.ErrRouteDispatchUncertain):
			code = http.StatusConflict
		}
		writeError(w, code, "logicalmodel.error", err.Error())
		return
	}
	httpx.WriteJSON(w, status, value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}
