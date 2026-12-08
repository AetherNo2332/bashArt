package logicalmodel

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

type TierPrice struct {
	Unit          int64
	Input         int64
	Output        int64
	Cached        int64
	CacheWrite    int64
	MultiplierBPS int64
}

type CatalogAccess struct {
	AllowsChannel      func(channelID string) bool
	TierPrice          func(channelModel *model.ChannelModel, tier *model.ChannelModelPriceTier) (TierPrice, error)
	ModelMultiplierBPS func(modelCode string) (int64, error)
}

type CatalogOptions struct {
	Intent           *Intent
	RouteBlocked     func(CatalogRoute) bool
	ProjectImageSpec func(CapabilitySpec, []CapabilitySpec) CapabilitySpec
	Match            func(CapabilitySpec, Intent) CapabilityMatch
}

func BuildCatalog(models []CatalogModel, access CatalogAccess, options CatalogOptions) ([]PublicLogicalModel, error) {
	result := make([]PublicLogicalModel, 0, len(models))
	for _, catalog := range models {
		grouped, visible, err := groupCatalogModel(catalog, access)
		if err != nil {
			continue
		}
		if !visible {
			continue
		}
		available := catalogAvailable(grouped, access, options)
		if options.Intent != nil {
			var matched bool
			matched, available = intentAvailability(grouped, access, options)
			if !matched {
				continue
			}
		}
		result = append(result, ProjectPublicLogicalModel(grouped, available, options.ProjectImageSpec))
	}
	return result, nil
}

func groupCatalogModel(catalog CatalogModel, access CatalogAccess) (CatalogModel, bool, error) {
	routes := make([]CatalogRoute, 0, len(catalog.Routes))
	for _, route := range catalog.Routes {
		if access.AllowsChannel != nil && !access.AllowsChannel(route.ChannelModel.ChannelID) {
			continue
		}
		if catalog.Model.PricePolicy != "channel" {
			routes = append(routes, route)
			continue
		}
		priced, skip := channelPricedRoute(route, access)
		if !skip {
			routes = append(routes, priced)
		}
	}
	if len(routes) == 0 && len(catalog.Routes) > 0 {
		return catalog, false, nil
	}
	catalog.Routes = routes
	if catalog.Model.PricePolicy == "channel" {
		return catalog, true, nil
	}
	multiplier, err := modelMultiplier(catalog.Model.Code, access)
	if err != nil {
		return catalog, false, err
	}
	catalog.Model = pricedLogicalModel(catalog.Model, multiplier)
	return catalog, true, nil
}

func channelPricedRoute(route CatalogRoute, access CatalogAccess) (CatalogRoute, bool) {
	channelModel := route.ChannelModel
	tiers := append([]model.ChannelModelPriceTier(nil), channelModel.PriceTiers...)
	for index := range tiers {
		prices, err := tierPrice(&channelModel, &tiers[index], access)
		if err != nil {
			return CatalogRoute{}, true
		}
		applyTierPrice(&tiers[index], prices)
	}
	channelModel.PriceTiers = tiers
	route.ChannelModel = channelModel
	return route, false
}

func tierPrice(channelModel *model.ChannelModel, tier *model.ChannelModelPriceTier, access CatalogAccess) (TierPrice, error) {
	if access.TierPrice == nil {
		return TierPrice{
			Unit: tier.UnitPriceMicrocredits, Input: tier.InputTokenPriceMicrocredits,
			Output: tier.OutputTokenPriceMicrocredits, Cached: tier.CachedTokenPriceMicrocredits,
			CacheWrite: tier.CacheWriteTokenPriceMicrocredits, MultiplierBPS: 10_000,
		}, nil
	}
	return access.TierPrice(channelModel, tier)
}

func applyTierPrice(tier *model.ChannelModelPriceTier, prices TierPrice) {
	multiplier := prices.MultiplierBPS
	if multiplier <= 0 {
		multiplier = 10_000
	}
	tier.UnitPriceMicrocredits = EffectiveCatalogPrice(prices.Unit, multiplier)
	tier.InputTokenPriceMicrocredits = EffectiveCatalogPrice(prices.Input, multiplier)
	tier.OutputTokenPriceMicrocredits = EffectiveCatalogPrice(prices.Output, multiplier)
	tier.CachedTokenPriceMicrocredits = EffectiveCatalogPrice(prices.Cached, multiplier)
	tier.CacheWriteTokenPriceMicrocredits = EffectiveCatalogPrice(prices.CacheWrite, multiplier)
}

