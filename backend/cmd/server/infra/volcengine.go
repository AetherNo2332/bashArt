package infra

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// ErrVolcengineTOS is the Volcengine TOS error family. Every VolcengineStore
// failure wraps this sentinel so callers classify with errors.Is.
var ErrVolcengineTOS = errors.New("infra: volcengine tos object storage")

// volcengineTOSHostPattern matches the official TOS host shapes:
//
//	tos-<region>.volces.com            console native endpoint
//	tos-s3-<region>.volces.com         S3-compatible endpoint
//	<bucket>.tos-<region>.volces.com   bucket-domain endpoint
//
// and the same three shapes on the internal ivolces.com domain. A custom
// domain does not match and must be rejected: otherwise the TOS selection could
// stand in for any S3-compatible service, bypassing the personal-S3 switch and
// the S3 connectivity test.
var volcengineTOSHostPattern = regexp.MustCompile(`^(?:([a-z0-9][a-z0-9-]*)\.)?tos-(?:s3-)?([a-z0-9-]+)\.(volces\.com|ivolces\.com)$`)

// volcengineTOSRegionPattern matches an official TOS region such as
// cn-beijing or ap-southeast-1. The region is folded into the hostname and the
// SigV4 scope, so it accepts no other characters.
var volcengineTOSRegionPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)

// volcengineTOSHost is the parsed official TOS host: the optional bucket prefix,
// the region segment and the public/internal domain.
type volcengineTOSHost struct {
	bucket string
	region string
	domain string
}

// parseVolcengineTOSHost splits a hostname into its bucket prefix, region and
// domain. It returns ok=false for anything that is not an official TOS host.
func parseVolcengineTOSHost(hostname string) (volcengineTOSHost, bool) {
	match := volcengineTOSHostPattern.FindStringSubmatch(strings.TrimSuffix(strings.ToLower(hostname), "."))
	if match == nil {
		return volcengineTOSHost{}, false
	}
	return volcengineTOSHost{bucket: match[1], region: match[2], domain: match[3]}, true
}

// VolcengineTOSS3Endpoint returns the public S3-compatible endpoint for a
// region, e.g. https://tos-s3-cn-beijing.volces.com. It returns "" when the
// region is not an official TOS region shape.
func VolcengineTOSS3Endpoint(region string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	if !volcengineTOSRegionPattern.MatchString(region) {
		return ""
	}
	return "https://tos-s3-" + region + ".volces.com"
}

// normalizeVolcengineTOSLocation rewrites only the official domains that can be
// resolved with certainty: a native or bucket-domain endpoint becomes the
// same-region S3-compatible host, and the region is derived from the host when
// unset. A custom domain, or a bucket prefix that does not match the configured
// bucket, is left untouched for ValidateVolcengineTOSLocation to reject.
func normalizeVolcengineTOSLocation(cfg VolcengineConfig) VolcengineConfig {
	cfg.Region = strings.ToLower(strings.TrimSpace(cfg.Region))
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		cfg.Endpoint = VolcengineTOSS3Endpoint(cfg.Region)
		return cfg
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return cfg
	}
	host, ok := parseVolcengineTOSHost(parsed.Hostname())
	if !ok || (host.bucket != "" && host.bucket != strings.ToLower(strings.TrimSpace(cfg.Bucket))) {
		return cfg
	}
	if cfg.Region == "" {
		cfg.Region = host.region
	}
	hostname := "tos-s3-" + host.region + "." + host.domain
	if port := parsed.Port(); port != "" {
		hostname = net.JoinHostPort(hostname, port)
	}
	parsed.Host = hostname
	cfg.Endpoint = strings.TrimRight(parsed.String(), "/")
	return cfg
}

// ValidateVolcengineTOSLocation accepts only official TOS domains and rejects a
// Region, Bucket or endpoint that do not line up. The region is required, and
// must match the region segment carried by the endpoint host.
func ValidateVolcengineTOSLocation(cfg VolcengineConfig) error {
	cfg = normalizeVolcengineTOSLocation(cfg)
	if cfg.Region != "" && !volcengineTOSRegionPattern.MatchString(cfg.Region) {
		return fmt.Errorf("%w: Volcengine.Region must be a TOS region like cn-beijing", ErrInvalidConfig)
	}
	endpoint := cfg.Endpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" {
		return fmt.Errorf("%w: Volcengine.Endpoint is malformed", ErrInvalidConfig)
	}
	host, official := parseVolcengineTOSHost(parsed.Hostname())
	if !official {
		return fmt.Errorf("%w: Volcengine TOS accepts only official endpoints (tos-s3-<region>.volces.com); other S3-compatible services use the s3 driver", ErrInvalidConfig)
	}
	if host.bucket != "" && host.bucket != strings.ToLower(strings.TrimSpace(cfg.Bucket)) {
		return fmt.Errorf("%w: Volcengine endpoint bucket does not match the configured bucket", ErrInvalidConfig)
	}
	if cfg.Region == "" {
		return fmt.Errorf("%w: Volcengine.Region is required", ErrInvalidConfig)
	}
	if host.region != cfg.Region {
		return fmt.Errorf("%w: Volcengine Region does not match the endpoint region", ErrInvalidConfig)
	}
	return nil
}

