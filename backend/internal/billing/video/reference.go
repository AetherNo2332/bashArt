package video

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// referenceVideoQuoteFallbackMillis is the estimated total duration used when a
// quote has no reference-video duration, matching the Token estimate ceiling.
// Real tasks billed per second never use it; the backend measures them.
const referenceVideoQuoteFallbackMillis int64 = 15_000

// ReferenceVideoUsage describes the reference videos attached to one video
// request. RecordedMillis comes from the resource library's durationMs, so it is
// only fit for quotes and invoice display; per-second billing must Measure.
type ReferenceVideoUsage struct {
	Count          int
	RecordedMillis int64
	RecordedKnown  bool
	// Measure totals every reference video in milliseconds on the backend. It is
	// nil for quotes, which have no stored resources to probe.
	Measure func() (int64, error)
}

// ReferenceVideoUsageFromInput reads reference videos from task input.
// processingKey marks a video-processing source video, which is the processed
// object rather than a reference and must not be billed twice.
func ReferenceVideoUsageFromInput(input map[string]any, processingKey string) ReferenceVideoUsage {
	if metadata, _ := input["metadata"].(map[string]any); metadata != nil {
		if processing, _ := metadata[processingKey].(bool); processing {
			return ReferenceVideoUsage{}
		}
	}
	references, _ := input["referenceVideos"].([]any)
	usage := ReferenceVideoUsage{Count: len(references), RecordedKnown: len(references) > 0}
	for _, raw := range references {
		media, _ := raw.(map[string]any)
		duration, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(media["durationMs"])), 10, 64)
		if media == nil || err != nil || duration <= 0 || duration > math.MaxInt64-usage.RecordedMillis {
			usage.RecordedKnown = false
			continue
		}
		usage.RecordedMillis += duration
	}
	return usage
}

// PerSecondMillis returns the reference-video milliseconds billed per second.
// Real tasks accept only the backend measurement; quotes use recorded durations
// and fall back to the ceiling, flagged as estimated, when they are unknown.
func (u ReferenceVideoUsage) PerSecondMillis() (int64, bool, error) {
	if u.Count == 0 {
		return 0, false, nil
	}
	if u.Measure != nil {
		millis, err := u.Measure()
		if err != nil {
			return 0, false, err
		}
		return millis, false, nil
	}
	if u.RecordedKnown {
		return u.RecordedMillis, false, nil
	}
	return max(u.RecordedMillis, referenceVideoQuoteFallbackMillis), true, nil
}

// ReferenceVideoResourceID extracts the stored resource ID from a reference.
func ReferenceVideoResourceID(media map[string]any) string {
	if media == nil {
		return ""
	}
	if key := strings.TrimSpace(stringValue(media["storageKey"])); strings.HasPrefix(key, "resource:") {
		return strings.TrimSpace(strings.TrimPrefix(key, "resource:"))
	}
	for _, field := range []string{"url", "fileUrl"} {
		if id := assets.IDFromFileURL(strings.TrimSpace(stringValue(media[field]))); id != "" {
			return id
		}
	}
	return ""
}

// TokenEstimateWithoutReferences recomputes the video Token formula for the
// generated duration only, used by models that do not bill reference videos.
// Dimensions, frame rate and margin stay identical to the original estimate.
func TokenEstimateWithoutReferences(estimate *VideoTokenEstimate) *VideoTokenEstimate {
	if estimate == nil || estimate.ReferenceSeconds == 0 {
		return estimate
	}
	result := *estimate
	pixels := result.OutputWidth * result.OutputHeight
	result.FormulaTokens = (result.OutputSeconds*1000*pixels*result.FramesPerSecond + 1_023_999) / 1_024_000
	result.ReservedTokens = (result.FormulaTokens*(100+result.ReservationMarginPercent) + 99) / 100
	result.ReferenceSeconds = 0
	result.ReferenceDurationEstimated = false
	return &result
}

// ReferenceVideoBillingEstimate applies the model's reference-video billing
// switch to a video Token estimate. The caller owns the aggregate that stores
// OutputTokens; billed reports whether it must be replaced with ReservedTokens.
func ReferenceVideoBillingEstimate(item *model.ChannelModel, capability string, estimate *VideoTokenEstimate) (*VideoTokenEstimate, bool) {
	if capability != "video" || item == nil || item.ReferenceVideoBilling || estimate == nil {
		return estimate, false
	}
	return TokenEstimateWithoutReferences(estimate), true
}

// ReferenceVideoPricedTier returns the price tier a reference-video request
// actually uses. A zero reference price next to a non-zero base price means
// "not configured": reject the order instead of billing references for free.
func ReferenceVideoPricedTier(tier *model.ChannelModelPriceTier) (*model.ChannelModelPriceTier, error) {
	priced := *tier
	switch tier.BillingMode {
	case "per_second":
		if tier.ReferenceVideoUnitPriceMicrocredits == 0 && tier.UnitPriceMicrocredits > 0 {
			return nil, kernel.BadAuthRequest("当前模型尚未配置带参考视频的价格，请联系管理员")
		}
		priced.UnitPriceMicrocredits = tier.ReferenceVideoUnitPriceMicrocredits
	case "token":
		if tier.ReferenceVideoOutputTokenPriceMicrocredits == 0 && tier.OutputTokenPriceMicrocredits > 0 {
			return nil, kernel.BadAuthRequest("当前模型尚未配置带参考视频的价格，请联系管理员")
		}
		priced.OutputTokenPriceMicrocredits = tier.ReferenceVideoOutputTokenPriceMicrocredits
	}
	return &priced, nil
}
