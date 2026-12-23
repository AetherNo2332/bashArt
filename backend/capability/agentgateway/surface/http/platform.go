package http

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"bashart/backend/capability/agentgateway"
	"bashart/backend/capability/agentgateway/api"
)

// NewPlatformError builds one classified platform/gateway error.
func NewPlatformError(status int, code, message string, retryable bool) *api.PlatformError {
	return &api.PlatformError{HTTPStatus: status, Code: code, Message: message, Retryable: retryable}
}

// VerifyPlatformAuth validates the shared service identity and (unless
// allowServiceOnly) the user delegation. A valid service token never replaces
// user delegation for user-scoped platform execution; a supplied delegation is
// always verified, even on service-only endpoints.
func VerifyPlatformAuth(r *http.Request, serviceToken string, delegationKey []byte, now time.Time, skew time.Duration, allowServiceOnly bool) (api.DelegationClaims, *api.PlatformError) {
	if r == nil {
		return api.DelegationClaims{}, NewPlatformError(http.StatusUnauthorized, "unauthorized", "missing request", false)
	}
	return agentgateway.AuthenticatePlatform(
		r.Header.Get(api.ContractVersionHeader),
		r.Header.Get("Authorization"),
		r.Header.Get(api.DelegationHeader),
		serviceToken, delegationKey, now, skew, allowServiceOnly,
	)
}

// WritePlatformError writes the frozen platform/gateway JSON error envelope.
// An error that is not a *api.PlatformError maps to the generic 500/internal
// body; a message from an arbitrary error is never echoed.
func WritePlatformError(w http.ResponseWriter, err error) {
	var e *api.PlatformError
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
