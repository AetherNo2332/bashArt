package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/channeladmin"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	"bashart/backend/capability/logicalmodel"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	fsubmission "bashart/backend/foundation/submission"
)

// taskPreparer is the one Preflight adapter: generation profile validation,
// logical route selection and billing quotation, in that order, with no writes.
type taskPreparer struct {
	logical      *logicalmodel.Module
	channelAdmin *channeladmin.Module
	generation   *generation.Module
	billing      *billing.Module
	now          func() time.Time
}

// preparedInput is the sanitized prompt/reference snapshot the worker reads.
type preparedInput struct {
	Prompt     string              `json:"prompt"`
	References []taskapi.Reference `json:"references,omitempty"`
	Options    map[string]any      `json:"options,omitempty"`
	Width      int                 `json:"width,omitempty"`
	Height     int                 `json:"height,omitempty"`
	Resolution string              `json:"resolution,omitempty"`
	// Snapshot is the consumer's frozen generic submission, carried verbatim
	// when present. It is opaque to task: preflight neither rewrites nor
	// re-interprets it.
	Snapshot *fsubmission.Submission `json:"snapshot,omitempty"`
}

// preparedPlan freezes the provider route and the generation profile snapshot.
type preparedPlan struct {
	Capability   string                         `json:"capability"`
	Operation    string                         `json:"operation"`
	Model        string                         `json:"model"`
	Protocol     string                         `json:"protocol"`
	Resolution   string                         `json:"resolution,omitempty"`
	Width        int                            `json:"width,omitempty"`
	Height       int                            `json:"height,omitempty"`
	VideoSeconds float64                        `json:"video_seconds,omitempty"`
	ImageCount   int                            `json:"image_count,omitempty"`
	Options      map[string]any                 `json:"options,omitempty"`
	Frozen       generationapi.FrozenSubmission `json:"frozen"`
	// Settle is the measured-usage hint billing settles against. It is derived
	// from the same trusted quote that placed the hold (fixed: zero; token:
	// quoted tokens; per_second: billed seconds), never from client money.
	// The short wire names keep the secret scrubber from mistaking a token
	// count for a credential ("*_tokens" keys are redacted in stored JSON).
	Settle planUsage `json:"settle"`
}

// planUsage is the stored settlement hint. Its JSON field names deliberately
// do not contain credential-looking words: intake scrubs the plan before it is
// persisted.
type planUsage struct {
	Input    int64 `json:"u_in,omitempty"`
	Output   int64 `json:"u_out,omitempty"`
	Cached   int64 `json:"u_cached,omitempty"`
	CacheW   int64 `json:"u_cw,omitempty"`
	Duration int64 `json:"u_ms,omitempty"`
}

func planUsageOf(usage taskapi.Usage) planUsage {
	return planUsage{Input: usage.InputTokens, Output: usage.OutputTokens, Cached: usage.CachedTokens,
		CacheW: usage.CacheWriteTokens, Duration: usage.ActualDurationMillis}
}

func (u planUsage) taskUsage() taskapi.Usage {
	return taskapi.Usage{InputTokens: u.Input, OutputTokens: u.Output, CachedTokens: u.Cached,
		CacheWriteTokens: u.CacheW, ActualDurationMillis: u.Duration}
}

