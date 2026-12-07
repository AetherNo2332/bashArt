package app

import "yingce/backend/internal/provider"

func requestAsMap(value interface{}) (map[string]interface{}, error) {
	return provider.RequestAsMap(value)
}

type (
	seedanceVideosRequest       = provider.SeedanceVideosRequest
	grokImageRequest            = provider.GrokImageRequest
	grokImageInput              = provider.GrokImageInput
	geminiImageRequest          = provider.GeminiImageRequest
	geminiImageContent          = provider.GeminiImageContent
	geminiImageContentPart      = provider.GeminiImageContentPart
	geminiImageInlineData       = provider.GeminiImageInlineData
	geminiImageGenerationConfig = provider.GeminiImageGenerationConfig
	geminiImageConfig           = provider.GeminiImageConfig
	seedanceAgentPlanRequest    = provider.SeedanceAgentPlanRequest
)
