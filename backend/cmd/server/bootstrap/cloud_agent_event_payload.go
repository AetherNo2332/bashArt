package bootstrap

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionevent"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
)

func cloudAgentBoundEventPayload(payload map[string]any) map[string]any {
	raw, err := json.Marshal(payload)
	if err != nil {
		return payload
	}
	bounded, err := sessionevent.BoundPayload(raw, cloudAgentEventPayloadLimitBytes)
	if err != nil || len(raw) <= cloudAgentEventPayloadLimitBytes {
		return payload
	}
	var value map[string]any
	if json.Unmarshal(bounded, &value) != nil {
		return payload
	}
	if size, ok := value["payloadSlimmedBytes"].(float64); ok {
		value["payloadSlimmedBytes"] = int(size)
	}
	return value
}

func cloudAgentDecodeEventPayload(raw json.RawMessage) (map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var payload map[string]any
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	normalized, _ := cloudAgentNormalizeEventNumbers(payload).(map[string]any)
	return normalized, nil
}

// Event numbers retain int64 when int cannot represent them, unlike metrics.
func cloudAgentNormalizeEventNumbers(value any) any {
	switch typed := value.(type) {
	case json.Number:
		if number, err := typed.Int64(); err == nil {
			if int64(int(number)) == number {
				return int(number)
			}
			return number
		}
		if number, err := typed.Float64(); err == nil {
			return number
		}
		return typed.String()
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = cloudAgentNormalizeEventNumbers(item)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = cloudAgentNormalizeEventNumbers(item)
		}
		return result
	default:
		return value
	}
}

// Historical in-process query result codec; no query or pricing decisions.
func decodeCloudAgentQuery[T any](raw json.RawMessage) (any, error) {
	var err error
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	if _, multi := fields["groups"]; !multi {
		var result T
		err = json.Unmarshal(raw, &result)
		normalizeCloudAgentModelQuery(any(&result))
		return &result, err
	}
	var result map[string]any
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	var groups []json.RawMessage
	if err = json.Unmarshal(fields["groups"], &groups); err != nil {
		return nil, err
	}
	values := make([]map[string]any, 0, len(groups))
	for _, body := range groups {
		var group map[string]any
		var encoded struct {
			Group, RowCount int
			RowIDs          []string `json:"rowIds"`
			Catalog         T
			Quote           *legacyStoryboardGroupQuote `json:"quote"`
		}
		if err = json.Unmarshal(body, &group); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(body, &encoded); err != nil {
			return nil, err
		}
		normalizeCloudAgentModelQuery(any(&encoded.Catalog))
		group["group"], group["rowCount"], group["rowIds"], group["catalog"] = encoded.Group, encoded.RowCount, encoded.RowIDs, &encoded.Catalog
		if specs, ok := group["resolvedSpecs"].(map[string]any); ok {
			group["resolvedSpecs"] = legacyIntegralNumbers(specs)
		}
		if encoded.Quote != nil {
			group["quote"] = encoded.Quote.compatibilityValue()
		}
		values = append(values, group)
	}
	result["groups"] = values
	for _, key := range []string{"totalRows", "requestedRows", "resolvedRows", "failedRows"} {
		var value int
		if err = json.Unmarshal(fields[key], &value); err != nil {
			return nil, err
		}
		result[key] = value
	}
	if rows, ok := result["rows"].([]any); ok {
		for _, item := range rows {
			if row, ok := item.(map[string]any); ok {
				if group, ok := row["group"].(float64); ok {
					row["group"] = int(group)
				}
			}
		}
	}
	return result, nil
}

// normalizeCloudAgentModelQuery restores the typed detail fields that the
// historical query projection returned before the domain port switched to
// json.RawMessage.
func normalizeCloudAgentModelQuery(value any) {
	result, ok := value.(*cloudAgentModelQueryResult)
	if !ok || result == nil {
		return
	}
	for index := range result.Models {
		detail := result.Models[index].Details
		if detail == nil {
			continue
		}
		for _, combination := range detail.BillableCombinations {
			selector, ok := combination["selector"].(map[string]any)
			if !ok {
				continue
			}
			typed := make(map[string]string, len(selector))
			for key, item := range selector {
				if text, ok := item.(string); ok {
					typed[key] = text
				}
			}
			combination["selector"] = typed
		}
	}
}

// Query specs restore int only for integral float64 values in the int32 range;
// larger values and fractions retain float64, including on 64-bit hosts.
func legacyIntegralNumbers(value any) any {
	switch item := value.(type) {
	case map[string]any:
		for key, field := range item {
			item[key] = legacyIntegralNumbers(field)
		}
		return item
	case []any:
		for index, field := range item {
			item[index] = legacyIntegralNumbers(field)
		}
		return item
	case float64:
		if item == math.Trunc(item) && item >= math.MinInt32 && item <= math.MaxInt32 {
			return int(item)
		}
		return item
	}
	return value
}

