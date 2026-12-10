package analytics

import (
	"encoding/json"
	"reflect"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = kernel.NewAppError(503, "统计服务未配置")

type OverviewStore interface {
	AnalyticsTasks(Filter) ([]TaskFact, error)
	AnalyticsAPICallLogs(Filter) ([]model.ApiCallLog, error)
	AnalyticsActivities(Filter) ([]model.UserDailyActivity, error)
	Users() ([]model.User, error)
	TotalCreditBalance() (int64, error)
	CurrentQueuedTaskCount() (int64, error)
}
type LogFilter struct {
	Filter
	RecordType string
	Keyword    string
	Status     string
	IDs        []string
	Page       int
	Limit      int
}
type ChannelName struct {
	ID   string
	Name string
}

// Stored task previews cross the port as immutable resource identity, never a
// rewritten URL. task.MediaPreview already excludes non-store media.
type TaskReference struct {
	ID                string
	UserID            string
	Status            model.TaskStatus
	MediaStage        string
	PreviewResourceID string
	PreviewKind       string
}
type TaskMedia struct {
	UserID            string
	PreviewResourceID string
}
type LogStore interface {
	QueryAPICallLogs(LogFilter) ([]model.ApiCallLog, int64, error)
	ExportAPICallLogs(LogFilter, int) ([]model.ApiCallLog, error)
	APICallLog(string) (*model.ApiCallLog, error)
	HistoricalChannelNames() ([]ChannelName, error)
	APICallLogTasks([]string) ([]TaskReference, error)
	TaskMedia(string) (TaskMedia, error)
	ResourceForUser(string, string) (*model.Resource, error)
	BillingOrders([]string) ([]model.BillingOrder, error)
}
type PricingStore interface {
	ModelPricings() ([]model.ModelPricing, error)
	ModelPricing(string, string, string) (*model.ModelPricing, error)
	ModelPricingByID(string) (*model.ModelPricing, error)
	SaveModelPricing(*model.ModelPricing) error
	DeleteModelPricing(string) error
}
type ActivityStore interface {
	RecordUserActivity(string, string, int, time.Time) error
}
type MediaPort interface {
	OpenStoredResourceRange(string, *model.Resource, string) (*assets.ResourceStream, error)
	PrepareStoredResourceDelivery(string, *model.Resource, assets.AccessOptions, string) (*assets.ResourceDelivery, error)
}

// ApplicationSemantics keeps provider JSON at its serialization boundary. The
// legacy pure helpers retain their internal maps; no map crosses these ports.
type ApplicationSemantics struct {
	CreditCost      CreditCostFunc
	FailureDetails  func(json.RawMessage) (string, string)
	UserFacingError func(int, string) string
}
type ApplicationDeps struct {
	Overview     OverviewStore
	Logs         LogStore
	Pricing      PricingStore
	Activity     ActivityStore
	Media        MediaPort
	RequireAdmin func(*model.User) error
	Semantics    ApplicationSemantics
}
type Application struct{ deps ApplicationDeps }

func nilApplicationPort(value any) bool {
	if value == nil {
		return true
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflect.ValueOf(value).IsNil()
	}
	return false
}
func NewApplication(deps ApplicationDeps) (*Application, error) {
	app := &Application{deps: deps}
	if err := app.ready(); err != nil {
		return nil, err
	}
	return app, nil
}
func (s *Application) ready() error {
	if s == nil {
		return ErrUnavailable
	}
	for _, port := range []any{s.deps.Overview, s.deps.Logs, s.deps.Pricing, s.deps.Activity, s.deps.Media, s.deps.RequireAdmin, s.deps.Semantics.CreditCost, s.deps.Semantics.FailureDetails, s.deps.Semantics.UserFacingError} {
		if nilApplicationPort(port) {
			return ErrUnavailable
		}
	}
	return nil
}
func (s *Application) requireAdmin(actor *model.User) error {
	if err := s.ready(); err != nil {
		return err
	}
	return s.deps.RequireAdmin(actor)
}
func (s *Application) dependencies() Dependencies {
	return Dependencies{
		CreditCost:      s.deps.Semantics.CreditCost,
		UserFacingError: s.deps.Semantics.UserFacingError,
		FailureDetails: func(payload map[string]any) (string, string) {
			// Payloads come only from the existing UseNumber JSON decoder. Marshal does
			// not coerce their numeric lexemes or touch any caller-owned request fields.
			raw, err := json.Marshal(payload)
			if err != nil {
				return "", ""
			}
			return s.deps.Semantics.FailureDetails(raw)
		},
	}
}
