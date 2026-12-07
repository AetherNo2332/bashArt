package app

import "yingce/backend/internal/provider"

const (
	contentModerationErrorCode    = provider.ContentModerationErrorCode
	contentModerationRetryMessage = provider.ContentModerationRetryMessage
)

func providerFailureDetails(payload map[string]any) (string, string) {
	return provider.FailureDetails(payload)
}

func providerResponseBusinessFailure(responseBody []byte) (string, string, bool) {
	return provider.ResponseBusinessFailure(responseBody)
}

func providerPayloadBusinessFailure(payload map[string]any) (string, string, bool) {
	return provider.PayloadBusinessFailure(payload)
}

func normalizedProviderErrorCode(value any) string {
	return provider.NormalizedErrorCode(value)
}

func isContentModerationFailure(value string) bool {
	return provider.IsContentModerationFailure(value)
}