func modelMultiplier(modelCode string, access CatalogAccess) (int64, error) {
	if access.ModelMultiplierBPS == nil {
		return 10_000, nil
	}
	multiplier, err := access.ModelMultiplierBPS(modelCode)
	if err != nil {
		return 0, err
	}
	if multiplier <= 0 {
		return 10_000, nil
	}
	return multiplier, nil
}

func pricedLogicalModel(item model.LogicalModel, multiplier int64) model.LogicalModel {
	item.UnitPriceMicrocredits = EffectiveCatalogPrice(item.UnitPriceMicrocredits, multiplier)
	item.InputPriceMicrocredits = EffectiveCatalogPrice(item.InputPriceMicrocredits, multiplier)
	item.OutputPriceMicrocredits = EffectiveCatalogPrice(item.OutputPriceMicrocredits, multiplier)
	item.CachedPriceMicrocredits = EffectiveCatalogPrice(item.CachedPriceMicrocredits, multiplier)
	item.CacheWritePriceMicrocredits = EffectiveCatalogPrice(item.CacheWritePriceMicrocredits, multiplier)
	return item
}

func catalogAvailable(catalog CatalogModel, access CatalogAccess, options CatalogOptions) bool {
	specs := AvailableRouteSpecs(catalog.Routes)
	coverage := len(specs) > 0 && ValidateProductSpecWithinRoutes(catalog.ProductSpec, specs) == nil
	return coverage && healthyRoute(catalog.Routes, options.RouteBlocked)
}

func intentAvailability(catalog CatalogModel, access CatalogAccess, options CatalogOptions) (bool, bool) {
	intent := *options.Intent
	intent.Options = MergeIntentDefaults(intent.Options, catalog.Defaults)
	if !catalogMatch(options, catalog.ProductSpec, intent).Matched {
		return false, false
	}
	specs := AvailableRouteSpecs(catalog.Routes)
	if len(specs) == 0 || ValidateProductSpecWithinRoutes(catalog.ProductSpec, specs) != nil {
		return true, false
	}
	for _, route := range catalog.Routes {
		if routeMatchesIntent(route, catalog.Model.PricePolicy, intent, options) {
			return true, true
		}
	}
	return true, false
}

func routeMatchesIntent(route CatalogRoute, pricePolicy string, intent Intent, options CatalogOptions) bool {
	if !route.Route.Enabled || route.Route.Weight <= 0 {
		return false
	}
	if options.RouteBlocked != nil && options.RouteBlocked(route) {
		return false
	}
	if pricePolicy == "channel" && !HasCompatiblePriceTier(route.ChannelModel, intent, route.CapabilitySpec) {
		return false
	}
	return catalogMatch(options, route.CapabilitySpec, intent).Matched
}

func catalogMatch(options CatalogOptions, spec CapabilitySpec, intent Intent) CapabilityMatch {
	if options.Match != nil {
		return options.Match(spec, intent)
	}
	return MatchCapability(spec, intent)
}

func healthyRoute(routes []CatalogRoute, blocked func(CatalogRoute) bool) bool {
	for _, route := range routes {
		if route.Route.Enabled && route.Route.Weight > 0 && (blocked == nil || !blocked(route)) {
			return true
		}
	}
	return false
}

func ProjectPublicLogicalModel(catalog CatalogModel, available bool, projectImageSpec func(CapabilitySpec, []CapabilitySpec) CapabilitySpec) PublicLogicalModel {
	item := catalog.Model
	productSpec := CapabilitySpecWithRoutePresets(catalog.ProductSpec, EnabledLogicalRouteSpecs(catalog.Routes), projectImageSpec)
	profiles := capabilityProfiles(catalog.Routes)
	priceTiers := PublicPriceTiers(catalog)
	pricingMode, displayPrice, priceLabel := ModelPriceDisplay(item, priceTiers)
	return PublicLogicalModel{
		ID: item.ID, Code: item.Code, Name: item.Name, Icon: item.Icon,
		Description: item.Description, Capability: item.Capability, SortOrder: item.SortOrder,
		PricePolicy: item.PricePolicy, PricingMode: pricingMode, DisplayPrice: displayPrice,
		PriceLabel: priceLabel, BillingMode: item.BillingMode,
		UnitPriceMicrocredits: item.UnitPriceMicrocredits, InputPriceMicrocredits: item.InputPriceMicrocredits,
		OutputPriceMicrocredits: item.OutputPriceMicrocredits, CachedPriceMicrocredits: item.CachedPriceMicrocredits,
		CacheWritePriceMicrocredits: item.CacheWritePriceMicrocredits,
		PriceTiers:                  priceTiers, LegacyModelIDs: DecodeLegacyModelIDs(item.LegacyModelIDsJSON),
		CapabilitySpec: productSpec, CapabilityProfiles: profiles,
		DefaultOptions: catalog.Defaults, Available: available,
	}
}

