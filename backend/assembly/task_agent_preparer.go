package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"

	billingapi "bashart/backend/capability/billing/api"
	generationapi "bashart/backend/capability/generation/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
)

// capabilityTaskPreparer is the composition-root preflight dispatcher. It
// routes the two frozen agent task capabilities to their real adapters and
// leaves every existing media/text capability on the unchanged taskPreparer.
// Task core itself never branches on an agent capability name: the generic
// mechanisms are the unbilled control-lease declaration and the ordinary
// text capability profile plus billing token quote.
type capabilityTaskPreparer struct {
	media *taskPreparer
}

func newCapabilityTaskPreparer(media *taskPreparer) *capabilityTaskPreparer {
	return &capabilityTaskPreparer{media: media}
}

func (p *capabilityTaskPreparer) Prepare(ctx context.Context, request taskapi.PrepareRequest) (taskapi.Prepared, error) {
	switch strings.ToLower(strings.TrimSpace(request.Capability)) {
	case "agent.run":
		return p.prepareRunControlLease(request)
	case "agent.model_step":
		return p.prepareModelStep(ctx, request)
	default:
		return p.media.Prepare(ctx, request)
	}
}

// prepareRunControlLease produces the explicitly unbilled control lease plan.
// It carries no price, no reservation and no generation profile: the Run's
// own definition/snapshot lives in the agent capability, this Task only owns
// its execution lease lifetime. The frozen input is the caller's control
// options plus the Run association so a replay stays byte-identical.
func (p *capabilityTaskPreparer) prepareRunControlLease(request taskapi.PrepareRequest) (taskapi.Prepared, error) {
	rawScope, ok := request.Options["scope"]
	if !ok {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent.run requires a frozen scope", taskapi.ErrInvalid)
	}
	scopeJSON, err := json.Marshal(rawScope)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent.run scope is not JSON serialisable", taskapi.ErrInvalid)
	}
	var scope agentWorkerScopeRef
	if err := json.Unmarshal(scopeJSON, &scope); err != nil || !agentWorkerScopeUsable(scope) {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent.run scope is invalid", taskapi.ErrInvalid)
	}
	input, err := json.Marshal(struct {
		RunID   string         `json:"run_id,omitempty"`
		Options map[string]any `json:"options"`
	}{RunID: request.BusinessRef, Options: map[string]any{"scope": map[string]string{"type": scope.Type, "id": scope.ID}}})
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: run control lease input cannot be frozen", taskapi.ErrInvalid)
	}
	plan, err := json.Marshal(struct {
		Kind       string `json:"kind"`
		Capability string `json:"capability"`
	}{Kind: "control_lease", Capability: "agent.run"})
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: run control lease plan cannot be frozen", taskapi.ErrInvalid)
	}
	operation := strings.TrimSpace(request.Operation)
	if operation == "" {
		operation = "run"
	}
	return taskapi.Prepared{
		TaskType: task.TypeForCapability("agent.run"), Capability: "agent.run", Operation: operation,
		InputJSON: string(input), PlanJSON: string(plan), Unbilled: true,
	}, nil
}

