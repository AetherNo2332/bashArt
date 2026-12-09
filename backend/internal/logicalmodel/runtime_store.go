package logicalmodel

import (
	"context"
	"time"
	"yingce/backend/internal/model"
)

type runtimeStore struct {
	port StorePort
	ctx  context.Context
}

func (s runtimeStore) WithContext(ctx context.Context) runtimeStore { s.ctx = ctx; return s }

func (s runtimeStore) PublicModelAvailabilityLogs(filter AvailabilityFilter) ([]model.ApiCallLog, error) {
	return s.port.PublicModelAvailabilityLogs(s.ctx, filter)
}

func (s runtimeStore) ReserveBillingOrder(order *model.BillingOrder) error {
	return s.port.ReserveBillingOrder(s.ctx, order)
}

func (s runtimeStore) BillingOrder(id string) (*model.BillingOrder, error) {
	return s.port.BillingOrder(s.ctx, id)
}

func (s runtimeStore) ChannelModels(channelID string, includeDisabled bool) ([]model.ChannelModel, error) {
	raw, err := s.port.ChannelModels(s.ctx, channelID, includeDisabled)
	if err != nil {
		return nil, err
	}
	return decodeChannelModels(raw)
}

func (s runtimeStore) ChannelModelByID(channelID string, id string) (*model.ChannelModel, error) {
	raw, err := s.port.ChannelModelByID(s.ctx, channelID, id)
	if err != nil {
		return nil, err
	}
	return decodeChannelModel(raw)
}

func (s runtimeStore) ChannelModelByKey(channelID string, modelKey string) (*model.ChannelModel, error) {
	raw, err := s.port.ChannelModelByKey(s.ctx, channelID, modelKey)
	if err != nil {
		return nil, err
	}
	return decodeChannelModel(raw)
}

func (s runtimeStore) LogicalModels(includeDisabled bool) ([]model.LogicalModel, error) {
	return s.port.LogicalModels(s.ctx, includeDisabled)
}

func (s runtimeStore) LogicalModel(id string) (*model.LogicalModel, error) {
	return s.port.LogicalModel(s.ctx, id)
}

func (s runtimeStore) LogicalModelRevision(id string) (*model.LogicalModelRevision, error) {
	return s.port.LogicalModelRevision(s.ctx, id)
}

func (s runtimeStore) LogicalModelRoutes(revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error) {
	return s.port.LogicalModelRoutes(s.ctx, revisionID, includeDisabled)
}

func (s runtimeStore) LogicalModelRoute(id string) (*model.LogicalModelRoute, error) {
	return s.port.LogicalModelRoute(s.ctx, id)
}

func (s runtimeStore) ChannelModelsByIDs(ids []string) ([]model.ChannelModel, error) {
	raw, err := s.port.ChannelModelsByIDs(s.ctx, ids)
	if err != nil {
		return nil, err
	}
	return decodeChannelModels(raw)
}

func (s runtimeStore) SystemChannelsByIDs(ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	return s.port.SystemChannelsByIDs(s.ctx, ids, includeDisabled)
}

func (s runtimeStore) ChannelModel(id string) (*model.ChannelModel, error) {
	raw, err := s.port.ChannelModel(s.ctx, id)
	if err != nil {
		return nil, err
	}
	return decodeChannelModel(raw)
}

func (s runtimeStore) LogicalModelGraphs(items []model.LogicalModel, includeDisabled bool) (map[string]*Graph, error) {
	raw, err := s.port.LogicalModelGraphs(s.ctx, items, includeDisabled)
	if err != nil {
		return nil, err
	}
	return decodeGraphs(raw)
}

func (s runtimeStore) CreateRouteAttempt(item *model.RouteAttempt) error {
	return s.port.CreateRouteAttempt(s.ctx, item)
}

func (s runtimeStore) SaveRouteAttempt(item *model.RouteAttempt) error {
	return s.port.SaveRouteAttempt(s.ctx, item)
}

func (s runtimeStore) MarkRouteAttemptDispatching(id string) error {
	return s.port.MarkRouteAttemptDispatching(s.ctx, id)
}

func (s runtimeStore) RouteAttempts(taskID string, routeRun int) ([]model.RouteAttempt, error) {
	return s.port.RouteAttempts(s.ctx, taskID, routeRun)
}

func (s runtimeStore) SwitchTaskLogicalRoute(taskID string, expectedRouteID string, routeID string, inputJSON string, billingOrderID string, channelID string, channelModelID string, replacement *model.BillingOrder, cost model.BillingCostSnapshot) error {
	return s.port.SwitchTaskLogicalRoute(s.ctx, taskID, expectedRouteID, routeID, inputJSON, billingOrderID, channelID, channelModelID, replacement, cost)
}

func (s runtimeStore) SaveLogicalModelBundle(item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error {
	return s.port.SaveLogicalModelBundle(s.ctx, item, revision, routes, creating)
}

func (s runtimeStore) ArchiveLogicalModel(id string, audit *model.AdminAuditEvent, now time.Time) error {
	return s.port.ArchiveLogicalModel(s.ctx, id, audit, now)
}

func (s runtimeStore) NextPrefixedID(prefix string) (string, error) {
	return s.port.NextPrefixedID(s.ctx, prefix)
}

func (s runtimeStore) SystemChannels(includeDisabled bool) ([]model.ModelChannel, error) {
	return s.port.SystemChannels(s.ctx, includeDisabled)
}

func (s runtimeStore) SystemChannel(id string) (*model.ModelChannel, error) {
	return s.port.SystemChannel(s.ctx, id)
}

func (s runtimeStore) AdminSystemChannel(id string) (*model.ModelChannel, error) {
	return s.port.AdminSystemChannel(s.ctx, id)
}

func (s runtimeStore) UpdateTaskProviderState(id string, providerRequestID string, pollStage string, nextPollAt *time.Time) error {
	return s.port.UpdateTaskProviderState(s.ctx, id, providerRequestID, pollStage, nextPollAt)
}