func (p *taskPreparer) Prepare(ctx context.Context, request taskapi.PrepareRequest) (taskapi.Prepared, error) {
	capability := strings.ToLower(strings.TrimSpace(request.Capability))
	options := cloneOptions(request.Options)
	resolution := strings.TrimSpace(request.Resolution)
	if resolution == "" {
		if raw, ok := options["resolution"].(string); ok {
			resolution = strings.TrimSpace(raw)
		}
	}
	delete(options, "resolution")
	if seconds, ok := options["seconds"]; ok {
		if _, exists := options["videoSeconds"]; !exists {
			options["videoSeconds"] = seconds
		}
		delete(options, "seconds")
	}
	model, err := p.resolveModel(ctx, strings.TrimSpace(request.Model))
	if err != nil {
		return taskapi.Prepared{}, err
	}
	if !strings.EqualFold(model.Capability, capability) || !model.Enabled {
		return taskapi.Prepared{}, fmt.Errorf("%w: logical model is disabled or serves a different capability", taskapi.ErrInvalid)
	}
	resolved, err := p.logical.Resolve(ctx, model.ID, "default", seedFor(request.TaskID))
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: logical route resolution failed: %v", taskapi.ErrInvalid, err)
	}
	channelModel, err := p.channelAdmin.ChannelModelByID(ctx, resolved.ChannelModelID)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: routed channel model is unavailable: %v", taskapi.ErrInvalid, err)
	}
	if !channelModel.Enabled || !strings.EqualFold(channelModel.Capability, capability) ||
		strings.TrimSpace(channelModel.Protocol) == "" {
		return taskapi.Prepared{}, fmt.Errorf("%w: routed channel model is disabled or incomplete", taskapi.ErrInvalid)
	}
	var spec generationapi.CapabilitySpec
	if err := json.Unmarshal(resolved.CapabilitySpec, &spec); err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: capability profile is malformed", taskapi.ErrInvalid)
	}
	if !strings.EqualFold(spec.Capability, capability) {
		return taskapi.Prepared{}, fmt.Errorf("%w: capability profile does not match the requested capability", taskapi.ErrInvalid)
	}
	providerModelKey := strings.TrimSpace(channelModel.ProviderModelKey)
	if providerModelKey == "" {
		providerModelKey = strings.TrimSpace(channelModel.ModelKey)
	}
	if providerModelKey == "" {
		return taskapi.Prepared{}, fmt.Errorf("%w: routed channel model has no provider model key", taskapi.ErrInvalid)
	}
	refs := make([]generationapi.ReferenceInput, 0, len(request.References))
	for _, ref := range request.References {
		role := strings.ToLower(strings.TrimSpace(ref.Role))
		role = strings.ReplaceAll(role, "-", "_")
		if role != "" {
			role = p.generation.NormalizeReferenceRole(role)
		}
		refs = append(refs, generationapi.ReferenceInput{Kind: strings.ToLower(strings.TrimSpace(ref.Kind)), Role: role, ID: ref.ResourceID})
	}
	frozen, err := p.generation.Freeze(&spec, generationapi.SubmissionRequest{
		Capability: capability, Model: providerModelKey, Operation: strings.TrimSpace(request.Operation),
		Resolution: resolution, Width: request.Width, Height: request.Height,
		References: refs, Options: options,
	}, int64(spec.Version))
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: %w", taskapi.ErrInvalid, err)
	}
	imageCount := 1
	explicitImageCount := int64(0)
	if raw, ok := options["count"]; ok {
		n, valid := numericInt64(raw)
		if !valid || n < 1 || n > 20 {
			return taskapi.Prepared{}, fmt.Errorf("%w: count must be 1..20", taskapi.ErrInvalid)
		}
		imageCount = int(n)
		// Only an explicit image count is a persisted billing quantity fact.
		// The default 1 above still drives the image quote/worker plan, but a
		// missing count must not be fabricated into the order snapshot.
		if capability == "image" {
			explicitImageCount = n
		}
	}
	seconds := 0.0
	if raw, ok := options["videoSeconds"]; ok {
		switch typed := raw.(type) {
		case float64:
			seconds = typed
		case int:
			seconds = float64(typed)
		case int64:
			seconds = float64(typed)
		case json.Number:
			seconds, _ = typed.Float64()
		}
	}
	skus, err := p.logical.PriceSKUs(ctx, resolved.Revision.ID)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: price sku lookup failed: %v", taskapi.ErrInvalid, err)
	}
	sku := selectPriceSKU(skus, frozen.Resolution, seconds)
	mode := effectiveBillingMode(sku, &model, channelModel, capability)
	unit := priceForMode(mode, capability, &model, sku)
	if unit <= 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: no positive unit price is configured", taskapi.ErrInvalid)
	}
	multiplier, err := p.logical.EffectiveMultiplier(ctx, "default", model.Code)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: group multiplier lookup failed: %v", taskapi.ErrInvalid, err)
	}
	currency := strings.TrimSpace(channelModel.PriceCurrency)
	if currency == "" {
		currency = "CNY"
	}
	var unitBig big.Int
	unitBig.SetInt64(unit)
	quoteRequest := billingapi.QuoteRequest{
		Capability: capability, BillingMode: mode, Text: request.Prompt,
		MultiplierBPS: multiplier, PriceCurrency: currency,
	}
	durationMillis := int64(0)
	videoSeconds := int64(0)
	if capability == "video" && seconds > 0 {
		durationMillis = int64(math.Round(seconds * 1000))
	}
	if seconds > 0 {
		videoSeconds = int64(math.Round(seconds))
	}
	pixels := int64(0)
	if frozen.Width > 0 && frozen.Height > 0 {
		pixels = int64(frozen.Width) * int64(frozen.Height)
	}
	switch mode {
	case "token":
		quoteRequest.TokenMicrocredits = unitBig
		if capability == "video" {
			quoteRequest.VideoMillis = durationMillis
			quoteRequest.VideoPixels = pixels
		}
	case "per_second":
		quoteRequest.UnitPriceMicrocredits = unitBig
		quoteRequest.DurationMillis = durationMillis
	case "fixed":
		quoteRequest.UnitPriceMicrocredits = unitBig
		if capability == "image" {
			quoteRequest.ImageCount = imageCount
		}
	}
	quote, err := p.billing.Quote(ctx, quoteRequest)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: billing quote failed: %v", taskapi.ErrInvalid, err)
	}
	amount, err := bigToInt64(quote.Microcredits)
	if err != nil || amount <= 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: quoted amount is not a positive int64", taskapi.ErrInvalid)
	}
	usage := usageForQuote(capability, quote)
	snapshot := taskapi.ReserveSnapshot{
		Capability: capability, BillingMode: quote.BillingMode,
		Model:                   providerModelKey,
		LogicalModelID:          resolved.LogicalModel.ID,
		ChannelID:               resolved.ChannelID,
		ChannelModelID:          resolved.ChannelModelID,
		Resolution:              frozen.Resolution,
		VideoSeconds:            videoSeconds,
		Quantity:                explicitImageCount,
		Microcredits:            amount,
		ChargeLimitSet:          true,
		ChargeLimitMicrocredits: amount,
		MultiplierBPS:           quote.MultiplierBPS, UserGroup: "default", PriceCurrency: currency,
		ReferenceVideoDurationMillis: durationMillis, ReferenceVideoPixels: pixels,
	}
	if sku != nil {
		snapshot.PriceTierID = sku.ID
		snapshot.PriceTierVersion = sku.Version
	}
	quotedUnit, err := bigToInt64(quote.UnitPriceMicrocredits)
	if err != nil || quotedUnit < 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: quoted unit price is not a non-negative int64", taskapi.ErrInvalid)
	}
	rate, err := bigToInt64(quote.CurrencyRateMicrocredits)
	if err != nil || rate < 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: quoted currency rate is not a non-negative int64", taskapi.ErrInvalid)
	}
	snapshot.CurrencyRateMicrocredits = rate
	if mode == "token" {
		// The quote used one flat token price for both directions, so the
		// settle snapshot records the same unit in every tier. Settlement then
		// prices the measured tokens with exactly the quote's formula.
		snapshot.InputTokenPriceMicrocredits = unit
		snapshot.OutputTokenPriceMicrocredits = unit
		snapshot.CachedTokenPriceMicrocredits = unit
		snapshot.CacheWriteTokenPriceMicrocredits = unit
		if capability == "video" {
			total := int64(0)
			for _, line := range quote.Lines {
				total += line.Quantity
			}
			snapshot.VideoFormulaTokens = total
		}
	} else {
		snapshot.UnitPriceMicrocredits = unit
	}
	plan := preparedPlan{
		Capability: capability, Operation: frozen.Operation, Model: providerModelKey,
		Protocol: strings.TrimSpace(channelModel.Protocol), Resolution: frozen.Resolution,
		Width: frozen.Width, Height: frozen.Height, VideoSeconds: seconds, ImageCount: imageCount,
		Options: options, Frozen: frozen, Settle: planUsageOf(usage),
	}
	input := preparedInput{
		Prompt: request.Prompt, References: append([]taskapi.Reference(nil), request.References...),
		Options: options, Width: frozen.Width, Height: frozen.Height, Resolution: frozen.Resolution,
		Snapshot: request.Snapshot,
	}
	for i := range input.References {
		input.References[i].Kind = strings.ToLower(strings.TrimSpace(input.References[i].Kind))
		input.References[i].Role = p.generation.NormalizeReferenceRole(input.References[i].Role)
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: input snapshot encode failed", taskapi.ErrInvalid)
	}
	planJSON, err := json.Marshal(plan)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: plan snapshot encode failed", taskapi.ErrInvalid)
	}
	return taskapi.Prepared{
		TaskType: task.TypeForCapability(capability), Capability: capability, Operation: frozen.Operation,
		LogicalModelID: resolved.LogicalModel.ID, LogicalModelRevisionID: resolved.Revision.ID,
		RouteID: resolved.Route.ID, ChannelModelID: resolved.ChannelModelID, ChannelID: resolved.ChannelID,
		Model: providerModelKey, Protocol: plan.Protocol,
		InputJSON: string(inputJSON), PlanJSON: string(planJSON),
		ChargeMicrocredits: amount, MultiplierBPS: quote.MultiplierBPS,
		Reserve: snapshot,
	}, nil
}

