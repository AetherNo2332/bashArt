package contracttest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/logicalmodel/api"
)

// RecordingStore wraps a Store and counts every call through the mutation and
// lookup seams used by capability tests. Keeping the api.Store name in api/**
// satisfies guard G3 while letting module tests prove actor checks happen before
// any store method is reached.
type RecordingStore struct {
	api.Store
	calls int
}

// Calls reports how many guarded methods were reached.
func (s *RecordingStore) Calls() int { return s.calls }

func (s *RecordingStore) Model(ctx context.Context, id string) (api.LogicalModel, error) {
	s.calls++
	return s.Store.Model(ctx, id)
}
func (s *RecordingStore) SaveModel(ctx context.Context, model api.LogicalModel) (api.LogicalModel, error) {
	s.calls++
	return s.Store.SaveModel(ctx, model)
}
func (s *RecordingStore) ArchiveModel(ctx context.Context, id string, now time.Time) error {
	s.calls++
	return s.Store.ArchiveModel(ctx, id, now)
}
func (s *RecordingStore) PublishRevision(ctx context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (api.Revision, error) {
	s.calls++
	return s.Store.PublishRevision(ctx, modelID, spec, defaults, actor, now)
}
func (s *RecordingStore) Revision(ctx context.Context, id string) (api.Revision, error) {
	s.calls++
	return s.Store.Revision(ctx, id)
}
func (s *RecordingStore) SaveRoute(ctx context.Context, route api.Route) (api.Route, error) {
	s.calls++
	return s.Store.SaveRoute(ctx, route)
}
func (s *RecordingStore) DeleteRoute(ctx context.Context, id string) error {
	s.calls++
	return s.Store.DeleteRoute(ctx, id)
}
func (s *RecordingStore) SavePriceSKU(ctx context.Context, sku api.PriceSKU) (api.PriceSKU, error) {
	s.calls++
	return s.Store.SavePriceSKU(ctx, sku)
}
func (s *RecordingStore) DeletePriceSKU(ctx context.Context, id string, now time.Time) error {
	s.calls++
	return s.Store.DeletePriceSKU(ctx, id, now)
}
func (s *RecordingStore) Group(ctx context.Context, code string) (api.UserGroup, error) {
	s.calls++
	return s.Store.Group(ctx, code)
}
func (s *RecordingStore) GroupByID(ctx context.Context, id string) (api.UserGroup, error) {
	s.calls++
	return s.Store.GroupByID(ctx, id)
}
func (s *RecordingStore) SaveGroup(ctx context.Context, group api.UserGroup) (api.UserGroup, error) {
	s.calls++
	return s.Store.SaveGroup(ctx, group)
}
func (s *RecordingStore) DeleteGroup(ctx context.Context, id string) error {
	s.calls++
	return s.Store.DeleteGroup(ctx, id)
}
func (s *RecordingStore) ReplaceGroupChannels(ctx context.Context, groupID string, channelIDs []string, now time.Time) error {
	s.calls++
	return s.Store.ReplaceGroupChannels(ctx, groupID, channelIDs, now)
}

// FaultStore wraps a Store and injects wrapped sentinel or read errors on the
// lookup seams module.go classifies with errors.Is. It stays in contracttest so
// module tests never name api.Store directly (guard G3).
type FaultStore struct {
	api.Store
	WrapModelNotFound bool
	WrapGroupNotFound bool
	ModelByCodeErr    error
	GroupErr          error
	RevisionErr       error
	RevisionsByIDsErr error
	PriceSKUsErr      error
	ModelsErr         error
	ModelsByIDsErr    error
}

func (s FaultStore) ModelByCode(ctx context.Context, code string) (api.LogicalModel, error) {
	if s.ModelByCodeErr != nil {
		return api.LogicalModel{}, s.ModelByCodeErr
	}
	model, err := s.Store.ModelByCode(ctx, code)
	if err != nil && s.WrapModelNotFound && errors.Is(err, api.ErrNotFound) {
		return api.LogicalModel{}, fmt.Errorf("store model lookup: %w", err)
	}
	return model, err
}

func (s FaultStore) Group(ctx context.Context, code string) (api.UserGroup, error) {
	if s.GroupErr != nil {
		return api.UserGroup{}, s.GroupErr
	}
	group, err := s.Store.Group(ctx, code)
	if err != nil && s.WrapGroupNotFound && errors.Is(err, api.ErrGroupNotFound) {
		return api.UserGroup{}, fmt.Errorf("store group lookup: %w", err)
	}
	return group, err
}

func (s FaultStore) Revision(ctx context.Context, id string) (api.Revision, error) {
	if s.RevisionErr != nil {
		return api.Revision{}, s.RevisionErr
	}
	return s.Store.Revision(ctx, id)
}

func (s FaultStore) RevisionsByIDs(ctx context.Context, ids []string) (map[string]api.Revision, error) {
	if s.RevisionsByIDsErr != nil {
		return nil, s.RevisionsByIDsErr
	}
	return s.Store.RevisionsByIDs(ctx, ids)
}

func (s FaultStore) PriceSKUs(ctx context.Context, revisionID string) ([]api.PriceSKU, error) {
	if s.PriceSKUsErr != nil {
		return nil, s.PriceSKUsErr
	}
	return s.Store.PriceSKUs(ctx, revisionID)
}

func (s FaultStore) Models(ctx context.Context, includeArchived bool) ([]api.LogicalModel, error) {
	if s.ModelsErr != nil {
		return nil, s.ModelsErr
	}
	return s.Store.Models(ctx, includeArchived)
}

func (s FaultStore) ModelsByIDs(ctx context.Context, ids []string) ([]api.LogicalModel, error) {
	if s.ModelsByIDsErr != nil {
		return nil, s.ModelsByIDsErr
	}
	return s.Store.ModelsByIDs(ctx, ids)
}
