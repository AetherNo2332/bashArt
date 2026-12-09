package modelview

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"yingce/backend/internal/analytics"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

// cloudAgentModelQueryResult 是 model_list 的紧凑公开返回。列表项只承载选择句柄、
// 展示名、公开线路、有效规格与当前报价；渠道编号、模型键、供应商键与原始能力树
// 都不出现在这里。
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

// cloudAgentRouteLabel 只使用管理员明确填写的公开线路名；否则把规范的 CHANNEL_数字
// 显示为「线路 数字」，其他历史 ID 显示中性名。绝不回退供应商模型键或渠道内部名称。
func cloudAgentRouteLabel(channelID, channelLabel string) string {
	if label := strings.TrimSpace(channelLabel); label != "" {
		return label
	}
	if strings.HasPrefix(channelID, "CHANNEL_") {
		digits := strings.TrimPrefix(channelID, "CHANNEL_")
		if digits != "" && isASCIIDigits(digits) {
			return "线路 " + digits
		}
	}
	return "未命名线路"
}

func isASCIIDigits(value string) bool {
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

// cloudAgentModelEffectiveSpecs 把归一后的内部意图投影成公开规格：每个公开字段按
// 生成入口声明的 JSON 类型输出（durationSeconds 为整数、videoGenerateAudio 为布尔、
// 其余为字符串），保证 effectiveSpecs 可以原样复制回生成参数。
func cloudAgentModelEffectiveSpecs(intent logicalmodel.Intent) map[string]any {
	specs := map[string]any{}
	options := intent.Options
	switch intent.Capability {
	case "image":
		copyModelSpecString(specs, options, "size", "size")
		copyModelSpecString(specs, options, "quality", "quality")
		copyModelSpecString(specs, options, "imageResolution", "imageResolution")
		copyModelSpecString(specs, options, "imageParameters", "imageParameters")
	case "video":
		copyModelSpecString(specs, options, "size", "size")
		copyModelSpecString(specs, options, "vquality", "quality")
		if seconds, ok := modelSpecInt(options["videoSeconds"]); ok && seconds > 0 {
			specs["durationSeconds"] = seconds
		}
		if flag, ok := modelSpecBool(options["videoGenerateAudio"]); ok {
			specs["videoGenerateAudio"] = flag
		}
	}
	return specs
}

func copyModelSpecString(target map[string]any, source map[string]any, key, publicKey string) {
	value, exists := source[key]
	if !exists || value == nil {
		return
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return
	}
	target[publicKey] = text
}

func modelSpecInt(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), typed == float64(int(typed))
	case json.Number:
		parsed, err := typed.Int64()
		return int(parsed), err == nil
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return 0, false
	}
}

func modelSpecBool(value any) (bool, bool) {
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return false, false
	}
}

// cloudAgentModelDefaultedFields 返回采用模型默认值的公开字段，按名称排序。
func cloudAgentModelDefaultedFields(effective, requested, known map[string]any) []string {
	defaulted := []string{}
	for key := range effective {
		if _, explicit := requested[key]; explicit {
			continue
		}
		if _, resolved := known[key]; resolved {
			continue
		}
		defaulted = append(defaulted, key)
	}
	sort.Strings(defaulted)
	return defaulted
}

func cloudAgentModelQuoteView(quote *logicalmodel.LogicalModelQuote, defaulted []string) *cloudAgentModelQuote {
	if quote == nil {
		return nil
	}
	basis := "explicit_intent"
	if len(defaulted) > 0 {
		basis = "model_defaults"
	}
	return &cloudAgentModelQuote{
		Status: "available", Basis: basis, Estimated: quote.Estimated, BillingMode: quote.BillingMode,
		Quantity: quote.Quantity, AmountMicrocredits: quote.AmountMicrocredits, ReferenceVideo: quote.ReferenceVideo,
	}
}

