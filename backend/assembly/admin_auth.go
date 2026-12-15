package assembly

import (
	"context"
	"net/http"
	"strings"

	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	identitysession "bashart/backend/capability/identity/session"
	"bashart/backend/foundation/errclass"
)

const adminRole = "admin"

// adminActor is the administrator gate for the admin HTTP surfaces. It resolves
// the live session behind an Authorization: Bearer token or the identity session
// cookie and releases the account id only for an administrator. A header or body
// written by the client can never name the actor.
//
// The admin surfaces are constructed before identity, so BuildSlice1 passes the
// module pointer through a closure; a nil module fails closed.
func adminActor(auth *identity.Module) func(context.Context, *http.Request) (string, error) {
	return func(ctx context.Context, r *http.Request) (string, error) {
		if auth == nil {
			return "", errclass.NewError(errclass.ClassUnauthenticated, "assembly.admin", "identity is not wired")
		}
		const bearer = "Bearer "
		if header := r.Header.Get("Authorization"); strings.HasPrefix(header, bearer) {
			token := strings.TrimSpace(strings.TrimPrefix(header, bearer))
			if token != "" {
				if principal, err := auth.ResolveSession(ctx, token); err == nil && isAdminPrincipal(principal) {
					return principal.UserID, nil
				}
			}
		}
		cookie, err := r.Cookie(identitysession.CookieName)
		if err == nil && cookie.Value != "" {
			if principal, err := auth.ResolveSession(ctx, cookie.Value); err == nil && isAdminPrincipal(principal) {
				return principal.UserID, nil
			}
		}
		return "", errclass.NewError(errclass.ClassDenied, "assembly.admin", "administrator authorization is required")
	}
}

// isAdminPrincipal accepts the account role or an explicit admin capability.
// Both are minted by identity from the account row; neither is read from a
// request. An empty account id never authorizes.
func isAdminPrincipal(principal identityapi.Principal) bool {
	if principal.UserID == "" {
		return false
	}
	if principal.Role == adminRole {
		return true
	}
	for _, capability := range principal.Capabilities {
		if capability == adminRole {
			return true
		}
	}
	return false
}
