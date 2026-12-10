package context

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	agentbudget "yingce/backend/internal/agent/budget"
	"yingce/backend/internal/kernel"
)

const CompactionRatio = 0.85
const RequestHardLimitBytes = 192 << 10

// MetricInput is a read-only measurement view, never a persisted Run/Canonical DTO.
type MetricInput struct {
	Messages           json.RawMessage
	CompactionMessages json.RawMessage
	Tools              json.RawMessage
	Envelope           json.RawMessage
	SystemPrompt       string
	Sections           []MetricSection
	SystemSegments     []PolicySegment
	Anchor             *agentbudget.TokenAnchor
	Step               int
	OutputTokens       int
	Timeout            time.Duration
	FrozenBreakdown    json.RawMessage
}
type MetricSection struct{ ID, Label, Text string }

func PressurePayload(pressure Pressure, input *MetricInput) (json.RawMessage, error) {
	return json.Marshal(pressurePayload(pressure, input))
}
func BreakdownPayload(input MetricInput) (json.RawMessage, error) {
	if len(input.FrozenBreakdown) > 0 {
		return append(json.RawMessage(nil), input.FrozenBreakdown...), nil
	}
	return json.Marshal(breakdownPayload(input))
}
func stringField(value map[string]any, key string) string { v, _ := value[key].(string); return v }

type Pressure struct {
	BudgetPlan               agentbudget.ContextBudget `json:"budgetPlan"`
	EstimatedInputTokens     int                       `json:"estimatedInputTokens"`
	ContextWindowTokens      int                       `json:"contextWindowTokens"`
	ReservedOutputTokens     int                       `json:"reservedOutputTokens"`
	UsableInputTokens        int                       `json:"usableInputTokens"`
	PressureRatio            float64                   `json:"pressureRatio"`
	SourceBytes              int                       `json:"sourceBytes"`
	PromptChars              int                       `json:"promptChars"`
	PromptLimitChars         int                       `json:"promptLimitChars"`
	ModelLimitConfigured     bool                      `json:"modelLimitConfigured"`
	Estimate                 bool                      `json:"estimate"`
	CompactionSourceBytes    int                       `json:"compactionSourceBytes"`
	CompactionThresholdBytes int                       `json:"compactionThresholdBytes"`
	HistoryMessages          int                       `json:"historyMessages"`
	HistoryMessageThreshold  int                       `json:"historyMessageThreshold"`
	CompactionPressureRatio  float64                   `json:"compactionPressureRatio"`
	OverheadTokens           int                       `json:"overheadTokens,omitempty"`
	InputBudgetTokens        int                       `json:"inputBudgetTokens,omitempty"`
	BudgetSource             string                    `json:"budgetSource,omitempty"`
	CompactAtTokens          int                       `json:"compactAtTokens,omitempty"`
}

