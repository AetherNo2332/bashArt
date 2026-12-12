package logicalmodel

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/billing"
	cp "yingce/backend/internal/creationplatform"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type VideoTokenEstimate = billing.VideoTokenEstimate
type ReferenceVideoUsage = billing.ReferenceVideoUsage

type QuoteEstimate struct {
	InputTokens     int64
	OutputTokens    int64
	Video           *VideoTokenEstimate
	ReferenceVideos ReferenceVideoUsage
	Err             error
}

type LogicalModelQuote struct {
	LogicalModelID     string               `json:"logicalModelId"`
	BillingMode        string               `json:"billingMode"`
	Quantity           int64                `json:"quantity"`
	AmountMicrocredits int64                `json:"amountMicrocredits"`
	Estimated          bool                 `json:"estimated"`
	VideoTokenEstimate *VideoTokenEstimate  `json:"videoTokenEstimate,omitempty"`
	ReferenceVideo     *QuoteReferenceVideo `json:"referenceVideo,omitempty"`
}

type ChannelModelQuoteRequest struct {
	ChannelID string `json:"channelId"`
	ModelKey  string `json:"modelKey"`
	Intent    Intent `json:"intent"`
}

type QuoteReferenceVideo struct {
	Count            int     `json:"count"`
	Billed           bool    `json:"billed"`
	GeneratedSeconds int64   `json:"generatedSeconds"`
	ReferenceSeconds float64 `json:"referenceSeconds"`
	BilledSeconds    int64   `json:"billedSeconds"`
	Estimated        bool    `json:"estimated"`
}

const maxQuoteReferenceVideoMillis int64 = 3_600_000

func ValidateQuoteIntent(intent Intent) error {
	if intent.Capability != "text" && intent.Capability != "image" && intent.Capability != "video" && intent.Capability != "audio" {
		return kernel.BadAuthRequest("报价请求缺少有效的模型能力类型")
	}
	for _, count := range intent.Inputs {
		if count < 0 || count > 128 {
			return kernel.BadAuthRequest("报价参考素材数量必须为 0 到 128 的整数")
		}
	}
	durations := intent.ReferenceVideoDurationsMs
	if len(durations) == 0 {
		return nil
	}
	if len(durations) != intent.Inputs["video"] {
		return kernel.BadAuthRequest("参考视频时长数量必须与参考视频数量一致")
	}
	for _, duration := range durations {
		if duration <= 0 || duration > maxQuoteReferenceVideoMillis {
			return kernel.BadAuthRequest("参考视频时长必须为 1 毫秒到 1 小时之间的整数")
		}
	}
	return nil
}

// BillingAmount applies the same fixed/second/token rules to quote and
// reservation calculations without creating or mutating an order.
func BillingAmount(item *model.LogicalModel, channelModel *model.ChannelModel, capability string, quantity int64, estimate QuoteEstimate, groupBPS int64) (int64, int64, error) {
	if item == nil {
		return 0, 0, kernel.BadAuthRequest("当前模型计费方式暂不支持")
	}
	amount, err := billingAmountForMode(item, channelModel, capability, &quantity, estimate, groupBPS)
	if err != nil {
		return 0, 0, err
	}
	if amount < 0 {
		return 0, 0, kernel.BadAuthRequest("当前模型尚未配置有效的用户价格")
	}
	return amount, quantity, nil
}

func billingAmountForMode(item *model.LogicalModel, channelModel *model.ChannelModel, capability string, quantity *int64, estimate QuoteEstimate, groupBPS int64) (int64, error) {
	switch item.BillingMode {
	case "fixed_request":
		*quantity = 1
		return CreditAmount(item.UnitPriceMicrocredits, *quantity, groupBPS)
	case "per_second":
		if (capability != "video" && capability != "audio") || *quantity <= 0 {
			return 0, kernel.BadAuthRequest("当前模型按时长计费，但请求未提供有效时长")
		}
		return CreditAmount(item.UnitPriceMicrocredits, *quantity, groupBPS)
	case "token":
		return tokenBillingAmount(item, channelModel, capability, quantity, estimate, groupBPS)
	default:
		return 0, kernel.BadAuthRequest("当前模型计费方式暂不支持")
	}
}

