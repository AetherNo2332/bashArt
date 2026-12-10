package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"time"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type step14ModelStore struct{ repo *repository.Repository }

var _ logicalmodel.StorePort = step14ModelStore{}

func newStep14ModelRuntime(repo *repository.Repository, coordinator *platform.Coordinator, deps logicalmodel.RuntimeDependencies) (*logicalmodel.Runtime, error) {
	if repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	deps.Store = step14ModelStore{repo}
	deps.VersionCache = platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond)
	if coordinator != nil {
		deps.Coordinator = step14ModelCoordinator{coordinator}
	}
	return logicalmodel.NewRuntime(deps)
}

type step14ModelError struct{ cause, domain error }

func (e step14ModelError) Error() string        { return e.cause.Error() }
func (e step14ModelError) Unwrap() error        { return e.cause }
func (e step14ModelError) Is(target error) bool { return target == e.domain }

func step14StoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return step14ModelError{err, logicalmodel.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return step14ModelError{err, logicalmodel.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrBillingChargeLimit):
		return step14ModelError{err, logicalmodel.ErrBillingChargeLimit}
	case errors.Is(err, repository.ErrLogicalModelInUse):
		return step14ModelError{err, logicalmodel.ErrLogicalModelInUse}
	default:
		return err
	}
}

type step14ModelCoordinator struct{ coordinator *platform.Coordinator }

var _ logicalmodel.CoordinatorPort = step14ModelCoordinator{}

func (s step14ModelCoordinator) Enabled() bool {
	return s.coordinator != nil && s.coordinator.HasRedis()
}

func (s step14ModelCoordinator) RouteCatalogVersion(ctx context.Context) (int64, error) {
	return s.coordinator.RouteCatalogVersion(ctx)
}

func (s step14ModelCoordinator) BumpRouteCatalogVersion(ctx context.Context) error {
	return s.coordinator.BumpRouteCatalogVersion(ctx)
}

func (s step14ModelCoordinator) RouteBlockedUntil(ctx context.Context, key string) (time.Time, error) {
	return s.coordinator.RouteBlockedUntil(ctx, key)
}

func (s step14ModelCoordinator) BlockRoute(ctx context.Context, key string, until time.Time) error {
	return s.coordinator.BlockRoute(ctx, key, until)
}

func (s step14ModelStore) PublicModelAvailabilityLogs(ctx context.Context, filter logicalmodel.AvailabilityFilter) ([]model.ApiCallLog, error) {
	value, err := s.repo.WithContext(ctx).PublicModelAvailabilityLogs(repository.PublicModelAvailabilityFilter{From: filter.From, To: filter.To, ChannelIDs: filter.ChannelIDs})
	return value, step14StoreError(err)
}

func (s step14ModelStore) ReserveBillingOrder(ctx context.Context, order *model.BillingOrder) error {
	return step14StoreError(s.repo.WithContext(ctx).ReserveBillingOrder(order))
}

func (s step14ModelStore) BillingOrder(ctx context.Context, id string) (*model.BillingOrder, error) {
	value, err := s.repo.WithContext(ctx).BillingOrder(id)
	return value, step14StoreError(err)
}

func (s step14ModelStore) ChannelModels(ctx context.Context, channelID string, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModels(channelID, includeDisabled)
	if err != nil {
		return nil, step14StoreError(err)
	}
	return marshalStep14ChannelModels(value)
}

func (s step14ModelStore) ChannelModelByID(ctx context.Context, channelID string, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByID(channelID, id)
	if err != nil {
		return nil, step14StoreError(err)
	}
	return marshalStep14ChannelModel(value)
}

func (s step14ModelStore) ChannelModelByKey(ctx context.Context, channelID string, modelKey string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByKey(channelID, modelKey)
	if err != nil {
		return nil, step14StoreError(err)
	}
	return marshalStep14ChannelModel(value)
}

func (s step14ModelStore) LogicalModels(ctx context.Context, includeDisabled bool) ([]model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModels(includeDisabled)
	return value, step14StoreError(err)
}

func (s step14ModelStore) LogicalModel(ctx context.Context, id string) (*model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModel(id)
	return value, step14StoreError(err)
}

func (s step14ModelStore) LogicalModelRevision(ctx context.Context, id string) (*model.LogicalModelRevision, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRevision(id)
	return value, step14StoreError(err)
}

func (s step14ModelStore) LogicalModelRoutes(ctx context.Context, revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoutes(revisionID, includeDisabled)
	return value, step14StoreError(err)
}

func (s step14ModelStore) LogicalModelRoute(ctx context.Context, id string) (*model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoute(id)
	return value, step14StoreError(err)
}

func (s step14ModelStore) ChannelModelsByIDs(ctx context.Context, ids []string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelsByIDs(ids)
	if err != nil {
		return nil, step14StoreError(err)
	}
	return marshalStep14ChannelModels(value)
}

func (s step14ModelStore) SystemChannelsByIDs(ctx context.Context, ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannelsByIDs(ids, includeDisabled)
	return value, step14StoreError(err)
}

