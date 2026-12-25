package infra

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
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

// ErrAliyunOSS is the Alibaba Cloud OSS error family. Every AliyunStore
// failure wraps this sentinel so callers classify with errors.Is.
var ErrAliyunOSS = errors.New("infra: aliyun object storage")

// ossErrorBodyLimit is the internal fallback for the bytes read from a non-2xx
// OSS error body so a hostile endpoint cannot stream an unbounded body into the
// driver. StorageTuning.MaxErrorBodyBytes overrides it.
const ossErrorBodyLimit = 64 * 1024

// AliyunStore adapts Alibaba Cloud OSS to the ObjectStore port using the native
// OSS V1 signature (HMAC-SHA1 + Base64). No third-party SDK is imported: the
// request is built and signed by hand, matching the verified old-repo behavior.
// It holds only immutable configuration, so one instance is safe for concurrent
// use.
type AliyunStore struct {
	endpoint       string
	bucket         string
	ak             string
	sk             string
	cdnBase        string
	httpc          *http.Client
	errorBodyLimit int64
}

// NewAliyunStore validates the Aliyun OSS block and freezes the configuration
// with the default tuning (no transfer timeout, 64 KiB error body ceiling). No
// network call is made here; endpoint/credential problems surface on the first
// IO call. The constructor receives an explicit config struct and never reads
// the process environment.
func NewAliyunStore(cfg AliyunConfig) (*AliyunStore, error) {
	return newAliyunStore(cfg, StorageTuning{})
}

// newAliyunStore is the tuning-aware constructor used by NewStorage. Tuning is
// frozen at construction: there is deliberately no post-construction setter.
func newAliyunStore(cfg AliyunConfig, tuning StorageTuning) (*AliyunStore, error) {
	switch {
	case strings.TrimSpace(cfg.Endpoint) == "":
		return nil, fmt.Errorf("%w: Aliyun.Endpoint is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.Bucket) == "":
		return nil, fmt.Errorf("%w: Aliyun.Bucket is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.AccessKeyID) == "":
		return nil, fmt.Errorf("%w: Aliyun.AccessKeyID is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.SecretAccessKey) == "":
		return nil, fmt.Errorf("%w: Aliyun.SecretAccessKey is required", ErrInvalidConfig)
	}
	return &AliyunStore{
		endpoint:       strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/"),
		bucket:         strings.TrimSpace(cfg.Bucket),
		ak:             strings.TrimSpace(cfg.AccessKeyID),
		sk:             cfg.SecretAccessKey,
		cdnBase:        strings.TrimRight(strings.TrimSpace(cfg.CDNBaseURL), "/"),
		httpc:          tuning.transferHTTPClient(),
		errorBodyLimit: tuning.errorBodyLimit(ossErrorBodyLimit),
	}, nil
}

// bucketURL resolves the service root URL and prefixes the bucket name in
// virtual-hosted style. localhost and literal IP endpoints stay path-style:
// 127.0.0.1 must not become bucket.127.0.0.1, which would both break the
// endpoint and make the local fallback impossible to exercise. A host already
// prefixed with the bucket name is left untouched.
func (s *AliyunStore) bucketURL() (*url.URL, error) {
	endpoint := s.endpoint
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("%w: parse endpoint: %v", ErrAliyunOSS, err)
	}
	if parsed.Scheme == "" {
		// A scheme-less endpoint defaults to https://.
		parsed, err = url.Parse("https://" + endpoint)
		if err != nil {
			return nil, fmt.Errorf("%w: parse endpoint: %v", ErrAliyunOSS, err)
		}
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("%w: endpoint %q has no host", ErrAliyunOSS, s.endpoint)
	}
	host := parsed.Hostname()
	alreadyBucket := strings.HasPrefix(strings.ToLower(parsed.Host), s.bucket+".")
	isLocal := host == "localhost" || strings.HasPrefix(strings.ToLower(host), "localhost:")
	if !isLocal && net.ParseIP(host) == nil && !alreadyBucket {
		parsed.Host = s.bucket + "." + parsed.Host
	}
	return parsed, nil
}

// signedRequest builds one V1-signed request. The body is wrapped in
// io.NopCloser: when the server returns early (e.g. a signature 403),
// http.Transport closes the unspent Request.Body; NopCloser makes that close a
// no-op so the caller's handle stays usable for a retry or local fallback.
// GET/HEAD/DELETE pass a nil body.
func (s *AliyunStore) signedRequest(ctx context.Context, method, key, contentType string, body io.Reader) (*http.Request, error) {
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
		return nil, fmt.Errorf("%w: build request: %v", ErrAliyunOSS, err)
	}
	req = req.WithContext(ctx)

	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	// OSS V1 stringToSign: Method\n\nContent-Type\nDate\n/<Bucket>/<ObjectKey>.
	canonical := "/" + s.bucket + "/" + key
	stringToSign := strings.Join([]string{method, "", contentType, date, canonical}, "\n")
	mac := hmac.New(sha1.New, []byte(s.sk))
	_, _ = mac.Write([]byte(stringToSign))
	req.Header.Set("Authorization", "OSS "+s.ak+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	return req, nil
}

// ossStatusError carries the non-2xx response classification: the OSS XML Code
// when parseable, the HTTP status and a trimmed error body detail.
type ossStatusError struct {
	statusCode int
	code       string
	detail     string
}

func (e *ossStatusError) Error() string {
	return fmt.Sprintf("OSS %d: %s", e.statusCode, e.detail)
}

// Unwrap keeps the driver error family reachable through errors.Is.
func (e *ossStatusError) Unwrap() error { return ErrAliyunOSS }

func parseOSSCode(body []byte) string {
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
// other non-2xx is returned as an *ossStatusError with a bounded body.
func (s *AliyunStore) do(req *http.Request, allow404 bool) (*http.Response, error) {
	resp, err := s.httpc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrAliyunOSS, err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	if allow404 && resp.StatusCode == http.StatusNotFound {
		return resp, nil
	}
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, s.errorBodyLimit))
	_ = resp.Body.Close()
	return nil, &ossStatusError{
		statusCode: resp.StatusCode,
		code:       parseOSSCode(detail),
		detail:     strings.TrimSpace(string(detail)),
	}
}

// Put writes one object.
func (s *AliyunStore) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrAliyunOSS, err)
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
		return fmt.Errorf("%w: put %q: %w", ErrAliyunOSS, key, err)
	}
	_ = resp.Body.Close()
	return nil
}

