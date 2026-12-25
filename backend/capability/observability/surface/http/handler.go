// Package http is the administrative HTTP surface of capability/observability.
// It projects api.SnapshotReader onto wire JSON and maps classified errors to
// statuses; it holds no reading rule of its own, so every route is read-only and
// the caller is always the resolved administrator session.
package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/observability/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

const (
	// mountPath is the full performance snapshot endpoint.
	mountPath = "/admin/system/performance"
	// processPath is the always-available process runtime subset; it is served
	// under the same mount point so one handler owns every route.
	processPath = mountPath + "/process"
)

// Deps is the surface's complete dependency statement.
type Deps struct {
	Snapshots api.SnapshotReader
	// Authorize resolves a live administrator actor. Any error or an empty actor
	// fails closed with 403.
	Authorize func(context.Context, *http.Request) (string, error)
}

// Handler serves the read-only performance routes.
type Handler struct {
	snapshots api.SnapshotReader
	authorize func(context.Context, *http.Request) (string, error)
}

// New validates the ports.
func New(deps Deps) (*Handler, error) {
	if deps.Snapshots == nil {
		return nil, errors.New("observability/http: Deps.Snapshots is required")
	}
	if deps.Authorize == nil {
		return nil, errors.New("observability/http: Deps.Authorize is required")
	}
	return &Handler{snapshots: deps.Snapshots, authorize: deps.Authorize}, nil
}

// ServeHTTP routes the two read-only endpoints. Authorization runs before the
// path is resolved, so an unknown route leaks no existence hint to a non-admin.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if actor, err := h.authorize(r.Context(), r); err != nil || strings.TrimSpace(actor) == "" {
		httpx.WriteError(w, http.StatusForbidden, "observability.forbidden", "administrator authorization is required")
		return
	}
	switch strings.TrimSuffix(r.URL.Path, "/") {
	case mountPath:
		h.snapshot(w, r)
	case processPath:
		h.process(w, r)
	default:
		httpx.WriteError(w, http.StatusNotFound, "observability.route", "unknown performance route")
	}
}

// snapshot serves the full snapshot. A missing probe or a failing backend is a
// classified 503: the endpoint never answers 200 with fabricated zeros.
func (h *Handler) snapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	snapshot, err := h.snapshots.Snapshot(r.Context())
	if err != nil {
		writeClassified(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, snapshot)
}

// process serves the process runtime axis, which needs no external port.
func (h *Handler) process(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	httpx.WriteJSON(w, http.StatusOK, h.snapshots.ProcessSnapshot())
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	httpx.WriteError(w, http.StatusMethodNotAllowed, "observability.method", "method not allowed")
}

func writeClassified(w http.ResponseWriter, err error) {
	status, code, message := classify(err)
	httpx.WriteError(w, status, code, message)
}

// classify maps each sentinel to its own status and code. An unclassified error
// keeps its own errclass code so the wire never reports an empty code.
func classify(err error) (int, string, string) {
	switch {
	case errors.Is(err, api.ErrUnavailable):
		return http.StatusServiceUnavailable, "observability.unavailable", "the performance snapshot source is not wired"
	case errors.Is(err, api.ErrDatabaseUnavailable):
		return http.StatusServiceUnavailable, "observability.database.unavailable", "database statistics are unavailable"
	case errors.Is(err, api.ErrRedisUnavailable):
		return http.StatusServiceUnavailable, "observability.redis.unavailable", "redis statistics are unavailable"
	}
	return errclass.ClassOf(err).HTTPStatus(), httpx.ClassifiedCode(err, "observability.internal"), "performance snapshot failed"
}