func tokenBillingAmount(item *model.LogicalModel, channelModel *model.ChannelModel, capability string, quantity *int64, estimate QuoteEstimate, groupBPS int64) (int64, error) {
	if channelModel == nil || channelModel.Capability != capability || !SupportsTokenBilling(capability, channelModel.Protocol) {
		return 0, kernel.BadAuthRequest("当前供应线路不支持前台模型的 Token 计费方式")
	}
	if capability == "video" && (item.InputPriceMicrocredits != 0 || item.CachedPriceMicrocredits != 0 || item.CacheWritePriceMicrocredits != 0) {
		return 0, kernel.BadAuthRequest("视频 Token 仅按视频用量定价，请将输入与缓存价格设为 0")
	}
	tokenPricing := &model.ChannelModel{
		InputTokenPriceMicrocredits:      item.InputPriceMicrocredits,
		OutputTokenPriceMicrocredits:     item.OutputPriceMicrocredits,
		CachedTokenPriceMicrocredits:     item.CachedPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: item.CacheWritePriceMicrocredits,
	}
	amount, err := TokenEstimateAmount(tokenPricing, estimate, groupBPS)
	*quantity = estimate.InputTokens + estimate.OutputTokens
	return amount, err
}

func CreditAmount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	if unitPrice < 0 || quantity <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("积分计费参数无效")
	}
	if unitPrice > (math.MaxInt64)/quantity {
		return 0, errors.New("积分计费金额溢出")
	}
	base := unitPrice * quantity
	if base > ((math.MaxInt64)-9_999)/multiplierBPS {
		return 0, errors.New("积分计费金额溢出")
	}
	amount := (base*multiplierBPS + 9_999) / 10_000
	if amount < 0 {
		return 0, fmt.Errorf("积分计费金额无效：%d", amount)
	}
	return amount, nil
}

func TokenEstimateAmount(item *model.ChannelModel, estimate QuoteEstimate, multiplierBPS int64) (int64, error) {
	if estimate.Err != nil {
		return 0, estimate.Err
	}
	if item == nil || estimate.InputTokens < 0 || estimate.OutputTokens <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("Token 计费参数无效")
	}
	amount, err := kernel.TokenBillingAmount(multiplierBPS,
		kernel.TokenBillingTerm{Tokens: estimate.InputTokens, PriceMicrocredits: max(item.InputTokenPriceMicrocredits, item.CacheWriteTokenPriceMicrocredits)},
		kernel.TokenBillingTerm{Tokens: estimate.OutputTokens, PriceMicrocredits: item.OutputTokenPriceMicrocredits},
	)
	if errors.Is(err, kernel.ErrTokenBillingOverflow) {
		return 0, errors.New("Token 计费金额溢出")
	}
	if err != nil {
		return 0, errors.New("Token 计费参数无效")
	}
	return amount, nil
}

func BuildQuoteReferenceVideo(order *model.BillingOrder, estimate QuoteEstimate) *QuoteReferenceVideo {
	if order == nil {
		return nil
	}
	references := estimate.ReferenceVideos
	if order.Capability != "video" || references.Count == 0 || (order.BillingMode != "per_second" && order.BillingMode != "token") {
		return nil
	}
	detail := &QuoteReferenceVideo{
		Count:            references.Count,
		Billed:           order.ReferenceVideoBilled,
		ReferenceSeconds: float64(order.ReferenceVideoMillis) / 1000,
	}
	switch order.BillingMode {
	case "per_second":
		populatePerSecondReference(detail, order, estimate)
	case "token":
		populateTokenReference(detail, order, estimate)
	}
	return detail
}

func populatePerSecondReference(detail *QuoteReferenceVideo, order *model.BillingOrder, estimate QuoteEstimate) {
	if order.ReferenceVideoBilled {
		detail.BilledSeconds = (order.ReferenceVideoMillis + 999) / 1000
		detail.Estimated = estimate.ReferenceVideos.Measure == nil && !estimate.ReferenceVideos.RecordedKnown
	}
	detail.GeneratedSeconds = order.Quantity - detail.BilledSeconds
}

