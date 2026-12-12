package logicalmodel

import (
	"context"
	"log"
	"math"
	"sort"
	"strings"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) invalidateRouteCatalog() {

	s.routeCatalogRefreshMu.Lock()

	s.routeCatalogMu.Lock()

	s.routeCatalog = nil

	s.routeCatalogVersion++

	s.routeCatalogRetryAt = time.Time{}

	s.routeCatalogRefreshError = nil

	s.routeCatalogMu.Unlock()

	s.routeCatalogRefreshMu.Unlock()

	if s.coordinator != nil {

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)

		defer cancel()

		if err := s.coordinator.BumpRouteCatalogVersion(ctx); err != nil {

			log.Printf("logical model route catalog distributed invalidation failed: %v", err)

		}

	}

	s.routeVersionReadCache.Clear()

}

func (s *Runtime) routeCatalogSnapshot() (*routeCatalogSnapshot, error) {

	now := time.Now()

	version := s.currentRouteCatalogVersion()

	s.routeCatalogMu.RLock()

	snapshot := s.routeCatalog

	if snapshot != nil && now.Sub(snapshot.LoadedAt) < s.routeCatalogTTL && snapshot.CatalogVersion == version {

		s.routeCatalogMu.RUnlock()

		return snapshot, nil

	}

	s.routeCatalogMu.RUnlock()

	s.routeCatalogRefreshMu.Lock()

	defer s.routeCatalogRefreshMu.Unlock()

	now = time.Now()

	version = s.currentRouteCatalogVersion()

	s.routeCatalogMu.RLock()

	snapshot = s.routeCatalog

	if snapshot != nil && now.Sub(snapshot.LoadedAt) < s.routeCatalogTTL && snapshot.CatalogVersion == version {

		s.routeCatalogMu.RUnlock()

		return snapshot, nil

	}

	s.routeCatalogMu.RUnlock()

	// 刷新锁只能防止并行回源，失败后还需要冷却，否则等待者会逐个重打数据库。

	if s.routeCatalogRefreshError != nil && now.Before(s.routeCatalogRetryAt) {

		if snapshot != nil && snapshot.CatalogVersion == version && now.Sub(snapshot.LoadedAt) <= s.routeCatalogMaxStale {

			return snapshot, nil

		}

		return nil, s.routeCatalogRefreshError

	}

	loaded, err := s.loadRouteCatalog()

	if err != nil {

		s.routeCatalogRefreshError = err

		s.routeCatalogRetryAt = time.Now().Add(2 * time.Second)

		log.Printf("logical model route catalog refresh failed; retry cooled down: %v", err)

		// 已有快照过期时允许短暂继续服务，数据库首次加载失败则明确失败。

		if snapshot != nil && snapshot.CatalogVersion == version && now.Sub(snapshot.LoadedAt) <= s.routeCatalogMaxStale {

			return snapshot, nil

		}

		return nil, err

	}

	s.routeCatalogRefreshError = nil

	s.routeCatalogRetryAt = time.Time{}

	s.routeCatalogMu.Lock()

	s.routeCatalog = loaded

	s.routeCatalogMu.Unlock()

	return loaded, nil

}

func (s *Runtime) currentRouteCatalogVersion() int64 {

	s.routeCatalogMu.RLock()

	localVersion := s.routeCatalogVersion

	s.routeCatalogMu.RUnlock()

	if s.coordinator == nil || !s.coordinator.Enabled() {

		return localVersion

	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)

	defer cancel()

	version, err := s.routeVersionReadCache.Get(ctx, "route-catalog-version", func(ctx context.Context) (int64, int, error) {

		value, err := s.coordinator.RouteCatalogVersion(ctx)

		if err != nil {

			log.Printf("logical model route catalog distributed version check failed: %v", err)

		}

		return value, 256, err

	})

	if err != nil {

		return localVersion

	}

	if version > localVersion {

		return version

	}

	return localVersion

}

func (s *Runtime) loadRouteCatalog() (*routeCatalogSnapshot, error) {

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	repo := s.repo.WithContext(ctx)
	items, err := repo.LogicalModels(false)
	if err != nil {
		return nil, err
	}

	snapshot := &routeCatalogSnapshot{LoadedAt: time.Now(), CatalogVersion: s.currentRouteCatalogVersion(), Models: make(map[string]cachedLogicalModel), Ordered: make([]string, 0, len(items))}

	graphs, err := repo.LogicalModelGraphs(items, false)
	if err != nil {
		return nil, err
	}

	enabled, err := catalogEnabledChannels(repo, graphs)
	if err != nil {
		return nil, err
	}

	for _, item := range items {
		cached, ok := s.cacheLogicalCatalogModel(item, graphs[item.ID], enabled)
		if !ok {
			continue
		}
		snapshot.Models[item.ID] = cached
		snapshot.Ordered = append(snapshot.Ordered, item.ID)
	}

	return snapshot, nil

}

