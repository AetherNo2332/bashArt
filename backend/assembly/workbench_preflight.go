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
	"bashart/backend/capability/generation"
	generationapi "bashart/backend/capability/generation/api"
	"bashart/backend/capability/logicalmodel"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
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
	if err := json.Unmarshal([]byte(resolved.CapabilitySpecJSON), &spec); err != nil {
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
	if raw, ok := options["count"]; ok {
		n, valid := numericInt64(raw)
		if !valid || n < 1 || n > 20 {
			return taskapi.Prepared{}, fmt.Errorf("%w: count must be 1..20", taskapi.ErrInvalid)
		}
		imageCount = int(n)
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
	unit := unitPrice(capability, &model, sku)
	if unit <= 0 {
		return taskapi.Prepared{}, fmt.Errorf("%w: no positive unit price is configured", taskapi.ErrInvalid)
	}
	multiplier, err := p.logical.EffectiveMultiplier(ctx, "default", model.Code)
	if err != nil {
		return taskapi.Prepared{}, fmt.Errorf("%w: group multiplier lookup failed: %v", taskapi.ErrInvalid, err)
	}
	quoteRequest := billingapi.QuoteRequest{
		Capability: capability, Text: request.Prompt, MultiplierBPS: multiplier,
		BaseMultiplierBPS: 10000, TokenMicrocredits: *big.NewInt(unit), ImageCount: imageCount,
	}
	if capability == "video" {
		if seconds > 0 {
			quoteRequest.VideoMillis = int64(math.Round(seconds * 1000))
		}
		if frozen.Width > 0 && frozen.Height > 0 {
			quoteRequest.VideoPixels = int64(frozen.Width) * int64(frozen.Height)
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
	lines := make([]string, 0, len(quote.Lines))
	for _, line := range quote.Lines {
		lines = append(lines, line.Label+"="+line.Microcredits.String())
	}
	plan := preparedPlan{
		Capability: capability, Operation: frozen.Operation, Model: providerModelKey,
		Protocol: strings.TrimSpace(channelModel.Protocol), Resolution: frozen.Resolution,
		Width: frozen.Width, Height: frozen.Height, VideoSeconds: seconds, ImageCount: imageCount,
		Options: options, Frozen: frozen,
	}
	input := preparedInput{
		Prompt: request.Prompt, References: append([]taskapi.Reference(nil), request.References...),
		Options: options, Width: frozen.Width, Height: frozen.Height, Resolution: frozen.Resolution,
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
		if strings.TrimSpace(sku.SelectorJSON) != "" {
			if err := json.Unmarshal([]byte(sku.SelectorJSON), &selector); err != nil {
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
		return firstPositive(model.UnitPriceMicrocredits, model.OutputPriceMicrocredits, model.InputPriceMicrocredits)
	}
	if capability == "video" {
		if sku != nil {
			if price := firstPositive(sku.OutputTokenPriceMicrocredits, sku.UnitPriceMicrocredits, sku.InputTokenPriceMicrocredits); price > 0 {
				return price
			}
		}
		return firstPositive(model.OutputPriceMicrocredits, model.UnitPriceMicrocredits, model.InputPriceMicrocredits)
	}
	if capability == "text" {
		if sku != nil {
			if price := firstPositive(sku.InputTokenPriceMicrocredits, sku.OutputTokenPriceMicrocredits, sku.UnitPriceMicrocredits); price > 0 {
				return price
			}
		}
		return firstPositive(model.InputPriceMicrocredits, model.UnitPriceMicrocredits)
	}
	if sku != nil {
		return firstPositive(sku.UnitPriceMicrocredits, sku.OutputTokenPriceMicrocredits)
	}
	return firstPositive(model.UnitPriceMicrocredits, model.OutputPriceMicrocredits)
}