// cloudAgentModelDetails 从规范化能力与实际启用价格档投影可提交合同：约束按能力
// 分段（image/video 各自声明 inputs/options/imageSize），可计费组合只列当前启用的档位选择器。
func cloudAgentModelDetails(model publicChannelModel) *cloudAgentModelDetail {
	capability := normalizeCapability(model.Capability)
	detail := &cloudAgentModelDetail{SubmittableFields: cloudAgentModelSubmittableFields(capability), BillableCombinations: []map[string]any{}}
	if capability == "audio" {
		detail.ParameterContract = "not_structured"
		detail.ParameterContractNote = "当前目录未结构化音频可选参数；提交仍按所用协议校验音色、格式与输入约束"
	}
	if spec := model.CapabilitySpec; spec != nil {
		if len(spec.Inputs) > 0 {
			detail.InputConstraints = spec.Inputs
		}
		if len(spec.Options) > 0 {
			options := make(map[string]generation.OptionConstraint, len(spec.Options))
			for name, constraint := range spec.Options {
				options[cloudAgentPublicSpecName(name)] = constraint
			}
			detail.OptionConstraints = options
		}
		if spec.ImageSize != nil {
			detail.ImageSize = spec.ImageSize
		}
		if len(spec.ImageParameters) > 0 {
			detail.ImageParameters = spec.ImageParameters
		}
	}
	for _, tier := range model.PriceTiers {
		if tier.BillingMode == "" || len(detail.BillableCombinations) >= 20 {
			continue
		}
		combination := map[string]any{"billingMode": tier.BillingMode}
		if len(tier.Selector) > 0 {
			selector := make(map[string]string, len(tier.Selector))
			for name, value := range tier.Selector {
				selector[cloudAgentPublicSpecName(name)] = value
			}
			combination["selector"] = selector
		}
		if tier.Resolution != "" {
			combination["resolution"] = tier.Resolution
		}
		if tier.VideoSeconds > 0 {
			combination["durationSeconds"] = tier.VideoSeconds
		}
		detail.BillableCombinations = append(detail.BillableCombinations, combination)
	}
	return detail
}
func cloudAgentModelSubmittableFields(capability string) []string {
	switch capability {
	case "image":
		return []string{"size", "quality", "imageResolution", "imageParameters"}
	case "video":
		return []string{"size", "quality", "durationSeconds", "videoGenerateAudio"}
	default:
		return []string{"prompt"}
	}
}

func cloudAgentModelConstraintMap(value any) map[string]any {
	constraints, ok := value.(map[string]any)
	if !ok || len(constraints) == 0 {
		return nil
	}
	copied := make(map[string]any, len(constraints))
	for key, item := range constraints {
		copied[key] = item
	}
	return copied
}

// cloudAgentModelExclusionReasonFor 把候选准入失败归类成淘汰原因；未知基础设施
// 错误返回 ok=false，由调用方按真实工具错误上报，不能伪装成「没有匹配」。

func cloudAgentExclusionKind(issueKind string) string {
	switch issueKind {
	case "input":
		return "input"
	case "capability":
		return "input"
	default:
		return "option"
	}
}

// cloudAgentPublicSpecName 把内部路由键映射为可提交的公开规格名。
func cloudAgentPublicSpecName(name string) string {
	switch name {
	case "videoSeconds":
		return "durationSeconds"
	case "vquality":
		return "quality"
	default:
		return name
	}
}

type publicChannelModel struct {
	Capability     string
	CapabilitySpec *generation.CapabilitySpec
	PriceTiers     []struct {
		BillingMode  string
		Selector     map[string]string
		Resolution   string
		VideoSeconds int
	}
}

func normalizeCapability(value string) string { return analytics.NormalizeCapability(value) }
func RouteLabel(channelID, channelLabel string) string {
	return cloudAgentRouteLabel(channelID, channelLabel)
}

// Scalar preserves the concrete source category without a JSON numeric coercion.
type Scalar struct {
	Kind    string
	Int     int
	Int64   int64
	Float64 float64
	Text    string
	Bool    bool
}