func catalogEnabledChannels(repo runtimeStore, graphs map[string]*Graph) (map[string]bool, error) {

	ids := []string{}
	for _, g := range graphs {
		if g == nil {
			continue
		}
		for _, m := range g.ChannelModels {
			ids = append(ids, m.ChannelID)
		}
	}

	channels, err := repo.SystemChannelsByIDs(ids, false)
	if err != nil {
		return nil, err
	}
	enabled := make(map[string]bool, len(channels))
	for _, c := range channels {
		enabled[c.ID] = true
	}
	return enabled, nil

}

func (s *Runtime) cacheLogicalCatalogModel(item model.LogicalModel, g *Graph, enabled map[string]bool) (cachedLogicalModel, bool) {

	if g == nil || g.Revision == nil {
		log.Printf("logical model omitted from route catalog id=%s: graph unavailable", item.ID)
		return cachedLogicalModel{}, false
	}

	spec, err := generation.DecodeCapabilitySpec(g.Revision.CapabilitySpecJSON)
	if err != nil {
		log.Printf("logical model omitted from route catalog id=%s: invalid product capability: %v", item.ID, err)
		return cachedLogicalModel{}, false
	}

	cached := cachedLogicalModel{Model: item, Revision: *g.Revision, ProductSpec: spec, Defaults: map[string]any{}, Routes: s.cacheLogicalCatalogRoutes(item, g, enabled)}

	spec = capabilitySpecWithRoutePresets(spec, enabledLogicalRouteSpecs(cached.Routes))
	defaults, err := DecodeLogicalDefaults(g.Revision.DefaultOptionsJSON, spec)

	if err != nil {
		log.Printf("logical model omitted from route catalog id=%s: invalid defaults: %v", item.ID, err)
		return cachedLogicalModel{}, false
	}

	cached.ProductSpec = spec
	cached.Defaults = defaults
	return cached, true

}

func (s *Runtime) cacheLogicalCatalogRoutes(item model.LogicalModel, g *Graph, enabled map[string]bool) []cachedLogicalRoute {

	byID := make(map[string]model.ChannelModel, len(g.ChannelModels))
	for _, m := range g.ChannelModels {
		byID[m.ID] = m
	}

	var routes []cachedLogicalRoute

	for _, r := range g.Routes {

		m, ok := byID[r.ChannelModelID]
		if !ok || !m.Enabled || !enabled[m.ChannelID] {
			continue
		}

		if !catalogRoutePriceEligible(item, m) {
			continue
		}

		spec, err := channelModelCapabilitySpec(m, s)
		if err != nil {
			log.Printf("logical route omitted from catalog route_id=%s channel_model_id=%s: invalid capability: %v", r.ID, m.ID, err)
			continue
		}

		routes = append(routes, cachedLogicalRoute{Route: r, CapabilitySpec: spec, ChannelModel: m})

	}
	return routes

}

func catalogRoutePriceEligible(item model.LogicalModel, m model.ChannelModel) bool {

	if item.PricePolicy == "unified" && item.BillingMode == "token" && !SupportsTokenBilling(item.Capability, m.Protocol) {
		return false
	}

	return item.PricePolicy != "channel" || HasActivePriceTier(m)

}

