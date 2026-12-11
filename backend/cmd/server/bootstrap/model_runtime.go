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

type modelStore struct{ repo *repository.Repository }

var _ logicalmodel.StorePort = modelStore{}

func newModelRuntime(repo *repository.Repository, coordinator *platform.Coordinator, deps logicalmodel.RuntimeDependencies) (*logicalmodel.Runtime, error) {
	if repo == nil {
		return nil, logicalmodel.ErrRuntimeUnavailable
	}
	deps.Store = modelStore{repo}
	deps.VersionCache = platform.NewBoundedReadCache[string, int64](1, 1024, 1, 250*time.Millisecond)
	if coordinator != nil {
		deps.Coordinator = modelCoordinator{coordinator}
	}
	return logicalmodel.NewRuntime(deps)
}

type modelError struct{ cause, domain error }

func (e modelError) Error() string        { return e.cause.Error() }
func (e modelError) Unwrap() error        { return e.cause }
func (e modelError) Is(target error) bool { return target == e.domain }

func storeError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return modelError{err, logicalmodel.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return modelError{err, logicalmodel.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrBillingChargeLimit):
		return modelError{err, logicalmodel.ErrBillingChargeLimit}
	case errors.Is(err, repository.ErrLogicalModelInUse):
		return modelError{err, logicalmodel.ErrLogicalModelInUse}
	default:
		return err
	}
}

type modelCoordinator struct{ coordinator *platform.Coordinator }

var _ logicalmodel.CoordinatorPort = modelCoordinator{}

func (s modelCoordinator) Enabled() bool {
	return s.coordinator != nil && s.coordinator.HasRedis()
}

func (s modelCoordinator) RouteCatalogVersion(ctx context.Context) (int64, error) {
	return s.coordinator.RouteCatalogVersion(ctx)
}

func (s modelCoordinator) BumpRouteCatalogVersion(ctx context.Context) error {
	return s.coordinator.BumpRouteCatalogVersion(ctx)
}

func (s modelCoordinator) RouteBlockedUntil(ctx context.Context, key string) (time.Time, error) {
	return s.coordinator.RouteBlockedUntil(ctx, key)
}

func (s modelCoordinator) BlockRoute(ctx context.Context, key string, until time.Time) error {
	return s.coordinator.BlockRoute(ctx, key, until)
}

func (s modelStore) PublicModelAvailabilityLogs(ctx context.Context, filter logicalmodel.AvailabilityFilter) ([]model.ApiCallLog, error) {
	value, err := s.repo.WithContext(ctx).PublicModelAvailabilityLogs(repository.PublicModelAvailabilityFilter{From: filter.From, To: filter.To, ChannelIDs: filter.ChannelIDs})
	return value, storeError(err)
}

func (s modelStore) ReserveBillingOrder(ctx context.Context, order *model.BillingOrder) error {
	return storeError(s.repo.WithContext(ctx).ReserveBillingOrder(order))
}

func (s modelStore) BillingOrder(ctx context.Context, id string) (*model.BillingOrder, error) {
	value, err := s.repo.WithContext(ctx).BillingOrder(id)
	return value, storeError(err)
}

func (s modelStore) ChannelModels(ctx context.Context, channelID string, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModels(channelID, includeDisabled)
	if err != nil {
		return nil, storeError(err)
	}
	return marshalChannelModels(value)
}

func (s modelStore) ChannelModelByID(ctx context.Context, channelID string, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByID(channelID, id)
	if err != nil {
		return nil, storeError(err)
	}
	return marshalChannelModel(value)
}

func (s modelStore) ChannelModelByKey(ctx context.Context, channelID string, modelKey string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByKey(channelID, modelKey)
	if err != nil {
		return nil, storeError(err)
	}
	return marshalChannelModel(value)
}

func (s modelStore) LogicalModels(ctx context.Context, includeDisabled bool) ([]model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModels(includeDisabled)
	return value, storeError(err)
}

func (s modelStore) LogicalModel(ctx context.Context, id string) (*model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModel(id)
	return value, storeError(err)
}

func (s modelStore) LogicalModelRevision(ctx context.Context, id string) (*model.LogicalModelRevision, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRevision(id)
	return value, storeError(err)
}

func (s modelStore) LogicalModelRoutes(ctx context.Context, revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoutes(revisionID, includeDisabled)
	return value, storeError(err)
}

func (s modelStore) LogicalModelRoute(ctx context.Context, id string) (*model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoute(id)
	return value, storeError(err)
}

func (s modelStore) ChannelModelsByIDs(ctx context.Context, ids []string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelsByIDs(ids)
	if err != nil {
		return nil, storeError(err)
	}
	return marshalChannelModels(value)
}

func (s modelStore) SystemChannelsByIDs(ctx context.Context, ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannelsByIDs(ids, includeDisabled)
	return value, storeError(err)
}

func (s modelStore) ChannelModel(ctx context.Context, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModel(id)
	if err != nil {
		return nil, storeError(err)
	}
	return marshalChannelModel(value)
}

