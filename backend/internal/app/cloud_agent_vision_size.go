package app

import "yingce/backend/internal/provider"

// validateCloudAgentImageResourceSize keeps the Agent-facing name; the size
// admission rule itself lives in the provider vision capability.
func validateCloudAgentImageResourceSize(size, limit int64) error {
	return provider.ValidateVisionImageSize(size, limit)
}
