package assembly

import (
	"context"
	"errors"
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

// adminActorAuthFirst distinguishes an unauthenticated request (no resolvable
// session) from an authenticated but non-admin one, so the transport can map
// them to 401 and 403. The legacy adminActor folds both into 403; existing
// surfaces keep that behavior, and this gate is the auth-first variant for
// surfaces that must report the two failure classes separately.
//
// The admin surfaces are constructed before identity, so BuildSlice1 passes
// the module pointer through a closure; a nil module fails closed.
func adminActorAuthFirst(auth *identity.Module) func(context.Context, *http.Request) (string, error) {
	return func(ctx context.Context, r *http.Request) (string, error) {
		if auth == nil {
			return "", errclass.NewError(errclass.ClassUnauthenticated, "assembly.admin", "identity is not wired")
		}
		principal, err := resolveSessionPrincipal(auth, ctx, r)
		if err != nil || principal.UserID == "" {
			return "", errclass.NewError(errclass.ClassUnauthenticated, "assembly.admin", "authentication is required")
		}
		if !isAdminPrincipal(principal) {
			return "", errclass.NewError(errclass.ClassDenied, "assembly.admin", "administrator authorization is required")
		}
		return principal.UserID, nil
	}
}

// resolveSessionPrincipal resolves the Bearer token or identity session cookie
// behind one request. A missing or invalid session returns an error.
func resolveSessionPrincipal(auth *identity.Module, ctx context.Context, r *http.Request) (identityapi.Principal, error) {
	const bearer = "Bearer "
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, bearer) {
		token := strings.TrimSpace(strings.TrimPrefix(header, bearer))
		if token != "" {
			return auth.ResolveSession(ctx, token)
		}
	}
	cookie, err := r.Cookie(identitysession.CookieName)
	if err != nil || cookie.Value == "" {
		return identityapi.Principal{}, errors.New("no session cookie")
	}
	return auth.ResolveSession(ctx, cookie.Value)
}
