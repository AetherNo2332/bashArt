package infra

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ErrObjectStorage is the remote object-store error family. Every S3Store
// failure wraps this sentinel so callers classify with errors.Is.
var ErrObjectStorage = errors.New("infra: object storage")

// ErrS3RangeNotSatisfiable marks a Range GET the endpoint answered with 416
// (requested range not satisfiable). Callers classify it separately from a
// generic store failure.
var ErrS3RangeNotSatisfiable = errors.New("infra: s3 range not satisfiable")

// S3 preset identifiers. The preset is a configuration declaration: it supplies
// default region/endpoint/lookup style and does not fork the SigV4 signing path.
const (
	s3PresetAWS    = "aws"
	s3PresetR2     = "r2"
	s3PresetB2     = "b2"
	s3PresetRustFS = "rustfs"
	s3PresetCustom = "custom"
)

// s3PresetSpec carries the defaults a preset fills in. fixedPathStyle marks
// whether the preset pins the bucket-lookup style; custom leaves it to the
// endpoint rule.
type s3PresetSpec struct {
	region         string
	endpoint       string
	fixedPathStyle bool
	pathStyle      bool
}

var s3PresetRegistry = map[string]s3PresetSpec{
	s3PresetAWS:    {region: "us-east-1", endpoint: "https://s3.us-east-1.amazonaws.com", fixedPathStyle: true, pathStyle: false},
	s3PresetR2:     {region: "auto", fixedPathStyle: true, pathStyle: false},
	s3PresetB2:     {region: "us-west-004", endpoint: "https://s3.us-west-004.backblazeb2.com", fixedPathStyle: true, pathStyle: false},
	s3PresetRustFS: {region: "us-east-1", endpoint: "http://127.0.0.1:9000", fixedPathStyle: true, pathStyle: true},
	s3PresetCustom: {},
}

// DefaultS3MaxBufferedUploadSize bounds how much a non-seekable reader is
// buffered in memory for upload. Above it the write fails instead of letting
// an unbounded body flow through the signed hash path. It is the fallback:
// StorageTuning.MaxBufferedUploadBytes overrides it.
const DefaultS3MaxBufferedUploadSize int64 = 64 << 20

// S3Store adapts an S3-compatible endpoint (minio-go v7.4.1) to the assets
// Objects port. It holds only immutable configuration, so one instance is safe
// for concurrent use.
//
// FreeBytes has no S3 analogue: free-space budgeting for local staging and the
// offload fallback stays with LocalStore; this driver deliberately does not
// implement an empty FreeBytes stub.
type S3Store struct {
	client            *minio.Client
	bucket            string
	maxBufferedUpload int64
}

// resolveS3Config trims the block, applies preset defaults and resolves the
// bucket-lookup style. Preset endpoint/region fill only unset fields; an explicit
// operator PathStyle override wins over the preset/endpoint rule.
func resolveS3Config(cfg S3Config) (S3Config, error) {
	cfg.Endpoint = strings.TrimSpace(cfg.Endpoint)
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.Bucket = strings.TrimSpace(cfg.Bucket)
	cfg.AccessKeyID = strings.TrimSpace(cfg.AccessKeyID)
	cfg.SecretAccessKey = strings.TrimSpace(cfg.SecretAccessKey)
	cfg.SessionToken = strings.TrimSpace(cfg.SessionToken)
	cfg.CDNBaseURL = strings.TrimSpace(cfg.CDNBaseURL)
	cfg.Preset = strings.ToLower(strings.TrimSpace(cfg.Preset))

	preset := s3PresetCustom
	if cfg.Preset != "" {
		if _, ok := s3PresetRegistry[cfg.Preset]; !ok {
			return S3Config{}, fmt.Errorf("%w: S3.Preset %q must be aws, r2, b2, rustfs or custom", ErrInvalidConfig, cfg.Preset)
		}
		preset = cfg.Preset
	}
	spec := s3PresetRegistry[preset]
	if cfg.Endpoint == "" {
		cfg.Endpoint = spec.endpoint
	}
	if cfg.Region == "" {
		cfg.Region = spec.region
	}
	if cfg.Region == "" {
		cfg.Region = DefaultS3Region
	}

	switch {
	case cfg.PathStyleExplicit:
		// Keep the operator override.
	case spec.fixedPathStyle:
		cfg.PathStyle = spec.pathStyle
	default:
		// Non-AWS S3-compatible endpoints default to path-style; AWS official
		// endpoints use virtual-hosted style.
		cfg.PathStyle = !isAWSOfficialEndpoint(cfg.Endpoint)
	}
	return cfg, nil
}

// normalizeHost lowercases and trims a hostname for exact comparison.
func normalizeHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
}