type legacyStoryboardGroupQuote mediaflow.ModelGroupQuote

// Preserve int64 prices and []map[string]any without a JSON/float64 round trip.
func (quote legacyStoryboardGroupQuote) compatibilityValue() map[string]any {
	values := make([]map[string]any, 0, len(quote.Quotes))
	for _, item := range quote.Quotes {
		values = append(values, map[string]any{
			"selectionId": item.SelectionID, "rowCount": item.RowCount,
			"amountMicrocredits": item.AmountMicrocredits, "estimated": item.Estimated,
		})
	}
	return map[string]any{"rowCount": quote.RowCount, "complete": quote.Complete, "quotes": values}
}

func cloudAgentLegacyGroupQuoteResult(group *mediaflow.ModelGroupQuote, err error) map[string]any {
	if err != nil || group == nil {
		return nil
	}
	return legacyStoryboardGroupQuote(*group).compatibilityValue()
}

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
	ParameterContract     string                                 `json:"parameterContract,omitempty"`
	ParameterContractNote string                                 `json:"parameterContractNote,omitempty"`
	SubmittableFields     []string                               `json:"submittableFields"`
	InputConstraints      map[string]generation.InputConstraint  `json:"inputConstraints,omitempty"`
	OptionConstraints     map[string]generation.OptionConstraint `json:"optionConstraints,omitempty"`
	ImageSize             *logicalmodel.CapabilityImageSize      `json:"imageSize,omitempty"`
	ImageParameters       any                                    `json:"imageParameters,omitempty"`
	BillableCombinations  []map[string]any                       `json:"billableCombinations,omitempty"`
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

func canvasReadPortObject(raw json.RawMessage) map[string]any {
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		panic(err)
	}
	return object
}
func canvasReadPortJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
func canvasRuleResult(raw json.RawMessage, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	var result any
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return result, nil
}

func canvasRuleMust[T any](raw json.RawMessage, err error) T {
	if err != nil {
		panic(err)
	}
	var result T
	if err := json.Unmarshal(raw, &result); err != nil {
		panic(err)
	}
	return result
}

// canvasRuleLegacyResult preserves the slice element types that the legacy
// in-process Director result exposed before the domain port moved to
// json.RawMessage. Callers outside this compatibility layer should use the
// transport-neutral canvasRuleResult.
func canvasRuleLegacyResult(raw json.RawMessage, err error) (any, error) {
	result, err := canvasRuleResult(raw, err)
	if err != nil {
		return nil, err
	}
	return normalizeCanvasRuleLegacyValue(result), nil
}

func canvasRuleLegacyArrangeResult(raw json.RawMessage, err error) (any, error) {
	value, err := canvasRuleLegacyResult(raw, err)
	if err != nil {
		return nil, err
	}
	result, _ := value.(map[string]any)
	for _, key := range []string{"moved", "wouldMove"} {
		if number, ok := result[key].(float64); ok && number == float64(int(number)) {
			result[key] = int(number)
		}
	}
	for _, key := range []string{"groups", "nodeIds", "skipped"} {
		if items, ok := result[key].([]any); ok {
			values := make([]string, 0, len(items))
			for _, item := range items {
				if text, ok := item.(string); ok {
					values = append(values, text)
				}
			}
			result[key] = values
		}
	}
	return result, nil
}

func canvasRuleLegacyPreflightResult(raw json.RawMessage, err error) (any, error) {
	value, err := canvasRuleLegacyResult(raw, err)
	if err != nil {
		return nil, err
	}
	result, _ := value.(map[string]any)
	for _, key := range []string{"failed", "warnings", "total"} {
		if number, ok := result[key].(float64); ok && number == float64(int(number)) {
			result[key] = int(number)
		}
	}
	if items, ok := result["items"].([]map[string]any); ok {
		for _, item := range items {
			if number, ok := item["index"].(float64); ok && number == float64(int(number)) {
				item["index"] = int(number)
			}
			if issues, ok := item["issues"].([]any); ok {
				values := make([]string, 0, len(issues))
				for _, issue := range issues {
					if text, ok := issue.(string); ok {
						values = append(values, text)
					}
				}
				item["issues"] = values
			}
		}
		result["items"] = items
	}
	if issues, ok := result["budgetIssues"].([]any); ok {
		values := make([]string, 0, len(issues))
		for _, issue := range issues {
			if text, ok := issue.(string); ok {
				values = append(values, text)
			}
		}
		result["budgetIssues"] = values
	}
	return result, nil
}

