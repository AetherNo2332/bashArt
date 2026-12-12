package logicalmodel

import (
	"sort"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

type (
	CapabilityImageSizePreset = generation.CapabilityImageSizePreset
	CapabilityImageSize       = generation.CapabilityImageSize
	CapabilitySpec            = generation.CapabilitySpec
	InputConstraint           = generation.InputConstraint
	OptionConstraint          = generation.OptionConstraint
)

type Intent struct {
	Capability                string         `json:"capability"`
	Operation                 string         `json:"operation,omitempty"`
	Inputs                    map[string]int `json:"inputs,omitempty"`
	Options                   map[string]any `json:"options,omitempty"`
	ReferenceVideoDurationsMs []int64        `json:"referenceVideoDurationsMs,omitempty"`
}

type CapabilityIssue struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type CapabilityMatch struct {
	Matched bool              `json:"matched"`
	Reasons []string          `json:"reasons,omitempty"`
	Issues  []CapabilityIssue `json:"issues,omitempty"`
}

type LogicalModelRequest struct {
	Code                        string                `json:"code"`
	Name                        string                `json:"name"`
	Icon                        string                `json:"icon"`
	Description                 string                `json:"description"`
	Capability                  string                `json:"capability"`
	Enabled                     bool                  `json:"enabled"`
	SortOrder                   int                   `json:"sortOrder"`
	PricePolicy                 string                `json:"pricePolicy"`
	BillingMode                 string                `json:"billingMode"`
	UnitPriceMicrocredits       int64                 `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits      int64                 `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits     int64                 `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits     int64                 `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits int64                 `json:"cacheWritePriceMicrocredits"`
	LegacyModelIDs              []string              `json:"legacyModelIds"`
	CapabilitySpec              CapabilitySpec        `json:"capabilitySpec"`
	DefaultOptions              map[string]any        `json:"defaultOptions"`
	Routes                      []LogicalRouteRequest `json:"routes"`
	SourceChannelModelID        string                `json:"-"`
}

type LogicalRouteRequest struct {
	ChannelModelID string `json:"channelModelId"`
	Enabled        bool   `json:"enabled"`
	Priority       int    `json:"priority"`
	Weight         int    `json:"weight"`
}

type PublicLogicalModel struct {
	ID                          string                        `json:"id"`
	Code                        string                        `json:"code"`
	Name                        string                        `json:"name"`
	Icon                        string                        `json:"icon"`
	Description                 string                        `json:"description"`
	Capability                  string                        `json:"capability"`
	SortOrder                   int                           `json:"sortOrder"`
	PricePolicy                 string                        `json:"pricePolicy"`
	PricingMode                 string                        `json:"pricingMode"`
	DisplayPrice                *int64                        `json:"displayPrice,omitempty"`
	PriceLabel                  string                        `json:"priceLabel"`
	BillingMode                 string                        `json:"billingMode"`
	UnitPriceMicrocredits       int64                         `json:"unitPriceMicrocredits"`
	InputPriceMicrocredits      int64                         `json:"inputPriceMicrocredits"`
	OutputPriceMicrocredits     int64                         `json:"outputPriceMicrocredits"`
	CachedPriceMicrocredits     int64                         `json:"cachedPriceMicrocredits"`
	CacheWritePriceMicrocredits int64                         `json:"cacheWritePriceMicrocredits"`
	PriceTiers                  []PublicLogicalModelPriceTier `json:"priceTiers"`
	LegacyModelIDs              []string                      `json:"legacyModelIds"`
	CapabilitySpec              CapabilitySpec                `json:"capabilitySpec"`
	CapabilityProfiles          []CapabilitySpec              `json:"capabilityProfiles"`
	DefaultOptions              map[string]any                `json:"defaultOptions"`
	Available                   bool                          `json:"available"`
}

type PublicLogicalModelPriceTier struct {
	Selector                         map[string]string `json:"selector"`
	Resolution                       string            `json:"resolution"`
	VideoSeconds                     int               `json:"videoSeconds"`
	BillingMode                      string            `json:"billingMode"`
	UnitPriceMicrocredits            int64             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64             `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64             `json:"cacheWriteTokenPriceMicrocredits"`
}

type AdminLogicalRoute struct {
	ID                    string `json:"id"`
	ChannelModelID        string `json:"channelModelId"`
	ChannelID             string `json:"channelId"`
	ChannelModelKey       string `json:"channelModelKey"`
	ChannelModelName      string `json:"channelModelName"`
	Enabled               bool   `json:"enabled"`
	Priority              int    `json:"priority"`
	Weight                int    `json:"weight"`
	Available             bool   `json:"available"`
	structurallyAvailable bool
	CapabilitySpec        CapabilitySpec `json:"capabilitySpec"`
}

type AdminLogicalModel struct {
	PublicLogicalModel
	Enabled            bool                `json:"enabled"`
	ActiveRevisionID   string              `json:"activeRevisionId"`
	RevisionVersion    int                 `json:"revisionVersion"`
	ConfigurationError string              `json:"configurationError,omitempty"`
	AvailabilityError  string              `json:"availabilityError,omitempty"`
	Routes             []AdminLogicalRoute `json:"routes"`
}

type RouteSimulationCandidate struct {
	RouteID          string   `json:"routeId"`
	ChannelModelID   string   `json:"channelModelId"`
	ChannelModelKey  string   `json:"channelModelKey"`
	ChannelModelName string   `json:"channelModelName"`
	Priority         int      `json:"priority"`
	Weight           int      `json:"weight"`
	Enabled          bool     `json:"enabled"`
	Matched          bool     `json:"matched"`
	Blocked          bool     `json:"blocked"`
	InPool           bool     `json:"inPool"`
	Reasons          []string `json:"reasons,omitempty"`
}

type RouteSimulationResult struct {
	ProductMatch CapabilityMatch            `json:"productMatch"`
	Candidates   []RouteSimulationCandidate `json:"candidates"`
}

type CatalogRoute struct {
	Route          model.LogicalModelRoute
	CapabilitySpec CapabilitySpec
	ChannelModel   model.ChannelModel
}

type CatalogModel struct {
	Model       model.LogicalModel
	Revision    model.LogicalModelRevision
	ProductSpec CapabilitySpec
	Defaults    map[string]any
	Routes      []CatalogRoute
}

type Graph struct {
	Revision      *model.LogicalModelRevision
	Routes        []model.LogicalModelRoute
	ChannelModels []model.ChannelModel
}

type Bundle struct {
	Item     *model.LogicalModel
	Revision *model.LogicalModelRevision
	Routes   []model.LogicalModelRoute
	Creating bool
}

type Clock func() time.Time

type SimulationOptions struct {
	Match        func(CapabilitySpec, Intent) CapabilityMatch
	RouteBlocked func(CatalogRoute) bool
}

func SimulateRoute(catalog CatalogModel, intent Intent, options SimulationOptions) RouteSimulationResult {
	intent.Options = MergeIntentDefaults(intent.Options, catalog.Defaults)
	match := options.Match
	if match == nil {
		match = MatchCapability
	}
	return RouteSimulationResult{
		ProductMatch: match(catalog.ProductSpec, intent),
		Candidates:   routeDiagnostics(catalog.Routes, intent, match, options.RouteBlocked),
	}
}

func routeDiagnostics(routes []CatalogRoute, intent Intent, match func(CapabilitySpec, Intent) CapabilityMatch, blocked func(CatalogRoute) bool) []RouteSimulationCandidate {
	result := make([]RouteSimulationCandidate, 0, len(routes))
	poolPriority := int(^uint(0) >> 1)
	poolPriority = -poolPriority - 1
	for _, route := range routes {
		routeMatch := match(route.CapabilitySpec, intent)
		isBlocked := blocked != nil && blocked(route)
		if routeInPool(route, routeMatch, isBlocked) && route.Route.Priority > poolPriority {
			poolPriority = route.Route.Priority
		}
		result = append(result, simulationCandidate(route, routeMatch, isBlocked))
	}
	for index := range result {
		result[index].InPool = candidateInPool(result[index], poolPriority)
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Priority > result[j].Priority })
	return result
}

func routeInPool(route CatalogRoute, match CapabilityMatch, blocked bool) bool {
	return route.Route.Enabled && route.Route.Weight > 0 && match.Matched && !blocked
}

func simulationCandidate(route CatalogRoute, match CapabilityMatch, blocked bool) RouteSimulationCandidate {
	return RouteSimulationCandidate{
		RouteID: route.Route.ID, ChannelModelID: route.ChannelModel.ID,
		ChannelModelKey: route.ChannelModel.ModelKey, ChannelModelName: route.ChannelModel.DisplayName,
		Priority: route.Route.Priority, Weight: route.Route.Weight, Enabled: route.Route.Enabled,
		Matched: match.Matched, Blocked: blocked, Reasons: match.Reasons,
	}
}

func candidateInPool(candidate RouteSimulationCandidate, poolPriority int) bool {
	return candidate.Enabled && candidate.Weight > 0 && candidate.Matched && !candidate.Blocked && candidate.Priority == poolPriority
}

func graphChannelIDs(graphs map[string]*Graph) []string {
	result := make([]string, 0)
	seen := make(map[string]bool)
	for _, graph := range graphs {
		if graph == nil {
			continue
		}
		for _, channelModel := range graph.ChannelModels {
			if !seen[channelModel.ChannelID] {
				seen[channelModel.ChannelID] = true
				result = append(result, channelModel.ChannelID)
			}
		}
	}
	return result
}

func SupportsLogicalModelTokenBilling(capability string, protocols []model.ChannelInterfaceType) bool {
	if capability == "text" {
		return true
	}
	if capability != "video" || len(protocols) == 0 {
		return false
	}
	for _, protocol := range protocols {
		if !SupportsTokenBilling(capability, protocol) {
			return false
		}
	}
	return true
}

func defaultMap(value map[string]any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	return value
}