// hostFromEndpoint extracts the lowercase hostname from an endpoint that may
// carry a scheme and/or a port. It returns "" for a malformed endpoint.
func hostFromEndpoint(endpoint string) string {
	raw := endpoint
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return normalizeHost(parsed.Hostname())
}

// allowedPrivateHTTPHost reports whether the plain-HTTP endpoint host may reach
// a private/loopback destination: localhost, loopback and private IP ranges,
// or an exact-match operator allow-list host. Public and link-local hosts must
// use https://.
func allowedPrivateHTTPHost(host string, allowList []string) bool {
	host = normalizeHost(host)
	if host == "" {
		return false
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = normalizeHost(h)
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	for _, allowed := range allowList {
		if normalizeHost(allowed) == host {
			return true
		}
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return false
}

// isAWSOfficialEndpoint reports whether the endpoint host is an AWS official S3
// endpoint: s3.amazonaws.com, s3.<region>.amazonaws.com(.cn), or
// s3-<region>.amazonaws.com.
func isAWSOfficialEndpoint(endpoint string) bool {
	host := hostFromEndpoint(endpoint)
	if host == "" {
		return false
	}
	if host == "s3.amazonaws.com" {
		return true
	}
	if strings.HasPrefix(host, "s3.") &&
		(strings.HasSuffix(host, ".amazonaws.com") || strings.HasSuffix(host, ".amazonaws.com.cn")) {
		return true
	}
	return strings.HasPrefix(host, "s3-") && strings.HasSuffix(host, ".amazonaws.com")
}

// validateS3EndpointLocation parses the endpoint and rejects anything that is
// not a service root URL: user info, query, fragment and a non-root path are
// refused, and plain http:// is limited to loopback/private hosts plus the
// operator allow-list (SSRF guard).
func validateS3EndpointLocation(cfg S3Config) error {
	if cfg.Endpoint == "" {
		return fmt.Errorf("%w: S3.Endpoint is required", ErrInvalidConfig)
	}
	raw := cfg.Endpoint
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return fmt.Errorf("%w: S3.Endpoint is malformed", ErrInvalidConfig)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") != "" {
		return fmt.Errorf("%w: S3.Endpoint must be a service root URL without credentials, path, query or fragment", ErrInvalidConfig)
	}
	if parsed.Scheme == "http" && !allowedPrivateHTTPHost(parsed.Hostname(), cfg.AllowedPrivateHosts) {
		return fmt.Errorf("%w: S3.Endpoint over http:// is allowed only on loopback/private hosts; use https:// for public endpoints", ErrInvalidConfig)
	}
	return nil
}

// NewS3Store validates the S3 block and builds the minio client with the
// default tuning (DefaultS3MaxBufferedUploadSize for non-seekable uploads). No
// network call is made here; endpoint/credential problems surface on the first
// IO call.
func NewS3Store(cfg S3Config) (*S3Store, error) {
	return newS3Store(cfg, StorageTuning{})
}

// newS3Store is the tuning-aware constructor used by NewStorage. Tuning is
// frozen at construction: there is deliberately no post-construction setter.
func newS3Store(cfg S3Config, tuning StorageTuning) (*S3Store, error) {
	cfg, err := resolveS3Config(cfg)
	if err != nil {
		return nil, err
	}
	switch {
	case cfg.Endpoint == "":
		return nil, fmt.Errorf("%w: S3.Endpoint is required", ErrInvalidConfig)
	case cfg.Bucket == "":
		return nil, fmt.Errorf("%w: S3.Bucket is required", ErrInvalidConfig)
	case cfg.AccessKeyID == "":
		return nil, fmt.Errorf("%w: S3.AccessKeyID is required", ErrInvalidConfig)
	case cfg.SecretAccessKey == "":
		return nil, fmt.Errorf("%w: S3.SecretAccessKey is required", ErrInvalidConfig)
	}
	if err := validateS3EndpointLocation(cfg); err != nil {
		return nil, err
	}
	lookup := minio.BucketLookupDNS
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, cfg.SessionToken),
		Secure:       cfg.Secure,
		Region:       cfg.Region,
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: build S3 client: %v", ErrObjectStorage, err)
	}
	return &S3Store{client: client, bucket: cfg.Bucket, maxBufferedUpload: tuning.bufferedUploadLimit()}, nil
}

// Put writes one object.
func (s *S3Store) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.putObject(ctx, key, bytes.NewReader(data), int64(len(data)))
}

