package logicalmodel

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrRuntimeUnavailable = errors.New("model runtime dependencies are unavailable")

var ErrInsufficientCredits = errors.New("model runtime insufficient credits")

var ErrBillingChargeLimit = errors.New("model runtime billing charge limit")

var ErrLogicalModelInUse = errors.New("logical model is in use")

var ErrCatalogMismatch = errors.New("logical model catalog mismatch")

type AvailabilityFilter struct {
	From, To   time.Time
	ChannelIDs []string
}

type StorePort interface {
	PublicModelAvailabilityLogs(ctx context.Context, filter AvailabilityFilter) ([]model.ApiCallLog, error)

	ReserveBillingOrder(ctx context.Context, order *model.BillingOrder) error

	BillingOrder(ctx context.Context, id string) (*model.BillingOrder, error)

	ChannelModels(ctx context.Context, channelID string, includeDisabled bool) (json.RawMessage, error)

	ChannelModelByID(ctx context.Context, channelID string, id string) (json.RawMessage, error)

	ChannelModelByKey(ctx context.Context, channelID string, modelKey string) (json.RawMessage, error)

	LogicalModels(ctx context.Context, includeDisabled bool) ([]model.LogicalModel, error)

	LogicalModel(ctx context.Context, id string) (*model.LogicalModel, error)

	LogicalModelRevision(ctx context.Context, id string) (*model.LogicalModelRevision, error)

	LogicalModelRoutes(ctx context.Context, revisionID string, includeDisabled bool) ([]model.LogicalModelRoute, error)

	LogicalModelRoute(ctx context.Context, id string) (*model.LogicalModelRoute, error)

	ChannelModelsByIDs(ctx context.Context, ids []string) (json.RawMessage, error)

	SystemChannelsByIDs(ctx context.Context, ids []string, includeDisabled bool) ([]model.ModelChannel, error)

	ChannelModel(ctx context.Context, id string) (json.RawMessage, error)

	LogicalModelGraphs(ctx context.Context, items []model.LogicalModel, includeDisabled bool) (json.RawMessage, error)

	CreateRouteAttempt(ctx context.Context, item *model.RouteAttempt) error

	SaveRouteAttempt(ctx context.Context, item *model.RouteAttempt) error

	MarkRouteAttemptDispatching(ctx context.Context, id string) error

	RouteAttempts(ctx context.Context, taskID string, routeRun int) ([]model.RouteAttempt, error)

	SwitchTaskLogicalRoute(ctx context.Context, taskID string, expectedRouteID string, routeID string, inputJSON string, billingOrderID string, channelID string, channelModelID string, replacement *model.BillingOrder, cost model.BillingCostSnapshot) error

	SaveLogicalModelBundle(ctx context.Context, item *model.LogicalModel, revision *model.LogicalModelRevision, routes []model.LogicalModelRoute, creating bool) error

	ArchiveLogicalModel(ctx context.Context, id string, audit *model.AdminAuditEvent, now time.Time) error

	NextPrefixedID(ctx context.Context, prefix string) (string, error)

	SystemChannels(ctx context.Context, includeDisabled bool) ([]model.ModelChannel, error)

	SystemChannel(ctx context.Context, id string) (*model.ModelChannel, error)

	AdminSystemChannel(ctx context.Context, id string) (*model.ModelChannel, error)

	UpdateTaskProviderState(ctx context.Context, id string, providerRequestID string, pollStage string, nextPollAt *time.Time) error
}

type CoordinatorPort interface {
	Enabled() bool
	RouteCatalogVersion(context.Context) (int64, error)
	BumpRouteCatalogVersion(context.Context) error
	RouteBlockedUntil(context.Context, string) (time.Time, error)
	BlockRoute(context.Context, string, time.Time) error
}

type Access struct {
	UserID           string
	AllowsChannel    func(string) bool
	Pricing          func(string, ...string) (billing.Pricing, error)
	ResolveSelection func(json.RawMessage, string, string) (json.RawMessage, error)
}

func (a *Access) allowsChannel(id string) bool {
	return a != nil && a.AllowsChannel != nil && a.AllowsChannel(id)
}

func (a *Access) requireChannel(id string) error {
	if a.allowsChannel(id) {
		return nil
	}
	return kernel.ModelCatalogMismatch("当前账号分组无权使用该模型，请刷新后重新选择")
}

func (a *Access) pricing(currency string, keys ...string) (billing.Pricing, error) {
	if a == nil || a.Pricing == nil {
		return billing.Pricing{}, ErrRuntimeUnavailable
	}
	return a.Pricing(currency, keys...)
}

type FailureFacts struct {
	Code, Message string
	SafeRejection bool
	RetryAfter    time.Duration
}

type RuntimeDependencies struct {
	VersionCache VersionCachePort

	Store StorePort

	Coordinator CoordinatorPort

	UserAccess func(string) (*Access, error)

	SystemAccess func() (*Access, error)

	CreditPolicy func() (billing.CreditPolicy, error)

	FeatureEnabled func(string) (bool, error)

	NormalizeCapability func(string, string, string, json.RawMessage) (json.RawMessage, error)

	TextWire func(string, model.ChannelInterfaceType) string

	ValidateThinking func(string) error

	ValidateWorkflow func(string, json.RawMessage) error

	ProtectTaskSecrets func(json.RawMessage) (json.RawMessage, error)

	DecryptTaskInputJSON func(string) (string, error)

	EstimateTaskBilling func(string, json.RawMessage, string) billing.TokenEstimate

	RequireAdmin func(*model.User) error

	AppendAudit func(*model.User, string, string, string, string, json.RawMessage) error

	NewAudit func(*model.User, string, string, string, string, json.RawMessage) (*model.AdminAuditEvent, error)

	CreateDirectAttempt func(*model.Task) (*model.RouteAttempt, error)

	FailureFacts func(error) FailureFacts
}

func missingDependency(v any) bool {
	if v == nil {
		return true
	}
	r := reflect.ValueOf(v)
	switch r.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return r.IsNil()
	}
	return false
}

func validateDependencies(d RuntimeDependencies) error {
	for _, v := range []any{d.VersionCache, d.Store, d.UserAccess, d.SystemAccess, d.CreditPolicy, d.FeatureEnabled, d.NormalizeCapability, d.TextWire, d.ValidateThinking, d.ValidateWorkflow, d.ProtectTaskSecrets, d.DecryptTaskInputJSON, d.EstimateTaskBilling, d.RequireAdmin, d.AppendAudit, d.NewAudit, d.CreateDirectAttempt, d.FailureFacts} {
		if missingDependency(v) {
			return ErrRuntimeUnavailable
		}
	}
	return nil
}
