// axis: task.authorization | root: TargetAuthorizer

// Package authorization holds the task capability's target-authorization
// coordination. Identity remains the authority that checks the live principal
// and issues control grants; the consuming domain resolves the target owner
// and epoch through TargetResolver. No business module is imported here.
package authorization

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

// The task binding only delegates read or write; manage and admin never cross
// this seam. The caller names the identity permission explicitly so this
// adapter never guesses or widens it.
const (
	identityRead  = identityapi.Capability("read")
	identityWrite = identityapi.Capability("write")
)

// TargetResolver resolves the owning account and ownership epoch of a task
// target. The consuming domain owns this fact; identity only binds the grant
// once it is told the owner and epoch.
type TargetResolver interface {
	ResolveTarget(ctx context.Context, principal taskapi.Principal, target taskapi.Target) (ownerUserID string, epoch int64, err error)
}

// Deps are the identity ports, the consumer-owned target resolver and the
// clock this adapter needs.
type Deps struct {
	Targets  identityapi.TargetAuthorizer
	Resolver TargetResolver
	Now      func() time.Time
}

// TargetAuthorizer adapts identity's TargetAuthorizer and control-grant issuer
// to task's Authorizer seam.
type TargetAuthorizer struct {
	targets  identityapi.TargetAuthorizer
	resolver TargetResolver
	now      func() time.Time
}

// New validates and freezes the identity adapters.
func New(deps Deps) (*TargetAuthorizer, error) {
	if deps.Targets == nil || deps.Resolver == nil || deps.Now == nil {
		return nil, errors.New("task/authorization: Targets, Resolver and Now are required")
	}
	return &TargetAuthorizer{targets: deps.Targets, resolver: deps.Resolver, now: deps.Now}, nil
}

// Authorize asks identity first, then mints the control grant bound to the
// resolved target owner and epoch. A control grant only carries read/write; the
// task binding never delegates manage or admin.
func (a *TargetAuthorizer) Authorize(ctx context.Context, principal taskapi.Principal, taskID string, target taskapi.Target,
	consumerKind, workbenchKind, capability string) (taskapi.Grant, error) {
	if a == nil || a.targets == nil || a.resolver == nil {
		return taskapi.Grant{}, fmt.Errorf("%w: authorizer is not wired", taskapi.ErrDenied)
	}
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return taskapi.Grant{}, fmt.Errorf("%w: a user principal is required", taskapi.ErrDenied)
	}
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(target.Kind) == "" || strings.TrimSpace(target.ID) == "" {
		return taskapi.Grant{}, fmt.Errorf("%w: task, target kind and target id are required", taskapi.ErrDenied)
	}
	permission, err := identityPermission(capability)
	if err != nil {
		return taskapi.Grant{}, err
	}
	owner, epoch, err := a.resolver.ResolveTarget(ctx, principal, target)
	if err != nil {
		return taskapi.Grant{}, fmt.Errorf("%w: target owner resolution failed: %w", taskapi.ErrDenied, err)
	}
	owner = strings.TrimSpace(owner)
	if owner == "" || epoch <= 0 {
		return taskapi.Grant{}, fmt.Errorf("%w: target owner or epoch is missing", taskapi.ErrDenied)
	}
	// Control grants are self-owned: identity refuses issuing a grant whose
	// owner is not the acting principal, so fail before consulting pricing.
	if owner != principal.UserID {
		return taskapi.Grant{}, fmt.Errorf("%w: target is not owned by the acting principal", taskapi.ErrDenied)
	}
	subject := identitySubject(principal)
	access := identityapi.AccessRequest{
		Kind: target.Kind, Capability: permission, Owners: []string{owner},
	}
	if err := a.targets.Authorize(ctx, subject, access); err != nil {
		return taskapi.Grant{}, identityFailure(err)
	}
	grant, err := a.targets.IssueControlGrant(ctx, subject, identityapi.AccessRequest{
		Kind: target.Kind, Capability: permission, Owners: []string{owner},
		TargetID: target.ID, OwnerUserID: owner, Epoch: epoch,
		Capabilities: []identityapi.Capability{permission},
	})
	if err != nil {
		return taskapi.Grant{}, identityFailure(err)
	}
	if strings.TrimSpace(grant.ID) == "" || strings.TrimSpace(grant.Subject) == "" || !grant.ExpiresAt.After(a.now()) {
		return taskapi.Grant{}, fmt.Errorf("%w: minted control grant is missing or expired", taskapi.ErrDenied)
	}
	capabilities := make([]string, 0, len(grant.Capabilities))
	for _, item := range grant.Capabilities {
		capabilities = append(capabilities, string(item))
	}
	if len(capabilities) == 0 {
		return taskapi.Grant{}, fmt.Errorf("%w: minted control grant carries no capabilities", taskapi.ErrDenied)
	}
	return taskapi.Grant{
		ID: grant.ID, ExpiresAt: grant.ExpiresAt, Subject: grant.Subject,
		OwnerUserID: grant.OwnerUserID, Capabilities: capabilities,
	}, nil
}

