package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentvision "yingce/backend/internal/agent/vision"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/logicalmodel"
)

type cloudAgentContextPressure = agentcontext.Pressure

func cloudAgentProjectedInputTokens(pressure cloudAgentContextPressure, state *cloudAgentRuntime) (int, string) {
	var anchor *agentruntime.TokenAnchor
	if state != nil {
		anchor = state.TokenAnchor
	}
	return agentruntime.ProjectedInputTokens(pressure.EstimatedInputTokens, anchor)
}
func contextMetricJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
func contextMetricResult(raw json.RawMessage, err error) map[string]any {
	if err != nil {
		panic(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		panic(err)
	}
	result := make(map[string]any, len(fields))
	for key, value := range fields {
		result[key] = contextMetricValue(value)
	}
	return result
}
func contextMetricValue(raw json.RawMessage) any {
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		panic(err)
	}
	return contextMetricNumber(value)
}
func contextMetricNumber(value any) any {
	switch item := value.(type) {
	case json.Number:
		if integer, err := item.Int64(); err == nil {
			return int(integer)
		}
		number, err := item.Float64()
		if err != nil {
			panic(err)
		}
		return number
	case map[string]any:
		for key, child := range item {
			item[key] = contextMetricNumber(child)
		}
	case []any:
		for index, child := range item {
			item[index] = contextMetricNumber(child)
		}
	}
	return value
}
func contextMetricBreakdown(raw json.RawMessage) map[string]any {
	result := contextMetricResult(raw, nil)
	for _, key := range []string{"systemSegments", "messageSegments"} {
		if value, ok := result[key]; ok {
			var segments []cloudAgentContextSegment
			if err := json.Unmarshal(contextMetricJSON(value), &segments); err != nil {
				panic(err)
			}
			result[key] = segments
		}
	}
	if value, ok := result["buckets"].([]any); ok {
		buckets := make([]map[string]any, len(value))
		for index, item := range value {
			buckets[index] = item.(map[string]any)
		}
		result["buckets"] = buckets
	}
	return result
}
func cloudAgentMetricInput(state *cloudAgentRuntime, actual ...canonicalAgentRequest) *agentcontext.MetricInput {
	if state == nil {
		return nil
	}
	canonical := state.Canonical
	if len(actual) > 0 {
		canonical = actual[0]
	}
	facts := &agentcontext.MetricInput{CompactionMessages: contextMetricJSON(state.Canonical.Messages), Messages: contextMetricJSON(canonical.Messages), Tools: contextMetricJSON(canonical.Tools), Envelope: contextMetricJSON(canonical), SystemPrompt: canonical.SystemPrompt, Anchor: state.TokenAnchor, Step: state.Step, OutputTokens: state.StepLimits.OutputTokens, Timeout: state.StepLimits.Timeout, SystemSegments: state.Policy.SystemSegments}
	for _, section := range state.SystemPromptSections {
		facts.Sections = append(facts.Sections, agentcontext.MetricSection{ID: section.ID, Label: section.Label, Text: section.Text})
	}
	if len(actual) == 0 && len(state.LastStepBreakdown) > 0 {
		facts.FrozenBreakdown = contextMetricJSON(state.LastStepBreakdown)
	}
	return facts
}
func cloudAgentContextPressurePayload(pressure cloudAgentContextPressure, state *cloudAgentRuntime, actual ...canonicalAgentRequest) map[string]any {
	payload := contextMetricResult(agentcontext.PressurePayload(pressure, cloudAgentMetricInput(state, actual...)))
	payload["budgetPlan"] = pressure.BudgetPlan
	if state == nil {
		return payload
	}
	if len(actual) == 0 && len(state.LastStepBreakdown) > 0 {
		payload["breakdown"] = state.LastStepBreakdown
	} else {
		payload["breakdown"] = cloudAgentContextBreakdownPayload(state, actual...)
	}
	if anchor := state.TokenAnchor; anchor != nil && anchor.Accepted && anchor.InputTokens > 0 {
		payload["pressureTokens"], payload["normalizedInputTokens"] = anchor.InputTokens, anchor.InputTokens
		for _, key := range []string{"tokenUsage", "providerUsage"} {
			usage, _ := payload[key].(map[string]any)
			for field, value := range usage {
				if integer, ok := value.(int); ok {
					usage[field] = int64(integer)
				}
			}
		}
	}
	return payload
}
func cloudAgentContextBreakdownPayload(state *cloudAgentRuntime, actual ...canonicalAgentRequest) map[string]any {
	input := cloudAgentMetricInput(state, actual...)
	raw, err := agentcontext.BreakdownPayload(*input)
	if err != nil {
		panic(err)
	}
	if len(actual) == 0 && state != nil && len(state.LastStepBreakdown) > 0 {
		return state.LastStepBreakdown
	}
	return contextMetricBreakdown(raw)
}
func cloudAgentContextMessageSegments(messages []map[string]any, scaled func(int) int) []cloudAgentContextSegment {
	segments, err := agentcontext.MessageSegments(contextMetricJSON(messages), 1)
	if err != nil {
		panic(err)
	}
	for i := range segments {
		segments[i].ScaledTokens = scaled(segments[i].Tokens)
	}
	return segments
}
func estimateCloudAgentTokens(value []byte) int { return agentcontext.EstimateTokens(value) }

func (s *Host) cloudAgentContextPressure(canonical canonicalAgentRequest, prompt string, request CloudAgentRequest) cloudAgentContextPressure {
	promptLimit := 0
	if text := s.cloudAgentChannelTextCapability(request); text != nil {
		promptLimit = text.References.PromptMaxChars
	}
	resolved, ok := s.cloudAgentResolvedContextBudget(request)
	return agentcontext.MeasurePressure(contextMetricJSON(canonical), prompt, s.cloudAgentContextBudgetForRequest(request), resolved, ok, promptLimit)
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
