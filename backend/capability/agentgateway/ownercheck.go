package agentgateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	identityapi "bashart/backend/capability/identity/api"
)

// OwnerCheckHandler returns the service-only owner/check handler. Mount it at
// OwnerCheckPath. It requires the v1 contract header and the platform service
// token; a delegation is optional (allowServiceOnly=true). When a delegation is
// supplied it must still be valid, and if it names a subject the body's owner
// must match it.
func (g *AgentWorkerGateway) OwnerCheckHandler() http.Handler {
	return http.HandlerFunc(g.serveOwnerCheck)
}

func (g *AgentWorkerGateway) serveOwnerCheck(w http.ResponseWriter, r *http.Request) {
	claims, perr := VerifyPlatformAuth(r, g.platformToken, g.delegationKey, g.now(), g.clockSkew, true)
	if perr != nil {
		WritePlatformError(w, perr)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		WritePlatformError(w, NewPlatformError(http.StatusMethodNotAllowed, "invalid", "method not allowed", false))
		return
	}
	var body struct {
		OwnerUserID string `json:"owner_user_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxOwnerCheckBodyBytes+1)).Decode(&body); err != nil {
		WritePlatformError(w, NewPlatformError(http.StatusBadRequest, "invalid", "invalid request body", false))
		return
	}
	owner := body.OwnerUserID
	if owner == "" || owner != strings.TrimSpace(owner) {
		WritePlatformError(w, NewPlatformError(http.StatusBadRequest, "invalid", "owner_user_id is required", false))
		return
	}
	if claims.Sub != "" && claims.Sub != owner {
		WritePlatformError(w, RequireDelegatedOwner(claims, owner))
		return
	}

	principal, err := g.owners.TaskPrincipal(r.Context(), owner)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		switch {
		case errors.Is(err, identityapi.ErrDenied):
			// Identity refuses to mint a principal for an inactive account.
			WritePlatformError(w, NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false))
		case errors.Is(err, identityapi.ErrUnauthenticated):
			// TaskPrincipal reports a missing account as unauthenticated.
			WritePlatformError(w, NewPlatformError(http.StatusNotFound, "not_found", "owner was not found", false))
		case errors.Is(err, identityapi.ErrUnavailable):
			g.log("agentgateway: owner lookup unavailable: %v", err)
			WritePlatformError(w, NewPlatformError(http.StatusServiceUnavailable, "unavailable", "identity is unavailable", true))
		default:
			g.log("agentgateway: owner lookup failed: %v", err)
			WritePlatformError(w, NewPlatformError(http.StatusServiceUnavailable, "unavailable", "identity is unavailable", true))
		}
		return
	}
	if principal.UserID != owner {
		WritePlatformError(w, NewPlatformError(http.StatusNotFound, "not_found", "owner was not found", false))
		return
	}
	if principal.Status != "active" {
		WritePlatformError(w, NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false))
		return
	}
	WritePlatformJSON(w, http.StatusOK, map[string]any{"active": true, "status": "active"})
}

// WritePlatformError writes the frozen platform/gateway JSON error envelope.
// An error that is not a *PlatformError maps to the generic 500/internal body;
// a message from an arbitrary error is never echoed.
func WritePlatformError(w http.ResponseWriter, err error) {
	var e *PlatformError
	if !errors.As(err, &e) || e == nil {
		e = NewPlatformError(http.StatusInternalServerError, "internal", "internal error", false)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.HTTPStatus)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"code": e.Code, "message": e.Message, "retryable": e.Retryable,
	}})
}

// WritePlatformJSON writes one JSON success or error body with the frozen
// platform content type and status.
func WritePlatformJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