func (s *Runtime) resolveLogicalModel(access *Access, logicalModelID string, intent Intent) (*RoutedModel, error) {

	snapshot, err := s.routeCatalogSnapshot()

	if err != nil {

		return nil, err

	}

	cached, ok := snapshot.Models[strings.TrimSpace(logicalModelID)]

	if !ok {

		return nil, kernel.BadAuthRequest("所选模型不可用")

	}

	intent = ResolveIntent(cached.ProductSpec, intent, cached.Defaults)

	if parameters := cached.ProductSpec.ImageParameters; parameters != nil {

		if _, err := generation.ResolveImageParameterValues(parameters, intent.Options); err != nil {

			return nil, err

		}

	}

	if match := MatchCapability(cached.ProductSpec, intent); !match.Matched {

		return nil, CapabilityMismatchError(match)

	}

	eligible := s.eligibleLogicalRoutes(access, cached.Routes, intent, nil, cached.Model.PricePolicy == "channel")

	if len(eligible) == 0 {

		return nil, kernel.BadAuthRequest("当前模型暂时无法满足这组输入和参数")

	}

	selected := weightedRoute(eligible)

	var priceTier *model.ChannelModelPriceTier

	if cached.Model.PricePolicy == "channel" {

		priceTier = PriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)

		if priceTier == nil {

			return nil, kernel.BadAuthRequest("当前模型尚未配置所选规格的价格")

		}

	}

	return &RoutedModel{LogicalModel: cached.Model, Revision: cached.Revision, Route: selected.Route, ChannelModel: selected.ChannelModel, CapabilitySpec: selected.CapabilitySpec, PriceTier: priceTier, Defaults: cached.Defaults, Intent: intent}, nil

}

func (s *Runtime) eligibleLogicalRoutes(access *Access, routes []cachedLogicalRoute, intent Intent, tried map[string]bool, requirePriceTier bool) []cachedLogicalRoute {

	eligible := make([]cachedLogicalRoute, 0, len(routes))

	maxPriority := math.MinInt

	for _, route := range routes {

		if !route.Route.Enabled || route.Route.Weight <= 0 || tried[route.Route.ID] || s.logicalRouteBlocked(route) {

			continue

		}

		if access != nil && !access.allowsChannel(route.ChannelModel.ChannelID) {

			continue

		}

		if match := MatchCapability(route.CapabilitySpec, intent); !match.Matched {

			continue

		}

		if requirePriceTier && PriceTierForIntent(route.ChannelModel, intent, route.CapabilitySpec) == nil {

			continue

		}

		if route.Route.Priority > maxPriority {

			eligible = eligible[:0]

			maxPriority = route.Route.Priority

		}

		if route.Route.Priority == maxPriority {

			eligible = append(eligible, route)

		}

	}

	return eligible

}

func (s *Runtime) logicalRouteBlocked(route cachedLogicalRoute) bool {

	now := time.Now()

	keys := []string{"channel:" + route.ChannelModel.ChannelID, "channel-model:" + route.ChannelModel.ID, "route:" + route.Route.ID}

	// 这里会删除过期项，必须使用写锁；不要改成 RLock。

	s.routeHealthMu.Lock()

	for _, key := range keys {

		until, exists := s.routeHealthBlocked[key]

		if !exists {

			continue

		}

		if !until.After(now) {

			delete(s.routeHealthBlocked, key)

			continue

		}

		s.routeHealthMu.Unlock()

		return true

	}

	s.routeHealthMu.Unlock()

	if s.coordinator == nil || !s.coordinator.Enabled() {

		return false

	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)

	defer cancel()

	for _, key := range keys {

		until, err := s.coordinator.RouteBlockedUntil(ctx, key)

		if err != nil {

			log.Printf("logical route distributed health check failed key=%s: %v", key, err)

			return false

		}

		if until.After(now) {

			return true

		}

	}

	return false

}

func (s *Runtime) sortedRouteDiagnostics(routes []cachedLogicalRoute, intent Intent) []RouteSimulationCandidate {

	result := make([]RouteSimulationCandidate, 0, len(routes))

	poolPriority := math.MinInt

	for _, route := range routes {

		match := MatchCapability(route.CapabilitySpec, intent)

		blocked := s.logicalRouteBlocked(route)

		if route.Route.Enabled && route.Route.Weight > 0 && match.Matched && !blocked && route.Route.Priority > poolPriority {

			poolPriority = route.Route.Priority

		}

		result = append(result, RouteSimulationCandidate{RouteID: route.Route.ID, ChannelModelID: route.ChannelModel.ID, ChannelModelKey: route.ChannelModel.ModelKey, ChannelModelName: route.ChannelModel.DisplayName, Priority: route.Route.Priority, Weight: route.Route.Weight, Enabled: route.Route.Enabled, Matched: match.Matched, Blocked: blocked, Reasons: match.Reasons})

	}

	for index := range result {

		result[index].InPool = result[index].Enabled && result[index].Weight > 0 && result[index].Matched && !result[index].Blocked && result[index].Priority == poolPriority

	}

	sort.SliceStable(result, func(i, j int) bool { return result[i].Priority > result[j].Priority })

	return result

}
