package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strings"
	agentmodelview "yingce/backend/internal/agent/modelview"
	agentvision "yingce/backend/internal/agent/vision"
	"yingce/backend/internal/analytics"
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

type cloudAgentCatalogEntry struct {
	channelID string
	model     providercatalog.PublicChannelModel
}

func cloudAgentModelListDescription() string {
	return cloudAgentToolText("model_list")
}

func cloudAgentModelListSchema() map[string]any {
	str := cloudAgentToolStringSchema
	return map[string]any{
		"mode":               map[string]any{"type": "string", "enum": cloudAgentGenerationModeNames()},
		"referenceNodeIds":   map[string]any{"type": "array", "maxItems": 16, "items": str(cloudAgentToolText("parameter_045"))},
		"storyboardNodeId":   str("分镜表节点 ID；与 storyboardRowId 或 storyboardRowIds 同时传入，输入与时长从行读取"),
		"storyboardRowId":    str("单个分镜行 ID"),
		"storyboardRowIds":   map[string]any{"type": "array", "minItems": 1, "maxItems": 100, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1}},
		"size":               str("画幅或比例，与 generate_media 同名；视频必填，图片可选"),
		"quality":            str("生成质量档位；视频表示输出分辨率"),
		"imageResolution":    str("图片分辨率档位，与模型目录一致"),
		"imageParameters":    str("自定义图片参数 JSON 字符串，与 generate_media 相同口径"),
		"durationSeconds":    map[string]any{"type": "integer", "minimum": 0, "maximum": 60},
		"videoGenerateAudio": map[string]any{"type": "boolean"},
		"view":               map[string]any{"type": "string", "enum": []string{"candidates", "excluded", "details"}, "description": "默认 candidates"},
		"offset":             map[string]any{"type": "integer", "minimum": 0},
		"limit":              map[string]any{"type": "integer", "minimum": 1, "maximum": cloudAgentModelQueryMaxLimit},
		"detailSelectionIds": map[string]any{"type": "array", "minItems": 1, "maxItems": cloudAgentModelQueryMaxDetails, "uniqueItems": true, "items": str("model_list 返回的 selectionId")},
	}
}

func (s *Service) cloudAgentModelQuery(userID string, intent logicalmodel.Intent, requested map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	return s.cloudAgentModelQueryWithKnown(userID, intent, requested, nil, options)
}

// cloudAgentModelQueryWithKnown 的 known 是服务端从画布事实解析出的已知规格（如分镜行时长），
// 它既不是模型默认值，也不是调用方显式入参，只用于默认字段与来源判定。
func (s *Service) cloudAgentModelQueryWithKnown(userID string, intent logicalmodel.Intent, requested, known map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	access, err := s.ModelUserAccess(userID)
	if err != nil {
		return nil, err
	}
	catalog, err := agentModelCatalog(s, access)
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

func (s *Service) cloudAgentModelEvaluateCatalog(userID string, entries []cloudAgentCatalogEntry, intent logicalmodel.Intent, requested, known map[string]any) ([]cloudAgentModelCandidate, []cloudAgentModelExclusion, error) {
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

func (s *Service) cloudAgentModelEvaluateEntry(userID string, entry cloudAgentCatalogEntry, intent logicalmodel.Intent, requested, known map[string]any, withDetails bool) (*cloudAgentModelCandidate, *cloudAgentModelExclusion, error) {
	routeLabel := cloudAgentRouteLabel(entry.channelID, entry.model.ExplicitChannelLabel)
	displayName := cloudAgentModelDisplayName(entry.model.DisplayName)
	if analytics.NormalizeCapability(entry.model.Capability) != analytics.NormalizeCapability(intent.Capability) {
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: []cloudAgentModelExclusionReason{{Kind: "input", Field: "mode", Message: "该线路不支持当前生成模式"}}}, nil
	}
	if !entry.model.Available {
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: []cloudAgentModelExclusionReason{{Kind: "pricing_tier", Message: "未配置有效的启用价格档"}}}, nil
	}
	prepared, err := s.ModelRuntime.PrepareChannelModelQuote(userID, logicalmodel.ChannelModelQuoteRequest{ChannelID: entry.channelID, ModelKey: entry.model.ModelKey, Intent: intent})
	if err != nil {
		reasons, classified := cloudAgentModelExclusionReasonFor(err)
		if !classified {
			return nil, nil, err
		}
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: reasons}, nil
	}
	effective := cloudAgentModelEffectiveSpecs(prepared.Intent)
	selectionID, err := s.issueCloudAgentSelectionID(userID, cloudAgentSelection{ChannelModelID: entry.model.ID})
	if err != nil {
		return nil, nil, err
	}
	candidate := &cloudAgentModelCandidate{
		SelectionID: selectionID, DisplayName: displayName, RouteLabel: routeLabel,
		Capability: analytics.NormalizeCapability(entry.model.Capability), Tags: entry.model.Tags, Description: entry.model.Description,
		EffectiveSpecs: effective, DefaultedFields: cloudAgentModelDefaultedFields(effective, requested, known),
		Quote: cloudAgentModelQuoteView(prepared.Quote, cloudAgentModelDefaultedFields(effective, requested, known)),
	}
	if withDetails {
		candidate.Details = cloudAgentModelDetails(entry.model)
	}
	return candidate, nil, nil
}