func populateTokenReference(detail *QuoteReferenceVideo, order *model.BillingOrder, estimate QuoteEstimate) {
	if estimate.Video == nil {
		return
	}
	detail.GeneratedSeconds = estimate.Video.OutputSeconds
	if order.ReferenceVideoBilled {
		detail.ReferenceSeconds = estimate.Video.ReferenceSeconds
		detail.Estimated = estimate.Video.ReferenceDurationEstimated
	}
}

func QuoteFromOrder(logicalModelID string, order *model.BillingOrder, estimate QuoteEstimate) *LogicalModelQuote {
	if order == nil {
		return nil
	}
	quote := &LogicalModelQuote{
		LogicalModelID:     logicalModelID,
		BillingMode:        order.BillingMode,
		Quantity:           order.Quantity,
		AmountMicrocredits: order.AmountMicrocredits,
		Estimated:          order.BillingMode == "token",
	}
	if order.BillingMode == "token" && order.Capability == "video" {
		quote.VideoTokenEstimate = estimate.Video
		if !order.ReferenceVideoBilled {
			quote.VideoTokenEstimate = billing.TokenEstimateWithoutReferences(estimate.Video)
		}
	}
	quote.ReferenceVideo = BuildQuoteReferenceVideo(order, estimate)
	if quote.ReferenceVideo != nil && quote.ReferenceVideo.Estimated {
		quote.Estimated = true
	}
	return quote
}

func QuoteInput(intent Intent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		config[key] = value
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	for kind, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if count := intent.Inputs[kind]; count > 0 {
			input[key] = quoteReferences(kind, count, intent.ReferenceVideoDurationsMs)
		}
	}
	return input
}

func quoteReferences(kind string, count int, durations []int64) []any {
	references := make([]any, count)
	if kind != "video" || len(durations) != count {
		return references
	}
	for index, duration := range durations {
		references[index] = map[string]any{"durationMs": duration}
	}
	return references
}

func InputConfigValue(input map[string]any, key string) any {
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return nil
	}
	return config[key]
}

func SyncResolvedCapabilityOptions(input map[string]any) {
	config, _ := input["config"].(map[string]any)
	options, _ := input["capabilityOptions"].(map[string]any)
	if config == nil || options == nil {
		return
	}
	for _, key := range []string{"size", "quality", "imageResolution", "vquality", "videoSeconds", "videoGenerateAudio"} {
		if value, exists := config[key]; exists {
			options[key] = value
		}
	}
}

func RequestedBillingQuantity(capability string, config map[string]any) int64 {
	if capability == "audio" {
		if config == nil {
			return 1
		}
		value, present := config["audioSeconds"]
		if !present || strings.TrimSpace(fmt.Sprint(value)) == "" {
			return 1
		}
		return billingQuantity(capability, value)
	}
	if config == nil {
		return billingQuantity(capability, nil)
	}
	return billingQuantity(capability, config["videoSeconds"])
}

func billingQuantity(capability string, value any) int64 {
	if capability != "video" && capability != "audio" {
		return 1
	}
	quantity, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	if err != nil || quantity <= 0 {
		return 0
	}
	return quantity
}

func SupportsTokenBilling(capability string, _ model.ChannelInterfaceType) bool {
	return capability == "text" || capability == "video"
}

func HasActivePriceTier(channelModel model.ChannelModel) bool {
	for _, tier := range channelModel.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			return true
		}
	}
	return false
}

func PriceTierForIntent(channelModel model.ChannelModel, intent Intent, specs ...CapabilitySpec) *model.ChannelModelPriceTier {
	selector := SKUSelectorForIntent(intent)
	parameters := ImagePriceParametersForChannel(channelModel, specs...)
	if parameters != nil {
		selector = ImagePriceSelectorForParameters(parameters, intent)
	}
	bestScore := -1
	var best *model.ChannelModelPriceTier
	for index := range channelModel.PriceTiers {
		tier := &channelModel.PriceTiers[index]
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		tierSelector := SKUSelectorForTier(*tier)
		if parameters != nil {
			tierSelector = model.DecodeSKUSelector(tier.SelectorJSON)
			if ValidateImageParameterPriceSelector(parameters, tierSelector) != nil {
				continue
			}
		}
		matched, score := MatchSKUSelector(tierSelector, selector)
		if matched && score > bestScore {
			best, bestScore = tier, score
		}
	}
	return best
}

