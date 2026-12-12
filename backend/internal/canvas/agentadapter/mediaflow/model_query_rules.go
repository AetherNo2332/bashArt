package mediaflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	agentmodelview "yingce/backend/internal/agent/modelview"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

const (
	cloudAgentModelQueryDefaultLimit = 20
	cloudAgentModelQueryMaxLimit     = 50
	cloudAgentModelQueryMaxDetails   = 10
)

// cloudAgentModelView 只允许三种视图：候选、淘汰、按句柄详情。视图与分页/句柄的
// 组合在入口处校验，不靠静默忽略多余参数。
type cloudAgentModelView string

const (
	cloudAgentModelViewCandidates cloudAgentModelView = "candidates"
	cloudAgentModelViewExcluded   cloudAgentModelView = "excluded"
	cloudAgentModelViewDetails    cloudAgentModelView = "details"
)

type cloudAgentModelQueryOptions struct {
	View      cloudAgentModelView
	Offset    int
	Limit     int
	DetailIDs []string
}

func parseCloudAgentModelQueryOptions(view string, offset, limit int, detailIDs []string) (cloudAgentModelQueryOptions, error) {
	options := cloudAgentModelQueryOptions{View: cloudAgentModelViewCandidates, Offset: offset, Limit: cloudAgentModelQueryDefaultLimit, DetailIDs: detailIDs}
	switch strings.ToLower(strings.TrimSpace(view)) {
	case "", "candidates":
		options.View = cloudAgentModelViewCandidates
	case "excluded":
		options.View = cloudAgentModelViewExcluded
	case "details":
		options.View = cloudAgentModelViewDetails
	default:
		return options, cloudAgentFieldError("view", "invalid_value", "view 只能是 candidates、excluded 或 details")
	}
	if options.View == cloudAgentModelViewDetails {
		if len(detailIDs) == 0 || len(detailIDs) > cloudAgentModelQueryMaxDetails {
			return options, cloudAgentFieldError("detailSelectionIds", "invalid_value", fmt.Sprintf("详情视图需要 1 到 %d 个 detailSelectionIds", cloudAgentModelQueryMaxDetails))
		}
		if offset != 0 || limit != 0 {
			return options, cloudAgentFieldError("offset", "mutually_exclusive", "详情视图不支持分页参数")
		}
		return options, nil
	}
	if len(detailIDs) > 0 {
		return options, cloudAgentFieldError("detailSelectionIds", "mutually_exclusive", "detailSelectionIds 只用于 details 视图")
	}
	if offset < 0 {
		return options, cloudAgentFieldError("offset", "invalid_value", "offset 不能小于 0")
	}
	if limit > 0 {
		if limit > cloudAgentModelQueryMaxLimit {
			return options, cloudAgentFieldError("limit", "invalid_value", fmt.Sprintf("limit 不能大于 %d", cloudAgentModelQueryMaxLimit))
		}
		options.Limit = limit
	}
	return options, nil
}

type cloudAgentModelQueryResult struct {
	Status          string                        `json:"status"`
	ResolvedIntent  cloudAgentResolvedIntent      `json:"resolvedIntent"`
	Models          []cloudAgentModelCandidate    `json:"models"`
	Page            *cloudAgentModelPage          `json:"page,omitempty"`
	ExcludedSummary []cloudAgentModelExclusionSum `json:"excludedSummary"`
	ExcludedModels  []cloudAgentModelExclusion    `json:"excludedModels,omitempty"`
}

type cloudAgentResolvedIntent struct {
	Mode           string         `json:"mode"`
	RequestedSpecs map[string]any `json:"requestedSpecs"`
}

type cloudAgentModelPage struct {
	Offset     int  `json:"offset"`
	Limit      int  `json:"limit"`
	Total      int  `json:"total"`
	HasMore    bool `json:"hasMore"`
	NextOffset *int `json:"nextOffset,omitempty"`
}

type cloudAgentModelCandidate struct {
	SelectionID     string                  `json:"selectionId"`
	DisplayName     string                  `json:"displayName"`
	RouteLabel      string                  `json:"routeLabel"`
	Capability      string                  `json:"capability"`
	Tags            []model.ChannelModelTag `json:"tags"`
	Description     string                  `json:"description"`
	EffectiveSpecs  map[string]any          `json:"effectiveSpecs"`
	DefaultedFields []string                `json:"defaultedFields"`
	Quote           *cloudAgentModelQuote   `json:"quote"`
	Details         *cloudAgentModelDetail  `json:"details,omitempty"`
}

