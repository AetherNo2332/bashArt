// Package http exposes the read-only protocol catalog at GET /admin/protocols.
// The catalog is admin-only: every request is authorized before the registry is
// consulted. Metadata is projected as-is and enriched with the declared
// capability spec, so json:"-" fields never leave the process.
package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"bashart/backend/capability/protocol/api"
	"bashart/backend/foundation/httpx"
)

const protocolsPath = "/admin/protocols"

// Deps is the surface dependency statement. Registry is the frozen protocol
// catalog; Capabilities serves the declared capability spec per protocol id;
// Authorize resolves an administrator actor from the request. A failure or a
// blank actor denies the request (fail closed).
type Deps struct {
	Registry     api.Registry
	Capabilities api.CapabilityProvider
	Authorize    func(context.Context, *http.Request) (string, error)
}

// Handler serves the read-only protocol catalog.
type Handler struct {
	registry     api.Registry
	capabilities api.CapabilityProvider
	authorize    func(context.Context, *http.Request) (string, error)
}

// metadataProjection is the wire row: api.Metadata plus the declared
// capability spec, without mutating the shared api.Metadata contract.
type metadataProjection struct {
	api.Metadata
	Capabilities *api.CapabilitySpec `json:"capabilities,omitempty"`
}

// New validates every dependency.
func New(deps Deps) (*Handler, error) {
	if deps.Registry == nil || deps.Capabilities == nil || deps.Authorize == nil {
		return nil, errors.New("protocol/http: Registry, Capabilities and Authorize are required")
	}
	return &Handler{registry: deps.Registry, capabilities: deps.Capabilities, authorize: deps.Authorize}, nil
}

// ServeHTTP serves the authorized admin catalog read. Unknown paths and
// methods are rejected before the registry is consulted.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if path != protocolsPath {
		writeError(w, http.StatusNotFound, "protocol.not_found", "not found")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "protocol.method_not_allowed", "method not allowed")
		return
	}
	actor, err := h.authorize(r.Context(), r)
	if err != nil || strings.TrimSpace(actor) == "" {
		writeError(w, http.StatusForbidden, "protocol.forbidden", "administrator authorization is required")
		return
	}
	query := r.URL.Query()
	items := h.registry.List(api.Surface(query.Get("surface")), api.Capability(query.Get("capability")), false)
	rows := make([]metadataProjection, 0, len(items))
	for _, meta := range items {
		rows = append(rows, metadataProjection{
			Metadata:     meta,
			Capabilities: h.capabilities.Capabilities(meta.ID),
		})
	}
	httpx.WriteJSON(w, http.StatusOK, rows)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}
