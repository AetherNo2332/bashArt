package shortplay

import "encoding/json"

// TaskInputValues restores only numeric fields produced by this domain to their
// original Go types. Raw JSON is used so large int64 resource sizes never pass
// through float64. Other input fields remain owned by task admission.
type TaskInputValues struct {
	AssetID         *int
	MaxOutputTokens *int
	References      []TaskReferenceValues
}

type TaskReferenceValues struct {
	Bytes  *int64 `json:"bytes"`
	Width  *int   `json:"width"`
	Height *int   `json:"height"`
}

func DecodeTaskInputValues(raw json.RawMessage) (TaskInputValues, error) {
	var input struct {
		Metadata struct {
			AssetID *int `json:"assetId"`
		} `json:"metadata"`
		TextOptions struct {
			MaxOutputTokens *int `json:"maxOutputTokens"`
		} `json:"textOptions"`
		References []TaskReferenceValues `json:"referenceImages"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return TaskInputValues{}, err
	}
	return TaskInputValues{AssetID: input.Metadata.AssetID, MaxOutputTokens: input.TextOptions.MaxOutputTokens, References: input.References}, nil
}
