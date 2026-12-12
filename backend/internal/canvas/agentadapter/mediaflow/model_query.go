package mediaflow

import (
	"fmt"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/logicalmodel"
)

func (s *Runtime) cloudAgentModelQueryWithKnown(userID string, intent logicalmodel.Intent, requested, known map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	catalog, err := s.catalog(userID, false)
	if err != nil {
		return nil, err
	}
	entries := cloudAgentCatalogEntries(catalog)
	if options.View == cloudAgentModelViewDetails {
		return s.cloudAgentModelDetailsResult(userID, entries, intent, requested, known, options.DetailIDs)
	}
	candidates, excluded, err := s.cloudAgentModelEvaluateCatalog(userID, entries, intent, requested, known)
	if err != nil {
		return nil, err
	}
	return cloudAgentModelResult(intent, requested, candidates, excluded, options), nil
}

func (s *Runtime) cloudAgentModelEvaluateCatalog(userID string, entries []cloudAgentCatalogEntry, intent logicalmodel.Intent, requested, known map[string]any) ([]cloudAgentModelCandidate, []cloudAgentModelExclusion, error) {
	candidates := []cloudAgentModelCandidate{}
	excluded := []cloudAgentModelExclusion{}
	for _, entry := range entries {
		candidate, exclusion, err := s.cloudAgentModelEvaluateEntry(userID, entry, intent, requested, known, false)
		if err != nil {
			return nil, nil, err
		}
		if candidate != nil {
			candidates = append(candidates, *candidate)
			continue
		}
		if exclusion != nil {
			excluded = append(excluded, *exclusion)
		}
	}
	return candidates, excluded, nil
}

func (s *Runtime) cloudAgentModelEvaluateEntry(userID string, entry cloudAgentCatalogEntry, intent logicalmodel.Intent, requested, known map[string]any, withDetails bool) (*cloudAgentModelCandidate, *cloudAgentModelExclusion, error) {
	routeLabel := cloudAgentRouteLabel(entry.channelID, entry.model.ExplicitChannelLabel)
	displayName := cloudAgentModelDisplayName(entry.model.DisplayName)
	if analytics.NormalizeCapability(entry.model.Capability) != analytics.NormalizeCapability(intent.Capability) {
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: []cloudAgentModelExclusionReason{{Kind: "input", Field: "mode", Message: "该线路不支持当前生成模式"}}}, nil
	}
	if !entry.model.Available {
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: []cloudAgentModelExclusionReason{{Kind: "pricing_tier", Message: "未配置有效的启用价格档"}}}, nil
	}
	prepared, err := s.modelQuote(userID, logicalmodel.ChannelModelQuoteRequest{ChannelID: entry.channelID, ModelKey: entry.model.ModelKey, Intent: intent})
	if err != nil {
		reasons, classified, decodeErr := cloudAgentModelExclusionReasonFor(err)
		if decodeErr != nil {
			return nil, nil, decodeErr
		}
		if !classified {
			return nil, nil, err
		}
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: reasons}, nil
	}
	effective := cloudAgentModelEffectiveSpecs(prepared.Intent)
	selectionID, err := s.issueCloudAgentSelectionID(userID, Selection{ChannelModelID: entry.model.ID})
	if err != nil {
		return nil, nil, err
	}
	defaulted, err := cloudAgentModelDefaultedFields(effective, requested, known)
	if err != nil {
		return nil, nil, err
	}
	quote, err := cloudAgentModelQuoteView(prepared.Quote, defaulted)
	if err != nil {
		return nil, nil, err
	}
	candidate := &cloudAgentModelCandidate{
		SelectionID: selectionID, DisplayName: displayName, RouteLabel: routeLabel,
		Capability: analytics.NormalizeCapability(entry.model.Capability), Tags: entry.model.Tags, Description: entry.model.Description,
		EffectiveSpecs: effective, DefaultedFields: defaulted,
		Quote: quote,
	}
	if withDetails {
		candidate.Details, err = cloudAgentModelDetails(entry.model)
		if err != nil {
			return nil, nil, err
		}
	}
	return candidate, nil, nil
}

func (s *Runtime) cloudAgentModelDetailsResult(userID string, entries []cloudAgentCatalogEntry, intent logicalmodel.Intent, requested, known map[string]any, detailIDs []string) (*cloudAgentModelQueryResult, error) {
	byID := map[string]cloudAgentCatalogEntry{}
	for _, entry := range entries {
		byID[entry.model.ID] = entry
	}
	cards := []cloudAgentModelCandidate{}
	for index, token := range detailIDs {
		selection, err := s.resolveCloudAgentSelectionID(userID, token)
		if err != nil {
			return nil, cloudAgentFieldError(fmt.Sprintf("detailSelectionIds[%d]", index), "invalid_value", cloudAgentSafeToolError(err))
		}
		entry, exists := byID[selection.ChannelModelID]
		if !exists {
			return nil, cloudAgentModelQueryRequired(fmt.Sprintf("detailSelectionIds[%d]", index), "该 selectionId 已不在当前授权目录中；请重新调用 model_list")
		}
		candidate, _, err := s.cloudAgentModelEvaluateEntry(userID, entry, intent, requested, known, true)
		if err != nil {
			return nil, err
		}
		if candidate == nil {
			return nil, cloudAgentModelQueryRequired(fmt.Sprintf("detailSelectionIds[%d]", index), "该 selectionId 当前不可报价；请重新调用 model_list 查看最新状态")
		}
		cards = append(cards, *candidate)
	}
	return &cloudAgentModelQueryResult{
		Status: "ok", ResolvedIntent: cloudAgentResolvedIntent{Mode: intent.Capability, RequestedSpecs: requested},
		Models: cards, ExcludedSummary: []cloudAgentModelExclusionSum{},
	}, nil
}