func (s step14ModelStore) ChannelModel(ctx context.Context, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModel(id)
	if err != nil {
		return nil, step14StoreError(err)
	}
	return marshalStep14ChannelModel(value)
}

func (s step14ModelStore) LogicalModelGraphs(ctx context.Context, items []model.LogicalModel, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelGraphs(items, includeDisabled)
	if err != nil {
		return nil, step14StoreError(err)
	}
	return marshalStep14Graphs(value)
}

func (s step14ModelStore) CreateRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return step14StoreError(s.repo.WithContext(ctx).CreateRouteAttempt(item))
}

func (s step14ModelStore) SaveRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return step14StoreError(s.repo.WithContext(ctx).SaveRouteAttempt(item))
}

func (s step14ModelStore) MarkRouteAttemptDispatching(ctx context.Context, id string) error {
	return step14StoreError(s.repo.WithContext(ctx).MarkRouteAttemptDispatching(id))
}

func (s step14ModelStore) RouteAttempts(ctx context.Context, taskID string, routeRun int) ([]model.RouteAttempt, error) {
	value, err := s.repo.WithContext(ctx).RouteAttempts(taskID, routeRun)
	return value, step14StoreError(err)
}

func (s step14ModelStore) SwitchTaskLogicalRoute(ctx context.Context, taskID string, expectedRouteID string, routeID string, inputJSON string, billingOrderID string, channelID string, channelModelID string, replacement *model.BillingOrder, cost model.BillingCostSnapshot) error {
	return step14StoreError(s.repo.WithContext(ctx).SwitchTaskLogicalRoute(taskID, expectedRouteID, routeID, inputJSON, billingOrderID, channelID, channelModelID, replacement, cost))
}

func (s step14ModelStore) SaveLogicalModelBundle(ctx context.Context, item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error {
	return step14StoreError(s.repo.WithContext(ctx).SaveLogicalModelBundle(item, revision, routes, creating))
}

func (s step14ModelStore) ArchiveLogicalModel(ctx context.Context, id string, audit *model.AdminAuditEvent, now time.Time) error {
	return step14StoreError(s.repo.WithContext(ctx).ArchiveLogicalModel(id, audit, now))
}

func (s step14ModelStore) NextPrefixedID(ctx context.Context, prefix string) (string, error) {
	value, err := s.repo.WithContext(ctx).NextPrefixedID(prefix)
	return value, step14StoreError(err)
}

func (s step14ModelStore) SystemChannels(ctx context.Context, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannels(includeDisabled)
	return value, step14StoreError(err)
}

func (s step14ModelStore) SystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannel(id)
	return value, step14StoreError(err)
}

func (s step14ModelStore) AdminSystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).AdminSystemChannel(id)
	return value, step14StoreError(err)
}

func (s step14ModelStore) UpdateTaskProviderState(ctx context.Context, id string, providerRequestID string, pollStage string, nextPollAt *time.Time) error {
	return step14StoreError(s.repo.WithContext(ctx).UpdateTaskProviderState(id, providerRequestID, pollStage, nextPollAt))
}

type step14ChannelModelWire struct {
	Record         model.ChannelModel
	CapabilityJSON string
	Deleted        bool
	DeletedAt      time.Time
	Tiers          []step14PriceTierWire
}

type step14PriceTierWire struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	Deleted      bool
	DeletedAt    time.Time
}

type step14GraphWire struct {
	Revision      *model.LogicalModelRevision
	RevisionState *step14RevisionWire
	Routes        []model.LogicalModelRoute
	Models        []step14ChannelModelWire
}

func step14ChannelWire(r model.ChannelModel) step14ChannelModelWire {
	w := step14ChannelModelWire{Record: r, CapabilityJSON: r.CapabilityConfigJSON, Deleted: r.DeletedAt.Valid, DeletedAt: r.DeletedAt.Time}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, step14PriceTierWire{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time})
	}
	return w
}

func marshalStep14ChannelModel(r *model.ChannelModel) (json.RawMessage, error) {
	if r == nil {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(step14ChannelWire(*r))
}

func marshalStep14ChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	wire := make([]step14ChannelModelWire, 0, len(rows))
	for _, r := range rows {
		wire = append(wire, step14ChannelWire(r))
	}
	return json.Marshal(wire)
}

func marshalStep14Graphs(rows map[string]*repository.LogicalModelGraph) (json.RawMessage, error) {
	wire := make(map[string]*step14GraphWire, len(rows))
	for id, g := range rows {
		if g == nil {
			continue
		}
		w := &step14GraphWire{Revision: g.Revision, Routes: g.Routes}
		if g.Revision != nil {
			w.RevisionState = &step14RevisionWire{*g.Revision, g.Revision.CapabilitySpecJSON, g.Revision.DefaultOptionsJSON}
		}
		for _, r := range g.ChannelModels {
			w.Models = append(w.Models, step14ChannelWire(r))
		}
		wire[id] = w
	}
	return json.Marshal(wire)
}

type step14RevisionWire struct {
	Record                                 model.LogicalModelRevision
	CapabilitySpecJSON, DefaultOptionsJSON string
}
