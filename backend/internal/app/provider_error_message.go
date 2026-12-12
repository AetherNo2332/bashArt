package app

import "yingce/backend/internal/provider"

func providerErrorDetail(raw string) string {
	return provider.ErrorDetail(raw)
}

func providerErrorWithDetail(fallback, raw string) string {
	return provider.ErrorWithDetail(fallback, raw)
}

func appendProviderErrorDetail(fallback, raw string) string {
	return provider.AppendErrorDetail(fallback, raw)
}
