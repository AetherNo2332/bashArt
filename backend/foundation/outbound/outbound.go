// Package outbound is the one SSRF-safe HTTP client. Every outbound request in
// bashArt (OIDC discovery, OAuth token endpoints, media probes, webhooks) goes
// through it: private/loopback/link-local targets are refused, DNS answers are
// re-checked at dial time (anti-rebinding), bodies are bounded and redirects are
// refused unless explicitly allowed.
package outbound

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"bashart/backend/foundation/errclass"
)

// Policy is the request envelope. The zero value is the strict one: HTTPS only,
// no redirects, 8 MiB body cap, no private networks.
type Policy struct {
	AllowPrivate  bool
	AllowInsecure bool
	MaxBodyBytes  int64
	MaxRedirects  int
	Timeout       time.Duration

	// ProxyURL is the only proxy this client will ever use. The proxy host is
	// trusted wiring, so it is dialled directly; every other target still passes
	// the private-address guard.
	ProxyURL string
	// AllowEnvironmentProxy opts back into HTTP(S)_PROXY. It is off by default:
	// an environment proxy would see (and could rewrite) every request while
	// bypassing the dial-time address check.
	AllowEnvironmentProxy bool
}

// Deps is the package's complete dependency statement.
type Deps struct {
	Policy Policy
}

// Client is an immutable, concurrency-safe HTTP client.
type Client struct {
	policy Policy
	http   *http.Client
}

// Response is a fully read, bounded response.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

const defaultMaxBody = 8 << 20

// New validates the policy and builds the transport with a dial-time guard.
func New(deps Deps) (*Client, error) {
	policy := deps.Policy
	if policy.MaxBodyBytes <= 0 {
		policy.MaxBodyBytes = defaultMaxBody
	}
	if policy.MaxRedirects < 0 {
		return nil, errclass.NewError(errclass.ClassInvalid, "outbound.policy", "MaxRedirects must be >= 0")
	}
	if policy.Timeout <= 0 {
		policy.Timeout = 15 * time.Second
	}
	proxyURL, err := explicitProxy(policy)
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DialContext:         guardedDialContext(policy, proxyURL),
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
		IdleConnTimeout:     30 * time.Second,
	}
	switch {
	case proxyURL != nil:
		transport.Proxy = http.ProxyURL(proxyURL)
	case policy.AllowEnvironmentProxy:
		transport.Proxy = http.ProxyFromEnvironment
	}
	client := &http.Client{Transport: transport, Timeout: policy.Timeout}
	if policy.MaxRedirects <= 0 {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	} else {
		limit := policy.MaxRedirects
		client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) > limit {
				return errclass.Wrap(errclass.ClassDenied, "outbound.redirect_limit", "too many redirects", nil)
			}
			if _, err := CheckURL(req.URL.String(), policy); err != nil {
				return err
			}
			return nil
		}
	}
	return &Client{policy: policy, http: client}, nil
}

// Get fetches rawURL after validating the URL itself.
func (c *Client) Get(ctx context.Context, rawURL string) (*Response, error) {
	u, err := CheckURL(rawURL, c.policy)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInvalid, "outbound.request", "build request failed", err)
	}
	return c.Do(ctx, req)
}

// Do executes a request and reads at most MaxBodyBytes.
func (c *Client) Do(ctx context.Context, req *http.Request) (*Response, error) {
	if req == nil || req.URL == nil {
		return nil, errclass.NewError(errclass.ClassInvalid, "outbound.request", "nil request")
	}
	if _, err := CheckURL(req.URL.String(), c.policy); err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ce *errclass.ClassifiedError
		if errors.As(err, &ce) {
			return nil, err
		}
		return nil, errclass.Wrap(errclass.ClassUnavailable, "outbound.transport", "upstream request failed", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.policy.MaxBodyBytes+1))
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassUnavailable, "outbound.body", "read body failed", err)
	}
	if int64(len(body)) > c.policy.MaxBodyBytes {
		return nil, errclass.NewError(errclass.ClassInvalid, "outbound.body_too_large", "response body exceeds MaxBodyBytes")
	}
	return &Response{Status: resp.StatusCode, Header: resp.Header.Clone(), Body: body}, nil
}

// CheckURL validates scheme, credentials and a literal IP host.
func CheckURL(raw string, policy Policy) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errclass.Wrap(errclass.ClassInvalid, "outbound.url", "unparsable url", err)
	}
	if u.Host == "" {
		return nil, errclass.NewError(errclass.ClassInvalid, "outbound.url", "url has no host")
	}
	if u.User != nil {
		return nil, errclass.NewError(errclass.ClassDenied, "outbound.userinfo", "url must not embed credentials")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !policy.AllowInsecure {
			return nil, errclass.NewError(errclass.ClassDenied, "outbound.insecure_scheme", "http is refused unless AllowInsecure is set")
		}
	default:
		return nil, errclass.NewError(errclass.ClassDenied, "outbound.scheme", "only http(s) is allowed")
	}
	host := u.Hostname()
	if addr, err := netip.ParseAddr(host); err == nil {
		if err := checkAddrPort(netip.AddrPortFrom(addr, 0), policy.AllowPrivate); err != nil {
			return nil, err
		}
	}
	return u, nil
}

