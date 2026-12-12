// Package modelstore adapts repository logical-model persistence to the
// logicalmodel runtime store port. It owns the persistence error mapping so the
// capability package never imports repository or gorm.
package modelstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Store implements logicalmodel.StorePort on top of one repository handle.
// The handle may be root or transaction scoped; callers own that choice.
type Store struct{ repo *repository.Repository }

var _ logicalmodel.StorePort = Store{}

// New returns a store over repo, which must be non-nil and may be root or
// transaction scoped.
func New(repo *repository.Repository) Store { return Store{repo: repo} }

type storeError struct{ cause, domain error }

func (e storeError) Error() string        { return e.cause.Error() }
func (e storeError) Unwrap() error        { return e.cause }
func (e storeError) Is(target error) bool { return target == e.domain }

func mapStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return storeError{err, logicalmodel.ErrNotFound}
	case errors.Is(err, repository.ErrInsufficientCredits):
		return storeError{err, logicalmodel.ErrInsufficientCredits}
	case errors.Is(err, repository.ErrBillingChargeLimit):
		return storeError{err, logicalmodel.ErrBillingChargeLimit}
	case errors.Is(err, repository.ErrLogicalModelInUse):
		return storeError{err, logicalmodel.ErrLogicalModelInUse}
	default:
		return err
	}
}

func (s Store) PublicModelAvailabilityLogs(ctx context.Context, filter logicalmodel.AvailabilityFilter) ([]model.ApiCallLog, error) {
	value, err := s.repo.WithContext(ctx).PublicModelAvailabilityLogs(repository.PublicModelAvailabilityFilter{From: filter.From, To: filter.To, ChannelIDs: filter.ChannelIDs})
	return value, mapStoreError(err)
}

func (s Store) ReserveBillingOrder(ctx context.Context, order *model.BillingOrder) error {
	return mapStoreError(s.repo.WithContext(ctx).ReserveBillingOrder(order))
}

func (s Store) BillingOrder(ctx context.Context, id string) (*model.BillingOrder, error) {
	value, err := s.repo.WithContext(ctx).BillingOrder(id)
	return value, mapStoreError(err)
}

func (s Store) ChannelModels(ctx context.Context, channelID string, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModels(channelID, includeDisabled)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return marshalChannelModels(value)
}

func (s Store) ChannelModelByID(ctx context.Context, channelID string, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByID(channelID, id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return marshalChannelModel(value)
}

func (s Store) ChannelModelByKey(ctx context.Context, channelID string, modelKey string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelByKey(channelID, modelKey)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return marshalChannelModel(value)
}

func (s Store) LogicalModels(ctx context.Context, includeDisabled bool) ([]model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModels(includeDisabled)
	return value, mapStoreError(err)
}

func (s Store) LogicalModel(ctx context.Context, id string) (*model.LogicalModel, error) {
	value, err := s.repo.WithContext(ctx).LogicalModel(id)
	return value, mapStoreError(err)
}

func (s Store) LogicalModelRevision(ctx context.Context, id string) (*model.LogicalModelRevision, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRevision(id)
	return value, mapStoreError(err)
}

func (s Store) LogicalModelRoutes(ctx context.Context, revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoutes(revisionID, includeDisabled)
	return value, mapStoreError(err)
}

func (s Store) LogicalModelRoute(ctx context.Context, id string) (*model.LogicalModelRoute, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelRoute(id)
	return value, mapStoreError(err)
}

func (s Store) ChannelModelsByIDs(ctx context.Context, ids []string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModelsByIDs(ids)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return marshalChannelModels(value)
}

func (s Store) SystemChannelsByIDs(ctx context.Context, ids []string, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannelsByIDs(ids, includeDisabled)
	return value, mapStoreError(err)
}

func (s Store) ChannelModel(ctx context.Context, id string) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).ChannelModel(id)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return marshalChannelModel(value)
}

func (s Store) LogicalModelGraphs(ctx context.Context, items []model.LogicalModel, includeDisabled bool) (json.RawMessage, error) {
	value, err := s.repo.WithContext(ctx).LogicalModelGraphs(items, includeDisabled)
	if err != nil {
		return nil, mapStoreError(err)
	}
	return marshalGraphs(value)
}

func (s Store) CreateRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return mapStoreError(s.repo.WithContext(ctx).CreateRouteAttempt(item))
}

func (s Store) SaveRouteAttempt(ctx context.Context, item *model.RouteAttempt) error {
	return mapStoreError(s.repo.WithContext(ctx).SaveRouteAttempt(item))
}

func (s Store) MarkRouteAttemptDispatching(ctx context.Context, id string) error {
	return mapStoreError(s.repo.WithContext(ctx).MarkRouteAttemptDispatching(id))
}

func (s Store) RouteAttempts(ctx context.Context, taskID string, routeRun int) ([]model.RouteAttempt, error) {
	value, err := s.repo.WithContext(ctx).RouteAttempts(taskID, routeRun)
	return value, mapStoreError(err)
}

func (s Store) SwitchTaskLogicalRoute(ctx context.Context, taskID string, expectedRouteID string, routeID string, inputJSON string, billingOrderID string, channelID string, channelModelID string, replacement *model.BillingOrder, cost model.BillingCostSnapshot) error {
	return mapStoreError(s.repo.WithContext(ctx).SwitchTaskLogicalRoute(taskID, expectedRouteID, routeID, inputJSON, billingOrderID, channelID, channelModelID, replacement, cost))
}

func (s Store) SaveLogicalModelBundle(ctx context.Context, item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error {
	return mapStoreError(s.repo.WithContext(ctx).SaveLogicalModelBundle(item, revision, routes, creating))
}

func (s Store) ArchiveLogicalModel(ctx context.Context, id string, audit *model.AdminAuditEvent, now time.Time) error {
	return mapStoreError(s.repo.WithContext(ctx).ArchiveLogicalModel(id, audit, now))
}

func (s Store) NextPrefixedID(ctx context.Context, prefix string) (string, error) {
	value, err := s.repo.WithContext(ctx).NextPrefixedID(prefix)
	return value, mapStoreError(err)
}

func (s Store) SystemChannels(ctx context.Context, includeDisabled bool) ([]model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannels(includeDisabled)
	return value, mapStoreError(err)
}

func (s Store) SystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).SystemChannel(id)
	return value, mapStoreError(err)
}

func (s Store) AdminSystemChannel(ctx context.Context, id string) (*model.ModelChannel, error) {
	value, err := s.repo.WithContext(ctx).AdminSystemChannel(id)
	return value, mapStoreError(err)
}

func (s Store) UpdateTaskProviderState(ctx context.Context, id string, providerRequestID string, pollStage string, nextPollAt *time.Time) error {
	return mapStoreError(s.repo.WithContext(ctx).UpdateTaskProviderState(id, providerRequestID, pollStage, nextPollAt))
}