func (p *taskPreparer) resolveModel(ctx context.Context, modelRef string) (logicalmodelapi.LogicalModel, error) {
	if modelRef == "" {
		return logicalmodelapi.LogicalModel{}, fmt.Errorf("%w: logical model is required", taskapi.ErrInvalid)
	}
	if model, err := p.logical.Model(ctx, modelRef); err == nil && model.ID != "" {
		return model, nil
	}
	if model, err := p.logical.ModelByCode(ctx, modelRef); err == nil && model.ID != "" {
		return model, nil
	}
	return logicalmodelapi.LogicalModel{}, fmt.Errorf("%w: logical model %q was not found", taskapi.ErrInvalid, modelRef)
}

func seedFor(value string) int64 {
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte(value))
	return int64(hasher.Sum64() & 0x7fffffffffffffff)
}

func cloneOptions(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func selectPriceSKU(skus []logicalmodelapi.PriceSKU, resolution string, seconds float64) *logicalmodelapi.PriceSKU {
	bestScore := -1
	var best *logicalmodelapi.PriceSKU
	for i := range skus {
		sku := &skus[i]
		if !sku.Enabled {
			continue
		}
		var selector map[string]any
		if raw := strings.TrimSpace(string(sku.Selector)); raw != "" && raw != "null" {
			if err := json.Unmarshal(sku.Selector, &selector); err != nil {
				continue
			}
		}
		score := 0
		matched := true
		for key, value := range selector {
			switch strings.ToLower(key) {
			case "resolution":
				wanted, _ := value.(string)
				if !strings.EqualFold(strings.TrimSpace(wanted), strings.TrimSpace(resolution)) {
					matched = false
				} else {
					score++
				}
			case "videoseconds":
				var wanted float64
				switch typed := value.(type) {
				case float64:
					wanted = typed
				case int:
					wanted = float64(typed)
				}
				if math.Abs(wanted-seconds) > 0.0001 {
					matched = false
				} else {
					score++
				}
			}
			if !matched {
				break
			}
		}
		if matched && score > bestScore {
			bestScore = score
			best = sku
		}
	}
	return best
}

func unitPrice(capability string, model *logicalmodelapi.LogicalModel, sku *logicalmodelapi.PriceSKU) int64 {
	firstPositive := func(values ...int64) int64 {
		for _, value := range values {
			if value > 0 {
				return value
			}
		}
		return 0
	}
	if capability == "image" {
		if sku != nil {
			if price := firstPositive(sku.UnitPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.InputTokenPriceMicrocredits); price > 0 {
				return price
			}
		}
		return firstPositive(model.UnitPriceMicrocredits, model.OutputTokenPriceMicrocredits, model.InputTokenPriceMicrocredits)
	}
	if capability == "video" {
		if sku != nil {
			if price := firstPositive(sku.OutputTokenPriceMicrocredits, sku.UnitPriceMicrocredits, sku.InputTokenPriceMicrocredits); price > 0 {
				return price
			}
		}
		return firstPositive(model.OutputTokenPriceMicrocredits, model.UnitPriceMicrocredits, model.InputTokenPriceMicrocredits)
	}
	if capability == "text" {
		if sku != nil {
			if price := firstPositive(sku.InputTokenPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.UnitPriceMicrocredits); price > 0 {
				return price
			}
		}
		return firstPositive(model.InputTokenPriceMicrocredits, model.UnitPriceMicrocredits)
	}
	if sku != nil {
		return firstPositive(sku.UnitPriceMicrocredits, sku.OutputTokenPriceMicrocredits)
	}
	return firstPositive(model.UnitPriceMicrocredits, model.OutputTokenPriceMicrocredits)
}

// effectiveBillingMode picks the declarative mode the admin configured for the
// selected SKU, falling back to the model/channel configuration and then to
// billing's own capability default. The old "unit" label is not a billing
// formula, so it falls through to the default instead of reaching Quote.
func effectiveBillingMode(sku *logicalmodelapi.PriceSKU, model *logicalmodelapi.LogicalModel, channelModel channeladminapi.ChannelModel, capability string) string {
	normalize := func(raw string) string {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "token":
			return "token"
		case "fixed", "fixed_request":
			return "fixed"
		case "per_second":
			return "per_second"
		}
		return ""
	}
	if sku != nil {
		if mode := normalize(sku.BillingMode); mode != "" {
			return mode
		}
	}
	if model != nil {
		if mode := normalize(model.BillingMode); mode != "" {
			return mode
		}
	}
	if mode := normalize(channelModel.BillingMode); mode != "" {
		return mode
	}
	switch capability {
	case "image":
		return "fixed"
	case "video", "text":
		return "token"
	}
	return ""
}

