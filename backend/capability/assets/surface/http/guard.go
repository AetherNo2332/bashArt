// Package http is the HTTP surface of capability/assets. It owns the read-only
// protection middleware: a write is refused once the account is over its
// storage grant and the seven day grace window has passed.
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
	"encoding/json"
	"errors"
	"net/http"

	"bashart/backend/capability/assets/api"
	"bashart/backend/foundation/errclass"
)

// Quota is the narrow port the guard needs (satisfied by api.QuotaChecker).
type Quota interface {
	Status(ctx context.Context, userID string) (api.QuotaStatus, error)
}

// Deps is the surface's complete dependency statement.
type Deps struct {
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

// New validates the ports.
func New(deps Deps) (*Guard, error) {
	if deps.Quota == nil {
		return nil, errors.New("assets/http: Deps.Quota is required")
	}
	if deps.UserID == nil {
		return nil, errors.New("assets/http: Deps.UserID is required")
	}
	return &Guard{quota: deps.Quota, userID: deps.UserID}, nil
}

// Wrap returns the guarded handler. Read-only methods pass; every other method
// is checked against the quota before it reaches next.
func (g *Guard) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isReadOnly(r.Method) {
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

// isReadOnly is the only exemption this middleware grants.
func isReadOnly(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return false
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": message})
}

// WriteClassified maps a classified capability error to a status. Exported for
// the route handlers assembly wires in a later slice.
func WriteClassified(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, errclass.Code(err), err.Error())
	case errors.Is(err, api.ErrNotFound):
		writeError(w, http.StatusNotFound, "assets.not_found", "resource not found")
	case errors.Is(err, api.ErrReferenced):
		writeError(w, http.StatusConflict, "assets.referenced", "resource is still referenced")
	case errors.Is(err, api.ErrQuotaExceeded), errors.Is(err, api.ErrDailyBudgetExceeded), errors.Is(err, api.ErrOverLimit):
		writeError(w, StatusInsufficientStorage, "assets.over_limit", err.Error())
	case errors.Is(err, api.ErrTooManySessions):
		writeError(w, http.StatusTooManyRequests, "assets.too_many_sessions", err.Error())
	case errors.Is(err, api.ErrStoreUnavailable):
		writeError(w, http.StatusServiceUnavailable, "assets.unavailable", "assets store unavailable")
	default:
		writeError(w, errclass.ClassOf(err).HTTPStatus(), errclass.Code(err), "assets request failed")
	}
}
