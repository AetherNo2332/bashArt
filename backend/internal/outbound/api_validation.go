package outbound

import (
	"net/url"
	"yingce/backend/internal/kernel"
)

func ValidateOutboundURLForAPI(rawURL string) (*url.URL, error) {
	parsed, err := ValidateOutboundURL(rawURL)
	return parsed, APIError(err)
}

func ValidateCustomRelayURLForAPI(rawURL string) (*url.URL, error) {
	parsed, err := ValidateCustomRelayURL(rawURL)
	return parsed, APIError(err)
}

func ValidateProxyURLForAPI(rawURL string) (*url.URL, error) {
	parsed, err := ValidateProxyURL(rawURL)
	return parsed, APIError(err)
}

func NormalizeOutboundHeadersForAPI(headers []OutboundHeader) ([]OutboundHeader, error) {
	normalized, err := NormalizeOutboundHeaders(headers)
	return normalized, APIError(err)
}

func EncodeOutboundHeadersJSONForAPI(headers []OutboundHeader) (string, error) {
	encoded, err := EncodeOutboundHeadersJSON(headers)
	return encoded, APIError(err)
}

func ParseOutboundHeadersJSONForAPI(raw string) ([]OutboundHeader, error) {
	decoded, err := ParseOutboundHeadersJSON(raw)
	return decoded, APIError(err)
}

func DecodeRelayOutboundHeadersForAPI(encoded string) ([]OutboundHeader, error) {
	decoded, err := DecodeRelayOutboundHeaders(encoded)
	return decoded, APIError(err)
}

func ValidateOutboundHostForAPI(host string) error {
	return APIError(ValidateOutboundHost(host))
}

// APIError preserves structured API errors and translates outbound validation failures.
func APIError(err error) error {
	if err == nil {
		return nil
	}
	if req, ok := err.(*BadRequestError); ok {
		return kernel.BadAuthRequest(req.Message)
	}
	return err
}
