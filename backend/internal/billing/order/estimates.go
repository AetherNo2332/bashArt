package order

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/billing/credit"
	"yingce/backend/internal/billing/video"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const videoProcessingMetadataKey = "videoProcessing"

// TokenEstimate is the billing aggregate reserved before provider usage exists.
type TokenEstimate struct {
	InputTokens  int64
	OutputTokens int64
	Video        *video.VideoTokenEstimate
	// ReferenceVideos describes attached videos independently of the billing
	// mode; per-second and Token orders both use it for billing decisions.
	ReferenceVideos video.ReferenceVideoUsage
	Err             error
}

// Quote is the already-priced amount and its immutable pricing snapshot.
type Quote struct {
	BillingMode                      string
	PriceVersion                     int64
	UnitPriceMicrocredits            int64
	MultiplierBasisPoints            int64
	Quantity                         int64
	AmountMicrocredits               int64
	InputTokenPriceMicrocredits      int64
	OutputTokenPriceMicrocredits     int64
	CachedTokenPriceMicrocredits     int64
	CacheWriteTokenPriceMicrocredits int64
	PriceTierID                      string
	PriceTierVersion                 int64
	PriceSelectorJSON                string
	UserGroup                        string
	PriceCurrency                    string
	CurrencyRateMicrocredits         int64
	VideoFormulaTokens               int64
	ReferenceVideoCount              int
	ReferenceVideoMillis             int64
	ReferenceVideoBilled             bool
	TokenPriceRules                  []model.BillingTokenPriceRule
}

// DraftInput contains only order-level facts. Consumer identifiers such as a
// task ID are attached by the composition layer after the draft is returned.
type DraftInput struct {
	ID             string
	UserID         string
	IdempotencyKey string
	ChannelID      string
	ChannelModelID string
	Model          string
	Capability     string
	Scene          string
	Quote          Quote
	CostTier       *model.ChannelModelPriceTier
	CostQuantity   int64
	TokenEstimate  TokenEstimate
}

// NewDraft creates a reserved billing order from an already-priced quote.
func NewDraft(input DraftInput) (*model.BillingOrder, error) {
	quote := input.Quote
	order := &model.BillingOrder{
		ID:                               input.ID,
		UserID:                           input.UserID,
		IdempotencyKey:                   input.IdempotencyKey,
		ChannelID:                        input.ChannelID,
		ChannelModelID:                   input.ChannelModelID,
		PriceTierID:                      quote.PriceTierID,
		PriceTierVersion:                 quote.PriceTierVersion,
		PriceSelectorJSON:                quote.PriceSelectorJSON,
		Model:                            input.Model,
		Capability:                       input.Capability,
		Scene:                            quoteScene(input.Scene),
		BillingMode:                      quote.BillingMode,
		PriceVersion:                     quote.PriceVersion,
		UnitPriceMicrocredits:            quote.UnitPriceMicrocredits,
		MultiplierBasisPoints:            quote.MultiplierBasisPoints,
		Quantity:                         quote.Quantity,
		AmountMicrocredits:               quote.AmountMicrocredits,
		ReservedAmountMicrocredits:       quote.AmountMicrocredits,
		InputTokenPriceMicrocredits:      quote.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     quote.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:     quote.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: quote.CacheWriteTokenPriceMicrocredits,
		UserGroup:                        quote.UserGroup,
		PriceCurrency:                    quote.PriceCurrency,
		CurrencyRateMicrocredits:         quote.CurrencyRateMicrocredits,
		VideoFormulaTokens:               quote.VideoFormulaTokens,
		ReferenceVideoCount:              quote.ReferenceVideoCount,
		ReferenceVideoMillis:             quote.ReferenceVideoMillis,
		ReferenceVideoBilled:             quote.ReferenceVideoBilled,
		Status:                           model.BillingStatusReserved,
	}
	if len(quote.TokenPriceRules) > 0 {
		encoded, err := model.EncodeBillingTokenPriceRules(quote.TokenPriceRules)
		if err != nil {
			return nil, err
		}
		order.TokenPriceRulesJSON = encoded
	}
	videoFormulaTokens := int64(0)
	if input.TokenEstimate.Video != nil {
		videoFormulaTokens = input.TokenEstimate.Video.FormulaTokens
	}
	credit.SnapshotCost(order, input.CostTier, input.CostQuantity, videoFormulaTokens)
	return order, nil
}

