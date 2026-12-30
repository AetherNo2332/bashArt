// Package http is the administrator HTTP surface for the provider catalog
// wizard. Authorization runs before method or path dispatch, so a non-admin
// cannot probe provider existence or refresh state.
package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/foundation/httpx"
)

const (
	maxVerifyBody = 16 << 10
	maxInstallBody = 64 << 10
)

// Catalog is the transport-neutral facade consumed by this surface.
type Catalog interface {
	View(ctx context.Context) (api.CatalogView, error)
	Refresh(ctx context.Context) (api.CatalogView, error)
	Verify(ctx context.Context, providerID string, req api.VerifyRequest) (api.VerifyResult, error)
	Install(ctx context.Context, actor, providerID string, req api.InstallRequest) (api.InstallResult, error)
}

// Deps is the surface dependency statement. Authorize is supplied by assembly
// from capability/identity and must reject every non-administrator.
type Deps struct {
	Catalog   Catalog
	Authorize func(context.Context, *http.Request) (string, error)
}

// Handler serves the four /admin/provider-catalog endpoints.
type Handler struct {
	catalog   Catalog
	authorize func(context.Context, *http.Request) (string, error)
}

// New validates every dependency.
func New(deps Deps) (*Handler, error) {
	if deps.Catalog == nil || deps.Authorize == nil {
		return nil, errors.New("providercatalog/http: Catalog and Authorize are required")
	}
	return &Handler{catalog: deps.Catalog, authorize: deps.Authorize}, nil
}

// ServeHTTP dispatches the four admin endpoints after authorization.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, err := h.authorize(r.Context(), r)
	if err != nil || strings.TrimSpace(actor) == "" {
		httpx.WriteError(w, http.StatusForbidden, "providercatalog.forbidden", "administrator authorization is required")
		return
	}
	path := strings.TrimSuffix(r.URL.Path, "/")
	switch {
	case path == "/admin/provider-catalog":
		if r.Method != http.MethodGet {
			methodNotAllowed(w, http.MethodGet)
			return
		}
		view, err := h.catalog.View(r.Context())
		writeResult(w, view, err)
	case path == "/admin/provider-catalog/refresh":
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		view, err := h.catalog.Refresh(r.Context())
		writeResult(w, view, err)
	case strings.HasPrefix(path, "/admin/provider-catalog/") && strings.HasSuffix(path, "/verify"):
		id := segment(path, "/admin/provider-catalog/", "/verify")
		if id == "" || strings.Contains(id, "/") || id == "refresh" {
			notFound(w)
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		var req api.VerifyRequest
		if !decode(w, r, &req, maxVerifyBody) {
			return
		}
		result, err := h.catalog.Verify(r.Context(), id, req)
		writeResult(w, result, err)
	case strings.HasPrefix(path, "/admin/provider-catalog/") && strings.HasSuffix(path, "/install"):
		id := segment(path, "/admin/provider-catalog/", "/install")
		if id == "" || strings.Contains(id, "/") || id == "refresh" {
			notFound(w)
			return
		}
		if r.Method != http.MethodPost {
			methodNotAllowed(w, http.MethodPost)
			return
		}
		var req api.InstallRequest
		if !decode(w, r, &req, maxInstallBody) {
			return
		}
		result, err := h.catalog.Install(r.Context(), actor, id, req)
		writeResult(w, result, err)
	default:
		notFound(w)
	}
}

func segment(path, prefix, suffix string) string {
	return strings.TrimSuffix(strings.TrimPrefix(path, prefix), suffix)
}

func decode(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	if err := httpx.DecodeJSON(w, r, dst, maxBytes); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "providercatalog.invalid_input", "invalid JSON body")
		return false
	}
	return true
}

func writeResult(w http.ResponseWriter, body any, err error) {
	if err == nil {
		httpx.WriteJSON(w, http.StatusOK, body)
		return
	}
	switch {
	case errors.Is(err, api.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "providercatalog.forbidden", err.Error())
	case errors.Is(err, api.ErrInvalidInput):
		httpx.WriteError(w, http.StatusBadRequest, "providercatalog.invalid_input", err.Error())
	case errors.Is(err, api.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "providercatalog.not_found", err.Error())
	case errors.Is(err, api.ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "providercatalog.conflict", err.Error())
	case errors.Is(err, api.ErrInvalidCredentials):
		httpx.WriteError(w, http.StatusBadGateway, "providercatalog.invalid_credentials", err.Error())
	case errors.Is(err, api.ErrUpstreamUnavailable):
		httpx.WriteError(w, http.StatusBadGateway, "providercatalog.unavailable", err.Error())
	case errors.Is(err, api.ErrUnavailable):
		httpx.WriteError(w, http.StatusServiceUnavailable, "providercatalog.unavailable", err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, "providercatalog.internal", "internal error")
	}
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	httpx.WriteError(w, http.StatusMethodNotAllowed, "providercatalog.method_not_allowed", "method not allowed")
}

func notFound(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusNotFound, "providercatalog.not_found", "not found")
}