func capabilityProfiles(routes []CatalogRoute) []CapabilitySpec {
	profiles := make([]CapabilitySpec, 0, len(routes))
	seen := make(map[string]bool, len(routes))
	for _, route := range routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		key := CapabilityFingerprint(route.CapabilitySpec)
		if !seen[key] {
			seen[key] = true
			profiles = append(profiles, route.CapabilitySpec)
		}
	}
	return profiles
}

func PublicPriceTiers(catalog CatalogModel) []PublicLogicalModelPriceTier {
	if catalog.Model.PricePolicy != "channel" {
		return []PublicLogicalModelPriceTier{}
	}
	result := make([]PublicLogicalModelPriceTier, 0)
	seen := make(map[string]bool)
	for _, route := range catalog.Routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		appendPublicPriceTiers(&result, seen, route)
	}
	return result
}

func appendPublicPriceTiers(result *[]PublicLogicalModelPriceTier, seen map[string]bool, route CatalogRoute) {
	for _, tier := range route.ChannelModel.PriceTiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		selector, valid := publicTierSelector(route, tier)
		if !valid {
			continue
		}
		_, selectorKey, err := model.CanonicalSKUSelector(selector)
		if err != nil {
			continue
		}
		key := priceTierKey(selectorKey, tier)
		if seen[key] {
			continue
		}
		seen[key] = true
		*result = append(*result, publicPriceTier(selector, tier))
	}
}

func publicTierSelector(route CatalogRoute, tier model.ChannelModelPriceTier) (map[string]string, bool) {
	selector := SKUSelectorForTier(tier)
	if route.CapabilitySpec.ImageParameters == nil {
		return selector, true
	}
	selector = model.DecodeSKUSelector(tier.SelectorJSON)
	return selector, ValidateImageParameterPriceSelector(route.CapabilitySpec.ImageParameters, selector) == nil
}

func priceTierKey(selectorKey string, tier model.ChannelModelPriceTier) string {
	return fmt.Sprintf("%s:%s:%d:%d:%d:%d:%d", selectorKey, tier.BillingMode, tier.UnitPriceMicrocredits,
		tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits,
		tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits)
}

func publicPriceTier(selector map[string]string, tier model.ChannelModelPriceTier) PublicLogicalModelPriceTier {
	return PublicLogicalModelPriceTier{
		Selector: selector, Resolution: NormalizeTierResolution(tier.Resolution), VideoSeconds: tier.VideoSeconds,
		BillingMode: tier.BillingMode, UnitPriceMicrocredits: tier.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
	}
}

func DecodeLegacyModelIDs(raw string) []string {
	var values []string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return []string{}
	}
	return NormalizeLegacyModelIDs(values)
}