// prepareModelStep is the real text LLM step preflight: it validates a text
// logical model and route, freezes the text capability profile through the
// generation capability, and prices the token quote with the four frozen
// token tiers. The agent request object is frozen verbatim in the input JSON.
func (p *capabilityTaskPreparer) prepareModelStep(ctx context.Context, request taskapi.PrepareRequest) (taskapi.Prepared, error) {
	rawRequest, ok := request.Options["request"]
	if !ok {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent.model_step requires options.request", taskapi.ErrInvalid)
	}
	requestJSON, err := json.Marshal(rawRequest)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step request is not JSON serialisable", taskapi.ErrInvalid)
	}
	var requestObject map[string]json.RawMessage
	if err := json.Unmarshal(requestJSON, &requestObject); err != nil || requestObject == nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step request must be a JSON object", taskapi.ErrInvalid)
	}
	messagesRaw, ok := requestObject["messages"]
	if !ok {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step request requires messages", taskapi.ErrInvalid)
	}
	var messages []json.RawMessage
	if err := json.Unmarshal(messagesRaw, &messages); err != nil || len(messages) == 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step messages must be a non-empty array", taskapi.ErrInvalid)
	}
	var promptText strings.Builder
	if raw, ok := requestObject["system"]; ok {
		var system string
		if err := json.Unmarshal(raw, &system); err != nil {
			return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step system must be a string", taskapi.ErrInvalid)
		}
		promptText.WriteString(system)
	}
	for _, rawMessage := range messages {
		var message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(rawMessage, &message); err != nil || strings.TrimSpace(message.Role) == "" {
			return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step message must carry role and content", taskapi.ErrInvalid)
		}
		promptText.WriteString("\n")
		promptText.WriteString(message.Content)
	}
	var maxOutputTokens int64
	if raw, ok := requestObject["max_output_tokens"]; ok {
		var number json.Number
		if err := json.Unmarshal(raw, &number); err != nil {
			return taskapi.Prepared{}, fmt.Errorf("%w: max_output_tokens must be an integer", taskapi.ErrInvalid)
		}
		parsed, err := number.Int64()
		if err != nil || parsed <= 0 {
			return taskapi.Prepared{}, fmt.Errorf("%w: max_output_tokens must be a positive integer", taskapi.ErrInvalid)
		}
		maxOutputTokens = parsed
	}
	var stepIndex *int64
	if raw, ok := request.Options["step_index"]; ok {
		if parsed, ok := numericInt64(raw); ok && parsed >= 0 {
			stepIndex = &parsed
		}
	}

	// --- real text capability preflight: logical model -> route -> generation
	// profile freeze (the text capability adapter, never a media profile) ---
	model, err := p.media.resolveModel(ctx, strings.TrimSpace(request.Model))
	if err != nil {
		return taskapi.Prepared{}, err
	}
	if !model.Enabled || !strings.EqualFold(model.Capability, "text") {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent.model_step requires an enabled text logical model", taskapi.ErrInvalid)
	}
	resolved, err := p.media.logical.Resolve(ctx, model.ID, "default", seedFor(request.TaskID))
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: logical route resolution failed: %v", taskapi.ErrInvalid, err)
	}
	channelModel, err := p.media.channelAdmin.ChannelModelByID(ctx, resolved.ChannelModelID)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: routed channel model is unavailable: %v", taskapi.ErrInvalid, err)
	}
	if !channelModel.Enabled || !strings.EqualFold(channelModel.Capability, "text") ||
		strings.TrimSpace(channelModel.Protocol) == "" {
		return taskapi.Prepared{}, fmt.Errorf("%w: routed channel model is disabled or incomplete for text", taskapi.ErrInvalid)
	}
	var spec generationapi.CapabilitySpec
	if err := json.Unmarshal([]byte(resolved.CapabilitySpecJSON), &spec); err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: text capability profile is malformed", taskapi.ErrInvalid)
	}
	if !strings.EqualFold(spec.Capability, "text") {
		return taskapi.Prepared{}, fmt.Errorf("%w: capability profile does not match text", taskapi.ErrInvalid)
	}
	providerModelKey := strings.TrimSpace(channelModel.ProviderModelKey)
	if providerModelKey == "" {
		providerModelKey = strings.TrimSpace(channelModel.ModelKey)
	}
	if providerModelKey == "" {
		return taskapi.Prepared{}, fmt.Errorf("%w: routed channel model has no provider model key", taskapi.ErrInvalid)
	}
	frozen, err := p.media.generation.Freeze(&spec, generationapi.SubmissionRequest{
		Capability: "text", Model: providerModelKey, Operation: "text", Options: nil,
	}, int64(spec.Version))
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: %w", taskapi.ErrInvalid, err)
	}

	// --- four-tier token pricing from the frozen SKU/model prices ---
	skus, err := p.media.logical.PriceSKUs(ctx, resolved.Revision.ID)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: price sku lookup failed: %v", taskapi.ErrInvalid, err)
	}
	tokenSKUs := make([]logicalmodelapi.PriceSKU, 0, len(skus))
	for _, sku := range skus {
		if sku.Enabled && (strings.TrimSpace(sku.BillingMode) == "" || strings.EqualFold(sku.BillingMode, "token")) {
			tokenSKUs = append(tokenSKUs, sku)
		}
	}
	sku := selectPriceSKU(tokenSKUs, "", 0)
	mode := effectiveBillingMode(sku, &model, channelModel, "text")
	if mode != "token" {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent.model_step requires token billing, got %q", taskapi.ErrInvalid, mode)
	}
	var (
		skuInput, skuOutput, skuCached int64
	)
	if sku != nil {
		skuInput, skuOutput, skuCached = sku.InputTokenPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.CachedTokenPriceMicrocredits
	}
	inputPrice := firstPositivePrice(skuInput, model.InputPriceMicrocredits, model.UnitPriceMicrocredits)
	outputPrice := firstPositivePrice(skuOutput, model.OutputPriceMicrocredits)
	cachedPrice := firstPositivePrice(skuCached, model.CachedPriceMicrocredits)
	cacheWritePrice := model.CacheWritePriceMicrocredits
	if inputPrice <= 0 || outputPrice <= 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: text model has no frozen input/output token price", taskapi.ErrInvalid)
	}
	multiplier, err := p.media.logical.EffectiveMultiplier(ctx, "default", model.Code)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: group multiplier lookup failed: %v", taskapi.ErrInvalid, err)
	}
	currency := strings.TrimSpace(channelModel.PriceCurrency)
	if currency == "" {
		currency = "CNY"
	}
	quote, err := p.media.billing.Quote(ctx, billingapi.QuoteRequest{
		Capability: "text", BillingMode: "token", Text: promptText.String(), MaxOutputTokens: maxOutputTokens,
		MultiplierBPS: multiplier, PriceCurrency: currency,
		InputTokenPriceMicrocredits:      bigOfInt64(inputPrice),
		OutputTokenPriceMicrocredits:     bigOfInt64(outputPrice),
		CachedTokenPriceMicrocredits:     bigOfInt64(cachedPrice),
		CacheWriteTokenPriceMicrocredits: bigOfInt64(cacheWritePrice),
	})
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: billing quote failed: %v", taskapi.ErrInvalid, err)
	}
	amount, err := bigToInt64(quote.Microcredits)
	if err != nil || amount <= 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: quoted amount is not a positive int64", taskapi.ErrInvalid)
	}
	rate, err := bigToInt64(quote.CurrencyRateMicrocredits)
	if err != nil || rate < 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: quoted currency rate is invalid", taskapi.ErrInvalid)
	}
	snapshot := taskapi.ReserveSnapshot{
		Capability: "agent.model_step", BillingMode: quote.BillingMode, Microcredits: amount,
		ChargeLimitSet: true, ChargeLimitMicrocredits: amount, MultiplierBPS: quote.MultiplierBPS,
		UserGroup: "default", PriceCurrency: currency, CurrencyRateMicrocredits: rate,
		InputTokenPriceMicrocredits: inputPrice, OutputTokenPriceMicrocredits: outputPrice,
		CachedTokenPriceMicrocredits: cachedPrice, CacheWriteTokenPriceMicrocredits: cacheWritePrice,
	}
	if sku != nil {
		snapshot.PriceTierID, snapshot.PriceTierVersion = sku.ID, sku.Version
	}
	inputJSON, err := json.Marshal(struct {
		RunID     string          `json:"run_id,omitempty"`
		StepID    string          `json:"step_id,omitempty"`
		StepIndex *int64          `json:"step_index,omitempty"`
		Request   json.RawMessage `json:"request"`
	}{RunID: request.BusinessRef, StepID: request.OperationID, StepIndex: stepIndex, Request: requestJSON})
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step input cannot be frozen", taskapi.ErrInvalid)
	}
	planJSON, err := json.Marshal(struct {
		Capability             string                         `json:"capability"`
		Operation              string                         `json:"operation"`
		Model                  string                         `json:"model"`
		Protocol               string                         `json:"protocol"`
		LogicalModelID         string                         `json:"logical_model_id"`
		LogicalModelRevisionID string                         `json:"logical_model_revision_id"`
		RouteID                string                         `json:"route_id"`
		ChannelID              string                         `json:"channel_id"`
		ChannelModelID         string                         `json:"channel_model_id"`
		MaxOutputTokens        int64                          `json:"max_output_tokens,omitempty"`
		Frozen                 generationapi.FrozenSubmission `json:"frozen"`
	}{
		Capability: "agent.model_step", Operation: "model_step", Model: providerModelKey,
		Protocol: channelModel.Protocol, LogicalModelID: resolved.LogicalModel.ID,
		LogicalModelRevisionID: resolved.Revision.ID, RouteID: resolved.Route.ID,
		ChannelID: resolved.ChannelID, ChannelModelID: resolved.ChannelModelID,
		MaxOutputTokens: maxOutputTokens, Frozen: frozen,
	})
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: agent model-step plan cannot be frozen", taskapi.ErrInvalid)
	}
	return taskapi.Prepared{
		TaskType: task.TypeForCapability("agent.model_step"), Capability: "agent.model_step", Operation: "model_step",
		LogicalModelID: resolved.LogicalModel.ID, LogicalModelRevisionID: resolved.Revision.ID,
		RouteID: resolved.Route.ID, ChannelModelID: resolved.ChannelModelID, ChannelID: resolved.ChannelID,
		Model: providerModelKey, Protocol: channelModel.Protocol,
		InputJSON: string(inputJSON), PlanJSON: string(planJSON),
		ChargeMicrocredits: amount, MultiplierBPS: quote.MultiplierBPS, Reserve: snapshot,
	}, nil
}

func bigOfInt64(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}