// readBoundedBody reads a non-seekable reader into memory, capped at max bytes.
// A declared size that matches the body tightens the cap; more body than the
// cap, or a declared length mismatch, fails closed. max is the buffered upload
// ceiling (StorageTuning.MaxBufferedUploadBytes, defaulting to
// DefaultS3MaxBufferedUploadSize); the split keeps the bound testable without
// holding a 64 MiB fixture.
func readBoundedBody(body io.Reader, size int64, max int64) ([]byte, error) {
	limit := max + 1
	if size >= 0 && size < limit {
		limit = size + 1
	}
	data, err := io.ReadAll(io.LimitReader(body, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) >= limit {
		return nil, fmt.Errorf("body exceeds the %d MiB buffered upload limit", max/(1<<20))
	}
	if size >= 0 && int64(len(data)) != size {
		return nil, fmt.Errorf("body has %d bytes, declared %d", len(data), size)
	}
	return data, nil
}

// putObject uploads body through the SigV4 path. A seekable reader is streamed
// straight through with its known length; a non-seekable reader is bounded-read
// into memory up to the configured ceiling, and a declared length mismatch
// fails closed. The ObjectStore port stays []byte; this internal helper exists
// so reader shapes can be tightened without changing the port.
func (s *S3Store) putObject(ctx context.Context, key string, body io.Reader, size int64) error {
	const contentType = "application/octet-stream"
	if seeker, ok := body.(io.ReadSeeker); ok {
		_, err := s.client.PutObject(ctx, s.bucket, key, seeker, size, minio.PutObjectOptions{ContentType: contentType})
		if err != nil {
			return fmt.Errorf("%w: put %q: %v", ErrObjectStorage, key, err)
		}
		return nil
	}

	data, err := readBoundedBody(body, size, s.maxBufferedUpload)
	if err != nil {
		return fmt.Errorf("%w: read body for %q: %v", ErrObjectStorage, key, err)
	}
	_, err = s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("%w: put %q: %v", ErrObjectStorage, key, err)
	}
	return nil
}

// Delete removes one object. A missing object is not an error: deletion is
// idempotent so a retried outbox job does not fail forever.
func (s *S3Store) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.Code == minio.NoSuchKey || resp.StatusCode == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("%w: delete %q: %v", ErrObjectStorage, key, err)
	}
	return nil
}

// Join concatenates part objects into the destination object. Parts are
// StatObject'd for their sizes, then fetched in order and streamed into the
// destination; the whole joined object is never held in memory. On any error
// every opened body is closed early. An empty part list is rejected.
func (s *S3Store) Join(ctx context.Context, destKey string, partKeys []string) error {
	if err := validateObjectKey(destKey); err != nil {
		return fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if len(partKeys) == 0 {
		return fmt.Errorf("%w: no parts to join", ErrObjectStorage)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	type part struct {
		key  string
		size int64
	}
	parts := make([]part, 0, len(partKeys))
	total := int64(0)
	for _, pk := range partKeys {
		if err := validateObjectKey(pk); err != nil {
			return fmt.Errorf("%w: %w", ErrObjectStorage, err)
		}
		info, err := s.client.StatObject(ctx, s.bucket, pk, minio.StatObjectOptions{})
		if err != nil {
			return fmt.Errorf("%w: stat part %q: %v", ErrObjectStorage, pk, err)
		}
		parts = append(parts, part{key: pk, size: info.Size})
		total += info.Size
	}

	bodies := make([]*minio.Object, 0, len(parts))
	defer func() {
		for _, body := range bodies {
			_ = body.Close()
		}
	}()
	for _, p := range parts {
		obj, err := s.client.GetObject(ctx, s.bucket, p.key, minio.GetObjectOptions{})
		if err != nil {
			return fmt.Errorf("%w: get part %q: %v", ErrObjectStorage, p.key, err)
		}
		bodies = append(bodies, obj)
	}

	joined := &joinedPartsReader{bodies: bodies}
	_, err := s.client.PutObject(ctx, s.bucket, destKey, joined, total,
		minio.PutObjectOptions{ContentType: "application/octet-stream"})
	if err != nil {
		return fmt.Errorf("%w: join into %q: %v", ErrObjectStorage, destKey, err)
	}
	return nil
}

// Read returns the whole object.
func (s *S3Store) Read(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("%w: get %q: %v", ErrObjectStorage, key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		return nil, fmt.Errorf("%w: read %q: %v", ErrObjectStorage, key, err)
	}
	return data, nil
}

// ReadHead returns at most limit leading bytes of the object. It issues a Range
// GET and wraps the body in a client-side LimitReader so the bound holds even
// when the endpoint ignores the Range header and returns the whole object as
// 200. limit must be positive. The body is always closed.
func (s *S3Store) ReadHead(ctx context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: read limit %d must be positive", ErrObjectStorage, limit)
	}
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts := minio.GetObjectOptions{}
	if err := opts.SetRange(0, limit-1); err != nil {
		return nil, fmt.Errorf("%w: range: %v", ErrObjectStorage, err)
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, opts)
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.Code == "InvalidRange" {
			return nil, fmt.Errorf("%w: %w: head %q", ErrObjectStorage, ErrS3RangeNotSatisfiable, key)
		}
		return nil, fmt.Errorf("%w: get head %q: %v", ErrObjectStorage, key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(io.LimitReader(obj, limit))
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.Code == "InvalidRange" {
			return nil, fmt.Errorf("%w: %w: head %q", ErrObjectStorage, ErrS3RangeNotSatisfiable, key)
		}
		return nil, fmt.Errorf("%w: read head %q: %v", ErrObjectStorage, key, err)
	}
	return data, nil
}

// ReadStream opens a Range GET over the object. StatObject supplies the whole
// size; the range is clamped to the object tail and sent through SetRange. The
// returned body streams the requested window without buffering the whole
// object. A 416 from the endpoint surfaces as ErrS3RangeNotSatisfiable.
func (s *S3Store) ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		return nil, -1, fmt.Errorf("%w: stat %q: %w", ErrObjectStorage, key, err)
	}
	size := info.Size
	start, length, ok := clampRange(start, length, size)
	if !ok {
		return nil, size, fmt.Errorf("%w: %w: range start %d past the %d-byte object", ErrObjectStorage, ErrS3RangeNotSatisfiable, start, size)
	}
	end := start + length - 1
	opts := minio.GetObjectOptions{}
	if err := opts.SetRange(start, end); err != nil {
		return nil, size, fmt.Errorf("%w: range: %v", ErrObjectStorage, err)
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, opts)
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.Code == "InvalidRange" {
			return nil, size, fmt.Errorf("%w: %w: stream %q", ErrObjectStorage, ErrS3RangeNotSatisfiable, key)
		}
		return nil, size, fmt.Errorf("%w: get stream %q: %w", ErrObjectStorage, key, err)
	}
	return obj, size, nil
}