// cloudAgentModelDetailsResult 按句柄展开详情：句柄必须属于本用户、当前仍可解析，
// 且详情只展开该记录当前的有效报价，不用历史查询结果代替。
func (s *Service) cloudAgentModelDetailsResult(userID string, entries []cloudAgentCatalogEntry, intent logicalmodel.Intent, requested, known map[string]any, detailIDs []string) (*cloudAgentModelQueryResult, error) {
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

// cloudAgentModelExcludedSummary 按原因种类与字段汇总数量；字段为空的按种类合并。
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

// cloudAgentModelDisplayName 只做中性展示补齐：空展示名不暴露模型键或供应商名。
func cloudAgentModelDisplayName(value string) string {
	if trimmed := strings.TrimSpace(value); trimmed != "" {
		return trimmed
	}
	return "未命名模型"
}

// cloudAgentGroupQuote 把同一意图组的单行报价换算成行级合计；只有该组所有行都成功
// 解析并核价时才给出完整组价，逐行金额仍以单行为准，estimated 原样保留。
func cloudAgentGroupQuote(catalog *cloudAgentModelQueryResult, rowCount int) map[string]any {
	if catalog == nil || rowCount <= 0 || len(catalog.Models) == 0 {
		return nil
	}
	quotes := []map[string]any{}
	complete := true
	for _, model := range catalog.Models {
		if model.Quote == nil || model.Quote.Status != "available" {
			complete = false
			continue
		}
		quotes = append(quotes, map[string]any{
			"selectionId": model.SelectionID, "rowCount": rowCount,
			"amountMicrocredits": model.Quote.AmountMicrocredits * int64(rowCount), "estimated": model.Quote.Estimated,
		})
	}
	if len(quotes) == 0 {
		return nil
	}
	return map[string]any{"rowCount": rowCount, "complete": complete, "quotes": quotes}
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

var cloudAgentRouteLabel = agentmodelview.RouteLabel

var cloudAgentModelSubmittableFields = agentmodelview.SubmittableFields

var cloudAgentPublicSpecName = agentmodelview.PublicSpecName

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

func cloudAgentModelDefaultedFields(effective, requested, known map[string]any) []string {
	return mediaDecodeDefaulted(agentmodelview.DefaultedFields(mediaJSON(effective), mediaJSON(requested), mediaJSON(known)))
}

func mediaDecodeDefaulted(value []string, err error) []string {
	if err != nil {
		panic(err)
	}
	return value
}

func cloudAgentModelQuoteView(quote *logicalmodel.LogicalModelQuote, defaulted []string) *cloudAgentModelQuote {
	return mediaDecode[*cloudAgentModelQuote](agentmodelview.QuoteView(quote, defaulted))
}

func cloudAgentModelDetails(model providercatalog.PublicChannelModel) *cloudAgentModelDetail {
	input := struct {
		Capability     string
		CapabilitySpec *generation.CapabilitySpec
		PriceTiers     []providercatalog.PublicChannelModelPriceTier
	}{model.Capability, model.CapabilitySpec, model.PriceTiers}
	return mediaDecode[*cloudAgentModelDetail](agentmodelview.Details(mediaJSON(input)))
}

func cloudAgentModelExclusionReasonFor(err error) ([]cloudAgentModelExclusionReason, bool) {
	var modelErr *kernel.ModelError
	if !errors.As(err, &modelErr) || modelErr == nil {
		return nil, false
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
		return nil, false
	}
	return mediaDecode[[]cloudAgentModelExclusionReason](raw, nil), true
}

// Keep canonical fields and original part values in app; only explicit patches cross back.
func projectCloudAgentVisionRequest(canonical canonicalAgentRequest, budget cloudAgentVisionBatchBudget, delivered ...map[string]string) (canonicalAgentRequest, []cloudAgentImageInspection) {
	projection, batch, err := agentvision.Project(cloudAgentVisionProjectionFacts(canonical.Messages), agentvision.Budget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, delivered...)
	images := mediaDecode[[]cloudAgentImageInspection](batch, err)
	canonical.Messages = append([]map[string]any(nil), canonical.Messages...)
	for i, message := range canonical.Messages {
		if parts, ok := message["content"].([]any); ok {
			copied := maps.Clone(message)
			copied["content"] = append(make([]any, 0, len(parts)), parts...)
			canonical.Messages[i] = copied
		}
	}
	for _, replacement := range projection.Replacements {
		parts := canonical.Messages[replacement.MessageIndex]["content"].([]any)
		parts[replacement.PartIndex] = mediaDecode[map[string]any](replacement.Content, nil)
	}
	if projection.AppendMessage != nil {
		canonical.Messages = append(canonical.Messages, mediaDecode[map[string]any](projection.AppendMessage, nil))
	}
	return canonical, images
}

func cloudAgentVisionProjectionFacts(messages []map[string]any) []agentvision.Message {
	facts := make([]agentvision.Message, len(messages))
	for i, message := range messages {
		facts[i] = agentvision.Message{Role: stringValue(message["role"]), Content: stringValue(message["content"])}
		parts, _ := message["content"].([]any)
		for index, raw := range parts {
			part, _ := raw.(map[string]any)
			if stringValue(part["type"]) != "image_url" {
				continue
			}
			caption := ""
			if index > 0 {
				previous, _ := parts[index-1].(map[string]any)
				caption = stringValue(previous["text"])
			}
			image, _ := part["image_url"].(map[string]any)
			receipt := agentvision.PendingReceipt(caption)
			decoded := mediaDecode[map[string]any](receipt, nil)
			facts[i].Parts = append(facts[i].Parts, agentvision.Part{Index: index, Kind: "image_url", URL: stringValue(image["url"]), Caption: caption, Receipt: receipt, Stats: cloudAgentVisionStats(decoded)})
		}
	}
	return facts
}

func cloudAgentMediaCapabilityArgumentError(err error) error {
	if err == nil {
		return nil
	}
	var argumentErr *generation.CapabilityArgumentError
	if errors.As(err, &argumentErr) && argumentErr != nil && argumentErr.Field != "" {
		return cloudAgentFieldError(argumentErr.Field, argumentErr.Issue, argumentErr.Error())
	}
	var modelErr *kernel.ModelError
	if errors.As(err, &modelErr) && modelErr != nil {
		field, _ := modelErr.Details["field"].(string)
		issue, _ := modelErr.Details["issue"].(string)
		if field != "" && issue != "" {
			message, _ := modelErr.Details["message"].(string)
			if message == "" {
				message = modelErr.Error()
			}
			return cloudAgentFieldError(field, issue, message+"；请按本回合 model_list 返回的能力参数修正后重试")
		}
	}
	return nil
}
