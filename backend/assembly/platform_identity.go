package assembly

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	critiqueapi "bashart/backend/modules/critique/api"
	dramaapi "bashart/backend/modules/drama/api"
	projectapi "bashart/backend/modules/project/api"
)

// identitySubjectReader is the narrow identity read assembly adapters need:
// the live task principal of one account.
type identitySubjectReader interface {
	TaskPrincipal(ctx context.Context, userID string) (identityapi.Principal, error)
}

// platformIdentitySubject resolves the current account state for an already
// authenticated domain caller. HTTP surfaces obtain Caller only from the live
// session resolver; agent tool calls obtain it from their trusted tool call.
// The fresh principal is used only for an identity Authorize/Task call; callers
// still authorize the concrete domain target.
func platformIdentitySubject(ctx context.Context, auth identitySubjectReader, userID string) (identityapi.Principal, error) {
	userID = strings.TrimSpace(userID)
	if auth == nil {
		return identityapi.Principal{}, fmt.Errorf("identity is not wired")
	}
	if userID == "" {
		return identityapi.Principal{}, fmt.Errorf("a user id is required")
	}
	return auth.TaskPrincipal(ctx, userID)
}

func projectPrincipalFromIdentity(p identityapi.Principal) projectapi.Principal {
	capabilities := make([]string, 0, len(p.Capabilities))
	for _, capability := range p.Capabilities {
		capabilities = append(capabilities, string(capability))
	}
	return projectapi.Principal{
		UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind,
		Actor: p.Actor, Role: p.Role, Status: p.Status, Capabilities: capabilities,
		IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt,
	}
}

func identityPrincipalFromProject(p projectapi.Principal) identityapi.Principal {
	capabilities := make([]identityapi.Capability, 0, len(p.Capabilities))
	for _, capability := range p.Capabilities {
		capabilities = append(capabilities, identityapi.Capability(capability))
	}
	return identityapi.Principal{
		UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind,
		Actor: p.Actor, Role: p.Role, Status: p.Status, Capabilities: capabilities,
		IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt,
	}
}

func projectPrincipalResolver(auth *identity.Module) func(*http.Request) (projectapi.Principal, error) {
	return func(r *http.Request) (projectapi.Principal, error) {
		p, err := resolveRequestPrincipal(auth, r)
		if err != nil {
			return projectapi.Principal{}, err
		}
		return projectPrincipalFromIdentity(p), nil
	}
}

func critiquePrincipalResolver(auth *identity.Module) func(*http.Request) (critiqueapi.Caller, error) {
	return func(r *http.Request) (critiqueapi.Caller, error) {
		p, err := resolveRequestPrincipal(auth, r)
		if err != nil {
			return critiqueapi.Caller{}, err
		}
		return critiqueapi.Caller{UserID: p.UserID}, nil
	}
}

func dramaPrincipalResolver(auth *identity.Module) func(*http.Request) (dramaapi.Caller, error) {
	return func(r *http.Request) (dramaapi.Caller, error) {
		p, err := resolveRequestPrincipal(auth, r)
		if err != nil {
			return dramaapi.Caller{}, err
		}
		return dramaapi.Caller{UserID: p.UserID}, nil
	}
}
