package infra

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrTencentCOS is the Tencent Cloud COS error family. Every TencentStore
// failure wraps this sentinel so callers classify with errors.Is.
var ErrTencentCOS = errors.New("infra: tencent cos object storage")

// cosErrorBodyLimit is the internal fallback for the bytes read from a non-2xx
// COS error body so a hostile endpoint cannot stream an unbounded body into the
// driver. StorageTuning.MaxErrorBodyBytes overrides it.
const cosErrorBodyLimit = 64 * 1024

// cosSignWindow is the validity window for one hand-signed COS request.
const cosSignWindow = 15 * time.Minute

// TencentStore adapts Tencent Cloud COS to the ObjectStore port using the COS
// v5 signature (HMAC-SHA1, q-sign-algorithm=sha1). No third-party SDK is
// imported: the request is built and signed by hand. It holds only immutable
// configuration, so one instance is safe for concurrent use.
type TencentStore struct {
	endpoint       string
	region         string
	bucket         string
	ak             string
	sk             string
	cdnBase        string
	httpc          *http.Client
	errorBodyLimit int64
}

// NewTencentStore validates the COS block and freezes the configuration with
// the default tuning (no transfer timeout, 64 KiB error body ceiling). No
// network call is made here; endpoint/credential problems surface on the first
// IO call. The constructor receives an explicit config struct and never reads
// the process environment.
func NewTencentStore(cfg TencentConfig) (*TencentStore, error) {
	return newTencentStore(cfg, StorageTuning{})
}

