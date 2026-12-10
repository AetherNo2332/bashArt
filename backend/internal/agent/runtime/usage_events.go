package runtime

import "encoding/json"

// UsageEvent is one normalized usage event. Payload keeps the wire JSON so the
// host can preserve the pressure owner's full field set.
type UsageEvent struct {
	Kind    string
	Payload json.RawMessage
	// ProviderUsage carries the int64-typed anchor metrics for a pressure event.
	ProviderUsage *ProviderUsageMetrics
}

// ProviderUsageMetrics projects an accepted provider anchor into the exact
// int64 shapes the pressure payload uses.
type ProviderUsageMetrics struct {
	PressureTokens        int64
	NormalizedInputTokens int64
	TokenUsage            map[string]int64
	ProviderUsage         map[string]int64
}

// ProviderUsageMetricsFor reports the typed provider metrics only for an
// accepted anchor with reported input usage.
func ProviderUsageMetricsFor(anchor *TokenAnchor) (ProviderUsageMetrics, bool) {
	if anchor == nil || !anchor.Accepted || anchor.InputTokens <= 0 {
		return ProviderUsageMetrics{}, false
	}
	uncached := max(0, anchor.InputTokens-anchor.CachedTokens)
	return ProviderUsageMetrics{
		PressureTokens:        anchor.InputTokens,
		NormalizedInputTokens: anchor.InputTokens,
		TokenUsage: map[string]int64{
			"inputTokens": anchor.InputTokens, "cachedInputTokens": anchor.CachedTokens,
			"uncachedInputTokens": uncached, "outputTokens": anchor.OutputTokens,
		},
		ProviderUsage: map[string]int64{
			"inputTokens": anchor.InputTokens, "cacheReadTokens": anchor.CachedTokens,
			"uncachedInputTokens": uncached, "outputTokens": anchor.OutputTokens,
		},
	}, true
}

// NormalizeUsageRecording attaches typed provider metrics to the pressure
// event while leaving unrelated events untouched.
func NormalizeUsageRecording(recording UsageRecording) []UsageEvent {
	events := make([]UsageEvent, 0, len(recording.Events))
	for _, event := range recording.Events {
		normalized := UsageEvent{Kind: event.Kind, Payload: event.Payload}
		if event.Kind == "context_pressure" {
			if metrics, ok := ProviderUsageMetricsFor(recording.Decision.Anchor); ok {
				normalized.ProviderUsage = &metrics
			}
		}
		events = append(events, normalized)
	}
	return events
}

// SelectionFor reads the model selection frozen on a run request.
func SelectionFor(request CloudAgentRequest) ModelSelection {
	return ModelSelection{Model: request.Model, ChannelID: request.ChannelID, ChannelModelKey: request.ChannelModelKey, LogicalModelID: request.LogicalModelID}
}
