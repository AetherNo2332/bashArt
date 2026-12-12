package logicalmodel

import (
	"context"
	"fmt"
	"sync"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

type Runtime struct {
	deps RuntimeDependencies

	repo runtimeStore

	coordinator CoordinatorPort

	routeVersionReadCache VersionCachePort

	routeCatalogMu sync.RWMutex

	routeCatalogRefreshMu sync.Mutex

	routeCatalog *routeCatalogSnapshot

	routeCatalogVersion int64

	routeCatalogTTL, routeCatalogMaxStale time.Duration

	routeCatalogRetryAt time.Time

	routeCatalogRefreshError error

	routeHealthMu sync.Mutex

	routeHealthBlocked map[string]time.Time

	modelAvailabilityMu sync.RWMutex

	modelAvailabilityCache map[availabilityKey]*PublicModelAvailability

	modelAvailabilityAt time.Time
}

// VersionCachePort is supplied once per Runtime; its implementation owns no route state.

type VersionCachePort interface {
	Get(context.Context, string, func(context.Context) (int64, int, error)) (int64, error)

	Clear()

	ClearAndCount() int
}

func NewRuntime(d RuntimeDependencies) (*Runtime, error) {

	if err := validateDependencies(d); err != nil {
		return nil, err
	}

	return &Runtime{deps: d, repo: runtimeStore{port: d.Store, ctx: context.Background()}, coordinator: d.Coordinator, routeVersionReadCache: d.VersionCache, routeCatalogTTL: 30 * time.Second, routeCatalogMaxStale: 5 * time.Minute, routeHealthBlocked: make(map[string]time.Time)}, nil

}

func (s *Runtime) Ready() error {
	if s == nil {
		return ErrRuntimeUnavailable
	}
	return validateDependencies(s.deps)
}

func (s *Runtime) InvalidateRouteCatalog() {
	if s != nil {
		s.invalidateRouteCatalog()
	}
}

func (s *Runtime) ClearModelCaches() int {

	if s == nil {
		return 0
	}

	count := s.routeVersionReadCache.ClearAndCount()

	s.routeHealthMu.Lock()
	count += len(s.routeHealthBlocked)
	s.routeHealthBlocked = make(map[string]time.Time)
	s.routeHealthMu.Unlock()

	s.routeCatalogRefreshMu.Lock()
	s.routeCatalogMu.Lock()

	if s.routeCatalog != nil {
		count++
	}
	s.routeCatalog = nil
	s.routeCatalogVersion = 0
	s.routeCatalogRetryAt = time.Time{}
	s.routeCatalogRefreshError = nil

	s.routeCatalogMu.Unlock()
	s.routeCatalogRefreshMu.Unlock()
	return count

}

type cachedLogicalModel struct {
	Model model.LogicalModel

	Revision model.LogicalModelRevision

	ProductSpec CapabilitySpec

	Defaults map[string]any

	Routes []cachedLogicalRoute
}

type cachedLogicalRoute struct {
	Route model.LogicalModelRoute

	CapabilitySpec CapabilitySpec

	ChannelModel model.ChannelModel
}

type routeCatalogSnapshot struct {
	LoadedAt time.Time

	CatalogVersion int64

	Models map[string]cachedLogicalModel

	Ordered []string
}

type PinnedRoute struct {
	LogicalModelID string `json:"logicalModelId,omitempty"`

	LogicalModelRevisionID string `json:"logicalModelRevisionId,omitempty"`

	RouteID string `json:"routeId,omitempty"`

	ChannelModelID string `json:"channelModelId,omitempty"`

	PriceTierID string `json:"priceTierId,omitempty"`
}

type availabilityKey struct {
	channelID string

	modelKey string
}

type availabilityAccumulator struct {
	total int

	success int

	latest time.Time
}

const publicModelAvailabilityMinimumSamples = 10

type preparedChannelModelQuote struct {
	Intent Intent
	Quote  *LogicalModelQuote
}

type routeDispatchUncertainError struct{ message string }

func (e routeDispatchUncertainError) Error() string { return e.message }

func IsRouteDispatchUncertain(err error) bool { return isRouteDispatchUncertain(err) }

func creationConflict(message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Message: message}
}

func runtimeString(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func tokenEstimateIdentity(e billing.TokenEstimate) billing.TokenEstimate { return e }

func runtimeQuoteEstimate(e billing.TokenEstimate) QuoteEstimate {
	return QuoteEstimate{InputTokens: e.InputTokens, OutputTokens: e.OutputTokens, Video: e.Video, ReferenceVideos: e.ReferenceVideos, Err: e.Err}
}

func runtimeQuoteFromOrder(id string, o *model.BillingOrder, e billing.TokenEstimate) *LogicalModelQuote {
	return QuoteFromOrder(id, o, runtimeQuoteEstimate(e))
}

func runtimeBillingAmount(l *model.LogicalModel, c *model.ChannelModel, capability string, q int64, e billing.TokenEstimate, bps int64) (int64, int64, error) {
	return BillingAmount(l, c, capability, q, runtimeQuoteEstimate(e), bps)
}

func snapshotCreditCost(o *model.BillingOrder, t *model.ChannelModelPriceTier, q int64, e billing.TokenEstimate) {
	var tokens int64
	if e.Video != nil {
		tokens = e.Video.FormulaTokens
	}
	billing.SnapshotCreditCost(o, t, q, tokens)
}

type ModelCatalogSource = providercatalog.ModelCatalogSource

type ModelCatalogResponse = providercatalog.ModelCatalogResponse

type PublicModelAvailability = providercatalog.PublicModelAvailability

type PublicModelAvailabilityDataState = providercatalog.PublicModelAvailabilityDataState

type PublicModelAvailabilityDay = providercatalog.PublicModelAvailabilityDay

type PublicChannelCatalog = providercatalog.PublicChannelCatalog

type PublicChannelModel = providercatalog.PublicChannelModel

type PublicChannelModelPriceTier = providercatalog.PublicChannelModelPriceTier

const ModelCatalogSourceSystem = providercatalog.ModelCatalogSourceSystem

const PublicModelAvailabilityReady = providercatalog.PublicModelAvailabilityReady

const PublicModelAvailabilityInsufficient = providercatalog.PublicModelAvailabilityInsufficient

const PublicModelAvailabilityNoData = providercatalog.PublicModelAvailabilityNoData
