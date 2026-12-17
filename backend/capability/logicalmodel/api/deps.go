package api

import (
	"context"
	"time"
)

// Store is the persistence port for logicalmodel-owned tables only. Channel
// access facts are supplied separately through ChannelDirectory.
type Store interface {
	Model(ctx context.Context, id string) (LogicalModel, error)
	ModelByCode(ctx context.Context, code string) (LogicalModel, error)
	ModelByLegacyID(ctx context.Context, legacyID string) (LogicalModel, error)
	Models(ctx context.Context, includeArchived bool) ([]LogicalModel, error)
	SaveModel(ctx context.Context, model LogicalModel) (LogicalModel, error)
	ArchiveModel(ctx context.Context, id string, now time.Time) error
	Revision(ctx context.Context, id string) (Revision, error)
	Routes(ctx context.Context, revisionID string) ([]Route, error)
	PriceSKUs(ctx context.Context, revisionID string) ([]PriceSKU, error)
	PublishRevision(ctx context.Context, modelID, specJSON, defaultsJSON, actor string, now time.Time) (Revision, error)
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

// Deps is the complete dependency statement of capability/logicalmodel.
type Deps struct {
	Store    Store
	Audit    Audit
	Channels ChannelDirectory
	Now      func() time.Time
	NewID    func() (string, error)
}