func (s modelStore) LogicalModelGraphs(ctx context.Context, items []model.LogicalModel, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelGraphs(items, includeDisabled)
	if err != nil {
		return nil, storeError(err)
	}
	return marshalGraphs(value)
}

func (s modelStore) CreateRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return storeError(s.repo.WithContext(ctx).CreateRouteAttempt(item))
}

func (s modelStore) SaveRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return storeError(s.repo.WithContext(ctx).SaveRouteAttempt(item))
}

func (s modelStore) MarkRouteAttemptDispatching(ctx context.Context, id string) error {
	return storeError(s.repo.WithContext(ctx).MarkRouteAttemptDispatching(id))
}

func (s modelStore) RouteAttempts(ctx context.Context, taskID string, routeRun int) ([]model.RouteAttempt, error) {
	value, err := s.repo.WithContext(ctx).RouteAttempts(taskID, routeRun)
	return value, storeError(err)
}

func (s modelStore) SwitchTaskLogicalRoute(ctx context.Context, taskID string, expectedRouteID string, routeID string, inputJSON string, billingOrderID string, channelID string, channelModelID string, replacement *model.BillingOrder, cost model.BillingCostSnapshot) error {
	return storeError(s.repo.WithContext(ctx).SwitchTaskLogicalRoute(taskID, expectedRouteID, routeID, inputJSON, billingOrderID, channelID, channelModelID, replacement, cost))
}

func (s modelStore) SaveLogicalModelBundle(ctx context.Context, item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error {
	return storeError(s.repo.WithContext(ctx).SaveLogicalModelBundle(item, revision, routes, creating))
}

func (s modelStore) ArchiveLogicalModel(ctx context.Context, id string, audit *model.AdminAuditEvent, now time.Time) error {
	return storeError(s.repo.WithContext(ctx).ArchiveLogicalModel(id, audit, now))
}

func (s modelStore) NextPrefixedID(ctx context.Context, prefix string) (string, error) {
	value, err := s.repo.WithContext(ctx).NextPrefixedID(prefix)
	return value, storeError(err)
}

func (s modelStore) SystemChannels(ctx context.Context, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannels(includeDisabled)
	return value, storeError(err)
}

func (s modelStore) SystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannel(id)
	return value, storeError(err)
}

func (s modelStore) AdminSystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).AdminSystemChannel(id)
	return value, storeError(err)
}

func (s modelStore) UpdateTaskProviderState(ctx context.Context, id string, providerRequestID string, pollStage string, nextPollAt *time.Time) error {
	return storeError(s.repo.WithContext(ctx).UpdateTaskProviderState(id, providerRequestID, pollStage, nextPollAt))
}

type channelModelPayload struct {
	Record         model.ChannelModel
	CapabilityJSON string
	Deleted        bool
	DeletedAt      time.Time
	Tiers          []priceTierPayload
}

type priceTierPayload struct {
	Record       model.ChannelModelPriceTier
	SelectorJSON string
	Cost         model.CreditCostPricing
	Deleted      bool
	DeletedAt    time.Time
}

type graphPayload struct {
	Revision      *model.LogicalModelRevision
	RevisionState *revisionPayload
	Routes        []model.LogicalModelRoute
	Models        []channelModelPayload
}

func channelPayload(r model.ChannelModel) channelModelPayload {
	w := channelModelPayload{Record: r, CapabilityJSON: r.CapabilityConfigJSON, Deleted: r.DeletedAt.Valid, DeletedAt: r.DeletedAt.Time}
	for _, t := range r.PriceTiers {
		w.Tiers = append(w.Tiers, priceTierPayload{Record: t, SelectorJSON: t.SelectorJSON, Cost: t.CostPricing, Deleted: t.DeletedAt.Valid, DeletedAt: t.DeletedAt.Time})
	}
	return w
}

func marshalChannelModel(r *model.ChannelModel) (json.RawMessage, error) {
	if r == nil {
		return json.RawMessage("null"), nil
	}
	return json.Marshal(channelPayload(*r))
}

func marshalChannelModels(rows []model.ChannelModel) (json.RawMessage, error) {
	wire := make([]channelModelPayload, 0, len(rows))
	for _, r := range rows {
		wire = append(wire, channelPayload(r))
	}
	return json.Marshal(wire)
}

func marshalGraphs(rows map[string]*repository.LogicalModelGraph) (json.RawMessage, error) {
	wire := make(map[string]*graphPayload, len(rows))
	for id, g := range rows {
		if g == nil {
			continue
		}
		w := &graphPayload{Revision: g.Revision, Routes: g.Routes}
		if g.Revision != nil {
			w.RevisionState = &revisionPayload{*g.Revision, g.Revision.CapabilitySpecJSON, g.Revision.DefaultOptionsJSON}
		}
		for _, r := range g.ChannelModels {
			w.Models = append(w.Models, channelPayload(r))
		}
		wire[id] = w
	}
	return json.Marshal(wire)
}

type revisionPayload struct {
	Record                                 model.LogicalModelRevision
	CapabilitySpecJSON, DefaultOptionsJSON string
}