// AuthorizeCancel re-checks the current owner fact and permission of a task
// target without minting a control grant. capability is the identity permission
// the cancellation asks for (read or write), never the semantic task capability.
// The task capability pairs this answer with the durable task owner; the
// consuming domain's resolver is the source of the owner/epoch fact and identity
// decides the permission.
func (a *TargetAuthorizer) AuthorizeCancel(ctx context.Context, principal taskapi.Principal, target taskapi.Target, consumerKind, capability string) error {
	if a == nil || a.targets == nil || a.resolver == nil {
		return fmt.Errorf("%w: authorizer is not wired", taskapi.ErrDenied)
	}
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return fmt.Errorf("%w: a user principal is required", taskapi.ErrDenied)
	}
	if strings.TrimSpace(target.Kind) == "" || strings.TrimSpace(target.ID) == "" {
		return fmt.Errorf("%w: target kind and target id are required", taskapi.ErrDenied)
	}
	if strings.TrimSpace(consumerKind) == "" {
		return fmt.Errorf("%w: consumer kind is required", taskapi.ErrDenied)
	}
	permission, err := identityPermission(capability)
	if err != nil {
		return err
	}
	owner, epoch, err := a.resolver.ResolveTarget(ctx, principal, target)
	if err != nil {
		return fmt.Errorf("%w: target owner resolution failed: %w", taskapi.ErrDenied, err)
	}
	owner = strings.TrimSpace(owner)
	if owner == "" || epoch <= 0 {
		return fmt.Errorf("%w: target owner or epoch is missing", taskapi.ErrDenied)
	}
	if owner != principal.UserID {
		return fmt.Errorf("%w: target is not owned by the acting principal", taskapi.ErrDenied)
	}
	if err := a.targets.Authorize(ctx, identitySubject(principal), identityapi.AccessRequest{
		Kind: target.Kind, Capability: permission, Owners: []string{owner},
	}); err != nil {
		return identityFailure(err)
	}
	return nil
}

// identityPermission accepts only the two capabilities a task binding can
// delegate. Anything else is refused before identity is consulted.
func identityPermission(capability string) (identityapi.Capability, error) {
	permission := identityapi.Capability(strings.TrimSpace(capability))
	switch permission {
	case identityRead, identityWrite:
		return permission, nil
	default:
		return "", fmt.Errorf("%w: unsupported identity capability %q", taskapi.ErrDenied, capability)
	}
}

// identityFailure preserves an identity persistence outage: it stays
// recognisable as identityapi.ErrUnavailable and is never folded into a denial.
// Every other identity refusal is a denied grant.
func identityFailure(err error) error {
	if errors.Is(err, identityapi.ErrUnavailable) {
		return fmt.Errorf("%w: identity authorization unavailable: %v", identityapi.ErrUnavailable, err)
	}
	return fmt.Errorf("%w: %w", taskapi.ErrDenied, err)
}

func identitySubject(principal taskapi.Principal) identityapi.Principal {
	subject := identityapi.Principal{
		UserID: principal.UserID, SessionID: principal.SessionID, OwnerKind: principal.OwnerKind,
		Actor: principal.Actor, Role: principal.Role, Status: principal.Status,
		IssuedAt: principal.IssuedAt, ExpiresAt: principal.ExpiresAt,
	}
	for _, item := range principal.Capabilities {
		subject.Capabilities = append(subject.Capabilities, identityapi.Capability(item))
	}
	return subject
}