// Only nonempty all-object arrays become []map[string]any; empty and mixed
// arrays retain []any. Numeric restoration belongs to the specific result codec.
func normalizeCanvasRuleLegacyValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = normalizeCanvasRuleLegacyValue(item)
		}
		return result
	case []any:
		items := make([]any, len(typed))
		objects := make([]map[string]any, 0, len(typed))
		allObjects := len(typed) > 0
		for index, item := range typed {
			normalized := normalizeCanvasRuleLegacyValue(item)
			items[index] = normalized
			object, ok := normalized.(map[string]any)
			if !ok {
				allObjects = false
			} else if allObjects {
				objects = append(objects, object)
			}
		}
		if allObjects {
			return objects
		}
		return items
	default:
		return value
	}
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

// Metrics preserve the historical int cast for Int64 values and float64 for
// fractions; this intentionally differs from event and query-spec codecs.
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

type cloudAgentUsagePressure struct{ state *cloudAgentRuntime }

func (h cloudAgentUsagePressure) CompletedRequestPressure(measurement agentruntime.UsageMeasurement) (json.RawMessage, error) {
	state := *h.state
	state.TokenAnchor = measurement.Anchor
	pressure := cloudAgentContextPressure{EstimatedInputTokens: measurement.EstimatedInputTokens}
	if state.LastStepPressure != nil {
		pressure = *state.LastStepPressure
	}
	return json.Marshal(cloudAgentContextPressurePayload(pressure, &state))
}

func cloudAgentApplyUsageEvents(runID string, state *cloudAgentRuntime, result agentruntime.UsageRecording) {
	for _, event := range agentruntime.NormalizeUsageRecording(result) {
		payload := contextMetricResult(event.Payload, nil)
		if usage := event.ProviderUsage; usage != nil {
			payload["pressureTokens"], payload["normalizedInputTokens"] = usage.PressureTokens, usage.NormalizedInputTokens
			if _, ok := payload["tokenUsage"]; ok {
				payload["tokenUsage"] = cloudAgentMetricMap(usage.TokenUsage)
			}
			if _, ok := payload["providerUsage"]; ok {
				payload["providerUsage"] = cloudAgentMetricMap(usage.ProviderUsage)
			}
		}
		state.event(runID, event.Kind, payload)
	}
}

func cloudAgentMetricMap(values map[string]int64) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func (s *Host) recordCloudAgentTokenAnchorWithRepository(store agentruntime.UsageTaskStore, userID string, state *cloudAgentRuntime) {
	if s == nil || state == nil {
		return
	}
	result, err := agentruntime.PlanUsageRecording(agentruntime.NewTaskUsagePort(store, userID), cloudAgentUsagePressure{state}, agentruntime.UsageRequest{TaskID: state.LastStepTaskID, Operation: state.LastStepOperation, Step: state.Step, EstimatedTokens: state.LastStepEstimate, SourceBytes: state.LastStepSourceBytes, WindowTokens: state.LastStepWindowTokens, Signature: state.LastStepSignature, Model: state.LastStepModel, ChannelID: state.LastStepChannelID, Selection: cloudAgentAnchorSelection(state.Request), Anchor: state.TokenAnchor})
	if err != nil {
		return
	}
	state.LastStepModel, state.LastStepChannelID, state.TokenAnchor = result.Decision.Model, result.Decision.ChannelID, result.Decision.Anchor
	cloudAgentApplyUsageEvents(state.RuntimeRunID, state, result)
}

func cloudAgentProjectProviderMetricTypes(payload map[string]any, anchor *cloudAgentTokenAnchor) {
	usage, ok := agentruntime.ProviderUsageMetricsFor(anchor)
	if !ok {
		return
	}
	payload["pressureTokens"], payload["normalizedInputTokens"] = usage.PressureTokens, usage.NormalizedInputTokens
	if _, ok := payload["tokenUsage"]; ok {
		payload["tokenUsage"] = cloudAgentMetricMap(usage.TokenUsage)
	}
	if _, ok := payload["providerUsage"]; ok {
		payload["providerUsage"] = cloudAgentMetricMap(usage.ProviderUsage)
	}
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

func cloudAgentNoteContextWindowResolved(runID string, state *cloudAgentRuntime, pressure cloudAgentContextPressure) {
	if state == nil {
		return
	}
	if event, ok := agentcontext.WindowResolvedEvent(runID, state.ContextWindowKnown, pressure); ok {
		state.ContextWindowKnown = true
		state.event(runID, event.Type, contextMetricResult(event.Payload, nil))
	}
}