// newTencentStore is the tuning-aware constructor used by NewStorage. Tuning is
// frozen at construction: there is deliberately no post-construction setter.
func newTencentStore(cfg TencentConfig, tuning StorageTuning) (*TencentStore, error) {
	switch {
	case strings.TrimSpace(cfg.Endpoint) == "":
		return nil, fmt.Errorf("%w: Tencent.Endpoint is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.Bucket) == "":
		return nil, fmt.Errorf("%w: Tencent.Bucket is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.AccessKeyID) == "":
		return nil, fmt.Errorf("%w: Tencent.AccessKeyID is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.SecretAccessKey) == "":
		return nil, fmt.Errorf("%w: Tencent.SecretAccessKey is required", ErrInvalidConfig)
	}
	store := &TencentStore{
		endpoint:       strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/"),
		region:         strings.TrimSpace(cfg.Region),
		bucket:         strings.TrimSpace(cfg.Bucket),
		ak:             strings.TrimSpace(cfg.AccessKeyID),
		sk:             cfg.SecretAccessKey,
		cdnBase:        strings.TrimRight(strings.TrimSpace(cfg.CDNBaseURL), "/"),
		httpc:          tuning.transferHTTPClient(),
		errorBodyLimit: tuning.errorBodyLimit(cosErrorBodyLimit),
	}
	if store.region == "" {
		store.region = store.regionFromEndpoint()
	}
	return store, nil
}

// regionFromEndpoint derives the COS region from the endpoint host, e.g.
// cos.ap-guangzhou.myqcloud.com → ap-guangzhou. It returns "" when the host
// carries no recognizable region segment.
func (s *TencentStore) regionFromEndpoint() string {
	parsed, err := url.Parse(s.endpoint)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	for _, suffix := range []string{".myqcloud.com", ".tencentcos.cn"} {
		if strings.HasSuffix(host, suffix) {
			rest := strings.TrimSuffix(host, suffix)
			for _, part := range strings.Split(rest, ".") {
				if part == "cos" || part == "cos-internal" || part == "cos-website" {
					continue
				}
				return part
			}
		}
	}
	return ""
}

// bucketURL resolves the service root URL and prefixes the bucket name in
// virtual-hosted style. The endpoint must be a bare host: credentials, path,
// query and fragment are rejected. Official `.myqcloud.com` / `.tencentcos.cn`
// hosts carry a `cos.` / `cos-internal.` / `cos-website.` service prefix that
// the bucket name is prepended to; any other host must already be prefixed
// with the bucket name, otherwise the bucket/endpoint pair is inconsistent.
func (s *TencentStore) bucketURL() (*url.URL, error) {
	endpoint := s.endpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("%w: parse endpoint: %v", ErrTencentCOS, err)
	}
	if parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
		strings.Trim(parsed.Path, "/") != "" {
		return nil, fmt.Errorf("%w: COS Endpoint must be a bare host without credentials, path, query or fragment: %q", ErrTencentCOS, s.endpoint)
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case strings.HasSuffix(host, ".myqcloud.com"), strings.HasSuffix(host, ".tencentcos.cn"):
		if strings.HasPrefix(host, "cos.") || strings.HasPrefix(host, "cos-internal.") || strings.HasPrefix(host, "cos-website.") {
			parsed.Host = s.bucket + "." + parsed.Host
		} else if !strings.HasPrefix(host, s.bucket+".") {
			return nil, fmt.Errorf("%w: COS endpoint host %q does not match configured bucket %q", ErrTencentCOS, host, s.bucket)
		}
	default:
		// localhost and literal IP endpoints stay path-style: 127.0.0.1 must not
		// become bucket.127.0.0.1, which would break the local fallback. Any
		// other host must already be prefixed with the bucket name, otherwise
		// the endpoint/bucket pair is inconsistent.
		isLocal := host == "localhost" || strings.HasPrefix(host, "localhost:")
		if !isLocal && net.ParseIP(host) == nil && !strings.HasPrefix(host, s.bucket+".") {
			return nil, fmt.Errorf("%w: COS endpoint host %q must already be prefixed with bucket %q", ErrTencentCOS, host, s.bucket)
		}
	}
	return parsed, nil
}

// cosHMACSHA1 returns the hex-encoded HMAC-SHA1 of data under key.
func cosHMACSHA1(key, data []byte) string {
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}

// canonicalParams sorts a signed parameter set into the q-url-param-list name
// list and the canonical `key=value` string used in StringToSign. Values are
// kept raw, matching the verified COS signing rule.
func canonicalParams(values url.Values) (list string, canonical string) {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	pairs := make([]string, 0, len(names))
	for _, name := range names {
		pairs = append(pairs, name+"="+values.Get(name))
	}
	return strings.Join(names, ";"), strings.Join(pairs, "&")
}

// signedRequest builds one v5-signed request. The body is wrapped in
// io.NopCloser: when the server returns early (e.g. a signature 403),
// http.Transport closes the unspent Request.Body; NopCloser makes that close a
// no-op so the caller's handle stays usable for a retry or local fallback.
// GET/HEAD/DELETE pass a nil body.
func (s *TencentStore) signedRequest(ctx context.Context, method, key, contentType string, body io.Reader) (*http.Request, error) {
	base, err := s.bucketURL()
	if err != nil {
		return nil, err
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + strings.TrimLeft(key, "/")

	var reqBody io.Reader
	if body != nil {
		reqBody = io.NopCloser(body)
	}
	req, err := http.NewRequest(method, base.String(), reqBody)
	if err != nil {
		return nil, fmt.Errorf("%w: build request: %v", ErrTencentCOS, err)
	}
	req = req.WithContext(ctx)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	now := time.Now().UTC()
	keyTime := strconv.FormatInt(now.Unix(), 10) + ";" + strconv.FormatInt(now.Add(cosSignWindow).Unix(), 10)

	// COS does not sign Host; only Content-Type participates among the headers
	// this driver sets.
	headerNames := make([]string, 0, 1)
	headerPairs := make([]string, 0, 1)
	if contentType != "" {
		headerNames = append(headerNames, "content-type")
		headerPairs = append(headerPairs, "content-type="+contentType)
	}
	sort.Strings(headerNames)

	// Ordinary signed requests carry no signed query parameters.
	paramList, paramCanonical := canonicalParams(url.Values{})

	stringToSign := strings.Join([]string{
		"sha1",
		method,
		base.Path,
		paramCanonical,
		strings.Join(headerPairs, "&"),
	}, "\n")

	signKey := cosHMACSHA1([]byte(s.sk), []byte(keyTime))
	signature := cosHMACSHA1([]byte(signKey), []byte(stringToSign))

	req.Header.Set("Authorization", strings.Join([]string{
		"q-sign-algorithm=sha1",
		"q-ak=" + s.ak,
		"q-sign-time=" + keyTime,
		"q-key-time=" + keyTime,
		"q-header-list=" + strings.Join(headerNames, ";"),
		"q-url-param-list=" + paramList,
		"q-signature=" + signature,
	}, "&"))
	return req, nil
}

// cosStatusError carries the non-2xx COS response classification: the COS XML
// Code when parseable, the HTTP status and a trimmed error body detail.
type cosStatusError struct {
	statusCode int
	code       string
	detail     string
}

func (e *cosStatusError) Error() string {
	return fmt.Sprintf("COS %d: %s", e.statusCode, e.detail)
}

// Unwrap keeps the driver error family reachable through errors.Is.
func (e *cosStatusError) Unwrap() error { return ErrTencentCOS }

func parseCOSErrorCode(body []byte) string {
	var parsed struct {
		Code string `xml:"Code"`
	}
	if err := xml.Unmarshal(body, &parsed); err != nil {
		return ""
	}
	return strings.TrimSpace(parsed.Code)
}

// do issues the signed request and classifies the response. A 404 is reported
// as a nil-allowed response only when allow404 is set (delete semantics); every
// other non-2xx is returned as a *cosStatusError with a bounded body.
func (s *TencentStore) do(req *http.Request, allow404 bool) (*http.Response, error) {
	resp, err := s.httpc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTencentCOS, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	if allow404 && resp.StatusCode == http.StatusNotFound {
		return resp, nil
	}
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, s.errorBodyLimit))
	_ = resp.Body.Close()
	return nil, &cosStatusError{
		statusCode: resp.StatusCode,
		code:       parseCOSErrorCode(detail),
		detail:     strings.TrimSpace(string(detail)),
	}
}

// Put writes one object.
func (s *TencentStore) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := s.signedRequest(ctx, http.MethodPut, key, "application/octet-stream", bytes.NewReader(data))
	if err != nil {
		return err
	}
	resp, err := s.do(req, false)
	if err != nil {
		return fmt.Errorf("%w: put %q: %w", ErrTencentCOS, key, err)
	}
	_ = resp.Body.Close()
	return nil
}

