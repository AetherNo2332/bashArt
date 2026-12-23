// axis: identity.api.principal-issuer | root: PrincipalIssuer

package api

import (
	"context"
)

// PrincipalIssuer mints and resolves the subject every capability authorizes.
type PrincipalIssuer interface {
	// ResolveSession turns a raw session token into a principal. An empty,
	// unknown or expired token is an error, never a zero principal.
	ResolveSession(ctx context.Context, rawToken string) (Principal, error)
	// TaskPrincipal mints a principal for a background task acting for userID.
	TaskPrincipal(ctx context.Context, userID string) (Principal, error)
}
