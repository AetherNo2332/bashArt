package app

import (
	"yingce/backend/internal/generation"
)

// CapabilityView 保留 app 内调用面；只读投影归 internal/generation。
type CapabilityView = generation.CapabilityView

func NewCapabilityView(spec CapabilitySpec, defaults map[string]any, protocol ...string) CapabilityView {
	return generation.NewCapabilityView(spec, defaults, protocol...)
}

func CapabilityViewFromModelConfig(profile *ModelCapabilityConfig, capability string, protocol ...string) (CapabilityView, error) {
	return generation.CapabilityViewFromModelConfig(profile, capability, protocol...)
}
