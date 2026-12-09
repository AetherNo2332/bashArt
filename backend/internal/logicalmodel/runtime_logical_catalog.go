package logicalmodel

import (
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Runtime) publicSystemLogicalModels() ([]PublicLogicalModel, error) {

	access, err := s.deps.SystemAccess()

	if err != nil {

		return nil, err

	}

	return s.publicLogicalModels(access, nil)

}

func (s *Runtime) publicLogicalModels(access *Access, intent *Intent) ([]PublicLogicalModel, error) {

	if access == nil {

		return nil, kernel.Unauthorized("请先登录")

	}

	policy, err := s.deps.CreditPolicy()

	if err != nil {

		return nil, err

	}

	snapshot, err := s.routeCatalogSnapshot()

	if err != nil {

		return nil, err

	}

	models := make([]CatalogModel, 0, len(snapshot.Ordered))

	for _, id := range snapshot.Ordered {

		models = append(models, domainCatalogModel(snapshot.Models[id]))

	}

	var domainIntent *Intent

	if intent != nil {

		converted := *intent

		domainIntent = &converted

	}

	return BuildCatalog(models, CatalogAccess{

		AllowsChannel: access.allowsChannel,

		TierPrice: func(channelModel *model.ChannelModel, tier *model.ChannelModelPriceTier) (TierPrice, error) {

			pricing, prices, err := groupTierPricesWithPolicy(policy, access, channelModel, tier, channelModel.ModelKey)

			if err != nil {

				return TierPrice{}, err

			}

			return TierPrice{

				Unit: prices.Unit, Input: prices.Input, Output: prices.Output,

				Cached: prices.Cached, CacheWrite: prices.CacheWrite, MultiplierBPS: pricing.MultiplierBPS,
			}, nil

		},

		ModelMultiplierBPS: func(modelCode string) (int64, error) {

			pricing, err := access.pricing(model.PriceCurrencyCredits, modelCode)

			return pricing.MultiplierBPS, err

		},
	}, CatalogOptions{

		Intent: domainIntent,

		RouteBlocked: s.domainRouteBlocked,

		ProjectImageSpec: EffectiveImageParameterSpec,

		Match: func(spec generation.CapabilitySpec, domainIntent Intent) CapabilityMatch {

			return domainCapabilityMatch(MatchCapability(spec, appModelRequestIntent(domainIntent)))

		},
	})

}

func enabledLogicalRouteSpecs(routes []cachedLogicalRoute) []generation.CapabilitySpec {

	converted := make([]CatalogRoute, 0, len(routes))

	for _, route := range routes {

		converted = append(converted, domainCatalogRoute(route))

	}

	return EnabledLogicalRouteSpecs(converted)

}

func capabilitySpecWithRoutePresets(spec generation.CapabilitySpec, routes []generation.CapabilitySpec) generation.CapabilitySpec {

	return CapabilitySpecWithRoutePresets(spec, routes, EffectiveImageParameterSpec)

}

func domainCatalogModel(cached cachedLogicalModel) CatalogModel {

	routes := make([]CatalogRoute, 0, len(cached.Routes))

	for _, route := range cached.Routes {

		routes = append(routes, domainCatalogRoute(route))

	}

	return CatalogModel{

		Model: cached.Model, Revision: cached.Revision, ProductSpec: cached.ProductSpec,

		Defaults: cloneIntentOptions(cached.Defaults), Routes: routes,
	}

}

func domainCatalogRoute(route cachedLogicalRoute) CatalogRoute {

	return CatalogRoute{

		Route: route.Route, CapabilitySpec: route.CapabilitySpec, ChannelModel: route.ChannelModel,
	}

}

func (s *Runtime) domainRouteBlocked(route CatalogRoute) bool {

	return s.logicalRouteBlocked(cachedLogicalRoute{

		Route: route.Route, CapabilitySpec: route.CapabilitySpec, ChannelModel: route.ChannelModel,
	})

}

func appSimulationResult(result RouteSimulationResult) *RouteSimulationResult {

	candidates := make([]RouteSimulationCandidate, 0, len(result.Candidates))

	for _, candidate := range result.Candidates {

		candidates = append(candidates, RouteSimulationCandidate{

			RouteID: candidate.RouteID, ChannelModelID: candidate.ChannelModelID,

			ChannelModelKey: candidate.ChannelModelKey, ChannelModelName: candidate.ChannelModelName,

			Priority: candidate.Priority, Weight: candidate.Weight, Enabled: candidate.Enabled,

			Matched: candidate.Matched, Blocked: candidate.Blocked, InPool: candidate.InPool,

			Reasons: append([]string(nil), candidate.Reasons...),
		})

	}

	return &RouteSimulationResult{

		ProductMatch: CapabilityMatch{

			Matched: result.ProductMatch.Matched,

			Reasons: append([]string(nil), result.ProductMatch.Reasons...),

			Issues: appCapabilityIssues(result.ProductMatch.Issues),
		},

		Candidates: candidates,
	}

}

func appCapabilityIssues(issues []CapabilityIssue) []CapabilityIssue {

	result := make([]CapabilityIssue, 0, len(issues))

	for _, issue := range issues {

		result = append(result, CapabilityIssue{Kind: issue.Kind, Name: issue.Name, Reason: issue.Reason})

	}

	return result

}

func domainCapabilityMatch(match CapabilityMatch) CapabilityMatch {

	return CapabilityMatch{

		Matched: match.Matched,

		Reasons: append([]string(nil), match.Reasons...),

		Issues: domainCapabilityIssues(match.Issues),
	}

}

func domainCapabilityIssues(issues []CapabilityIssue) []CapabilityIssue {

	result := make([]CapabilityIssue, 0, len(issues))

	for _, issue := range issues {

		result = append(result, CapabilityIssue{Kind: issue.Kind, Name: issue.Name, Reason: issue.Reason})

	}

	return result

}

func appModelRequestIntent(intent Intent) Intent {

	return Intent{

		Capability: intent.Capability, Operation: intent.Operation,

		Inputs: cloneIntentInputs(intent.Inputs), Options: cloneIntentOptions(intent.Options),

		ReferenceVideoDurationsMs: append([]int64(nil), intent.ReferenceVideoDurationsMs...),
	}

}
