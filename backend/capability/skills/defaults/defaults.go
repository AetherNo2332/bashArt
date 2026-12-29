// Package defaults owns the agent_skill_defaults invariant across scopes
// global | canvas | drama: ordering, enabled flag, context token/byte
// estimation, dangling reference preservation and CAS revision checks.
package defaults

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/defaults/internal"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type store interface {
	GetAgentSkillDefaults(ctx context.Context, scope string) (api.AgentSkillDefaultsSnapshot, error)
	SaveAgentSkillDefaults(ctx context.Context, actor string, scope string, expectedRevision int64, items []api.AgentSkillDefaultInput, updatedAt time.Time, then func(tx.Tx) error) (api.AgentSkillDefaultsSnapshot, error)
}

type clock interface {
	Now() time.Time
}

type authorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, request identity.AccessRequest) error
}

// Deps is the defaults subpackage's dependency statement.
type Deps struct {
	Store      store
	Clock      clock
	Audit      audit.Sink
	Authorizer authorizer
}

// T is the agent skill defaults invariant facade.
type T struct {
	store store
	clock clock
	audit audit.Sink
	authz authorizer
}

// New validates required ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("defaults: Deps.Store is required")
	case deps.Clock == nil:
		return nil, internal.Invalid("defaults: Deps.Clock is required")
	case deps.Authorizer == nil:
		return nil, internal.Invalid("defaults: Deps.Authorizer is required")
	}
	return &T{store: deps.Store, clock: deps.Clock, audit: deps.Audit, authz: deps.Authorizer}, nil
}

// Get returns the configured defaults and context estimate for one scope.
func (t *T) Get(ctx context.Context, principal identity.Principal, scope string) (api.AgentSkillDefaultsSnapshot, error) {
	if err := t.authorizeAdmin(ctx, principal); err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	normScope, err := internal.NormalizeScope(scope)
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	snap, err := t.store.GetAgentSkillDefaults(ctx, normScope)
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, mapStoreErr(err)
	}
	decorateSnapshot(&snap, normScope)
	return snap, nil
}

// Update replaces one scope's default list under expected_revision CAS while
// preserving any dangling skill references.
func (t *T) Update(ctx context.Context, principal identity.Principal, in api.UpdateAgentSkillDefaultsInput) (api.AgentSkillDefaultsSnapshot, error) {
	if err := t.authorizeAdmin(ctx, principal); err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	normScope, err := internal.NormalizeScope(in.Scope)
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	if in.ExpectedRevision < 0 {
		return api.AgentSkillDefaultsSnapshot{}, internal.Invalid("expected_revision must not be negative")
	}
	items, err := internal.ValidateItems(in.Items)
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, err
	}
	var then func(tx.Tx) error
	if t.audit != nil {
		then = func(txn tx.Tx) error {
			return t.audit.AppendTx(ctx, txn, audit.Entry{
				ActorUserID: principal.UserID,
				Action:      api.AuditActionDefaultsUpdate,
				TargetType:  api.AuditTargetSkillAgentDefaults,
				TargetID:    normScope,
				Summary:     "update agent skill defaults for " + normScope,
			})
		}
	}
	snap, err := t.store.SaveAgentSkillDefaults(ctx, principal.UserID, normScope, in.ExpectedRevision, items, t.clock.Now().UTC(), then)
	if err != nil {
		return api.AgentSkillDefaultsSnapshot{}, mapStoreErr(err)
	}
	decorateSnapshot(&snap, normScope)
	return snap, nil
}

func (t *T) authorizeAdmin(ctx context.Context, principal identity.Principal) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return api.ErrUnauthenticated
	}
	if err := t.authz.Authorize(ctx, principal, identity.AccessRequest{
		Kind:       api.AuthzKind,
		Capability: identity.CapAdmin,
		Owners:     []string{principal.UserID},
		TargetID:   "defaults",
	}); err != nil {
		return fmt.Errorf("%w: %v", api.ErrForbidden, err)
	}
	return nil
}

func decorateSnapshot(snap *api.AgentSkillDefaultsSnapshot, scope string) {
	snap.Scope = scope
	if snap.Items == nil {
		snap.Items = []api.AgentSkillDefault{}
	}
	var totalBytes, totalTokens int64
	var danglingCount int
	for i := range snap.Items {
		item := &snap.Items[i]
		if item.Dangling {
			danglingCount++
			item.EstimatedTokens = 0
			continue
		}
		item.EstimatedTokens = internal.EstimateTokens(item.TotalBytes)
		if item.Enabled {
			totalBytes += item.TotalBytes
			totalTokens += item.EstimatedTokens
		}
	}
	snap.TotalBytes = totalBytes
	snap.EstimatedTokens = totalTokens
	snap.DanglingCount = danglingCount
}

func mapStoreErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, api.ErrRevisionConflict):
		return api.ErrRevisionConflict
	case errors.Is(err, api.ErrConflict):
		return api.ErrConflict
	case errors.Is(err, api.ErrInvalidRequest):
		return api.ErrInvalidRequest
	case errors.Is(err, api.ErrNotFound):
		return api.ErrNotFound
	default:
		return fmt.Errorf("%w: %v", api.ErrStoreUnavailable, err)
	}
}
