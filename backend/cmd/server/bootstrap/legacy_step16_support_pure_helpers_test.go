package bootstrap

import (
	"encoding/json"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/shortplay"
)

// Keep the legacy test projection; the billing owner computes and validates it.
func estimateArkVideoTokens(input map[string]any) billing.TokenEstimate {
	detail, err := billing.EstimateArkVideoTokenUsage(input)
	if err != nil {
		return billing.TokenEstimate{Err: err}
	}
	return billing.TokenEstimate{OutputTokens: detail.ReservedTokens, Video: detail}
}

// Decode domain-produced integers through shortplay; this adapter only projects
// those values into the existing test input without adding absent collections.
func restoreShortplayTaskInput(raw json.RawMessage, input map[string]any) error {
	var envelope struct {
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return err
	}
	values, err := shortplay.DecodeTaskInputValues(envelope.Input)
	if err != nil {
		return err
	}
	if metadata, ok := input["metadata"].(map[string]any); ok && values.AssetID != nil {
		metadata["assetId"] = *values.AssetID
	}
	if options, ok := input["textOptions"].(map[string]any); ok && values.MaxOutputTokens != nil {
		options["maxOutputTokens"] = *values.MaxOutputTokens
	}
	references, _ := input["referenceImages"].([]any)
	for i, value := range values.References {
		if i >= len(references) {
			break
		}
		reference, ok := references[i].(map[string]any)
		if !ok {
			continue
		}
		if value.Bytes != nil {
			reference["bytes"] = *value.Bytes
		}
		if value.Width != nil {
			reference["width"] = *value.Width
		}
		if value.Height != nil {
			reference["height"] = *value.Height
		}
	}
	return nil
}
