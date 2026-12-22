// Package config parses decrypted channel credentials and enforces gateway URL
// allowlists shared by the in-process payment adapters.
package config

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultTimeout bounds every upstream call made by a channel adapter.
const DefaultTimeout = 15 * time.Second

// Deps is the constructor dependency statement of every channel adapter.
// Credentials holds the decrypted manifest fields keyed by their camelCase
// field names. Now and HTTPClient are optional; the defaults are time.Now and
// a timeout-bounded client that does not follow redirects.
type Deps struct {
	Credentials map[string]string
	Now         func() time.Time
	HTTPClient  *http.Client
}

// Credentials is a strongly typed view over the decrypted field map.
type Credentials struct {
	raw map[string]string
}

// New wraps a copy of the raw credential map.
func New(raw map[string]string) Credentials {
	copied := make(map[string]string, len(raw))
	for key, value := range raw {
		copied[key] = value
	}
	return Credentials{raw: copied}
}

// Required returns a trimmed non-empty public field.
func (c Credentials) Required(key string) (string, error) {
	value := strings.TrimSpace(c.raw[key])
	if value == "" {
		return "", fmt.Errorf("missing required credential %s", key)
	}
	return value, nil
}

// Secret returns a trimmed non-empty secret field.
func (c Credentials) Secret(key string) (string, error) {
	return c.Required(key)
}

// Optional returns the trimmed field or def when it is absent or blank.
func (c Credentials) Optional(key, def string) string {
	if value := strings.TrimSpace(c.raw[key]); value != "" {
		return value
	}
	return def
}

// Select returns the trimmed field after checking it against allowed, or def
// when the field is absent.
func (c Credentials) Select(key, def string, allowed ...string) (string, error) {
	value := strings.TrimSpace(c.raw[key])
	if value == "" {
		return def, nil
	}
	for _, candidate := range allowed {
		if value == candidate {
			return value, nil
		}
	}
	return "", fmt.Errorf("credential %s must be one of %s", key, strings.Join(allowed, ", "))
}

// Raw returns a defensive copy of the underlying fields.
func (c Credentials) Raw() map[string]string {
	return New(c.raw).raw
}

// Clock returns the injected clock or time.Now.
func (d Deps) Clock() func() time.Time {
	if d.Now != nil {
		return d.Now
	}
	return time.Now
}

// HTTPClientOr returns the injected HTTP client or a safe default client.
func (d Deps) HTTPClientOr() *http.Client {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return DefaultClient()
}

// DefaultClient returns a timeout-bounded HTTP client that refuses redirects.
// Bill downloads opt in to bounded, host-validated redirects through
// common.ClientWithTrustedRedirects.
func DefaultClient() *http.Client {
	return &http.Client{
		Timeout: DefaultTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ValidateGatewayURL validates an HTTPS gateway against an allowlist of exact
// hostnames or "*.suffix" patterns. Any host allowlist entry is mandatory: an
// empty allowlist is rejected so a gateway cannot be chosen freely.
func ValidateGatewayURL(raw string, allowedHosts []string) (*url.URL, error) {
	if len(allowedHosts) == 0 {
		return nil, fmt.Errorf("gateway host allowlist is required")
	}
	return ValidateGatewayURLWithSchemes(raw, []string{"https"}, allowedHosts)
}

// ValidateGatewayURLWithSchemes validates a gateway URL with explicit allowed
// schemes. A nil/empty allowedHosts permits any public hostname (for merchant
// configured self-hosted gateways) but still refuses IP-literal private,
// loopback, link-local and unspecified addresses.
func ValidateGatewayURLWithSchemes(raw string, schemes []string, allowedHosts []string) (*url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("gateway URL is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" {
		return nil, fmt.Errorf("gateway URL is invalid")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, fmt.Errorf("gateway URL must not carry credentials, query or fragment")
	}
	allowedScheme := false
	for _, scheme := range schemes {
		if strings.EqualFold(parsed.Scheme, scheme) {
			allowedScheme = true
			break
		}
	}
	if !allowedScheme {
		return nil, fmt.Errorf("gateway URL scheme %q is not allowed", parsed.Scheme)
	}
	port := parsed.Port()
	if port != "" {
		if (parsed.Scheme == "https" && port != "443") || (parsed.Scheme == "http" && port != "80") {
			return nil, fmt.Errorf("gateway URL uses a non-standard port")
		}
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
		return nil, fmt.Errorf("gateway URL must not target a local hostname")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, fmt.Errorf("gateway URL must not target an internal address")
		}
	}
	if len(allowedHosts) > 0 && !HostAllowed(host, allowedHosts) {
		return nil, fmt.Errorf("gateway host %q is not allowed", host)
	}
	return parsed, nil
}

// HostAllowed matches a hostname against exact entries or "*.suffix" patterns.
func HostAllowed(host string, allowed []string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, pattern := range allowed {
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		if pattern == "" {
			continue
		}
		if strings.HasPrefix(pattern, "*.") {
			suffix := strings.TrimPrefix(pattern, "*.")
			if host == suffix || strings.HasSuffix(host, "."+suffix) {
				return true
			}
			continue
		}
		if host == pattern {
			return true
		}
	}
	return false
}

// NotificationURL builds the public callback URL for a provider order.
func NotificationURL(publicBaseURL, providerOrderID string) (string, error) {
	return publicURL(publicBaseURL, "/api/payment/notify", providerOrderID)
}

// ReturnURL builds the browser return URL for a provider order.
func ReturnURL(publicBaseURL, providerOrderID string) (string, error) {
	return publicURL(publicBaseURL, "/api/payment/return", providerOrderID)
}

func publicURL(publicBaseURL, path, providerOrderID string) (string, error) {
	base, err := ValidateGatewayURLWithSchemes(publicBaseURL, []string{"http", "https"}, nil)
	if err != nil {
		return "", fmt.Errorf("publicBaseUrl: %w", err)
	}
	root := strings.TrimRight(base.Path, "/")
	if strings.HasSuffix(strings.ToLower(root), "/api") {
		return "", fmt.Errorf("publicBaseUrl must be the service root without /api")
	}
	return base.Scheme + "://" + base.Host + root + path + "?provider_order_id=" + url.QueryEscape(providerOrderID), nil
}
