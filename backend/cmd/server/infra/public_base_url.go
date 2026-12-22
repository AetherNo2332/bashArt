package infra

import (
	"fmt"
	"net/url"
	"strings"
)

// ValidatePublicResourceBaseURL checks the public root URL the browser uses to
// fetch local-volume objects. It mirrors the validated public base URL rule
// from the shipped implementation:
//
//   - the value must be a complete http/https URL with a non-empty host;
//   - userinfo (credentials) is rejected;
//   - query parameters and the fragment are rejected;
//   - an /api suffix is rejected so the operator fills the service root.
//
// A root path or a path prefix is allowed. The returned URL strips any trailing
// slash so the store can join the object key without producing double slashes.
func ValidatePublicResourceBaseURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: local public base URL is required", ErrInvalidConfig)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		return "", fmt.Errorf("%w: local public base URL must be a complete http/https address", ErrInvalidConfig)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "", fmt.Errorf("%w: local public base URL only supports http/https", ErrInvalidConfig)
	}
	if parsed.User != nil {
		return "", fmt.Errorf("%w: local public base URL must not contain credentials", ErrInvalidConfig)
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", fmt.Errorf("%w: local public base URL must not contain query parameters or fragment", ErrInvalidConfig)
	}
	if strings.HasSuffix(strings.TrimRight(parsed.Path, "/"), "/api") {
		return "", fmt.Errorf("%w: local public base URL must be the root address, without /api", ErrInvalidConfig)
	}
	base := parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/")
	return base, nil
}
