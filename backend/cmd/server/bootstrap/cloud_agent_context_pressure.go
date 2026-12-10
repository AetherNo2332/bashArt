package bootstrap

import (
	"encoding/json"
	"errors"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	agentvision "yingce/backend/internal/agent/vision"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
)

type cloudAgentContextPressure = agentcontext.Pressure

func cloudAgentProjectedInputTokens(pressure cloudAgentContextPressure, state *cloudAgentRuntime) (int, string) {
	var anchor *agentruntime.TokenAnchor
	if state != nil {
		anchor = state.TokenAnchor
	}
	return agentruntime.ProjectedInputTokens(pressure.EstimatedInputTokens, anchor)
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
	cloudAgentProjectProviderMetricTypes(payload, state.TokenAnchor)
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

var estimateCloudAgentTokens = agentcontext.EstimateTokens

func (s *Host) cloudAgentContextPressure(canonical canonicalAgentRequest, prompt string, request CloudAgentRequest) cloudAgentContextPressure {
	if s == nil || s.repo == nil {
		return agentcontext.RequestPressure(nil, cloudAgentBudgetSelection(request), contextMetricJSON(canonical), prompt)
	}
	return agentcontext.RequestPressure(cloudAgentBudgetHost{s}, cloudAgentBudgetSelection(request), contextMetricJSON(canonical), prompt)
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
	if state == nil {
		return
	}
	if event, ok := agentcontext.WindowResolvedEvent(runID, state.ContextWindowKnown, pressure); ok {
		state.ContextWindowKnown = true
		state.event(runID, event.Type, contextMetricResult(event.Payload, nil))
	}
}
func projectCloudAgentVisionRequest(canonical canonicalAgentRequest, budget cloudAgentVisionBatchBudget, delivered ...map[string]string) (canonicalAgentRequest, []cloudAgentImageInspection) {
	projection, err := agentvision.ProjectMessages(mediaJSON(canonical.Messages), agentvision.Budget{MaxImages: budget.MaxImages, MaxCost: budget.MaxCost}, delivered...)
	images := mediaDecode[[]cloudAgentImageInspection](projection.Inspections, err)
	canonical.Messages = applyCloudAgentVisionProjection(canonical.Messages, projection, nil)
	return canonical, images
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
	record, err := agentcontext.RecordPressure(agentcontext.PressureRecordFacts{
		RunID: run.ID, RequestID: task.ID, Model: model, ChannelID: channelID,
		Signature: signature, WindowKnown: state.ContextWindowKnown,
		Pressure: *contextPressure, Metrics: *cloudAgentMetricInput(state, requestCanonical),
	})
	if err != nil {
		panic(err)
	}
	state.LastStepBreakdown = contextMetricBreakdown(record.Breakdown)
	state.ContextWindowKnown = record.WindowKnown
	for _, event := range record.Events {
		payload := contextMetricResult(event.Payload, nil)
		if event.Type == "context_pressure" {
			payload["budgetPlan"] = record.Pressure.BudgetPlan
			payload["breakdown"] = state.LastStepBreakdown
			cloudAgentProjectProviderMetricTypes(payload, state.TokenAnchor)
		}
		state.event(run.ID, event.Type, payload)
	}
	state.LastStepEstimate, state.LastStepPressure = record.Estimate, &record.Pressure
	state.LastStepSourceBytes, state.LastStepSignature = record.SourceBytes, record.Signature
	state.LastStepModel, state.LastStepChannelID = record.Model, record.ChannelID
	state.LastStepWindowTokens = record.WindowTokens
	if !state.VisionRequestTail {
		state.cloudAgentRecordImageDeliverySHA(requestCanonical)
	}
}

func cloudAgentProjectProviderMetricTypes(payload map[string]any, anchor *cloudAgentTokenAnchor) {
	if anchor == nil || !anchor.Accepted || anchor.InputTokens <= 0 {
		return
	}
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

// Shared checkpoint/wire adapters; domain decisions execute through injected owners.
func mapStringValue(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}

func mapValue(values map[string]any, key string) any { return values[key] }
