package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	agentcontext "yingce/backend/internal/agent/context"
	agentvision "yingce/backend/internal/agent/vision"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/logicalmodel"
)

type cloudAgentContextPressure struct {
	BudgetPlan               cloudAgentContextBudget `json:"budgetPlan"`
	EstimatedInputTokens     int                     `json:"estimatedInputTokens"`
	ContextWindowTokens      int                     `json:"contextWindowTokens"`
	ReservedOutputTokens     int                     `json:"reservedOutputTokens"`
	UsableInputTokens        int                     `json:"usableInputTokens"`
	PressureRatio            float64                 `json:"pressureRatio"`
	SourceBytes              int                     `json:"sourceBytes"`
	PromptChars              int                     `json:"promptChars"`
	PromptLimitChars         int                     `json:"promptLimitChars"`
	ModelLimitConfigured     bool                    `json:"modelLimitConfigured"`
	Estimate                 bool                    `json:"estimate"`
	CompactionSourceBytes    int                     `json:"compactionSourceBytes"`
	CompactionThresholdBytes int                     `json:"compactionThresholdBytes"`
	HistoryMessages          int                     `json:"historyMessages"`
	HistoryMessageThreshold  int                     `json:"historyMessageThreshold"`
	CompactionPressureRatio  float64                 `json:"compactionPressureRatio"`
	OverheadTokens           int                     `json:"overheadTokens,omitempty"`
	InputBudgetTokens        int                     `json:"inputBudgetTokens,omitempty"`
	BudgetSource             string                  `json:"budgetSource,omitempty"`
	CompactAtTokens          int                     `json:"compactAtTokens,omitempty"`
}