func (s Scalar) value() any {
	switch s.Kind {
	case "int":
		return s.Int
	case "int64":
		return s.Int64
	case "float64":
		return s.Float64
	case "number":
		return json.Number(s.Text)
	case "string":
		return s.Text
	case "bool":
		return s.Bool
	default:
		return nil
	}
}

type Option struct {
	Name  string
	Value Scalar
}

func EffectiveSpecs(capability string, options []Option) []Option {
	fields := make(map[string]any, len(options))
	for _, option := range options {
		fields[option.Name] = option.Value.value()
	}
	specs := cloudAgentModelEffectiveSpecs(logicalmodel.Intent{Capability: capability, Options: fields})
	result := make([]Option, 0, len(specs))
	for key, value := range specs {
		scalar := Scalar{}
		switch typed := value.(type) {
		case string:
			scalar = Scalar{Kind: "string", Text: typed}
		case int:
			scalar = Scalar{Kind: "int", Int: typed}
		case bool:
			scalar = Scalar{Kind: "bool", Bool: typed}
		}
		result = append(result, Option{Name: key, Value: scalar})
	}
	return result
}
func DefaultedFields(effective, requested, known json.RawMessage) ([]string, error) {
	var a, b, c map[string]any
	for _, item := range []struct {
		raw    json.RawMessage
		target *map[string]any
	}{{effective, &a}, {requested, &b}, {known, &c}} {
		if err := json.Unmarshal(item.raw, item.target); err != nil {
			return nil, err
		}
	}
	return cloudAgentModelDefaultedFields(a, b, c), nil
}
func QuoteView(quote *logicalmodel.LogicalModelQuote, defaulted []string) (json.RawMessage, error) {
	return json.Marshal(cloudAgentModelQuoteView(quote, defaulted))
}
func Details(raw json.RawMessage) (json.RawMessage, error) {
	var catalog publicChannelModel
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return nil, err
	}
	return json.Marshal(cloudAgentModelDetails(catalog))
}
func SpecInt(value Scalar) (int, bool)   { return modelSpecInt(value.value()) }
func SpecBool(value Scalar) (bool, bool) { return modelSpecBool(value.value()) }
func SubmittableFields(capability string) []string {
	return cloudAgentModelSubmittableFields(capability)
}
func PublicSpecName(name string) string { return cloudAgentPublicSpecName(name) }

type CapabilityIssue struct {
	Kind   string
	Name   string
	Reason string
}
type ExclusionInput struct {
	Code         string
	Message      string
	Field        string
	FieldMessage string
	Issues       []CapabilityIssue
}

func ExclusionReason(input ExclusionInput) (json.RawMessage, bool) {
	var reasons []cloudAgentModelExclusionReason
	switch input.Code {
	case "model_price_not_configured", "model_route_unavailable":
		reasons = []cloudAgentModelExclusionReason{{Kind: "pricing_tier", Message: input.Message}}
	case "invalid_model_selection", "model_catalog_mismatch":
		reasons = []cloudAgentModelExclusionReason{{Kind: "input", Message: input.Message}}
	case "model_capability_not_supported":
		if input.Field != "" {
			message := input.FieldMessage
			if message == "" {
				message = input.Message
			}
			reasons = []cloudAgentModelExclusionReason{{Kind: "option", Field: input.Field, Message: message}}
		} else {
			for _, issue := range input.Issues {
				reasons = append(reasons, cloudAgentModelExclusionReason{Kind: cloudAgentExclusionKind(issue.Kind), Field: issue.Name, Message: issue.Reason})
			}
			if len(reasons) == 0 {
				reasons = []cloudAgentModelExclusionReason{{Kind: "option", Message: input.Message}}
			}
		}
	default:
		return nil, false
	}
	raw, err := json.Marshal(reasons)
	return raw, err == nil
}