// CheckAddr validates a dialable host:port pair (exported for probes).
func CheckAddr(addr string, allowPrivate bool) error {
	ap, err := netip.ParseAddrPort(addr)
	if err != nil {
		host, _, splitErr := net.SplitHostPort(addr)
		if splitErr != nil {
			return errclass.Wrap(errclass.ClassInvalid, "outbound.addr", "unparsable address", err)
		}
		ip, parseErr := netip.ParseAddr(host)
		if parseErr != nil {
			return errclass.Wrap(errclass.ClassInvalid, "outbound.addr", "address is not an IP", parseErr)
		}
		ap = netip.AddrPortFrom(ip, 0)
	}
	return checkAddrPort(ap, allowPrivate)
}

func checkAddrPort(ap netip.AddrPort, allowPrivate bool) error {
	addr := ap.Addr().Unmap()
	if allowPrivate {
		return nil
	}
	if !addr.IsValid() {
		return errclass.NewError(errclass.ClassDenied, "outbound.invalid_ip", "invalid IP")
	}
	if addr.IsUnspecified() || addr.IsLoopback() || addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() ||
		addr.IsInterfaceLocalMulticast() || addr.IsMulticast() ||
		!addr.IsGlobalUnicast() {
		return errclass.NewError(errclass.ClassDenied, "outbound.private_address", "private/reserved address refused")
	}
	// netip.IsPrivate() covers RFC1918 and fc00::/7 only; shared, documentation,
	// benchmarking and NAT64 ranges are still not public destinations.
	for _, prefix := range reservedPrefixes() {
		if prefix.Contains(addr) {
			return errclass.NewError(errclass.ClassDenied, "outbound.private_address", "reserved address range refused")
		}
	}
	return nil
}

// reservedPrefixes is the explicit non-public range list (function-local on
// purpose: foundation holds no package-level mutable tables).
func reservedPrefixes() []netip.Prefix {
	return []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("255.255.255.255/32"),
		netip.MustParsePrefix("64:ff9b::/96"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2001:10::/28"),
	}
}

// guardedDialContext resolves the name, re-validates every answer and only then
// dials, which closes the DNS-rebinding window between validation and connect.
func guardedDialContext(policy Policy, proxyURL *url.URL) func(ctx context.Context, network, addr string) (net.Conn, error) {
	trustedProxy := ""
	if proxyURL != nil {
		trustedProxy = proxyURL.Host
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if policy.AllowEnvironmentProxy {
			// Opting into an environment proxy means trusting an address the
			// client cannot validate up front (it is usually a private host).
			// This is the documented cost of the opt-in; the default policy never
			// takes this branch.
			return dialer.DialContext(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassInvalid, "outbound.addr", "unparsable dial address", err)
		}
		if trustedProxy != "" && strings.EqualFold(addr, trustedProxy) {
			return dialer.DialContext(ctx, network, addr)
		}
		if ip, err := netip.ParseAddr(host); err == nil {
			if err := checkAddrPort(netip.AddrPortFrom(ip, 0), policy.AllowPrivate); err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, addr)
		}
		resolved, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, errclass.Wrap(errclass.ClassUnavailable, "outbound.dns", "resolve failed", err)
		}
		var lastErr error
		for _, ip := range resolved {
			if err := checkAddrPort(netip.AddrPortFrom(ip.Unmap(), 0), policy.AllowPrivate); err != nil {
				lastErr = err
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errclass.NewError(errclass.ClassUnavailable, "outbound.dns", "no address left after validation")
	}
}

// explicitProxy validates the operator-configured proxy once. Credentials are
// refused: a proxy password belongs in the dialer, not in a request policy.
func explicitProxy(policy Policy) (*url.URL, error) {
	if strings.TrimSpace(policy.ProxyURL) == "" {
		return nil, nil
	}
	u, err := url.Parse(policy.ProxyURL)
	if err != nil || u.Host == "" {
		return nil, errclass.Wrap(errclass.ClassInvalid, "outbound.proxy", "proxy url is not absolute", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errclass.NewError(errclass.ClassInvalid, "outbound.proxy", "proxy scheme must be http or https")
	}
	if u.User != nil {
		return nil, errclass.NewError(errclass.ClassDenied, "outbound.proxy", "proxy url must not embed credentials")
	}
	return u, nil
}

// RedactURL is the log-safe form of a URL.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[REDACTED]"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimSpace(u.String())
}
