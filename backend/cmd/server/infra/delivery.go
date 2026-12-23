package infra

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CDNAuthModePublic is the bare CDN direct-link auth mode. The qiniu mode
// constant lives in qiniu.go (Kodo-only).
const CDNAuthModePublic = "public"

// Delivery carries the read-exit delivery policy resolved for one placement
// snapshot. It is a neutral fact set: the capability/assembly maps the
// snapshot fields onto it; infra recomputes no storage rule.
type Delivery struct {
	Provider          string
	CDNBaseURL        string
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
	// PathPrefix is the object-key prefix recorded on the placement snapshot.
	// It is a neutral fact carried through the composition root; the read exit
	// joins it to the key when the driver's URL builder consumes it.
	PathPrefix string
}

// CDNEnabled reports whether a CDN fronts this placement: a non-empty CDN base
// URL plus a recognized public/qiniu auth mode. An empty mode or an unknown
// mode means the origin is read directly.
func (d Delivery) CDNEnabled() bool {
	if strings.TrimSpace(d.CDNBaseURL) == "" {
		return false
	}
	switch d.CDNAuthMode {
	case CDNAuthModePublic, CDNAuthModeQiniu:
		return true
	}
	return false
}

// SignedCDNEnabled reports whether the CDN link must be signed with the Kodo
// private-domain v2 signature. It is true only for the qiniu auth mode on the
// qiniu (Kodo) provider.
func (d Delivery) SignedCDNEnabled() bool {
	return d.CDNAuthMode == CDNAuthModeQiniu && d.Provider == providerQiniu
}

// Validate checks the delivery policy against the recognized modes. An unknown
// auth mode, or the qiniu mode on a non-Kodo provider, is a classified
// configuration error; the caller never silently falls back to an origin link.
func (d Delivery) Validate() error {
	switch d.CDNAuthMode {
	case "", CDNAuthModePublic, CDNAuthModeQiniu:
	default:
		return fmt.Errorf("%w: CDNAuthMode %q must be \"\", public or qiniu", ErrInvalidConfig, d.CDNAuthMode)
	}
	if d.CDNAuthMode == CDNAuthModeQiniu && d.Provider != providerQiniu {
		return fmt.Errorf("%w: qiniu CDN auth mode applies only to the qiniu/Kodo provider, got %q", ErrInvalidConfig, d.Provider)
	}
	return nil
}

// SignCDNURL builds the browser-facing CDN URL for one object key.
//
//   - public: the bare CDN direct link joined to the key;
//   - qiniu on Kodo: the Kodo private-domain v2 signed URL (deadline = now +
//     ttl), signed with the Kodo access key pair;
//   - every other mode/provider combination fails closed with a classified
//     error; no silent origin fallback is produced here.
//
// RequireCDN is enforced by the caller: when it is set, an origin fallback must
// be refused instead of minting an origin URL.
func (d Delivery) SignCDNURL(key string, now time.Time, ttl time.Duration, accessKey, secretKey string) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	if strings.TrimSpace(key) == "" {
		return "", fmt.Errorf("%w: object key is required", ErrInvalidObjectKey)
	}
	base := strings.TrimRight(strings.TrimSpace(d.CDNBaseURL), "/")
	switch d.CDNAuthMode {
	case CDNAuthModePublic:
		return base + "/" + strings.TrimLeft(key, "/"), nil
	case CDNAuthModeQiniu:
		if strings.TrimSpace(accessKey) == "" || strings.TrimSpace(secretKey) == "" {
			return "", fmt.Errorf("%w: qiniu CDN signing needs the Kodo access key pair", ErrInvalidConfig)
		}
		deadline := now.Add(ttl).Unix()
		return SignQiniuPrivateCDNURL(accessKey, secretKey, base, key, deadline), nil
	}
	return "", fmt.Errorf("%w: CDN is not enabled for this placement", ErrInvalidConfig)
}

// providerQiniu is the snapshot provider value the Kodo driver registers under.
const providerQiniu = "qiniu"

// SignQiniuPrivateCDNURL signs one Kodo private-domain v2 CDN URL. The signed
// string is base + "/" + key + "?e=<deadline>"; the final URL appends
// "token=<AK>:<urlsafe-base64(HMAC-SHA1(SK, signSource))>". The algorithm
// mirrors the shipped Kodo private-read signature; no SDK is involved.
func SignQiniuPrivateCDNURL(accessKey, secretKey, baseURL, key string, deadline int64) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	signSource := base + "/" + strings.TrimLeft(key, "/") + "?e=" + strconv.FormatInt(deadline, 10)
	mac := hmac.New(sha1.New, []byte(secretKey))
	_, _ = mac.Write([]byte(signSource))
	sign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	return signSource + "&token=" + accessKey + ":" + sign
}

// IsPublicOrigin reports whether an endpoint may be served as a public origin
// site (reachable from a browser). Internal/loopback/private hosts and plain
// HTTP origins are rejected. It reuses the existing internal-endpoint judgment
// rather than keeping a second private-host list.
func IsPublicOrigin(endpoint string) bool {
	raw := strings.TrimSpace(endpoint)
	if raw == "" {
		return false
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	host := normalizeHost(parsed.Hostname())
	// Internal ivolces.com hosts are unreachable from browsers: reject every
	// host in the internal domain, not just the official TOS internal shape.
	if IsVolcengineTOSInternalEndpoint(raw) || host == "ivolces.com" || strings.HasSuffix(host, ".ivolces.com") {
		return false
	}
	if host == "" {
		return false
	}
	// Loopback, localhost and private IPs are not public origins. The empty
	// allow-list keeps the predicate to the loopback/private/loopback suffix
	// rule already shared by the S3 SSRF guard.
	if allowedPrivateHTTPHost(host, nil) {
		return false
	}
	// A public origin must be TLS; plain HTTP is only permitted on private
	// hosts, which were rejected above.
	return parsed.Scheme == "https"
}

// DeliveryParams is the neutral read-exit policy pair compared by the
// startup/consistency check. Only the three delivery switches are carried:
// the CDN base URL itself is compared by the caller as a non-empty fact.
type DeliveryParams struct {
	CDNAuthMode       string
	RequireCDN        bool
	AllowPrivateProxy bool
}

// DiffDeliveryParams returns the names of the delivery switches that differ
// between two sides. An empty slice means the two sides agree. Field names are
// stable tokens for the consistency report, not display strings.
func DiffDeliveryParams(a, b DeliveryParams) []string {
	var diff []string
	if a.CDNAuthMode != b.CDNAuthMode {
		diff = append(diff, "cdn_auth_mode")
	}
	if a.RequireCDN != b.RequireCDN {
		diff = append(diff, "require_cdn")
	}
	if a.AllowPrivateProxy != b.AllowPrivateProxy {
		diff = append(diff, "allow_private_proxy")
	}
	return diff
}

// DeliveryParamsEqual reports whether the two delivery policy sides agree.
func DeliveryParamsEqual(a, b DeliveryParams) bool {
	return len(DiffDeliveryParams(a, b)) == 0
}
