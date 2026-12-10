package bootstrap

import (
	"bytes"
	"encoding/json"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// Repository handles remain at the composition root. Every exported domain
// store method uses analytics-owned filters and typed read projections.
type analyticsStore struct{ *repository.Repository }

var _ analytics.OverviewStore = (*analyticsStore)(nil)
var _ analytics.LogStore = (*analyticsStore)(nil)
var _ analytics.PricingStore = (*analyticsStore)(nil)
var _ analytics.ActivityStore = (*analyticsStore)(nil)

func analyticsStoreFilter(filter analytics.Filter) repository.AnalyticsFilter {
	return repository.AnalyticsFilter{From: filter.From, To: filter.To, UserID: filter.UserID, Model: filter.Model, ChannelID: filter.ChannelID, Capability: filter.Capability}
}
func analyticsStoreLogFilter(filter analytics.LogFilter) repository.APICallLogFilter {
	return repository.APICallLogFilter{AnalyticsFilter: analyticsStoreFilter(filter.Filter), RecordType: filter.RecordType, Keyword: filter.Keyword, Status: filter.Status, IDs: filter.IDs, Page: filter.Page, Limit: filter.Limit}
}
func (s *analyticsStore) AnalyticsTasks(filter analytics.Filter) ([]analytics.TaskFact, error) {
	rows, err := s.Repository.AnalyticsTasks(analyticsStoreFilter(filter))
	if err != nil {
		return nil, err
	}
	result := make([]analytics.TaskFact, 0, len(rows))
	for _, row := range rows {
		result = append(result, analytics.TaskFact{ID: row.ID, UserID: row.UserID, Model: row.Model, Capability: taskmod.CapabilityFromTaskType(row.Type), Status: row.Status, CreatedAt: row.CreatedAt})
	}
	return result, nil
}
func (s *analyticsStore) AnalyticsAPICallLogs(filter analytics.Filter) ([]model.ApiCallLog, error) {
	return s.Repository.AnalyticsAPICallLogs(analyticsStoreFilter(filter))
}
func (s *analyticsStore) AnalyticsActivities(filter analytics.Filter) ([]model.UserDailyActivity, error) {
	return s.Repository.AnalyticsActivities(analyticsStoreFilter(filter))
}
func (s *analyticsStore) QueryAPICallLogs(filter analytics.LogFilter) ([]model.ApiCallLog, int64, error) {
	return s.Repository.QueryAPICallLogs(analyticsStoreLogFilter(filter))
}
func (s *analyticsStore) ExportAPICallLogs(filter analytics.LogFilter, limit int) ([]model.ApiCallLog, error) {
	return s.Repository.ExportAPICallLogs(analyticsStoreLogFilter(filter), limit)
}
func (s *analyticsStore) SaveModelPricing(row *model.ModelPricing) error {
	return s.Repository.Save(row)
}
func (s *analyticsStore) HistoricalChannelNames() ([]analytics.ChannelName, error) {
	rows, err := s.Repository.HistoricalSystemChannelReferences()
	if err != nil {
		return nil, err
	}
	result := make([]analytics.ChannelName, 0, len(rows))
	for _, row := range rows {
		result = append(result, analytics.ChannelName{ID: row.ID, Name: row.Name})
	}
	return result, nil
}
func (s *analyticsStore) APICallLogTasks(ids []string) ([]analytics.TaskReference, error) {
	rows, err := s.Repository.APICallLogTasks(ids)
	if err != nil {
		return nil, err
	}
	result := make([]analytics.TaskReference, 0, len(rows))
	for _, row := range rows {
		preview, kind := taskmod.MediaPreview(row.ResultJSON, row.Type)
		result = append(result, analytics.TaskReference{ID: row.ID, UserID: row.UserID, Status: row.Status, MediaStage: row.MediaStage, PreviewResourceID: assets.ResourceID(preview), PreviewKind: kind})
	}
	return result, nil
}
func (s *analyticsStore) TaskMedia(id string) (analytics.TaskMedia, error) {
	row, err := s.Repository.Task(id)
	if err != nil {
		return analytics.TaskMedia{}, err
	}
	if row == nil {
		return analytics.TaskMedia{}, analytics.ErrUnavailable
	}
	preview, _ := taskmod.MediaPreview(row.ResultJSON, row.Type)
	return analytics.TaskMedia{UserID: row.UserID, PreviewResourceID: assets.ResourceID(preview)}, nil
}
func (s *analyticsStore) BillingOrders(ids []string) ([]model.BillingOrder, error) {
	rows, err := s.Repository.BillingOrdersByIDs(ids)
	if err != nil {
		return nil, err
	}
	// Preserve repository's last-row-per-ID resolution without a map port.
	result := make([]model.BillingOrder, 0, len(rows))
	for _, row := range rows {
		result = append(result, row)
	}
	return result, nil
}

// This adapter intentionally resolves the resource instance at call time.
// Analytics is constructed first so resource's activity callback can bind it;
// no nil resource method value is captured during that construction.
type analyticsMedia struct{ svc *Host }

var _ analytics.MediaPort = analyticsMedia{}

func (h analyticsMedia) OpenStoredResourceRange(owner string, row *model.Resource, rangeHeader string) (*assets.ResourceStream, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, analytics.ErrUnavailable
	}
	return h.svc.ResourceService.OpenStoredResourceRange(owner, row, rangeHeader)
}
func (h analyticsMedia) PrepareStoredResourceDelivery(owner string, row *model.Resource, options assets.AccessOptions, rangeHeader string) (*assets.ResourceDelivery, error) {
	if h.svc == nil || h.svc.ResourceService == nil {
		return nil, analytics.ErrUnavailable
	}
	return h.svc.ResourceService.PrepareStoredResourceDelivery(owner, row, options, rangeHeader)
}

func step14AnalyticsSemantics() analytics.ApplicationSemantics {
	return analytics.ApplicationSemantics{
		CreditCost: billing.BillingCreditCost,
		FailureDetails: func(raw json.RawMessage) (string, string) {
			var payload map[string]any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err := decoder.Decode(&payload); err != nil {
				return "", ""
			}
			return generation.FailureDetails(payload)
		},
		UserFacingError: func(status int, body string) string {
			return generation.UserFacingErrorMessage(generation.HTTPError{StatusCode: status, Body: body})
		},
	}
}

func newAnalyticsRuntime(repo *repository.Repository, svc *Host) (*analytics.Application, error) {
	if repo == nil || svc == nil {
		return nil, analytics.ErrUnavailable
	}
	store := &analyticsStore{Repository: repo}
	return analytics.NewApplication(analytics.ApplicationDeps{Overview: store, Logs: store, Pricing: store, Activity: store, Media: analyticsMedia{svc: svc}, RequireAdmin: channeladmin.RequireAdmin, Semantics: step14AnalyticsSemantics()})
}