func HasCompatiblePriceTier(channelModel model.ChannelModel, intent Intent, specs ...CapabilitySpec) bool {
	requested := SKUSelectorForIntent(intent)
	parameters := ImagePriceParametersForChannel(channelModel, specs...)
	if parameters != nil {
		requested = ImagePriceSelectorForParameters(parameters, intent)
	}
	for _, tier := range channelModel.PriceTiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		selector := SKUSelectorForTier(tier)
		if parameters != nil {
			selector = model.DecodeSKUSelector(tier.SelectorJSON)
			if ValidateImageParameterPriceSelector(parameters, selector) != nil {
				continue
			}
		}
		if selectorCompatible(selector, requested) {
			return true
		}
	}
	return false
}

func selectorCompatible(tier map[string]string, requested map[string]string) bool {
	for key, expected := range tier {
		expected = strings.TrimSpace(expected)
		if expected == "" || expected == "*" {
			continue
		}
		if actual, provided := requested[key]; provided && actual != expected {
			return false
		}
	}
	return true
}

func SKUSelectorForIntent(intent Intent) map[string]string {
	selector := map[string]string{}
	if operation := strings.ToLower(strings.TrimSpace(intent.Operation)); operation != "" {
		selector["operation"] = operation
	}
	switch generation.NormalizeCapability(intent.Capability) {
	case "video":
		addVideoIntentSelector(selector, intent)
	case "image":
		addImageIntentSelector(selector, intent)
	}
	return selector
}

func addVideoIntentSelector(selector map[string]string, intent Intent) {
	if selector["operation"] != generation.VideoProcessingOperationEnhance {
		if intent.Inputs["video"] > 0 {
			selector["operation"] = "video_to_video"
		} else if intent.Inputs["image"] > 0 {
			selector["operation"] = "image_to_video"
		}
	}
	if count := intent.Inputs["image"]; count > 0 {
		selector["imageCount"] = strconv.Itoa(count)
	}
	if value := NormalizeTierResolution(fmt.Sprint(intent.Options["vquality"])); value != "*" {
		selector["vquality"] = value
	}
	if seconds, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(intent.Options["videoSeconds"]))); err == nil && seconds > 0 {
		selector["videoSeconds"] = strconv.Itoa(seconds)
	}
	if audio := generation.NormalizedScalar(intent.Options["videoGenerateAudio"]); audio == "true" || audio == "false" {
		selector["videoGenerateAudio"] = audio
	}
	if band := generation.NormalizedScalar(intent.Options["fpsBand"]); band == "le30" || band == "le60" || band == "le120" {
		selector["fpsBand"] = band
	}
}

func addImageIntentSelector(selector map[string]string, intent Intent) {
	for name, value := range intent.Options {
		if value != nil {
			selector[name] = fmt.Sprint(value)
		}
	}
	selector["operation"] = cp.DeriveImageOperation(intent.Inputs["image"])
	rawQuality, _ := intent.Options["quality"].(string)
	rawSize, _ := intent.Options["size"].(string)
	quality := normalizeImagePriceQuality(rawQuality, "")
	if quality != "" {
		selector["quality"] = quality
		if isImageResolutionTier(quality) {
			selector["resolution"] = quality
		}
	}
	if resolution := imageResolutionFromSize(rawSize); resolution != "" {
		selector["resolution"] = resolution
		if quality == "" || quality == "auto" || quality == "any" {
			selector["quality"] = resolution
		}
	}
	if quality := selector["quality"]; quality == "auto" || quality == "any" {
		delete(selector, "quality")
	}
	if value := strings.ToLower(strings.TrimSpace(rawSize)); value != "" && value != "auto" && value != "any" {
		selector["size"] = value
	}
}

