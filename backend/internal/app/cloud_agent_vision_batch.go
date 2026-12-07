package app

import "yingce/backend/internal/provider"

// cloudAgentImageCaption keeps the Agent-facing name; the caption contract is
// shared through the provider vision capability.
func cloudAgentImageCaption(index int) string {
	return provider.VisionImageCaption(index)
}