// Delete removes one object. A missing object (404) is not an error: deletion
// is idempotent so a retried outbox job does not fail forever.
func (s *AliyunStore) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrAliyunOSS, err)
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
		return fmt.Errorf("%w: delete %q: %w", ErrAliyunOSS, key, err)
	}
	_ = resp.Body.Close()
	return nil
}

// Join concatenates part objects into the destination object. Each part is
// fetched in order; the joined object is assembled in memory and written with
// Put. An empty part list is rejected.
func (s *AliyunStore) Join(ctx context.Context, destKey string, partKeys []string) error {
	if err := validateObjectKey(destKey); err != nil {
		return fmt.Errorf("%w: %w", ErrAliyunOSS, err)
	}
	if len(partKeys) == 0 {
		return fmt.Errorf("%w: no parts to join", ErrAliyunOSS)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var joined bytes.Buffer
	for _, pk := range partKeys {
		if err := validateObjectKey(pk); err != nil {
			return fmt.Errorf("%w: %w", ErrAliyunOSS, err)
		}
		part, err := s.Read(ctx, pk)
		if err != nil {
			return fmt.Errorf("%w: read part %q: %w", ErrAliyunOSS, pk, err)
		}
		joined.Write(part)
	}
	return s.Put(ctx, destKey, joined.Bytes())
}

// Read returns the whole object.
func (s *AliyunStore) Read(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAliyunOSS, err)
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
		return nil, fmt.Errorf("%w: get %q: %w", ErrAliyunOSS, key, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: read %q: %w", ErrAliyunOSS, key, err)
	}
	return data, nil
}

// ReadHead returns at most limit leading bytes of the object. It issues a Range
// GET and wraps the body in a client-side LimitReader so the bound holds even
// when the endpoint ignores the Range header and returns the whole object as
// 200. limit must be positive. The body is always closed.
func (s *AliyunStore) ReadHead(ctx context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: read limit %d must be positive", ErrAliyunOSS, limit)
	}
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAliyunOSS, err)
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
		return nil, fmt.Errorf("%w: get head %q: %w", ErrAliyunOSS, key, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("%w: read head %q: %w", ErrAliyunOSS, key, err)
	}
	return data, nil
}

