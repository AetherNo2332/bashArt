// Package curation owns the two-level marketplace curation tree (roots,
// categories and skill assignments) guarded by expected_revision CAS.
package curation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/skills/api"
	"bashart/backend/capability/skills/curation/internal"
	"bashart/backend/foundation/audit"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/tx"
)

type store interface {
	GetCuration(ctx context.Context) (api.CurationSnapshot, error)
	SaveCuration(ctx context.Context, actor string, in api.UpdateCurationInput, updatedAt time.Time, then func(tx.Tx) error) (api.CurationSnapshot, error)
}

type clock interface {
	Now() time.Time
}

type idGen interface {
	NewID() (string, error)
}

type authorizer interface {
	Authorize(ctx context.Context, principal identity.Principal, request identity.AccessRequest) error
}

// Deps is the curation subpackage's dependency statement.
type Deps struct {
	Store      store
	Clock      clock
	IDGen      idGen
	Audit      audit.Sink
	Authorizer authorizer
}

// T is the curation invariant facade.
type T struct {
	store store
	clock clock
	idGen idGen
	audit audit.Sink
	authz authorizer
}

// New validates required ports and freezes them.
func New(deps Deps) (*T, error) {
	switch {
	case deps.Store == nil:
		return nil, internal.Invalid("curation: Deps.Store is required")
	case deps.Clock == nil:
		return nil, internal.Invalid("curation: Deps.Clock is required")
	case deps.IDGen == nil:
		return nil, internal.Invalid("curation: Deps.IDGen is required")
	case deps.Authorizer == nil:
		return nil, internal.Invalid("curation: Deps.Authorizer is required")
	}
	return &T{store: deps.Store, clock: deps.Clock, idGen: deps.IDGen, audit: deps.Audit, authz: deps.Authorizer}, nil
}

// Get returns the marketplace curation tree.
func (t *T) Get(ctx context.Context) (api.CurationSnapshot, error) {
	snap, err := t.store.GetCuration(ctx)
	if err != nil {
		return api.CurationSnapshot{}, mapStoreErr(err)
	}
	normalizeSnapshot(&snap)
	return snap, nil
}

// AdminGet returns the marketplace curation tree after admin authorization.
func (t *T) AdminGet(ctx context.Context, principal identity.Principal) (api.CurationSnapshot, error) {
	if err := t.authorizeAdmin(ctx, principal); err != nil {
		return api.CurationSnapshot{}, err
	}
	return t.Get(ctx)
}

// Update replaces the full curation tree under expected_revision CAS.
func (t *T) Update(ctx context.Context, principal identity.Principal, in api.UpdateCurationInput) (api.CurationSnapshot, error) {
	if err := t.authorizeAdmin(ctx, principal); err != nil {
		return api.CurationSnapshot{}, err
	}
	norm, err := internal.ValidateAndNormalize(in, t.idGen.NewID)
	if err != nil {
		return api.CurationSnapshot{}, err
	}
	var then func(tx.Tx) error
	if t.audit != nil {
		then = func(txn tx.Tx) error {
			return t.audit.AppendTx(ctx, txn, audit.Entry{
				ActorUserID: principal.UserID,
				Action:      api.AuditActionCurationUpdate,
				TargetType:  api.AuditTargetSkillCuration,
				TargetID:    "singleton",
				Summary:     "update skill curation tree",
			})
		}
	}
	snap, err := t.store.SaveCuration(ctx, principal.UserID, norm, t.clock.Now().UTC(), then)
	if err != nil {
		return api.CurationSnapshot{}, mapStoreErr(err)
	}
	normalizeSnapshot(&snap)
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
		TargetID:   "curation",
	}); err != nil {
		return fmt.Errorf("%w: %v", api.ErrForbidden, err)
	}
	return nil
}

func normalizeSnapshot(snap *api.CurationSnapshot) {
	if snap.Roots == nil {
		snap.Roots = []api.CurationRoot{}
	}
	if snap.Categories == nil {
		snap.Categories = []api.CurationCategory{}
	}
	if snap.Assignments == nil {
		snap.Assignments = []api.CurationAssignment{}
	}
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
