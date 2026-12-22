package common

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"

	"bashart/backend/capability/payment/api"
	"bashart/backend/assembly/paymentproviders/config"
)

// MaxBillBytes bounds the size of a downloaded trade bill.
const MaxBillBytes = 64 << 20

// MaxResponseBytes bounds a normal API response body.
const MaxResponseBytes = 2 << 20

// ReadLimited reads at most limit+1 bytes and rejects oversize bodies.
func ReadLimited(reader io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return body, nil
}

// TrustedDownloadURL validates a provider-supplied download target against the
// base host, an extra host allowlist and optional domain suffixes. Redirect
// targets must pass the same check.
func TrustedDownloadURL(raw, baseURL string, allowedHosts []string, allowedSuffixes ...string) (*url.URL, error) {
	return trustedDownloadURL(raw, baseURL, allowedHosts, allowedSuffixes...)
}

func trustedDownloadURL(raw, baseURL string, allowedHosts []string, allowedSuffixes ...string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || target.Host == "" || target.User != nil || target.Fragment != "" {
		return nil, fmt.Errorf("invalid provider download URL")
	}
	base, _ := url.Parse(baseURL)
	baseMatch := base != nil && strings.EqualFold(target.Host, base.Host)
	suffixMatch := false
	for _, suffix := range allowedSuffixes {
		suffix = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(suffix), "."))
		if suffix == "" {
			continue
		}
		if config.HostAllowed(target.Hostname(), []string{"*." + suffix}) {
			suffixMatch = true
			break
		}
	}
	if !baseMatch && !suffixMatch && !config.HostAllowed(target.Hostname(), allowedHosts) {
		return nil, fmt.Errorf("provider download URL host is not trusted")
	}
	port := target.Port()
	if target.Scheme == "http" {
		if port != "" && port != "80" {
			return nil, fmt.Errorf("provider download URL uses a non-standard port")
		}
	} else if target.Scheme == "https" {
		if port != "" && port != "443" {
			return nil, fmt.Errorf("provider download URL uses a non-standard port")
		}
	} else {
		return nil, fmt.Errorf("provider download URL must use http or https")
	}
	if ip := net.ParseIP(strings.ToLower(target.Hostname())); ip != nil {
		if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return nil, fmt.Errorf("provider download URL must not target an internal address")
		}
	}
	return target, nil
}

// ClientWithTrustedRedirects copies client and validates every redirect hop
// before following it, including the final response URL.
func ClientWithTrustedRedirects(client *http.Client, baseURL string, allowedHosts []string, allowedSuffixes ...string) *http.Client {
	if client == nil {
		client = config.DefaultClient()
	}
	copied := *client
	// The download client owns the redirect policy: the default client refuses
	// redirects, so chaining it would disable validated bill redownloads.
	copied.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many provider download redirects")
		}
		_, err := trustedDownloadURL(request.URL.String(), baseURL, allowedHosts, allowedSuffixes...)
		return err
	}
	return &copied
}

// ValidateFinalDownloadURL re-checks the URL actually reached by the client.
func ValidateFinalDownloadURL(resp *http.Response, baseURL string, allowedHosts []string, allowedSuffixes ...string) error {
	if resp == nil || resp.Request == nil {
		return GatewayUnavailable("missing download response", nil)
	}
	if _, err := trustedDownloadURL(resp.Request.URL.String(), baseURL, allowedHosts, allowedSuffixes...); err != nil {
		return api.ErrInvalidRequest
	}
	return nil
}
