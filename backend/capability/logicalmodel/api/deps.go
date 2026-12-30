package api

import (
	"context"
	"encoding/json"
	"time"

	"bashart/backend/foundation/tx"
)

// Store is the persistence port for logicalmodel-owned tables only. Channel
// access facts are supplied separately through ChannelDirectory.
type Store interface {
	Model(ctx context.Context, id string) (LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (LogicalModel, error)
	ModelByLegacyID(ctx context.Context, legacyID string) (LogicalModel, error)
	Models(ctx context.Context, includeArchived bool) ([]LogicalModel, error)
	// ModelsByIDs returns the catalog rows matching the given ids in one batch
	// read. Archived rows are included, mirroring the point read Model. A caller
	// id with no matching row is simply absent from the slice; the caller never
	// treats a missing id as ErrNotFound unless its own rule requires that. An
	// empty input returns an empty slice without touching the database.
	ModelsByIDs(ctx context.Context, ids []string) ([]LogicalModel, error)
	SaveModel(ctx context.Context, model LogicalModel) (LogicalModel, error)
	ArchiveModel(ctx context.Context, id string, now time.Time) error
	Revision(ctx context.Context, id string) (Revision, error)
	// RevisionsByIDs returns revisions keyed by revision id in one batch read.
	// A caller-provided id with no matching row is simply absent from the map;
	// callers that pin an active revision treat a missing row as a read failure.
	RevisionsByIDs(ctx context.Context, ids []string) (map[string]Revision, error)
	Routes(ctx context.Context, revisionID string) ([]Route, error)
	PriceSKUs(ctx context.Context, revisionID string) ([]PriceSKU, error)
	PublishRevision(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (Revision, error)
	SaveRoute(ctx context.Context, route Route) (Route, error)
	DeleteRoute(ctx context.Context, id string) error
	SavePriceSKU(ctx context.Context, sku PriceSKU) (PriceSKU, error)
	DeletePriceSKU(ctx context.Context, id string, now time.Time) error
	Group(ctx context.Context, code string) (UserGroup, error)
	GroupByID(ctx context.Context, id string) (UserGroup, error)
	Groups(ctx context.Context) ([]UserGroup, error)
	SaveGroup(ctx context.Context, group UserGroup) (UserGroup, error)
	DeleteGroup(ctx context.Context, id string) error
	GroupChannels(ctx context.Context, groupID string) ([]string, error)
	ReplaceGroupChannels(ctx context.Context, groupID string, channelIDs []string, now time.Time) error
	InsertAttempt(ctx context.Context, attempt RouteAttempt) (RouteAttempt, error)
	AttemptByID(ctx context.Context, id string) (RouteAttempt, error)
	LatestAttempt(ctx context.Context, taskID string, routeRun int) (RouteAttempt, error)
	UpdateAttempt(ctx context.Context, attempt RouteAttempt, expected DispatchState) error
	Candidates(ctx context.Context, modelID string) ([]RouteCandidate, error)
}

// ChannelDirectory is the narrow read-only port through which route
// resolution observes the channel-owned channel models behind routes. It
// returns ErrNotFound when the channel model is not available to routing
// (absent, deleted, or outside its owning capability's routable scope); any
// other error is a read failure and must abort resolution. Assembly supplies
// the adapter; logicalmodel reads no channel-admin table.
type ChannelDirectory interface {
	ChannelAccess(ctx context.Context, channelModelID string) (ChannelAccess, error)
}

// GroupUserCounter is the read-only identity port that reports how many
// accounts hold a user-group code. Group deletion reads it to refuse a group
// that still holds accounts; logicalmodel never reads the identity account
// table itself or joins users in SQL. Assembly supplies the identity-backed
// adapter; a missing account for the code counts as zero users, while any
// other read failure fails the delete closed rather than releasing the group.
type GroupUserCounter interface {
	CountUsersByGroupCode(ctx context.Context, code string) (int, error)
}

// DefaultStore is the persistence port for the logicalmodel-owned
// model_defaults table. It is declared here and injected by assembly; no
// consumer imports the SQL adapter. Keys are the (Scope, ScopeID, Capability)
// triple. A point read that finds no row returns ErrDefaultNotFound.
type DefaultStore interface {
	// Default returns one row by its exact key. Not found is ErrDefaultNotFound.
	Default(ctx context.Context, scope, scopeID, capability string) (ModelDefault, error)
	// Defaults lists every row under a scope, ordered by capability.
	Defaults(ctx context.Context, scope, scopeID string) ([]ModelDefault, error)
	// SaveDefault writes one row using revision CAS: expectedRevision must
	// equal the stored revision (0 for a newly created row), otherwise it
	// returns ErrDefaultRevisionConflict and writes nothing. The then callback,
	// when non-nil, runs inside the same transaction as the write so an audit
	// failure rolls the value write back. It returns the persisted row.
	SaveDefault(ctx context.Context, row ModelDefault, expectedRevision int64, then func(tx.Tx) error) (ModelDefault, error)
	// DeleteDefault removes one row by its exact key. Not found is
	// ErrDefaultNotFound.
	DeleteDefault(ctx context.Context, scope, scopeID, capability string) error
}

// Deps is the complete dependency statement of capability/logicalmodel.
type Deps struct {
	Store    Store
	Audit    Audit
	Channels ChannelDirectory
	Now      func() time.Time
	NewID    func() (string, error)

	// GroupUsers is the identity account-count port used to protect a group
	// deletion from removing a group that still holds accounts. When nil, a
	// delete fails closed instead of proceeding without the occupancy check.
	GroupUsers GroupUserCounter

	// FrontendModelsGate is the site-level switch gating the public /api/models
	// catalog. When nil the public read fails closed (disabled); any read
	// failure propagates instead of being downgraded to the full model list.
	FrontendModelsGate FrontendModelsGate

	// DefaultStore is the model_defaults persistence port.
	DefaultStore DefaultStore
	// ValidateModel is the injected pure existence/enabled/capability predicate
	// over the logical model catalog. It is a func value (not a sibling import)
	// so the defaultmodels facade stays free of sibling packages. A default is
	// only written or resolved when this returns true; a false or error fails
	// closed. It is required (non-nil) at construction.
	ValidateModel func(ctx context.Context, modelID, capability string) (bool, error)
}
