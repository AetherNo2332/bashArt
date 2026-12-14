// Package taskadapters is the small adapter set between consumer domains and
// capability/task. It contains no business rule, no api/ contract of its own,
// and no storage: target authorization is delegated to identity and result
// delivery is a consumer callback registered by assembly.
package taskadapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	taskapi "bashart/backend/capability/task/api"
)

// AuthorizerDeps are the identity ports and the clock the adapter needs.
type AuthorizerDeps struct {
	Targets identityapi.TargetAuthorizer
	Grants  identityapi.WorkerGrantManager
	Now     func() time.Time
}

// TargetAuthorizer adapts identity's TargetAuthorizer + WorkerGrantManager to
// task's Authorizer seam. It is used by workbench consumer submissions.
type TargetAuthorizer struct {
	targets identityapi.TargetAuthorizer
	grants  identityapi.WorkerGrantManager
	now     func() time.Time
}

// NewTargetAuthorizer validates and freezes the identity adapters.
func NewTargetAuthorizer(deps AuthorizerDeps) (*TargetAuthorizer, error) {
	if deps.Targets == nil || deps.Grants == nil || deps.Now == nil {
		return nil, errors.New("taskadapters: Targets, Grants and Now are required")
	}
	return &TargetAuthorizer{targets: deps.Targets, grants: deps.Grants, now: deps.Now}, nil
}

// Authorize asks identity first, then mints the short-lived task control grant.
func (a *TargetAuthorizer) Authorize(ctx context.Context, principal taskapi.Principal, taskID string, target taskapi.Target,
	consumerKind, workbenchKind, capability string) (taskapi.Grant, error) {
	if a == nil || a.targets == nil || a.grants == nil {
		return taskapi.Grant{}, fmt.Errorf("%w: authorizer is not wired", taskapi.ErrDenied)
	}
	if strings.TrimSpace(principal.UserID) == "" || principal.OwnerKind != "user" {
		return taskapi.Grant{}, fmt.Errorf("%w: a user principal is required", taskapi.ErrDenied)
	}
	if strings.TrimSpace(taskID) == "" || strings.TrimSpace(target.Kind) == "" || strings.TrimSpace(target.ID) == "" {
		return taskapi.Grant{}, fmt.Errorf("%w: task, target kind and target id are required", taskapi.ErrDenied)
	}
	subject := identityapi.Principal{
		UserID: principal.UserID, SessionID: principal.SessionID, OwnerKind: principal.OwnerKind,
		Actor: principal.Actor, Role: principal.Role, Status: principal.Status,
		IssuedAt: principal.IssuedAt, ExpiresAt: principal.ExpiresAt,
	}
	for _, capability := range principal.Capabilities {
		subject.Capabilities = append(subject.Capabilities, identityapi.Capability(capability))
	}
	requested := identityapi.Capability("write")
	if capability == "manage" || capability == "admin" {
		requested = identityapi.Capability(capability)
	}
	if err := a.targets.Authorize(ctx, subject, identityapi.AccessRequest{
		Kind: target.Kind, Capability: requested, Owners: []string{target.ID},
	}); err != nil {
		return taskapi.Grant{}, fmt.Errorf("%w: %w", taskapi.ErrDenied, err)
	}
	body := strings.Join([]string{taskID, target.Kind, target.ID, consumerKind, workbenchKind, capability}, "\x00")
	grant, err := a.grants.IssueTaskGrant(ctx, identityapi.GrantRequest{
		Kind: "task", TaskID: taskID, UserID: principal.UserID, Body: []byte(body),
	})
	if err != nil {
		return taskapi.Grant{}, fmt.Errorf("%w: %w", taskapi.ErrDenied, err)
	}
	if strings.TrimSpace(grant.Token) == "" || !grant.ExpiresAt.After(a.now()) {
		return taskapi.Grant{}, fmt.Errorf("%w: minted grant is missing or expired", taskapi.ErrDenied)
	}
	sum := sha256.Sum256([]byte(grant.Token))
	return taskapi.Grant{ID: hex.EncodeToString(sum[:]), ExpiresAt: grant.ExpiresAt}, nil
}
