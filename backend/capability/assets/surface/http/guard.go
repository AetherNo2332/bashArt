// The write guard of the assets HTTP surface: a write is refused once the
// account is over its storage grant and the seven day grace window has passed.
// Reads pass, and DELETE is the explicit exception: freeing storage must stay
// possible while the account is over its grant.
//
// Defect fixed here (old storage_guard.go:54): the previous middleware exempted
// any request whose route was empty or "NoRoute" from the quota check, so a
// request that missed every registered route — a proxy fallthrough, a typo, a
// 404 path — skipped the write guard entirely. This implementation never looks
// at the route: the decision depends only on the method and the quota state, so
// an unmatched request is guarded exactly like a matched one.
package http

import (
	"context"
	"errors"
	"net/http"

	"bashart/backend/capability/assets/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/httpx"
)

// Quota is the narrow port the guard needs (satisfied by api.QuotaChecker).
type Quota interface {
	Status(ctx context.Context, userID string) (api.QuotaStatus, error)
}

// GuardDeps is the write guard's complete dependency statement.
type GuardDeps struct {
	Quota Quota
	// UserID resolves the authenticated caller. It is injected because assets
	// never imports the identity capability.
	UserID func(r *http.Request) (string, bool)
}

// Guard refuses writes that the storage quota forbids.
type Guard struct {
	quota  Quota
	userID func(r *http.Request) (string, bool)
}

// StatusInsufficientStorage is the one status this guard uses for a quota
// refusal (507, fixed: the write cannot be stored, and it is not a rate limit).
const StatusInsufficientStorage = http.StatusInsufficientStorage

// NewGuard validates the ports.
func NewGuard(deps GuardDeps) (*Guard, error) {
	if deps.Quota == nil {
		return nil, errors.New("assets/http: GuardDeps.Quota is required")
	}
	if deps.UserID == nil {
		return nil, errors.New("assets/http: GuardDeps.UserID is required")
	}
	return &Guard{quota: deps.Quota, userID: deps.UserID}, nil
}

// Wrap returns the guarded handler. Read-only methods and DELETE pass; every
// other method is checked against the quota before it reaches next.
func (g *Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isExempt(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		// No route inspection: r.URL.Path and r.Pattern may both be empty for an
		// unmatched request, and that must never buy an exemption.
		userID, ok := g.userID(r)
		if !ok || userID == "" {
			writeError(w, http.StatusUnauthorized, "assets.unauthenticated", "authentication is required for writes")
			return
		}
		status, err := g.quota.Status(r.Context(), userID)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "assets.quota_unavailable", "storage quota is unavailable")
			return
		}
		if status.OverLimit && status.GraceExpired {
			writeError(w, StatusInsufficientStorage, "assets.over_limit", "storage quota exceeded; delete files to continue")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isExempt is the only exemption this middleware grants: reads, plus DELETE so
// an over-limit account can still free storage (and get back under its grant).
func isExempt(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodDelete:
		return true
	}
	return false
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	httpx.WriteError(w, status, code, message)
}

// WriteClassified maps a classified capability error to a status. Exported for
// the route handlers of this surface.
func WriteClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, assetCode(err, "assets.invalid_input"), err.Error())
	case errors.Is(err, api.ErrNotFound):
		writeError(w, http.StatusNotFound, "assets.not_found", "resource not found")
	case errors.Is(err, api.ErrReferenced):
		writeError(w, http.StatusConflict, "assets.referenced", "resource is still referenced")
	case errors.Is(err, api.ErrDeletionPending):
		writeError(w, http.StatusConflict, "assets.deletion_pending", "resource has a pending deletion retry")
	case errors.Is(err, api.ErrRevisionConflict):
		writeError(w, http.StatusConflict, assetCode(err, "assets.revision_conflict"), "policy revision conflict")
	case errors.Is(err, api.ErrInvalidPolicy):
		writeError(w, http.StatusBadRequest, assetCode(err, "assets.invalid_policy"), err.Error())
	case errclass.Is(err, errclass.ClassQuotaExceeded):
		// Storagequota admission failures (grant / daily budget / over limit) and
		// the local offload budget refusal both land on the 507 status, matching
		// the pre-split behaviour. The quota rule itself stays in storagequota.
		writeError(w, StatusInsufficientStorage, assetCode(err, "assets.over_limit"), err.Error())
	case errors.Is(err, api.ErrTooManySessions):
		writeError(w, http.StatusTooManyRequests, "assets.too_many_sessions", "too many active upload sessions")
	case errors.Is(err, api.ErrStorageConnectionFailed):
		writeError(w, http.StatusServiceUnavailable, "assets.storage_unavailable", "storage connection test failed")
	case errors.Is(err, api.ErrStoreUnavailable):
		writeError(w, http.StatusServiceUnavailable, "assets.unavailable", "assets store unavailable")
	default:
		writeError(w, errclass.ClassOf(err).HTTPStatus(), assetCode(err, "assets.request_failed"), "assets request failed")
	}
}

// assetCode keeps the stable code of a classified error and falls back to the
// capability's own code when the error is only a wrapped sentinel.
func assetCode(err error, fallback string) string {
	return httpx.ClassifiedCode(err, fallback)
}