// Delete removes one object. A missing object (404) is not an error: deletion
// is idempotent so a retried outbox job does not fail forever.
func (s *TencentStore) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := s.signedRequest(ctx, http.MethodDelete, key, "", nil)
	if err != nil {
		return err
	}
	resp, err := s.do(req, true)
	if err != nil {
		return fmt.Errorf("%w: delete %q: %w", ErrTencentCOS, key, err)
	}
	_ = resp.Body.Close()
	return nil
}

// Join concatenates part objects into the destination object. Each part is
// fetched in order; the joined object is assembled in memory and written with
// Put. An empty part list is rejected.
func (s *TencentStore) Join(ctx context.Context, destKey string, partKeys []string) error {
	if err := validateObjectKey(destKey); err != nil {
		return fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if len(partKeys) == 0 {
		return fmt.Errorf("%w: no parts to join", ErrTencentCOS)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var joined bytes.Buffer
	for _, pk := range partKeys {
		if err := validateObjectKey(pk); err != nil {
			return fmt.Errorf("%w: %w", ErrTencentCOS, err)
		}
		part, err := s.Read(ctx, pk)
		if err != nil {
			return fmt.Errorf("%w: read part %q: %w", ErrTencentCOS, pk, err)
		}
		joined.Write(part)
	}
	return s.Put(ctx, destKey, joined.Bytes())
}

// Read returns the whole object.
func (s *TencentStore) Read(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := s.signedRequest(ctx, http.MethodGet, key, "", nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.do(req, false)
	if err != nil {
		return nil, fmt.Errorf("%w: get %q: %w", ErrTencentCOS, key, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read %q: %w", ErrTencentCOS, key, err)
	}
	return data, nil
}

// ReadHead returns at most limit leading bytes of the object. It issues a Range
// GET and wraps the body in a client-side LimitReader so the bound holds even
// when the endpoint ignores the Range header and returns the whole object as
// 200. limit must be positive. A 416 unsatisfiable range surfaces as a classified
// 416 error with an empty payload, aligning with the old COS behavior.
func (s *TencentStore) ReadHead(ctx context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: read limit %d must be positive", ErrTencentCOS, limit)
	}
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := s.signedRequest(ctx, http.MethodGet, key, "", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", limit-1))
	resp, err := s.do(req, false)
	if err != nil {
		var se *cosStatusError
		if errors.As(err, &se) && se.statusCode == http.StatusRequestedRangeNotSatisfiable {
			return nil, err
		}
		return nil, fmt.Errorf("%w: get head %q: %w", ErrTencentCOS, key, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("%w: read head %q: %w", ErrTencentCOS, key, err)
	}
	return data, nil
}

// ReadStream issues a Range GET and returns the open body as a streaming
// reader. The COS body is not seekable, so the reader streams the requested
// window directly; the total size is parsed from Content-Range (-1 when the
// endpoint omits it). A 416 is classified as ErrS3RangeNotSatisfiable.
func (s *TencentStore) ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := s.signedRequest(ctx, http.MethodGet, key, "", nil)
	if err != nil {
		return nil, -1, err
	}
	if start < 0 {
		start = 0
	}
	end := ""
	if length > 0 {
		end = fmt.Sprintf("%d", start+length-1)
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%s", start, end))
	resp, err := s.do(req, false)
	if err != nil {
		var se *cosStatusError
		if errors.As(err, &se) && se.statusCode == http.StatusRequestedRangeNotSatisfiable {
			return nil, -1, fmt.Errorf("%w: %w: stream %q", ErrTencentCOS, ErrS3RangeNotSatisfiable, key)
		}
		return nil, -1, err
	}
	size := parseContentRangeTotal(resp.Header.Get("Content-Range"))
	return resp.Body, size, nil
}

// Verify writes the probe sample, reads it back, compares the bytes and drops
// the probe object. A read-back mismatch reports ok=false; a backing-store
// failure is returned as a classified error. The probe object is removed on
// every path so the bucket holds no test residue.
func (s *TencentStore) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
	digest := sha256.Sum256(sample)
	hexDigest := hex.EncodeToString(digest[:])
	size := int64(len(sample))
	if err := s.Put(ctx, key, sample); err != nil {
		return false, hexDigest, size, err
	}
	readBack, err := s.Read(ctx, key)
	if err != nil {
		_ = s.Delete(ctx, key)
		return false, hexDigest, size, err
	}
	ok := bytes.Equal(readBack, sample)
	if err := s.Delete(ctx, key); err != nil {
		return ok, hexDigest, size, err
	}
	return ok, hexDigest, size, nil
}

// IsLocalBackend reports whether the driver is the local volume backend. The
// COS driver is a remote backend.
func (s *TencentStore) IsLocalBackend() bool { return false }

// cosFailureCategory maps a non-2xx status onto a stable failure class for the
// admin self-check: request rejected, credentials invalid, bucket not found,
// rate limited, unavailable. An unrecognized status returns "".
func cosFailureCategory(status int, code string) string {
	switch status {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return "request_rejected"
	case http.StatusUnauthorized, http.StatusForbidden:
		return "credentials_invalid"
	case http.StatusNotFound:
		return "bucket_not_found"
	case http.StatusTooManyRequests:
		return "rate_limited"
	}
	if status >= 500 {
		return "unavailable"
	}
	switch code {
	case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "AuthFailure", "Forbidden", "SignFailure":
		return "credentials_invalid"
	case "NoSuchBucket", "NotFound", "NoSuchKey":
		return "bucket_not_found"
	}
	return ""
}

// ClassifyReason maps a backing-store failure onto a stable probe reason token
// for the admin self-check. An unrecognized failure returns "" (generic
// unavailable); the cause is never fabricated.
func (s *TencentStore) ClassifyReason(err error) string {
	if err == nil {
		return ""
	}
	var se *cosStatusError
	if errors.As(err, &se) {
		if reason := cosFailureCategory(se.statusCode, se.code); reason != "" {
			return reason
		}
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "no such host"),
		strings.Contains(lower, "timeout"),
		strings.Contains(lower, "dial tcp"),
		strings.Contains(lower, "unreachable"),
		strings.Contains(lower, "connection reset"):
		return "endpoint_unreachable"
	}
	return ""
}

// PresignedGET builds a v5 presigned GET URL carrying the q-ak / q-sign-time /
// q-key-time / q-header-list / q-url-param-list / q-signature query parameters.
// The response-cache-control and response-content-disposition overrides are
// signed as COS URL parameters; their values are not escaped, matching the
// verified COS signing rule.
func (s *TencentStore) PresignedGET(ctx context.Context, key string, expiresIn time.Duration, opts SignOptions) (string, error) {
	if err := validateObjectKey(key); err != nil {
		return "", fmt.Errorf("%w: %w", ErrTencentCOS, err)
	}
	if s.ak == "" || s.sk == "" {
		return "", fmt.Errorf("%w: COS credentials unavailable", ErrTencentCOS)
	}
	if expiresIn <= 0 {
		return "", fmt.Errorf("%w: signature expiry must be positive", ErrTencentCOS)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	base, err := s.bucketURL()
	if err != nil {
		return "", err
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + strings.TrimLeft(key, "/")

	query := url.Values{}
	if opts.CacheControl != "" {
		query.Set("response-cache-control", opts.CacheControl)
	}
	if opts.ContentDisposition != "" {
		query.Set("response-content-disposition", opts.ContentDisposition)
	}

	now := time.Now().UTC()
	keyTime := strconv.FormatInt(now.Unix(), 10) + ";" + strconv.FormatInt(now.Add(expiresIn).Unix(), 10)

	paramList, paramCanonical := canonicalParams(query)
	stringToSign := strings.Join([]string{
		"sha1",
		http.MethodGet,
		base.Path,
		paramCanonical,
		"",
	}, "\n")

	signKey := cosHMACSHA1([]byte(s.sk), []byte(keyTime))
	signature := cosHMACSHA1([]byte(signKey), []byte(stringToSign))

	query.Set("q-sign-algorithm", "sha1")
	query.Set("q-ak", s.ak)
	query.Set("q-sign-time", keyTime)
	query.Set("q-key-time", keyTime)
	query.Set("q-header-list", "")
	query.Set("q-url-param-list", paramList)
	query.Set("q-signature", signature)
	base.RawQuery = query.Encode()
	return base.String(), nil
}

// PublicURL returns the optional CDN base URL joined to the object key. It
// returns "" when no CDN base URL is configured; it never issues a signed COS
// URL.
func (s *TencentStore) PublicURL(key string) string {
	if s.cdnBase == "" {
		return ""
	}
	return s.cdnBase + "/" + strings.TrimLeft(key, "/")
}
