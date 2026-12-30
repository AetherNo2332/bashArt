package http

import (
	"fmt"
	"net/http"
	"strings"

	"bashart/backend/capability/identity/api"
)

// adminOverviewPrefix is the path root of the administrator account-fact
// overview strip. Like the activity and policy surfaces it lives under
// /identity/ rather than /admin/users/ (that prefix treats a single segment as
// an account id).
const adminOverviewPrefix = "/identity/admin/overview"

// adminOverviewRoutes dispatches GET /identity/admin/overview. The injected
// admin gate resolves the session and role behind the 401/403 split, then the
// actor id comes from the gate, never from a request field or query parameter.
func (h *Handler) adminOverviewRoutes(w http.ResponseWriter, r *http.Request) {
	actorID, err := h.authorize(r.Context(), r)
	if err != nil {
		writeClassified(w, err)
		return
	}
	if strings.TrimSpace(actorID) == "" {
		writeClassified(w, fmt.Errorf("%w: administrator authorization is required", api.ErrDenied))
		return
	}
	if r.Method != http.MethodGet {
		methodNotAllowed(w, "GET")
		return
	}
	h.serve(w, r, http.MethodGet, h.getOverview)
}

// getOverview serves the account lifecycle counts owned by identity. The
// optional reader answers 503 rather than fabricating an empty projection when
// the wiring gap is present; a read failure passes through the classified
// error mapping.
func (h *Handler) getOverview(w http.ResponseWriter, r *http.Request) error {
	if h.overview == nil {
		return fmt.Errorf("%w: overview reader not wired", api.ErrUnavailable)
	}
	result, err := h.overview.UserOverviewTotals(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, result)
	return nil
}
