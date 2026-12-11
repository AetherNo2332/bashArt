// Package analyticsstore adapts repository analytics persistence to the
// analytics application store ports. It owns the analytics filter conversion
// and typed read projections so the capability never imports repository.
package analyticsstore

import (
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// Store preserves the repository's analytics reads and pricing writes. The
// handle may be root or transaction scoped; callers own that choice.
type Store struct{ *repository.Repository }

var _ analytics.OverviewStore = (*Store)(nil)
var _ analytics.LogStore = (*Store)(nil)
var _ analytics.PricingStore = (*Store)(nil)
var _ analytics.ActivityStore = (*Store)(nil)

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) *Store { return &Store{Repository: repo} }

func filterOf(filter analytics.Filter) repository.AnalyticsFilter {
	return repository.AnalyticsFilter{From: filter.From, To: filter.To, UserID: filter.UserID, Model: filter.Model, ChannelID: filter.ChannelID, Capability: filter.Capability}
}

// LogFilter converts an analytics log query without copying the caller's ID
// slice; the selected log IDs must stay identical to the request.
func LogFilter(filter analytics.LogFilter) repository.APICallLogFilter {
	return repository.APICallLogFilter{AnalyticsFilter: filterOf(filter.Filter), RecordType: filter.RecordType, Keyword: filter.Keyword, Status: filter.Status, IDs: filter.IDs, Page: filter.Page, Limit: filter.Limit}
}

func (s *Store) AnalyticsTasks(filter analytics.Filter) ([]analytics.TaskFact, error) {
	rows, err := s.Repository.AnalyticsTasks(filterOf(filter))
	if err != nil {
		return nil, err
	}
	result := make([]analytics.TaskFact, 0, len(rows))
	for _, row := range rows {
		result = append(result, analytics.TaskFact{ID: row.ID, UserID: row.UserID, Model: row.Model, Capability: taskmod.CapabilityFromTaskType(row.Type), Status: row.Status, CreatedAt: row.CreatedAt})
	}
	return result, nil
}

func (s *Store) AnalyticsAPICallLogs(filter analytics.Filter) ([]model.ApiCallLog, error) {
	return s.Repository.AnalyticsAPICallLogs(filterOf(filter))
}

func (s *Store) AnalyticsActivities(filter analytics.Filter) ([]model.UserDailyActivity, error) {
	return s.Repository.AnalyticsActivities(filterOf(filter))
}

func (s *Store) QueryAPICallLogs(filter analytics.LogFilter) ([]model.ApiCallLog, int64, error) {
	return s.Repository.QueryAPICallLogs(LogFilter(filter))
}

func (s *Store) ExportAPICallLogs(filter analytics.LogFilter, limit int) ([]model.ApiCallLog, error) {
	return s.Repository.ExportAPICallLogs(LogFilter(filter), limit)
}

func (s *Store) SaveModelPricing(row *model.ModelPricing) error {
	return s.Repository.Save(row)
}

func (s *Store) HistoricalChannelNames() ([]analytics.ChannelName, error) {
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

func (s *Store) APICallLogTasks(ids []string) ([]analytics.TaskReference, error) {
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

func (s *Store) TaskMedia(id string) (analytics.TaskMedia, error) {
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

func (s *Store) BillingOrders(ids []string) ([]model.BillingOrder, error) {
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
