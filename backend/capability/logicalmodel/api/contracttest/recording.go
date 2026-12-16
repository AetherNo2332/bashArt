package contracttest

import (
	"context"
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
func (s *RecordingStore) PublishRevision(ctx context.Context, modelID, spec, defaults, actor string, now time.Time) (api.Revision, error) {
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