type cloudAgentModelQuote struct {
	Status             string                            `json:"status"`
	Basis              string                            `json:"basis"`
	Estimated          bool                              `json:"estimated"`
	BillingMode        string                            `json:"billingMode"`
	Quantity           int64                             `json:"quantity"`
	AmountMicrocredits int64                             `json:"amountMicrocredits"`
	ReferenceVideo     *logicalmodel.QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

type cloudAgentModelDetail struct {
	ParameterContract     string           `json:"parameterContract,omitempty"`
	ParameterContractNote string           `json:"parameterContractNote,omitempty"`
	SubmittableFields     []string         `json:"submittableFields"`
	InputConstraints      any              `json:"inputConstraints,omitempty"`
	OptionConstraints     any              `json:"optionConstraints,omitempty"`
	ImageSize             any              `json:"imageSize,omitempty"`
	ImageParameters       any              `json:"imageParameters,omitempty"`
	BillableCombinations  []map[string]any `json:"billableCombinations,omitempty"`
}

type cloudAgentModelExclusionSum struct {
	Kind  string `json:"kind"`
	Field string `json:"field,omitempty"`
	Count int    `json:"count"`
}

type cloudAgentModelExclusion struct {
	DisplayName string                           `json:"displayName"`
	RouteLabel  string                           `json:"routeLabel"`
	Reasons     []cloudAgentModelExclusionReason `json:"reasons"`
}

type cloudAgentModelExclusionReason struct {
	Kind    string `json:"kind"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type cloudAgentCatalogEntry struct {
	channelID string
	model     providercatalog.PublicChannelModel
}

func cloudAgentCatalogEntries(catalog *providercatalog.ModelCatalogResponse) []cloudAgentCatalogEntry {
	entries := []cloudAgentCatalogEntry{}
	for _, channel := range catalog.Channels {
		for _, model := range channel.Models {
			entries = append(entries, cloudAgentCatalogEntry{channelID: channel.ID, model: model})
		}
	}
	// 记录 ID 是稳定身份：分页和详情都必须与目录顺序解耦，不能按展示名或价格排序。
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].model.ID != entries[j].model.ID {
			return entries[i].model.ID < entries[j].model.ID
		}
		return entries[i].channelID < entries[j].channelID
	})
	return entries
}

func cloudAgentModelResult(intent logicalmodel.Intent, requested map[string]any, candidates []cloudAgentModelCandidate, excluded []cloudAgentModelExclusion, options cloudAgentModelQueryOptions) *cloudAgentModelQueryResult {
	result := &cloudAgentModelQueryResult{
		Status: "ok", ResolvedIntent: cloudAgentResolvedIntent{Mode: intent.Capability, RequestedSpecs: requested},
		Models: []cloudAgentModelCandidate{}, ExcludedSummary: cloudAgentModelExcludedSummary(excluded),
	}
	if options.View == cloudAgentModelViewExcluded {
		page := cloudAgentModelPageFor(options.Offset, options.Limit, len(excluded))
		result.Page = page
		result.ExcludedModels = cloudAgentModelExclusionSlice(excluded, page)
		return result
	}
	page := cloudAgentModelPageFor(options.Offset, options.Limit, len(candidates))
	result.Page = page
	result.Models = cloudAgentModelCandidateSlice(candidates, page)
	if len(candidates) == 0 {
		result.Status = "no_match"
	}
	return result
}

func cloudAgentModelPageFor(offset, limit, total int) *cloudAgentModelPage {
	end := offset + limit
	if end > total {
		end = total
	}
	page := &cloudAgentModelPage{Offset: offset, Limit: limit, Total: total, HasMore: end < total}
	if page.HasMore {
		next := end
		page.NextOffset = &next
	}
	return page
}

func cloudAgentModelCandidateSlice(items []cloudAgentModelCandidate, page *cloudAgentModelPage) []cloudAgentModelCandidate {
	start, end := page.Offset, page.Offset+page.Limit
	if start > len(items) {
		start = len(items)
	}
	if end > len(items) {
		end = len(items)
	}
	return append([]cloudAgentModelCandidate{}, items[start:end]...)
}

func cloudAgentModelExclusionSlice(items []cloudAgentModelExclusion, page *cloudAgentModelPage) []cloudAgentModelExclusion {
	start, end := page.Offset, page.Offset+page.Limit
	if start > len(items) {
		start = len(items)
	}
	if end > len(items) {
		end = len(items)
	}
	return append([]cloudAgentModelExclusion{}, items[start:end]...)
}

func cloudAgentModelExcludedSummary(excluded []cloudAgentModelExclusion) []cloudAgentModelExclusionSum {
	counts := map[string]*cloudAgentModelExclusionSum{}
	for _, item := range excluded {
		for _, reason := range item.Reasons {
			key := reason.Kind + "\x00" + reason.Field
			if counts[key] == nil {
				counts[key] = &cloudAgentModelExclusionSum{Kind: reason.Kind, Field: reason.Field}
			}
			counts[key].Count++
		}
	}
	result := make([]cloudAgentModelExclusionSum, 0, len(counts))
	for _, item := range counts {
		result = append(result, *item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Kind != result[j].Kind {
			return result[i].Kind < result[j].Kind
		}
		return result[i].Field < result[j].Field
	})
	return result
}

func cloudAgentModelDisplayName(value string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return trimmed
	}
	return "未命名模型"
}

func cloudAgentModelScalar(value any) agentmodelview.Scalar {
	switch typed := value.(type) {
	case int:
		return agentmodelview.Scalar{Kind: "int", Int: typed}
	case int64:
		return agentmodelview.Scalar{Kind: "int64", Int64: typed}
	case float64:
		return agentmodelview.Scalar{Kind: "float64", Float64: typed}
	case json.Number:
		return agentmodelview.Scalar{Kind: "number", Text: string(typed)}
	case string:
		return agentmodelview.Scalar{Kind: "string", Text: typed}
	case bool:
		return agentmodelview.Scalar{Kind: "bool", Bool: typed}
	default:
		return agentmodelview.Scalar{}
	}
}

func modelSpecInt(value any) (int, bool) { return agentmodelview.SpecInt(cloudAgentModelScalar(value)) }

func modelSpecBool(value any) (bool, bool) {
	return agentmodelview.SpecBool(cloudAgentModelScalar(value))
}

func cloudAgentModelEffectiveSpecs(intent logicalmodel.Intent) map[string]any {
	options := make([]agentmodelview.Option, 0, len(intent.Options))
	for key, value := range intent.Options {
		options = append(options, agentmodelview.Option{Name: key, Value: cloudAgentModelScalar(value)})
	}
	result := map[string]any{}
	for _, option := range agentmodelview.EffectiveSpecs(intent.Capability, options) {
		switch option.Value.Kind {
		case "string":
			result[option.Name] = option.Value.Text
		case "int":
			result[option.Name] = option.Value.Int
		case "bool":
			result[option.Name] = option.Value.Bool
		}
	}
	return result
}

func cloudAgentModelDefaultedFields(effective, requested, known map[string]any) ([]string, error) {
	e, err := json.Marshal(effective)
	if err != nil {
		return nil, err
	}
	q, err := json.Marshal(requested)
	if err != nil {
		return nil, err
	}
	k, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	return agentmodelview.DefaultedFields(e, q, k)
}
func cloudAgentModelQuoteView(quote *logicalmodel.LogicalModelQuote, defaulted []string) (*cloudAgentModelQuote, error) {
	return mediaDecode[*cloudAgentModelQuote](agentmodelview.QuoteView(quote, defaulted))
}
func cloudAgentModelDetails(model providercatalog.PublicChannelModel) (*cloudAgentModelDetail, error) {
	input := struct {
		Capability     string
		CapabilitySpec *generation.CapabilitySpec
		PriceTiers     []providercatalog.PublicChannelModelPriceTier
	}{model.Capability, model.CapabilitySpec, model.PriceTiers}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return mediaDecode[*cloudAgentModelDetail](agentmodelview.Details(raw))
}
func cloudAgentModelExclusionReasonFor(err error) ([]cloudAgentModelExclusionReason, bool, error) {
	var modelErr *kernel.ModelError
	if !errors.As(err, &modelErr) || modelErr == nil {
		return nil, false, nil
	}
	input := agentmodelview.ExclusionInput{Code: string(modelErr.ErrorCode), Message: modelErr.Error()}
	input.Field, _ = modelErr.Details["field"].(string)
	input.FieldMessage, _ = modelErr.Details["message"].(string)
	if issues, ok := modelErr.Details["capabilityIssues"].([]logicalmodel.CapabilityIssue); ok {
		for _, issue := range issues {
			input.Issues = append(input.Issues, agentmodelview.CapabilityIssue{Kind: issue.Kind, Name: issue.Name, Reason: issue.Reason})
		}
	}
	raw, ok := agentmodelview.ExclusionReason(input)
	if !ok {
		return nil, false, nil
	}
	reasons, err := mediaDecode[[]cloudAgentModelExclusionReason](raw, nil)
	return reasons, true, err
}

var cloudAgentRouteLabel = agentmodelview.RouteLabel