func cloudAgentProjectedInputTokens(pressure cloudAgentContextPressure, state *cloudAgentRuntime) (int, string) {
	if state == nil || state.TokenAnchor == nil || !state.TokenAnchor.Accepted || state.TokenAnchor.InputTokens <= 0 {
		return pressure.EstimatedInputTokens, "estimate"
	}
	return int(state.TokenAnchor.InputTokens), "provider"
}
func cloudAgentContextPressurePayload(pressure cloudAgentContextPressure, state *cloudAgentRuntime, actual ...canonicalAgentRequest) map[string]any {
	payload := cloudAgentContextPressureBase(pressure)
	cloudAgentContextPressureWindow(payload, pressure)
	if state == nil {
		return payload
	}
	if state.StepLimits.OutputTokens > 0 {
		payload["stepMaxOutputTokens"] = state.StepLimits.OutputTokens
	}
	if state.StepLimits.Timeout > 0 {
		payload["stepTimeoutSeconds"] = int(state.StepLimits.Timeout / time.Second)
	}
	projectedTokens, tokenSource := cloudAgentContextPressureTokens(payload, pressure, state)
	cloudAgentContextPressureCompaction(payload, pressure, state, projectedTokens, tokenSource)
	payload["breakdown"] = cloudAgentContextBreakdownPayload(state, actual...)
	return payload
}
func cloudAgentContextPressureBase(pressure cloudAgentContextPressure) map[string]any {
	return map[string]any{
		"budgetPlan":    pressure.BudgetPlan,
		"budgetVersion": pressure.BudgetPlan.Version, "budgetDigest": pressure.BudgetPlan.Digest,
		"compactionReserveTokens": pressure.BudgetPlan.CompactionReserveTokens,
		"keepRecentTokens":        pressure.BudgetPlan.KeepRecentTokens,
		"summaryOutputTokens":     pressure.BudgetPlan.SummaryOutputTokens,
		"estimatedInputTokens":    pressure.EstimatedInputTokens, "sourceBytes": pressure.SourceBytes,
		"promptChars": pressure.PromptChars, "estimate": pressure.Estimate,
		"compactionThresholdBytes": agentcontext.ThresholdBytes, "historyMessageThreshold": agentcontext.ThresholdHistoryMessages,
		"requestHardLimitBytes": cloudAgentRequestHardLimitBytes,
		"readingScope":          "next_request", "estimateMethod": "local_v1",
		"schemaVersion": 2, "phase": "before_request",
	}
}
func cloudAgentContextPressureWindow(payload map[string]any, pressure cloudAgentContextPressure) {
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
func cloudAgentContextPressureTokens(payload map[string]any, pressure cloudAgentContextPressure, state *cloudAgentRuntime) (int, string) {
	projectedTokens, tokenSource := cloudAgentProjectedInputTokens(pressure, state)
	if anchor := state.TokenAnchor; anchor != nil {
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
		payload["normalizedInputTokens"] = state.TokenAnchor.InputTokens
		payload["readingScope"] = "latest_provider_request"
	} else {
		payload["normalizedInputTokens"] = pressure.EstimatedInputTokens
	}
	payload["projectedNextInputTokens"] = projectedTokens
	if anchor := state.TokenAnchor; anchor != nil {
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
func cloudAgentContextPressureCompaction(payload map[string]any, pressure cloudAgentContextPressure, state *cloudAgentRuntime, projectedTokens int, tokenSource string) {
	raw, _ := json.Marshal(state.Canonical.Messages)
	historyMessages := len(state.Canonical.Messages)
	byteRatio := float64(len(raw)) / float64(agentcontext.ThresholdBytes)
	messageRatio := float64(historyMessages) / float64(agentcontext.ThresholdHistoryMessages)
	payload["compactionSourceBytes"] = len(raw)
	payload["historyMessages"] = historyMessages
	payload["compactionThresholdRatio"] = cloudAgentCompactionRatio
	payload["compactionTokenSource"] = tokenSource
	payload["compactionThresholdBytes"] = agentcontext.ThresholdBytes
	if pressure.UsableInputTokens > 0 {
		payload["compactionBasis"] = "tokens"
		payload["compactionPressureRatio"] = math.Min(9.99, float64(projectedTokens)/float64(pressure.UsableInputTokens))
	} else {
		payload["compactionBasis"] = "bytes"
		payload["compactionPressureRatio"] = math.Max(byteRatio, messageRatio)
	}
}
func cloudAgentContextBreakdownPayload(state *cloudAgentRuntime, actual ...canonicalAgentRequest) map[string]any {
	if len(actual) == 0 && state != nil && len(state.LastStepBreakdown) > 0 {
		return state.LastStepBreakdown
	}
	canonical := state.Canonical
	if len(actual) > 0 {
		canonical = actual[0]
	}
	system := []byte(canonical.SystemPrompt)
	tools, _ := json.Marshal(canonical.Tools)
	messages, _ := json.Marshal(canonical.Messages)
	whole, _ := json.Marshal(canonical)
	systemTokens, toolTokens, messageTokens := estimateCloudAgentTokens(system), estimateCloudAgentTokens(tools), estimateCloudAgentTokens(messages)
	scale := 1.0
	if anchor := state.TokenAnchor; anchor != nil && anchor.Accepted && anchor.EstimatedTokens > 0 {
		scale = float64(anchor.InputTokens) / float64(anchor.EstimatedTokens)
	}
	scaled := func(tokens int) int { return int(math.Round(float64(tokens) * scale)) }
	var systemSegments []cloudAgentContextSegment
	if sections := state.SystemPromptSections; len(sections) > 0 {
		systemSegments = make([]cloudAgentContextSegment, 0, len(sections)+1)
		accountedBytes, accountedTokens := 0, 0
		for _, section := range sections {
			label := section.Label
			if label == "" {
				label = section.ID
			}
			if label == "" {
				label = "system"
			}
			segment := cloudAgentContextSegment{Key: systemSegmentKey(section), Label: label, Bytes: len(section.Text), Tokens: estimateCloudAgentTokens([]byte(section.Text))}
			systemSegments = append(systemSegments, segment)
			accountedBytes += segment.Bytes
			accountedTokens += segment.Tokens
		}
		if remainder := len(system) - accountedBytes; remainder > 0 {
			systemSegments = append(systemSegments, cloudAgentContextSegment{Key: "other", Label: "其它（标题与拼接）", Bytes: remainder, Tokens: max(0, estimateCloudAgentTokens(system)-accountedTokens)})
		}
	} else if segments := state.Policy.SystemSegments; len(segments) > 0 {
		systemSegments = append([]cloudAgentContextSegment{}, segments...)
		accountedBytes, accountedTokens := 0, 0
		for _, segment := range systemSegments {
			accountedBytes += segment.Bytes
			accountedTokens += segment.Tokens
		}
		if remainder := len(system) - accountedBytes; remainder > 0 {
			systemSegments = append(systemSegments, cloudAgentContextSegment{
				Key: "other", Label: "其它（标题与拼接）", Bytes: remainder,
				Tokens: max(0, estimateCloudAgentTokens(system)-accountedTokens),
			})
		}
	}
	scaledSystemTokens := scaled(systemTokens)
	if len(systemSegments) > 0 {
		systemTokens = 0
		scaledSystemTokens = 0
		for index := range systemSegments {
			systemSegments[index].ScaledTokens = scaled(systemSegments[index].Tokens)
			systemTokens += systemSegments[index].Tokens
			scaledSystemTokens += systemSegments[index].ScaledTokens
		}
	}
	messageSegments := cloudAgentContextMessageSegments(canonical.Messages, scaled)
	messageTokens, scaledMessageTokens := 0, 0
	for _, segment := range messageSegments {
		messageTokens += segment.Tokens
		scaledMessageTokens += segment.ScaledTokens
	}
	buckets := []map[string]any{
		{"key": "system", "label": "系统提示（含画布摘要）", "bytes": len(system), "tokens": systemTokens, "scaledTokens": scaledSystemTokens},
		{"key": "tools", "label": "工具 schema", "bytes": len(tools), "tokens": toolTokens, "scaledTokens": scaled(toolTokens)},
		{"key": "messages", "label": "会话消息（含工具结果）", "bytes": len(messages), "tokens": messageTokens, "scaledTokens": scaledMessageTokens},
	}
	bucketBytes := len(system) + len(tools) + len(messages)
	breakdown := map[string]any{
		"totalBytes": len(whole), "totalTokens": estimateCloudAgentTokens(whole),
		"bucketBytes": bucketBytes, "bucketTokens": systemTokens + toolTokens + messageTokens,
		"envelopeBytes":     max(0, len(whole)-bucketBytes),
		"buckets":           buckets,
		"tokenScale":        math.Round(scale*10000) / 10000,
		"scaledTotalTokens": scaled(estimateCloudAgentTokens(whole)),
	}
	if len(systemSegments) > 0 {
		breakdown["systemSegments"] = systemSegments
	}
	breakdown["messageSegments"] = messageSegments
	return breakdown
}
func systemSegmentKey(section PiSystemPromptSection) string {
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
func cloudAgentContextMessageSegments(messages []map[string]any, scaled func(int) int) []cloudAgentContextSegment {
	segments := make([]cloudAgentContextSegment, 0, max(1, len(messages)))
	if len(messages) == 0 {
		raw, _ := json.Marshal(messages)
		tokens := estimateCloudAgentTokens(raw)
		return append(segments, cloudAgentContextSegment{
			Key: "message:empty", Label: "空消息容器", Bytes: len(raw), Tokens: tokens, ScaledTokens: scaled(tokens),
		})
	}
	for index, message := range messages {
		raw, _ := json.Marshal(message)
		serialized := make([]byte, 0, len(raw)+2)
		if index == 0 {
			serialized = append(serialized, '[')
		} else {
			serialized = append(serialized, ',')
		}
		serialized = append(serialized, raw...)
		if index == len(messages)-1 {
			serialized = append(serialized, ']')
		}
		role := kernel.FirstNonEmpty(stringField(message, "role"), stringField(message, "type"), "unknown")
		key, label := fmt.Sprintf("message:%d", index), fmt.Sprintf("第 %d 条 · %s", index+1, role)
		if source := stringField(message, cloudAgentContextSourceKey); source != "" {
			key, label = source, source
		}
		tokens := estimateCloudAgentTokens(serialized)
		segments = append(segments, cloudAgentContextSegment{
			Key: key, Label: label, Bytes: len(serialized), Tokens: tokens, ScaledTokens: scaled(tokens),
		})
	}
	return segments
}
func estimateCloudAgentTokens(value []byte) int {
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
func (s *Service) cloudAgentContextPressure(canonical canonicalAgentRequest, prompt string, request CloudAgentRequest) cloudAgentContextPressure {
	raw, _ := json.Marshal(canonical)
	pressure := cloudAgentContextPressure{
		BudgetPlan:           s.cloudAgentContextBudgetForRequest(request),
		EstimatedInputTokens: estimateCloudAgentTokens(raw),
		SourceBytes:          len(raw),
		PromptChars:          utf8.RuneCountInString(prompt),
		Estimate:             true,
	}
	if text := s.cloudAgentChannelTextCapability(request); text != nil {
		pressure.PromptLimitChars = text.References.PromptMaxChars
	}
	budget, ok := s.cloudAgentResolvedContextBudget(request)
	if !ok {
		return pressure
	}
	pressure.ModelLimitConfigured = true
	pressure.ContextWindowTokens = budget.ContextWindowTokens
	pressure.ReservedOutputTokens = budget.ReservedOutputTokens
	pressure.OverheadTokens = budget.OverheadTokens
	pressure.InputBudgetTokens = budget.InputBudgetTokens
	pressure.CompactAtTokens = budget.CompactAtTokens
	pressure.BudgetSource = budget.Source
	pressure.UsableInputTokens = budget.InputBudgetTokens
	if pressure.UsableInputTokens > 0 {
		pressure.PressureRatio = math.Min(9.99, float64(pressure.EstimatedInputTokens)/float64(pressure.UsableInputTokens))
	}
	return pressure
}
func canonicalAgentRequestFromInput(input map[string]any) (canonicalAgentRequest, bool) {
	requests, ok := input["agentRequests"].(map[string]any)
	if !ok {
		return canonicalAgentRequest{}, false
	}
	if requests["canonical"] == nil {
		return canonicalAgentRequest{}, false
	}
	raw, err := json.Marshal(requests["canonical"])
	if err != nil {
		return canonicalAgentRequest{}, false
	}
	var canonical canonicalAgentRequest
	if json.Unmarshal(raw, &canonical) != nil {
		return canonicalAgentRequest{}, false
	}
	return canonical, true
}
func cloudAgentNoteContextWindowResolved(runID string, state *cloudAgentRuntime, pressure cloudAgentContextPressure) {
	if state == nil || runID == "" || !pressure.ModelLimitConfigured || state.ContextWindowKnown {
		return
	}
	state.ContextWindowKnown = true
	state.event(runID, "context_transition", map[string]any{
		"kind": "window_resolved", "reason": "window_resolved",
		"after": map[string]any{
			"contextWindowTokens": pressure.ContextWindowTokens, "usableInputTokens": pressure.UsableInputTokens,
			"source": kernel.FirstNonEmpty(pressure.BudgetSource, "channel-model"),
		},
		"text": "模型窗口已识别：读数改用窗口口径，这不是上下文变少",
	})
}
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
func (enqueue *cloudAgentTaskEnqueue) recordContextPressure() {
	run, state, task, requestCanonical, contextPressure := enqueue.run, enqueue.state, enqueue.task, enqueue.requestCanonical, enqueue.contextPressure
	if len(state.AdvertisedToolNames) == 0 {
		state.AdvertisedToolNames = cloudAgentToolNames(requestCanonical.Tools)
	}
	model, channelID := enqueue.input.Model, enqueue.input.ChannelID
	signature := cloudAgentRequestSignature(state, requestCanonical, channelID, model)
	cloudAgentExpireTokenAnchorForRequest(run.ID, state, contextPressure.ContextWindowTokens, signature, model, channelID)
	cloudAgentRecordHarnessSegments(&state.Policy, cloudAgentFrozenHarness(state.Snapshot), requestCanonical.SystemPrompt)
	payload := cloudAgentContextPressurePayload(*contextPressure, state, requestCanonical)
	payload["requestId"] = task.ID
	payload["step"] = state.Step + 1
	if breakdown, ok := payload["breakdown"].(map[string]any); ok {
		state.LastStepBreakdown = breakdown
	}
	cloudAgentNoteContextWindowResolved(run.ID, state, *contextPressure)
	state.event(run.ID, "context_pressure", payload)
	state.LastStepEstimate = contextPressure.EstimatedInputTokens
	state.LastStepPressure = contextPressure
	state.LastStepSourceBytes = contextPressure.SourceBytes
	state.LastStepSignature = signature
	state.LastStepModel = model
	state.LastStepChannelID = channelID
	state.LastStepWindowTokens = contextPressure.ContextWindowTokens
	if !state.VisionRequestTail {
		state.cloudAgentRecordImageDeliverySHA(requestCanonical)
	}
}

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func mapStringValue(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}

func mapValue(values map[string]any, key string) any { return values[key] }

func mediaJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Errorf("encode media adapter value: %w", err))
	}
	return raw
}

func mediaDecode[T any](raw json.RawMessage, err error) T {
	if err != nil {
		panic(fmt.Errorf("media projection: %w", err))
	}
	var value T
	if err = logicalmodel.DecodeStateJSON(raw, &value); err != nil {
		panic(fmt.Errorf("decode media projection: %w", err))
	}
	return value
}