// Verify writes the probe sample, reads it back, compares the bytes and drops
// the probe object. A read-back mismatch reports ok=false; a backing-store
// failure is returned as a classified error. The probe object is removed on
// every path so the bucket holds no test residue.
func (s *S3Store) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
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
// S3 driver is a remote backend; the local driver overrides this to true so the
// admin self-check can report skipped instead of a remote round-trip verdict.
func (s *S3Store) IsLocalBackend() bool { return false }

// ClassifyReason maps a backing-store failure onto a stable probe reason token
// for the admin self-check. An unrecognized failure returns "" (generic
// unavailable); the cause is never fabricated.
func (s *S3Store) ClassifyReason(err error) string {
	if err == nil {
		return ""
	}
	resp := minio.ToErrorResponse(err)
	switch resp.Code {
	case "AccessDenied", "InvalidAccessKeyId", "SignatureDoesNotMatch", "Forbidden":
		return "credentials_invalid"
	case "NoSuchBucket", "NotFound":
		return "bucket_not_found"
	}
	if resp.StatusCode == 404 {
		return "bucket_not_found"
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

// PresignedGET builds a SigV4 presigned GET URL through the minio client. The
// response-cache-control and response-content-disposition overrides are passed
// as S3 query parameters; expiresIn must be positive.
func (s *S3Store) PresignedGET(ctx context.Context, key string, expiresIn time.Duration, opts SignOptions) (string, error) {
	if err := validateObjectKey(key); err != nil {
		return "", fmt.Errorf("%w: %w", ErrObjectStorage, err)
	}
	if expiresIn <= 0 {
		return "", fmt.Errorf("%w: signature expiry must be positive", ErrObjectStorage)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	params := url.Values{}
	if opts.CacheControl != "" {
		params.Set("response-cache-control", opts.CacheControl)
	}
	if opts.ContentDisposition != "" {
		params.Set("response-content-disposition", opts.ContentDisposition)
	}
	u, err := s.client.PresignedGetObject(ctx, s.bucket, key, expiresIn, params)
	if err != nil {
		return "", fmt.Errorf("%w: presign %q: %v", ErrObjectStorage, key, err)
	}
	return u.String(), nil
}

// joinedPartsReader streams part bodies in order, concatenated without
// buffering the joined object. It moves to the next body at EOF and returns
// io.EOF only after the last body.
type joinedPartsReader struct {
	bodies []*minio.Object
	idx    int
}

func (r *joinedPartsReader) Read(p []byte) (int, error) {
	for r.idx < len(r.bodies) {
		n, err := r.bodies[r.idx].Read(p)
		if n > 0 {
			return n, nil
		}
		if err == io.EOF {
			r.idx++
			continue
		}
		return n, err
	}
	return 0, io.EOF
}