func quoteScene(scene string) string {
	runes := []rune(scene)
	if len(runes) > 80 {
		runes = runes[:80]
	}
	return string(runes)
}

// EstimateTaskTokens estimates text input and output tokens from a task input.
func EstimateTaskTokens(input map[string]any) TokenEstimate {
	encoded, _ := json.Marshal(input)
	return TokenEstimate{InputTokens: EstimatedTokens(encoded), OutputTokens: MaxOutputTokens(input)}
}

// EstimateTaskBillingTokens estimates a task by capability and attaches video
// reference facts without knowing any consumer/task identifiers.
func EstimateTaskBillingTokens(input map[string]any, capability string) TokenEstimate {
	if capability == "video" {
		detail, err := video.EstimateArkVideoTokenUsage(input)
		if err != nil {
			return TokenEstimate{Err: err, ReferenceVideos: video.ReferenceVideoUsageFromInput(input, videoProcessingMetadataKey)}
		}
		return TokenEstimate{
			OutputTokens:    detail.ReservedTokens,
			Video:           detail,
			ReferenceVideos: video.ReferenceVideoUsageFromInput(input, videoProcessingMetadataKey),
		}
	}
	return EstimateTaskTokens(input)
}

// EstimateProxyTokens estimates a proxy request body.
func EstimateProxyTokens(body []byte) TokenEstimate {
	var payload map[string]any
	_ = json.Unmarshal(body, &payload)
	return TokenEstimate{InputTokens: EstimatedTokens(body), OutputTokens: MaxOutputTokens(payload)}
}

// EstimatedTokens uses the conservative four-Unicode-scalars-per-token rule.
func EstimatedTokens(value []byte) int64 {
	count := int64((len([]rune(string(value))) + 3) / 4)
	if count < 1 {
		return 1
	}
	return count
}

// MaxOutputTokens reads the explicit output bound and applies the 4096 default.
func MaxOutputTokens(payload map[string]any) int64 {
	for _, key := range []string{"max_output_tokens", "max_tokens", "maxOutputTokens"} {
		value, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(payload[key])), 10, 64)
		if err == nil && value > 0 {
			if value > 131072 {
				return 131072
			}
			return value
		}
	}
	if config, ok := payload["config"].(map[string]any); ok {
		return MaxOutputTokens(config)
	}
	return 4096
}