func firstPositivePrice(values ...int64) int64 {
	for _, value := range values {
		if value > 0 {
			return value
		}
	}
	return 0
}

// priceForMode reads the unit the selected mode actually prices with: fixed
// and per_second use the unit column, token video uses its output tier and
// token text uses the input tier. No amount is computed here.
func priceForMode(mode, capability string, model *logicalmodelapi.LogicalModel, sku *logicalmodelapi.PriceSKU) int64 {
	if sku != nil {
		switch mode {
		case "fixed":
			if p := firstPositivePrice(sku.UnitPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.InputTokenPriceMicrocredits); p > 0 {
				return p
			}
		case "per_second":
			if p := firstPositivePrice(sku.UnitPriceMicrocredits); p > 0 {
				return p
			}
		case "token":
			if capability == "video" {
				if p := firstPositivePrice(sku.OutputTokenPriceMicrocredits, sku.UnitPriceMicrocredits, sku.InputTokenPriceMicrocredits); p > 0 {
					return p
				}
			} else if p := firstPositivePrice(sku.InputTokenPriceMicrocredits, sku.UnitPriceMicrocredits, sku.OutputTokenPriceMicrocredits); p > 0 {
				return p
			}
		}
	}
	if model == nil {
		return 0
	}
	switch mode {
	case "fixed":
		return firstPositivePrice(model.UnitPriceMicrocredits, model.OutputTokenPriceMicrocredits, model.InputTokenPriceMicrocredits)
	case "per_second":
		return firstPositivePrice(model.UnitPriceMicrocredits)
	case "token":
		if capability == "video" {
			return firstPositivePrice(model.OutputTokenPriceMicrocredits, model.UnitPriceMicrocredits, model.InputTokenPriceMicrocredits)
		}
		return firstPositivePrice(model.InputTokenPriceMicrocredits, model.UnitPriceMicrocredits, model.OutputTokenPriceMicrocredits)
	}
	return 0
}

// usageForQuote derives the measured-usage hint from the deterministic quote:
// fixed settles the hold itself, per_second settles the billed seconds, and
// token settles exactly the tokens the quote priced. No client amount is read.
func usageForQuote(capability string, quote billingapi.Quote) taskapi.Usage {
	switch strings.ToLower(quote.BillingMode) {
	case "token":
		if capability == "video" {
			total := int64(0)
			for _, line := range quote.Lines {
				total += line.Quantity
			}
			return taskapi.Usage{OutputTokens: total}
		}
		var input, output int64
		for _, line := range quote.Lines {
			if line.Label == "output_tokens" {
				output = line.Quantity
			} else {
				input += line.Quantity
			}
		}
		return taskapi.Usage{InputTokens: input, OutputTokens: output}
	case "per_second":
		return taskapi.Usage{ActualDurationMillis: quote.Quantity * 1000}
	default:
		return taskapi.Usage{}
	}
}