// VolcengineTOSRegionFromEndpoint reads the region out of an official endpoint
// host. Persisted resources record only the endpoint and bucket; after the
// platform configuration moves regions, historical resources must be signed
// with the region carried in their own endpoint, otherwise reads, presigns and
// deletes fail. It returns ok=false for a non-official or malformed endpoint.
func VolcengineTOSRegionFromEndpoint(endpoint string) (string, bool) {
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return "", false
	}
	host, ok := parseVolcengineTOSHost(parsed.Hostname())
	if !ok || !volcengineTOSRegionPattern.MatchString(host.region) {
		return "", false
	}
	return host.region, true
}

// IsVolcengineTOSInternalEndpoint reports whether the endpoint is an internal
// ivolces.com host. Internal hosts are unreachable from browsers and must not
// be used as a public origin site. Whether an internal endpoint may be saved at
// all is left to a later delivery batch: this batch supplies the judgment and
// normalization only; config validation does not reject an internal endpoint
// here.
func IsVolcengineTOSInternalEndpoint(endpoint string) bool {
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host, ok := parseVolcengineTOSHost(parsed.Hostname())
	return ok && host.domain == "ivolces.com"
}

// VolcengineStore adapts Volcengine TOS to the ObjectStore port through the
// existing SigV4 S3-compatible path (minio-go); no separate TOS SDK is
// imported. TOS S3-compatible hosts reach the bucket in virtual-hosted style,
// so the driver does not follow the generic S3 path-style default for non-AWS
// endpoints. TOS keeps long-term AK/SK only: the persisted config carries no
// session token and no path-style toggle, and both are dropped at construction.
// It holds only immutable configuration, so one instance is safe for concurrent
// use.
type VolcengineStore struct {
	*S3Store
	cdnBase  string
	internal bool
}

// deriveVolcengineS3Config normalizes and validates the TOS block, then builds
// the S3-compatible driver configuration. TOS accesses the bucket
// virtual-hosted (PathStyle=false) and keeps long-term AK/SK only: neither the
// persisted config nor the derived S3Config carries a session token field, so a
// token cannot be persisted or sent to TOS.
func deriveVolcengineS3Config(cfg VolcengineConfig) (S3Config, error) {
	cfg = normalizeVolcengineTOSLocation(cfg)
	if err := ValidateVolcengineTOSLocation(cfg); err != nil {
		return S3Config{}, err
	}

	// The endpoint scheme derives Secure: http:// means plain HTTP, https://
	// means TLS; a scheme-less host defaults to TLS, the public TOS transport.
	secure := true
	switch {
	case strings.HasPrefix(cfg.Endpoint, "http://"):
		secure = false
	case strings.HasPrefix(cfg.Endpoint, "https://"):
		secure = true
	}
	return S3Config{
		Endpoint:          cfg.Endpoint,
		Region:            cfg.Region,
		Bucket:            cfg.Bucket,
		AccessKeyID:       cfg.AccessKeyID,
		SecretAccessKey:   cfg.SecretAccessKey,
		Secure:            secure,
		PathStyle:         false,
		PathStyleExplicit: true,
	}, nil
}

// NewVolcengineStore validates the TOS block, normalizes the endpoint to its
// S3-compatible host and builds the underlying S3 client. No network call is
// made here; endpoint/credential problems surface on the first IO call.
func NewVolcengineStore(cfg VolcengineConfig) (*VolcengineStore, error) {
	switch {
	case strings.TrimSpace(cfg.Endpoint) == "":
		return nil, fmt.Errorf("%w: Volcengine.Endpoint is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.Bucket) == "":
		return nil, fmt.Errorf("%w: Volcengine.Bucket is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.AccessKeyID) == "":
		return nil, fmt.Errorf("%w: Volcengine.AccessKeyID is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.SecretAccessKey) == "":
		return nil, fmt.Errorf("%w: Volcengine.SecretAccessKey is required", ErrInvalidConfig)
	}
	s3Cfg, err := deriveVolcengineS3Config(cfg)
	if err != nil {
		return nil, err
	}
	s3Store, err := NewS3Store(s3Cfg)
	if err != nil {
		return nil, err
	}
	return &VolcengineStore{
		S3Store:  s3Store,
		cdnBase:  strings.TrimRight(strings.TrimSpace(cfg.CDNBaseURL), "/"),
		internal: IsVolcengineTOSInternalEndpoint(s3Cfg.Endpoint),
	}, nil
}

// IsInternalEndpoint reports whether this store targets an internal ivolces.com
// host. Such a host is unreachable from browsers and must not be served as a
// public origin site.
func (s *VolcengineStore) IsInternalEndpoint() bool { return s.internal }

// PublicURL returns the optional CDN base URL joined to the object key. It
// returns "" when no CDN base URL is configured; it never issues a signed TOS
// URL.
func (s *VolcengineStore) PublicURL(key string) string {
	if s.cdnBase == "" {
		return ""
	}
	return s.cdnBase + "/" + strings.TrimLeft(key, "/")
}

// PresignedGET builds a SigV4 presigned GET URL through the underlying S3
// client. The response-cache-control and response-content-disposition overrides
// are appended as S3 query parameters.
func (s *VolcengineStore) PresignedGET(ctx context.Context, key string, expiresIn time.Duration, opts SignOptions) (string, error) {
	return s.S3Store.PresignedGET(ctx, key, expiresIn, opts)
}
