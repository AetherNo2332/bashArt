// Package pricing holds business-neutral pure value vocabulary shared by
// pricing capabilities. It has no IO, no state and no business rules: the
// canonical selector matching and normalization belong to the owning capability.
package pricing

import "encoding/json"

// PriceTierSelector is the single-source selector vocabulary for
// selector-addressed price tiers (shared by channeladmin and providercatalog).
// Field names are the snake_case wire names. Attributes preserves arbitrary
// JSON values keyed by attribute name; nil means no attributes.
type PriceTierSelector struct {
	Resolution       string                     `json:"resolution,omitempty"`
	VideoSeconds     int                        `json:"video_seconds,omitempty"`
	ProviderModelKey string                     `json:"provider_model_key,omitempty"`
	BillingMode      string                     `json:"billing_mode,omitempty"`
	ReferenceVideo   bool                       `json:"reference_video,omitempty"`
	ReferenceSeconds int                        `json:"reference_seconds,omitempty"`
	Attributes       map[string]json.RawMessage `json:"attributes,omitempty"`
}