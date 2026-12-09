package app

import (
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

type (
	PublicLogicalModel          = logicalmodel.PublicLogicalModel
	PublicLogicalModelPriceTier = logicalmodel.PublicLogicalModelPriceTier
)

func (s *Service) PublicSystemLogicalModels() ([]PublicLogicalModel, error) {
	access, err := s.systemGroupAccess()
	if err != nil {
		return nil, err
	}
	return s.PublicLogicalModels(access, nil)
}

// PublicLogicalModels projects the domain catalog through the current user's
// group visibility and price conversion.
func (s *Service) PublicLogicalModels(access *userGroupAccess, intent *ModelRequestIntent) ([]PublicLogicalModel, error) {
	if access == nil {
		return nil, Unauthorized("请先登录")
	}
	policy, err := s.CreditPolicy()
	if err != nil {
		return nil, err
	}
	snapshot, err := s.routeCatalogSnapshot()
	if err != nil {
		return nil, err
	}
	models := make([]logicalmodel.CatalogModel, 0, len(snapshot.Ordered))
	for _, id := range snapshot.Ordered {
		models = append(models, domainCatalogModel(snapshot.Models[id]))
	}
	var domainIntent *logicalmodel.Intent
	if intent != nil {
		converted := logicalIntent(*intent)
		domainIntent = &converted
	}
	return logicalmodel.BuildCatalog(models, logicalmodel.CatalogAccess{
		AllowsChannel: access.allowsChannel,
		TierPrice: func(channelModel *model.ChannelModel, tier *model.ChannelModelPriceTier) (logicalmodel.TierPrice, error) {
			pricing, prices, err := groupTierPricesWithPolicy(policy, access, channelModel, tier, channelModel.ModelKey)
			if err != nil {
				return logicalmodel.TierPrice{}, err
			}
			return logicalmodel.TierPrice{
				Unit: prices.Unit, Input: prices.Input, Output: prices.Output,
				Cached: prices.Cached, CacheWrite: prices.CacheWrite, MultiplierBPS: pricing.MultiplierBPS,
			}, nil
		},
		ModelMultiplierBPS: func(modelCode string) (int64, error) {
			pricing, err := access.pricing(model.PriceCurrencyCredits, modelCode)
			return pricing.MultiplierBPS, err
		},
	}, logicalmodel.CatalogOptions{
		Intent:           domainIntent,
		RouteBlocked:     s.domainRouteBlocked,
		ProjectImageSpec: effectiveImageParameterSpec,
		Match: func(spec logicalmodel.CapabilitySpec, domainIntent logicalmodel.Intent) logicalmodel.CapabilityMatch {
			return domainCapabilityMatch(MatchCapability(spec, appModelRequestIntent(domainIntent)))
		},
	})
}

func enabledLogicalRouteSpecs(routes []cachedLogicalRoute) []CapabilitySpec {
	converted := make([]logicalmodel.CatalogRoute, 0, len(routes))
	for _, route := range routes {
		converted = append(converted, domainCatalogRoute(route))
	}
	return logicalmodel.EnabledLogicalRouteSpecs(converted)
}

func capabilitySpecWithRoutePresets(spec CapabilitySpec, routes []CapabilitySpec) CapabilitySpec {
	return logicalmodel.CapabilitySpecWithRoutePresets(spec, routes, effectiveImageParameterSpec)
}

func mergeCapabilityImageSize(specs []CapabilitySpec) *CapabilityImageSize {
	return logicalmodel.MergeCapabilityImageSize(specs)
}

func domainCatalogModel(cached cachedLogicalModel) logicalmodel.CatalogModel {
	routes := make([]logicalmodel.CatalogRoute, 0, len(cached.Routes))
	for _, route := range cached.Routes {
		routes = append(routes, domainCatalogRoute(route))
	}
	return logicalmodel.CatalogModel{
		Model: cached.Model, Revision: cached.Revision, ProductSpec: cached.ProductSpec,
		Defaults: cloneIntentOptions(cached.Defaults), Routes: routes,
	}
}

func domainCatalogRoute(route cachedLogicalRoute) logicalmodel.CatalogRoute {
	return logicalmodel.CatalogRoute{
		Route: route.Route, CapabilitySpec: route.CapabilitySpec, ChannelModel: route.ChannelModel,
	}
}

func (s *Service) domainRouteBlocked(route logicalmodel.CatalogRoute) bool {
	return s.logicalRouteBlocked(cachedLogicalRoute{
		Route: route.Route, CapabilitySpec: route.CapabilitySpec, ChannelModel: route.ChannelModel,
	})
}

func appSimulationResult(result logicalmodel.RouteSimulationResult) *RouteSimulationResult {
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
			Issues:  appCapabilityIssues(result.ProductMatch.Issues),
		},
		Candidates: candidates,
	}
}

func appCapabilityIssues(issues []logicalmodel.CapabilityIssue) []CapabilityIssue {
	result := make([]CapabilityIssue, 0, len(issues))
	for _, issue := range issues {
		result = append(result, CapabilityIssue{Kind: issue.Kind, Name: issue.Name, Reason: issue.Reason})
	}
	return result
}

func domainCapabilityMatch(match CapabilityMatch) logicalmodel.CapabilityMatch {
	return logicalmodel.CapabilityMatch{
		Matched: match.Matched,
		Reasons: append([]string(nil), match.Reasons...),
		Issues:  domainCapabilityIssues(match.Issues),
	}
}

func domainCapabilityIssues(issues []CapabilityIssue) []logicalmodel.CapabilityIssue {
	result := make([]logicalmodel.CapabilityIssue, 0, len(issues))
	for _, issue := range issues {
		result = append(result, logicalmodel.CapabilityIssue{Kind: issue.Kind, Name: issue.Name, Reason: issue.Reason})
	}
	return result
}

func appModelRequestIntent(intent logicalmodel.Intent) ModelRequestIntent {
	return ModelRequestIntent{
		Capability: intent.Capability, Operation: intent.Operation,
		Inputs: cloneIntentInputs(intent.Inputs), Options: cloneIntentOptions(intent.Options),
		ReferenceVideoDurationsMs: append([]int64(nil), intent.ReferenceVideoDurationsMs...),
	}
}
