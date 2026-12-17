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
	claims, perr := verifyPlatformAuth(r, g.platformToken, g.delegationKey, g.now(), g.clockSkew, true)
	if perr != nil {
		writePlatformError(w, perr)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writePlatformError(w, &platformError{status: http.StatusMethodNotAllowed, code: "invalid", message: "method not allowed"})
		return
	}
	var body struct {
		OwnerUserID string `json:"owner_user_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, maxOwnerCheckBodyBytes+1)).Decode(&body); err != nil {
		writePlatformError(w, &platformError{status: http.StatusBadRequest, code: "invalid", message: "invalid request body"})
		return
	}
	owner := body.OwnerUserID
	if owner == "" || owner != strings.TrimSpace(owner) {
		writePlatformError(w, &platformError{status: http.StatusBadRequest, code: "invalid", message: "owner_user_id is required"})
		return
	}
	if claims.Sub != "" && claims.Sub != owner {
		writePlatformError(w, requireDelegatedOwner(claims, owner))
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
			writePlatformError(w, &platformError{status: http.StatusForbidden, code: "owner_inactive", message: "owner is not active"})
		case errors.Is(err, identityapi.ErrUnauthenticated):
			// TaskPrincipal reports a missing account as unauthenticated.
			writePlatformError(w, &platformError{status: http.StatusNotFound, code: "not_found", message: "owner was not found"})
		case errors.Is(err, identityapi.ErrUnavailable):
			g.log("agentgateway: owner lookup unavailable: %v", err)
			writePlatformError(w, &platformError{status: http.StatusServiceUnavailable, code: "unavailable", message: "identity is unavailable", retryable: true})
		default:
			g.log("agentgateway: owner lookup failed: %v", err)
			writePlatformError(w, &platformError{status: http.StatusServiceUnavailable, code: "unavailable", message: "identity is unavailable", retryable: true})
		}
		return
	}
	if principal.UserID != owner {
		writePlatformError(w, &platformError{status: http.StatusNotFound, code: "not_found", message: "owner was not found"})
		return
	}
	if principal.Status != "active" {
		writePlatformError(w, &platformError{status: http.StatusForbidden, code: "owner_inactive", message: "owner is not active"})
		return
	}
	writePlatformJSON(w, http.StatusOK, map[string]any{"active": true, "status": "active"})
}

func writePlatformError(w http.ResponseWriter, e *platformError) {
	if e == nil {
		e = &platformError{status: http.StatusInternalServerError, code: "internal", message: "internal error"}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{
		"code": e.code, "message": e.message, "retryable": e.retryable,
	}})
}

func writePlatformJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
