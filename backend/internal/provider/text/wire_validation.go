package text

import "yingce/backend/internal/kernel"

// ThinkingRequestError preserves request validation error classification.
func ThinkingRequestError(err error) error {
	validation, ok := err.(*ValidationError)
	if !ok {
		return err
	}
	return kernel.BadAuthRequest(validation.Message)
}
func ValidateThinkingLevelRequest(value string) error {
	return ThinkingRequestError(ValidateLevelRequest(value))
}
func NormalizeThinkingConfig(value *Config, wire string, maxOutputTokens int) (*Config, error) {
	config, err := NormalizeConfig(value, wire, maxOutputTokens)
	return config, ThinkingRequestError(err)
}
func ResolveThinkingLevel(config *Config, requested string) (string, error) {
	level, err := ResolveLevel(config, requested)
	return level, ThinkingRequestError(err)
}