func projectedInputTokens(pressure Pressure, state *MetricInput) (int, string) {
	if state == nil || state.Anchor == nil || !state.Anchor.Accepted || state.Anchor.InputTokens <= 0 {
		return pressure.EstimatedInputTokens, "estimate"
	}
	return int(state.Anchor.InputTokens), "provider"
}
func pressurePayload(pressure Pressure, state *MetricInput) map[string]any {
	payload := pressureBase(pressure)
	pressureWindow(payload, pressure)
	if state == nil {
		return payload
	}
	if state.OutputTokens > 0 {
		payload["stepMaxOutputTokens"] = state.OutputTokens
	}
	if state.Timeout > 0 {
		payload["stepTimeoutSeconds"] = int(state.Timeout / time.Second)
	}
	projectedTokens, tokenSource := pressureTokens(payload, pressure, state)
	pressureCompaction(payload, pressure, state, projectedTokens, tokenSource)
	if len(state.FrozenBreakdown) > 0 {
		payload["breakdown"] = json.RawMessage(state.FrozenBreakdown)
	} else {
		payload["breakdown"] = breakdownPayload(*state)
	}
	return payload
}
func pressureBase(pressure Pressure) map[string]any {
	return map[string]any{
		"budgetPlan":    pressure.BudgetPlan,
		"budgetVersion": pressure.BudgetPlan.Version, "budgetDigest": pressure.BudgetPlan.Digest,
		"compactionReserveTokens": pressure.BudgetPlan.CompactionReserveTokens,
		"keepRecentTokens":        pressure.BudgetPlan.KeepRecentTokens,
		"summaryOutputTokens":     pressure.BudgetPlan.SummaryOutputTokens,
		"estimatedInputTokens":    pressure.EstimatedInputTokens, "sourceBytes": pressure.SourceBytes,
		"promptChars": pressure.PromptChars, "estimate": pressure.Estimate,
		"compactionThresholdBytes": ThresholdBytes, "historyMessageThreshold": ThresholdHistoryMessages,
		"requestHardLimitBytes": RequestHardLimitBytes,
		"readingScope":          "next_request", "estimateMethod": "local_v1",
		"schemaVersion": 2, "phase": "before_request",
	}
}
func pressureWindow(payload map[string]any, pressure Pressure) {
	if pressure.PromptLimitChars > 0 {
		payload["promptLimitChars"] = pressure.PromptLimitChars
	}
	payload["modelLimitConfigured"] = pressure.ModelLimitConfigured
	if pressure.ModelLimitConfigured {
		payload["contextWindowTokens"] = pressure.ContextWindowTokens
		payload["reservedOutputTokens"] = pressure.ReservedOutputTokens
		payload["usableInputTokens"] = pressure.UsableInputTokens
		payload["window"] = map[string]any{
			"contextWindowTokens": pressure.ContextWindowTokens, "reservedOutputTokens": pressure.ReservedOutputTokens,
			"usableInputTokens": pressure.UsableInputTokens, "overheadTokens": pressure.OverheadTokens,
			"source": kernel.FirstNonEmpty(pressure.BudgetSource, "channel-model"),
		}
		if pressure.UsableInputTokens > 0 {
			payload["pressureRatio"] = pressure.PressureRatio
		}
		payload["budgetSource"] = kernel.FirstNonEmpty(pressure.BudgetSource, "channel-model")
	} else if pressure.BudgetSource != "" {
		payload["budgetSource"] = pressure.BudgetSource
	}
	if pressure.OverheadTokens > 0 {
		payload["overheadTokens"] = pressure.OverheadTokens
	}
	if pressure.InputBudgetTokens > 0 {
		payload["inputBudgetTokens"] = pressure.InputBudgetTokens
	}
	if pressure.CompactAtTokens > 0 {
		payload["compactAtTokens"] = pressure.CompactAtTokens
	}
}
func pressureTokens(payload map[string]any, pressure Pressure, state *MetricInput) (int, string) {
	projectedTokens, tokenSource := projectedInputTokens(pressure, state)
	if anchor := state.Anchor; anchor != nil {
		payload["anchorStep"] = anchor.Step
		if tokenSource == "provider" {
			payload["pressureTokens"] = anchor.InputTokens
			payload["tokenUsage"] = map[string]any{
				"inputTokens": anchor.InputTokens, "cachedInputTokens": anchor.CachedTokens,
				"uncachedInputTokens": max(0, anchor.InputTokens-anchor.CachedTokens), "outputTokens": anchor.OutputTokens,
			}
			payload["providerMeasurementScope"] = "previous_request"
			payload["providerUsage"] = map[string]any{
				"inputTokens": anchor.InputTokens, "cacheReadTokens": anchor.CachedTokens,
				"uncachedInputTokens": max(0, anchor.InputTokens-anchor.CachedTokens),
				"outputTokens":        anchor.OutputTokens,
			}
			delta := pressure.EstimatedInputTokens - anchor.EstimatedTokens
			payload["anchorDeltaTokens"] = delta
			if anchor.EstimatedTokens > 0 {
				payload["tokenScale"] = math.Round(float64(anchor.InputTokens)/float64(anchor.EstimatedTokens)*10000) / 10000
			}
			tokenSource = "provider"
		} else if anchor.RejectReason != "" {
			payload["anchorRejected"] = anchor.RejectReason
		}
	}
	payload["projectedTokens"] = projectedTokens
	payload["tokenSource"] = tokenSource
	payload["estimate"] = tokenSource != "provider"
	payload["measurementSource"] = tokenSource
	if tokenSource == "provider" {
		payload["normalizedInputTokens"] = state.Anchor.InputTokens
		payload["readingScope"] = "latest_provider_request"
	} else {
		payload["normalizedInputTokens"] = pressure.EstimatedInputTokens
	}
	payload["projectedNextInputTokens"] = projectedTokens
	if anchor := state.Anchor; anchor != nil {
		payload["anchor"] = map[string]any{
			"id": anchor.TaskID, "valid": anchor.Accepted, "ageSteps": max(0, state.Step-anchor.Step),
		}
	}
	if pressure.ModelLimitConfigured && pressure.UsableInputTokens > 0 {
		ratio := math.Min(9.99, float64(projectedTokens)/float64(pressure.UsableInputTokens))
		payload["pressureRatio"], payload["projectedPressureRatio"] = ratio, ratio
	}
	return projectedTokens, tokenSource
}
func pressureCompaction(payload map[string]any, pressure Pressure, state *MetricInput, projectedTokens int, tokenSource string) {
	raw := state.CompactionMessages
	if len(raw) == 0 {
		raw = state.Messages
	}
	var messages []json.RawMessage
	_ = json.Unmarshal(raw, &messages)
	historyMessages := len(messages)
	byteRatio := float64(len(raw)) / float64(ThresholdBytes)
	messageRatio := float64(historyMessages) / float64(ThresholdHistoryMessages)
	payload["compactionSourceBytes"] = len(raw)
	payload["historyMessages"] = historyMessages
	payload["compactionThresholdRatio"] = CompactionRatio
	payload["compactionTokenSource"] = tokenSource
	payload["compactionThresholdBytes"] = ThresholdBytes
	if pressure.UsableInputTokens > 0 {
		payload["compactionBasis"] = "tokens"
		payload["compactionPressureRatio"] = math.Min(9.99, float64(projectedTokens)/float64(pressure.UsableInputTokens))
	} else {
		payload["compactionBasis"] = "bytes"
		payload["compactionPressureRatio"] = math.Max(byteRatio, messageRatio)
	}
}
func metricSystemSegments(input MetricInput, system []byte) []PolicySegment {
	var segments []PolicySegment
	if len(input.Sections) > 0 {
		for _, section := range input.Sections {
			label := kernel.FirstNonEmpty(section.Label, section.ID, "system")
			segments = append(segments, PolicySegment{Key: systemSegmentKey(section), Label: label, Bytes: len(section.Text), Tokens: EstimateTokens([]byte(section.Text))})
		}
	} else if len(input.SystemSegments) > 0 {
		segments = append([]PolicySegment{}, input.SystemSegments...)
	}
	if len(segments) == 0 {
		return nil
	}
	bytes, tokens := 0, 0
	for _, segment := range segments {
		bytes += segment.Bytes
		tokens += segment.Tokens
	}
	if remainder := len(system) - bytes; remainder > 0 {
		segments = append(segments, PolicySegment{Key: "other", Label: "其它（标题与拼接）", Bytes: remainder, Tokens: max(0, EstimateTokens(system)-tokens)})
	}
	return segments
}
func breakdownPayload(input MetricInput) map[string]any {
	system, tools, messages, whole := []byte(input.SystemPrompt), input.Tools, input.Messages, input.Envelope
	systemTokens, toolTokens, messageTokens := EstimateTokens(system), EstimateTokens(tools), EstimateTokens(messages)
	scale := 1.0
	if anchor := input.Anchor; anchor != nil && anchor.Accepted && anchor.EstimatedTokens > 0 {
		scale = float64(anchor.InputTokens) / float64(anchor.EstimatedTokens)
	}
	scaled := func(tokens int) int { return int(math.Round(float64(tokens) * scale)) }
	systemSegments := metricSystemSegments(input, system)
	scaledSystem := scaled(systemTokens)
	if len(systemSegments) > 0 {
		systemTokens, scaledSystem = 0, 0
		for i := range systemSegments {
			systemSegments[i].ScaledTokens = scaled(systemSegments[i].Tokens)
			systemTokens += systemSegments[i].Tokens
			scaledSystem += systemSegments[i].ScaledTokens
		}
	}
	segments := rawMessageSegments(messages, scaled)
	messageTokens, scaledMessages := 0, 0
	for _, segment := range segments {
		messageTokens += segment.Tokens
		scaledMessages += segment.ScaledTokens
	}
	buckets := []map[string]any{
		{"key": "system", "label": "系统提示（含画布摘要）", "bytes": len(system), "tokens": systemTokens, "scaledTokens": scaledSystem},
		{"key": "tools", "label": "工具 schema", "bytes": len(tools), "tokens": toolTokens, "scaledTokens": scaled(toolTokens)},
		{"key": "messages", "label": "会话消息（含工具结果）", "bytes": len(messages), "tokens": messageTokens, "scaledTokens": scaledMessages},
	}
	bytes := len(system) + len(tools) + len(messages)
	result := map[string]any{"totalBytes": len(whole), "totalTokens": EstimateTokens(whole), "bucketBytes": bytes, "bucketTokens": systemTokens + toolTokens + messageTokens, "envelopeBytes": max(0, len(whole)-bytes), "buckets": buckets, "tokenScale": math.Round(scale*10000) / 10000, "scaledTotalTokens": scaled(EstimateTokens(whole)), "messageSegments": segments}
	if len(systemSegments) > 0 {
		result["systemSegments"] = systemSegments
	}
	return result
}
func systemSegmentKey(section MetricSection) string {
	identity := strings.ToLower(section.ID + " " + section.Label)
	switch {
	case strings.Contains(identity, "skill"):
		return "skills"
	case strings.Contains(identity, "cwd") || strings.Contains(identity, "directory"):
		return "cwd"
	case identity == "":
		return "system"
	default:
		return "section"
	}
}
func MessageSegments(raw json.RawMessage, scale float64) ([]PolicySegment, error) {
	var messages []json.RawMessage
	if err := json.Unmarshal(raw, &messages); err != nil {
		return nil, err
	}
	return rawMessageSegments(raw, func(tokens int) int { return int(math.Round(float64(tokens) * scale)) }), nil
}
func rawMessageSegments(raw json.RawMessage, scaled func(int) int) []PolicySegment {
	var messages []json.RawMessage
	_ = json.Unmarshal(raw, &messages)
	if len(messages) == 0 {
		tokens := EstimateTokens(raw)
		return []PolicySegment{{Key: "message:empty", Label: "空消息容器", Bytes: len(raw), Tokens: tokens, ScaledTokens: scaled(tokens)}}
	}
	segments := make([]PolicySegment, 0, len(messages))
	for index, message := range messages {
		serialized := make([]byte, 0, len(message)+2)
		if index == 0 {
			serialized = append(serialized, '[')
		} else {
			serialized = append(serialized, ',')
		}
		serialized = append(serialized, message...)
		if index == len(messages)-1 {
			serialized = append(serialized, ']')
		}
		var fields struct {
			Role   string `json:"role"`
			Type   string `json:"type"`
			Source string `json:"agentContextSource"`
		}
		_ = json.Unmarshal(message, &fields)
		role := kernel.FirstNonEmpty(fields.Role, fields.Type, "unknown")
		key, label := fmt.Sprintf("message:%d", index), fmt.Sprintf("第 %d 条 · %s", index+1, role)
		if fields.Source != "" {
			key, label = fields.Source, fields.Source
		}
		tokens := EstimateTokens(serialized)
		segments = append(segments, PolicySegment{Key: key, Label: label, Bytes: len(serialized), Tokens: tokens, ScaledTokens: scaled(tokens)})
	}
	return segments
}
func EstimateTokens(value []byte) int {
	if len(value) == 0 {
		return 0
	}
	asciiUnits, nonASCII := 0, 0
	for len(value) > 0 {
		r, size := utf8.DecodeRune(value)
		if r == utf8.RuneError && size == 1 {
			asciiUnits++
			value = value[1:]
			continue
		}
		value = value[size:]
		if r <= unicode.MaxASCII {
			asciiUnits++
		} else {
			nonASCII++
		}
	}
	return int(math.Ceil(float64(asciiUnits)/4.0)) + nonASCII
}

func MeasurePressure(envelope json.RawMessage, prompt string, plan, resolved agentbudget.ContextBudget, configured bool, promptLimit int) Pressure {
	pressure := Pressure{BudgetPlan: plan, EstimatedInputTokens: EstimateTokens(envelope), SourceBytes: len(envelope), PromptChars: utf8.RuneCountInString(prompt), Estimate: true, PromptLimitChars: promptLimit}
	if !configured {
		return pressure
	}
	pressure.ModelLimitConfigured = true
	pressure.ContextWindowTokens = resolved.ContextWindowTokens
	pressure.ReservedOutputTokens = resolved.ReservedOutputTokens
	pressure.OverheadTokens = resolved.OverheadTokens
	pressure.InputBudgetTokens = resolved.InputBudgetTokens
	pressure.CompactAtTokens = resolved.CompactAtTokens
	pressure.BudgetSource = resolved.Source
	pressure.UsableInputTokens = resolved.InputBudgetTokens
	if pressure.UsableInputTokens > 0 {
		pressure.PressureRatio = math.Min(9.99, float64(pressure.EstimatedInputTokens)/float64(pressure.UsableInputTokens))
	}
	return pressure
}