func NormalizeLegacyModelIDs(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

func EnabledLogicalRouteSpecs(routes []CatalogRoute) []CapabilitySpec {
	specs := make([]CapabilitySpec, 0, len(routes))
	for _, route := range routes {
		if route.Route.Enabled && route.Route.Weight > 0 {
			specs = append(specs, route.CapabilitySpec)
		}
	}
	return specs
}

func AvailableRouteSpecs(routes []CatalogRoute) []CapabilitySpec {
	return EnabledLogicalRouteSpecs(routes)
}

func CapabilitySpecWithRoutePresets(spec CapabilitySpec, routes []CapabilitySpec, projectImageSpec func(CapabilitySpec, []CapabilitySpec) CapabilitySpec) CapabilitySpec {
	if spec.Capability == "image" && projectImageSpec != nil && routesHaveImageContract(routes) {
		return projectImageSpec(spec, routes)
	}
	result := cloneSpecOptions(spec)
	mergeWildcardPresets(&result, routes)
	if merged := MergeCapabilityImageSize(append([]CapabilitySpec{spec}, routes...)); merged != nil {
		mergeImageSize(&result, merged)
	}
	return result
}

func routesHaveImageContract(routes []CapabilitySpec) bool {
	for _, route := range routes {
		if route.ImageParameters != nil {
			return true
		}
	}
	return false
}

func cloneSpecOptions(spec CapabilitySpec) CapabilitySpec {
	result := spec
	result.Options = make(map[string]OptionConstraint, len(spec.Options))
	for name, constraint := range spec.Options {
		result.Options[name] = constraint
	}
	return result
}

func mergeWildcardPresets(result *CapabilitySpec, routes []CapabilitySpec) {
	for name, constraint := range result.Options {
		if !IsWildcardOptionConstraint(constraint) {
			continue
		}
		values := append([]any(nil), constraint.Values...)
		seen := optionValueSet(values)
		for _, route := range routes {
			values = appendUniqueValues(values, seen, route.Options[name].Values)
		}
		result.Options[name] = OptionConstraint{Values: values}
	}
}

func optionValueSet(values []any) map[string]bool {
	result := make(map[string]bool, len(values))
	for _, value := range values {
		result[generation.NormalizedScalar(value)] = true
	}
	return result
}

func appendUniqueValues(values []any, seen map[string]bool, additions []any) []any {
	for _, value := range additions {
		key := generation.NormalizedScalar(value)
		if key != "" && !seen[key] {
			seen[key] = true
			values = append(values, value)
		}
	}
	return values
}

func mergeImageSize(result *CapabilitySpec, merged *CapabilityImageSize) {
	if result.ImageSize == nil {
		result.ImageSize = merged
		return
	}
	restored := *result.ImageSize
	if restored.Parameter == "" {
		restored.Parameter = merged.Parameter
	}
	if !restored.AllowCustom {
		restored.AllowCustom = merged.AllowCustom
	}
	restored.Presets = merged.Presets
	result.ImageSize = &restored
}

func MergeCapabilityImageSize(specs []CapabilitySpec) *CapabilityImageSize {
	var result *CapabilityImageSize
	seen := map[string]bool{}
	for _, spec := range specs {
		if spec.ImageSize == nil {
			continue
		}
		result = mergeImageSizePart(result, spec.ImageSize, seen)
	}
	return result
}

func mergeImageSizePart(result *CapabilityImageSize, part *CapabilityImageSize, seen map[string]bool) *CapabilityImageSize {
	if result == nil {
		result = &CapabilityImageSize{Parameter: part.Parameter, AllowCustom: part.AllowCustom}
	} else {
		result.Parameter = preferredImageSizeParameter(result.Parameter, part.Parameter)
		result.AllowCustom = result.AllowCustom || part.AllowCustom
	}
	result.Presets = appendUniquePresets(result.Presets, part.Presets, seen)
	return result
}

func preferredImageSizeParameter(current string, candidate string) string {
	if current != "aspect_ratio" && candidate == "aspect_ratio" {
		return "aspect_ratio"
	}
	if current == "" {
		return candidate
	}
	return current
}

func appendUniquePresets(current []CapabilityImageSizePreset, additions []CapabilityImageSizePreset, seen map[string]bool) []CapabilityImageSizePreset {
	for _, preset := range additions {
		key := preset.Tier + ":" + preset.Ratio + ":" + preset.Size
		if key == "::" || seen[key] {
			continue
		}
		seen[key] = true
		current = append(current, preset)
	}
	return current
}

// CapabilityFingerprint removes order-only differences before deduplicating
// anonymous capability profiles.
func CapabilityFingerprint(spec CapabilitySpec) string {
	copySpec := spec
	copySpec.Operations = append([]string(nil), spec.Operations...)
	sort.Strings(copySpec.Operations)
	copySpec.Inputs = copyInputConstraints(spec.Inputs)
	copySpec.Options = copySortedOptionConstraints(spec.Options)
	encoded, _ := json.Marshal(copySpec)
	return string(encoded)
}

func SKUSelectorForTier(tier model.ChannelModelPriceTier) map[string]string {
	selector := model.DecodeSKUSelector(tier.SelectorJSON)
	if quality := strings.ToLower(strings.TrimSpace(selector["quality"])); isImageResolutionTier(quality) && strings.TrimSpace(selector["resolution"]) == "" {
		selector["resolution"] = quality
		delete(selector, "quality")
	}
	if len(selector) == 0 {
		addLegacyTierSelector(selector, tier)
	}
	return selector
}

func addLegacyTierSelector(selector map[string]string, tier model.ChannelModelPriceTier) {
	if resolution := NormalizeTierResolution(tier.Resolution); resolution != "*" {
		selector["vquality"] = resolution
	}
	if tier.VideoSeconds > 0 {
		selector["videoSeconds"] = strconv.Itoa(tier.VideoSeconds)
	}
}

func MatchSKUSelector(tier map[string]string, requested map[string]string) (bool, int) {
	score := 0
	for key, expected := range tier {
		expected = strings.TrimSpace(expected)
		if expected == "" || expected == "*" {
			continue
		}
		if requested[key] == expected {
			score++
			continue
		}
		if !legacyFifteenKFallback(key, requested[key], expected) {
			return false, 0
		}
	}
	return true, score
}

func legacyFifteenKFallback(key string, requested string, expected string) bool {
	if key != "quality" && key != "resolution" && key != "imageResolution" {
		return false
	}
	return strings.ToLower(strings.TrimSpace(requested)) == "1.5k" && (expected == "2k" || expected == "1k")
}

func copyInputConstraints(inputs map[string]InputConstraint) map[string]InputConstraint {
	result := make(map[string]InputConstraint, len(inputs))
	for name, constraint := range inputs {
		result[name] = constraint
	}
	return result
}

func copySortedOptionConstraints(options map[string]OptionConstraint) map[string]OptionConstraint {
	result := make(map[string]OptionConstraint, len(options))
	for name, constraint := range options {
		values := append([]any(nil), constraint.Values...)
		sort.SliceStable(values, func(i, j int) bool {
			return generation.NormalizedScalar(values[i]) < generation.NormalizedScalar(values[j])
		})
		constraint.Values = values
		result[name] = constraint
	}
	return result
}

func ModelPriceDisplay(item model.LogicalModel, priceTiers []PublicLogicalModelPriceTier) (string, *int64, string) {
	if item.PricePolicy == "channel" {
		return channelModelPriceDisplay(priceTiers)
	}
	return unifiedModelPriceDisplay(item)
}

func channelModelPriceDisplay(priceTiers []PublicLogicalModelPriceTier) (string, *int64, string) {
	if len(priceTiers) == 0 {
		return "provider", nil, "未配置"
	}
	if len(priceTiers) == 1 {
		price := TierDisplayPrice(priceTiers[0])
		if price > 0 {
			return "provider", &price, ""
		}
	}
	return "provider", nil, "按渠道规格计费"
}

func unifiedModelPriceDisplay(item model.LogicalModel) (string, *int64, string) {
	if item.BillingMode == "fixed_request" && item.UnitPriceMicrocredits > 0 {
		price := item.UnitPriceMicrocredits
		return "unified", &price, ""
	}
	if item.BillingMode == "per_second" && item.UnitPriceMicrocredits > 0 {
		price := item.UnitPriceMicrocredits
		return "unified", &price, "按秒"
	}
	if item.BillingMode == "token" && (item.InputPriceMicrocredits > 0 || item.OutputPriceMicrocredits > 0) {
		return "unified", nil, "按 Token"
	}
	return "unified", nil, "未配置"
}

func TierDisplayPrice(tier PublicLogicalModelPriceTier) int64 {
	if tier.BillingMode == "fixed_request" || tier.BillingMode == "per_second" {
		return tier.UnitPriceMicrocredits
	}
	if tier.OutputTokenPriceMicrocredits > 0 {
		return tier.OutputTokenPriceMicrocredits
	}
	return tier.InputTokenPriceMicrocredits
}

func MergeIntentDefaults(options map[string]any, defaults map[string]any) map[string]any {
	result := make(map[string]any, len(defaults)+len(options))
	for key, value := range defaults {
		result[key] = value
	}
	for key, value := range options {
		result[key] = value
	}
	return result
}