// TokenEstimateAmount prices an estimate, charging all input at the higher of
// input and cache-write prices to avoid under-reserving.
func TokenEstimateAmount(item *model.ChannelModel, estimate TokenEstimate, multiplierBPS int64) (int64, error) {
	if estimate.Err != nil {
		return 0, estimate.Err
	}
	if item == nil || estimate.InputTokens < 0 || estimate.OutputTokens <= 0 || multiplierBPS <= 0 {
		return 0, errors.New("Token 计费参数无效")
	}
	amount, err := kernel.TokenBillingAmount(multiplierBPS,
		kernel.TokenBillingTerm{
			Tokens:            estimate.InputTokens,
			PriceMicrocredits: max(item.InputTokenPriceMicrocredits, item.CacheWriteTokenPriceMicrocredits),
		},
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

// BillingQuantity parses a positive quantity for per-duration capabilities.
func BillingQuantity(capability string, value any) int64 {
	if capability != "video" && capability != "audio" {
		return 1
	}
	quantity, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	if err != nil || quantity <= 0 {
		return 0
	}
	return quantity
}

// RequestedBillingQuantity returns the preauthorized duration before a
// provider has returned generated media.
func RequestedBillingQuantity(capability string, config map[string]any) int64 {
	if capability == "audio" {
		if config == nil {
			return 1
		}
		value, present := config["audioSeconds"]
		if !present || strings.TrimSpace(fmt.Sprint(value)) == "" {
			return 1
		}
		return BillingQuantity(capability, value)
	}
	if config == nil {
		return BillingQuantity(capability, nil)
	}
	return BillingQuantity(capability, config["videoSeconds"])
}

// ValidateTokenBillingUsage rejects unsupported token orders.
func ValidateTokenBillingUsage(item *model.ChannelModel, tier *model.ChannelModelPriceTier, capability string, estimate TokenEstimate) error {
	if estimate.Err != nil {
		return estimate.Err
	}
	if !SupportsTokenBilling(item.Capability) || item.Capability != capability {
		return kernel.BadAuthRequest("Token 计费仅支持文本和视频生成")
	}
	if capability == "text" && (estimate.InputTokens <= 0 || estimate.OutputTokens <= 0) {
		return kernel.BadAuthRequest("无法估算文本 Token 用量")
	}
	if capability == "video" && estimate.OutputTokens <= 0 {
		return kernel.BadAuthRequest("无法计算视频 Token 用量，请检查时长与尺寸")
	}
	if capability == "video" && (tier.InputTokenPriceMicrocredits != 0 || tier.CachedTokenPriceMicrocredits != 0 || tier.CacheWriteTokenPriceMicrocredits != 0) {
		return kernel.BadAuthRequest("视频 Token 仅按视频用量定价，请将输入与缓存价格设为 0")
	}
	return nil
}

// SupportsTokenBilling reports the capabilities valid for token billing.
func SupportsTokenBilling(capability string) bool {
	return capability == "text" || capability == "video"
}

// BillsReferenceVideo reports whether a reference-video surcharge applies.
func BillsReferenceVideo(item *model.ChannelModel, tier *model.ChannelModelPriceTier, references video.ReferenceVideoUsage) bool {
	return references.Count > 0 && item.ReferenceVideoBilling &&
		(tier.BillingMode == "per_second" || tier.BillingMode == "token")
}

// BillingOrderQuantity resolves the charged quantity and recorded reference
// duration without depending on task state.
func BillingOrderQuantity(item *model.ChannelModel, tier *model.ChannelModelPriceTier, capability string, requestedQuantity int64, estimate TokenEstimate, referenceBilled bool, references video.ReferenceVideoUsage) (int64, int64, error) {
	quantity := int64(1)
	referenceMillis := int64(0)
	if references.RecordedKnown {
		referenceMillis = references.RecordedMillis
	}
	switch tier.BillingMode {
	case "fixed_request":
	case "per_second":
		if (item.Capability != "video" && item.Capability != "audio") || capability != item.Capability {
			return 0, 0, kernel.BadAuthRequest("按秒计费仅适用于视频或音频生成")
		}
		if requestedQuantity <= 0 {
			return 0, 0, kernel.BadAuthRequest("生成时长无效，无法按秒计费")
		}
		quantity = requestedQuantity
		if referenceBilled {
			millis, _, measureErr := references.PerSecondMillis()
			if measureErr != nil {
				return 0, 0, measureErr
			}
			referenceSeconds := (millis + 999) / 1000
			if referenceSeconds > math.MaxInt64-quantity {
				return 0, 0, kernel.BadAuthRequest("参考视频总时长超出计费范围")
			}
			quantity += referenceSeconds
			referenceMillis = millis
		}
	case "token":
		if err := ValidateTokenBillingUsage(item, tier, capability, estimate); err != nil {
			return 0, 0, err
		}
		quantity = estimate.InputTokens + estimate.OutputTokens
	default:
		return 0, 0, kernel.BadAuthRequest("当前模型计费方式暂不支持")
	}
	return quantity, referenceMillis, nil
}
