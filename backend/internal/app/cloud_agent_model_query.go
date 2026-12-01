package app

import (
	"fmt"
	"sort"
	"strings"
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
	model     PublicChannelModel
}

func cloudAgentModelListDescription() string {
	return cloudAgentToolText("model_list") + " 先传 mode 与本次真实输入（referenceNodeIds 或 storyboardNodeId+行），可同时给 size/quality/imageResolution/imageParameters/durationSeconds/videoGenerateAudio；返回的 effectiveSpecs 可按同名参数提交。view=candidates 分页看可计费候选，excluded 看未命中原因，details 用 detailSelectionIds 展开最多 10 项。"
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

func (s *Service) cloudAgentModelQuery(userID string, intent ModelRequestIntent, requested map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	return s.cloudAgentModelQueryWithKnown(userID, intent, requested, nil, options)
}

// cloudAgentModelQueryWithKnown 的 known 是服务端从画布事实解析出的已知规格（如分镜行时长），
// 它既不是模型默认值，也不是调用方显式入参，只用于默认字段与来源判定。
func (s *Service) cloudAgentModelQueryWithKnown(userID string, intent ModelRequestIntent, requested, known map[string]any, options cloudAgentModelQueryOptions) (*cloudAgentModelQueryResult, error) {
	access, err := s.userGroupAccess(userID)
	if err != nil {
		return nil, err
	}
	catalog, err := s.ModelCatalog(access, nil)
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

func cloudAgentCatalogEntries(catalog *ModelCatalogResponse) []cloudAgentCatalogEntry {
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

func (s *Service) cloudAgentModelEvaluateCatalog(userID string, entries []cloudAgentCatalogEntry, intent ModelRequestIntent, requested, known map[string]any) ([]cloudAgentModelCandidate, []cloudAgentModelExclusion, error) {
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

func (s *Service) cloudAgentModelEvaluateEntry(userID string, entry cloudAgentCatalogEntry, intent ModelRequestIntent, requested, known map[string]any, withDetails bool) (*cloudAgentModelCandidate, *cloudAgentModelExclusion, error) {
	routeLabel := cloudAgentRouteLabel(entry.channelID, entry.model.ExplicitChannelLabel)
	displayName := cloudAgentModelDisplayName(entry.model.DisplayName)
	if normalizeCapability(entry.model.Capability) != normalizeCapability(intent.Capability) {
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: []cloudAgentModelExclusionReason{{Kind: "input", Field: "mode", Message: "该线路不支持当前生成模式"}}}, nil
	}
	if !entry.model.Available {
		return nil, &cloudAgentModelExclusion{DisplayName: displayName, RouteLabel: routeLabel, Reasons: []cloudAgentModelExclusionReason{{Kind: "pricing_tier", Message: "未配置有效的启用价格档"}}}, nil
	}
	prepared, err := s.prepareChannelModelQuote(userID, ChannelModelQuoteRequest{ChannelID: entry.channelID, ModelKey: entry.model.ModelKey, Intent: intent})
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
		Capability: normalizeCapability(entry.model.Capability), Tags: entry.model.Tags, Description: entry.model.Description,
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
func (s *Service) cloudAgentModelDetailsResult(userID string, entries []cloudAgentCatalogEntry, intent ModelRequestIntent, requested, known map[string]any, detailIDs []string) (*cloudAgentModelQueryResult, error) {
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

func cloudAgentModelResult(intent ModelRequestIntent, requested map[string]any, candidates []cloudAgentModelCandidate, excluded []cloudAgentModelExclusion, options cloudAgentModelQueryOptions) *cloudAgentModelQueryResult {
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
