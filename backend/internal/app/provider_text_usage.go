package app

import "yingce/backend/internal/provider/text"

// providerPiUsageFromBody converts provider-reported text usage to Pi's field
// names. It returns only metrics actually reported upstream; missing provider
// usage must remain unknown, not become zeroes. Billing continues to use the
// separately persisted API-call log. 映射规则本体在 internal/provider/text。
func providerPiUsageFromBody(body []byte, protocol string) map[string]any {
	return text.ProjectPiUsage(providerResponsePayloads(body), protocol)
}

// providerPiUsageFromManifestUsage accepts a declarative provider's explicit
// Pi-shaped usage mapping. Fields are not synthesized: an incomplete mapping
// is omitted from Pi while the raw provider log remains available to billing.
func providerPiUsageFromManifestUsage(values map[string]any) map[string]any {
	return text.ProjectManifestUsage(values)
}

// providerPiUsageFromProviderUsage accepts the raw usage object already decoded
// by a declarative adapter. It supports either a provider-native usage object or
// an explicitly Pi-shaped mapping, while preserving omitted metrics as unknown.
func providerPiUsageFromProviderUsage(values map[string]any, protocol string) map[string]any {
	return text.ProjectProviderUsage(values, protocol)
}