// ReadStream issues a Range GET and returns the open body as a streaming
// reader. The OSS body is not seekable, so the reader streams the requested
// window directly; the total size is parsed from Content-Range (-1 when the
// endpoint omits it). A 416 is classified as ErrS3RangeNotSatisfiable.
func (s *AliyunStore) ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrAliyunOSS, err)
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
		var statusErr *ossStatusError
		if errors.As(err, &statusErr) && statusErr.statusCode == http.StatusRequestedRangeNotSatisfiable {
			return nil, -1, fmt.Errorf("%w: %w: stream %q", ErrAliyunOSS, ErrS3RangeNotSatisfiable, key)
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
func (s *AliyunStore) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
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
// Aliyun OSS driver is a remote backend.
func (s *AliyunStore) IsLocalBackend() bool { return false }

// ClassifyReason maps a backing-store failure onto a stable probe reason token
// for the admin self-check. An unrecognized failure returns "" (generic
// unavailable); the cause is never fabricated.
func (s *AliyunStore) ClassifyReason(err error) string {
	if err == nil {
		return ""
	}
	var se *ossStatusError
	if errors.As(err, &se) {
		switch se.code {
		case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "Forbidden":
			return "credentials_invalid"
		case "NoSuchBucket", "NotFound":
			return "bucket_not_found"
		}
		if se.statusCode == http.StatusNotFound {
			return "bucket_not_found"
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

// SignOptions carries the OSS response-* overrides for a presigned GET URL.
type SignOptions struct {
	CacheControl       string
	ContentDisposition string
}

// PresignedGET builds a V1 presigned GET URL carrying OSSAccessKeyId, Expires
// and Signature query parameters. The response-cache-control and
// response-content-disposition overrides are appended to the
// CanonicalizedResource in dictionary order; their values are not escaped,
// matching the verified OSS V1 signing rule.
func (s *AliyunStore) PresignedGET(ctx context.Context, key string, expiresIn time.Duration, opts SignOptions) (string, error) {
	if err := validateObjectKey(key); err != nil {
		return "", fmt.Errorf("%w: %w", ErrAliyunOSS, err)
	}
	if s.ak == "" || s.sk == "" {
		return "", fmt.Errorf("%w: OSS credentials unavailable", ErrAliyunOSS)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	base, err := s.bucketURL()
	if err != nil {
		return "", err
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + strings.TrimLeft(key, "/")

	expires := strconv.FormatInt(time.Now().Add(expiresIn).UTC().Unix(), 10)
	canonical := "/" + s.bucket + "/" + key
	query := base.Query()

	overrides := make([]string, 0, 2)
	if opts.CacheControl != "" {
		query.Set("response-cache-control", opts.CacheControl)
		overrides = append(overrides, "response-cache-control="+opts.CacheControl)
	}
	if opts.ContentDisposition != "" {
		query.Set("response-content-disposition", opts.ContentDisposition)
		overrides = append(overrides, "response-content-disposition="+opts.ContentDisposition)
	}
	sort.Strings(overrides)
	if len(overrides) > 0 {
		canonical += "?" + strings.Join(overrides, "&")
	}

	// Presigned V1 stringToSign: GET\n\n\nExpires\nCanonicalizedResource.
	stringToSign := strings.Join([]string{http.MethodGet, "", "", expires, canonical}, "\n")
	mac := hmac.New(sha1.New, []byte(s.sk))
	_, _ = mac.Write([]byte(stringToSign))
	query.Set("OSSAccessKeyId", s.ak)
	query.Set("Expires", expires)
	query.Set("Signature", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	base.RawQuery = query.Encode()
	return base.String(), nil
}

// PublicURL returns the optional CDN base URL joined to the object key. It
// returns "" when no CDN base URL is configured; it never issues a signed OSS
// URL.
func (s *AliyunStore) PublicURL(key string) string {
	if s.cdnBase == "" {
		return ""
	}
	return s.cdnBase + "/" + strings.TrimLeft(key, "/")
}