var seedream15kSizes = map[string]struct{}{
	"1536x1536": {}, "2048x1152": {}, "1152x2048": {}, "1792x1344": {},
	"1344x1792": {}, "1872x1248": {}, "1248x1872": {}, "2352x1008": {},
}

func imageResolutionTierForSize(width int64, height int64) string {
	if _, found := seedream15kSizes[fmt.Sprintf("%dx%d", width, height)]; found {
		return "1.5k"
	}
	pixels := width * height
	switch {
	case pixels <= 2_000_000:
		return "1k"
	case pixels <= 5_000_000:
		return "2k"
	case pixels <= 8_294_400:
		return "4k"
	default:
		return ""
	}
}

func normalizeImagePriceQuality(rawQuality string, rawSize string) string {
	quality := strings.ToLower(strings.TrimSpace(rawQuality))
	if quality != "" && quality != "auto" && quality != "any" {
		return quality
	}
	return imageResolutionFromSize(rawSize)
}

func imageResolutionFromSize(rawSize string) string {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(rawSize)), "x")
	if len(parts) != 2 {
		return ""
	}
	width, widthErr := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	height, heightErr := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 || width > (1<<32)/height {
		return ""
	}
	return imageResolutionTierForSize(width, height)
}

func isImageResolutionTier(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1k", "1.5k", "2k", "4k":
		return true
	default:
		return false
	}
}

func NormalizeTierResolution(raw string) string {
	value := strings.TrimSpace(raw)
	if value == "" || value == "*" || strings.EqualFold(value, "any") {
		return "*"
	}
	normalized := generation.NormalizeModelRequestOption("vquality", value)
	return strings.ToLower(strings.TrimSpace(fmt.Sprint(normalized)))
}

func ImagePriceParametersForChannel(channelModel model.ChannelModel, specs ...CapabilitySpec) []protocol.ImageParameter {
	if len(specs) > 0 {
		return specs[0].ImageParameters
	}
	config, err := generation.DecodeModelCapabilityConfig(channelModel.CapabilityConfigJSON)
	if err == nil && config != nil && config.Image != nil {
		return config.Image.Parameters
	}
	return nil
}

func ImagePriceSelectorForParameters(parameters []protocol.ImageParameter, intent Intent) map[string]string {
	selector := map[string]string{"operation": cp.DeriveImageOperation(intent.Inputs["image"])}
	for _, parameter := range parameters {
		if value, exists := intent.Options[parameter.Name]; exists && parameter.IsEnabled() && parameter.Pricing && value != nil {
			selector[parameter.Name] = fmt.Sprint(value)
		}
	}
	return selector
}

func ValidateImageParameterPriceSelector(parameters []protocol.ImageParameter, selector map[string]string) error {
	allowed := enabledPricingParameters(parameters)
	for name, value := range selector {
		if name == "operation" {
			if !validImageOperation(value) {
				return kernel.BadAuthRequest("图片价格生成方式无效")
			}
			continue
		}
		parameter, exists := allowed[name]
		if !exists {
			return kernel.BadAuthRequest("当前图片模型未声明此计价参数：" + name)
		}
		if value == "" || value == "*" {
			continue
		}
		normalized := generation.ImageParameterValue(parameter, value)
		if !parameter.Accepts(normalized) {
			return kernel.BadAuthRequest("价格档参数不在支持范围内：" + parameter.Label)
		}
		selector[name] = fmt.Sprint(parameter.CanonicalValue(normalized))
	}
	return nil
}

func EffectiveCatalogPrice(price int64, multiplierBPS int64) int64 {
	if price <= 0 {
		return price
	}
	amount, err := CreditAmount(price, 1, multiplierBPS)
	if err != nil {
		return price
	}
	return amount
}

func enabledPricingParameters(parameters []protocol.ImageParameter) map[string]protocol.ImageParameter {
	result := make(map[string]protocol.ImageParameter)
	for _, parameter := range parameters {
		if parameter.IsEnabled() && parameter.Pricing {
			result[parameter.Name] = parameter
		}
	}
	return result
}

func validImageOperation(value string) bool {
	return value == "text_to_image" || value == "image_to_image" || value == "" || value == "*"
}
