package infra

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// ErrQiniuKodo is the Qiniu Kodo error family. Every QiniuStore failure wraps
// this sentinel so callers classify with errors.Is.
var ErrQiniuKodo = errors.New("infra: qiniu kodo object storage")

// qiniuErrorBodyLimit is the internal fallback for the bytes read from a
// non-2xx Kodo error body so a hostile endpoint cannot stream an unbounded body
// into the driver. StorageTuning.MaxErrorBodyBytes overrides it.
const qiniuErrorBodyLimit = 64 * 1024

// qiniuUploadTokenTTL mirrors the old repo PutPolicy Expires=3600s upload-token
// window.
const qiniuUploadTokenTTL = 3600 * time.Second

// CDNAuthModeQiniu is the Kodo-only CDN private-auth mode. Per the old repo's
// delivery rule this mode applies only to the Kodo provider; the CDN signing
// and delivery wiring itself lands in a later batch. This constant documents the
// recognized mode so that batch can reject it on other providers.
const CDNAuthModeQiniu = "qiniu"

// qiniuRegionEntry maps one accepted Kodo zone label to its canonical SDK Zone
// key, its S3-compatible region and the zone's default upload host. Two
// spellings of the same zone (e.g. z0 and cn-east-1) fold to the same entry.
type qiniuRegionEntry struct {
	zoneKey  string
	s3Region string
	upHost   string
}

// qiniuRegionMap is the single source for the two region mappings the old repo
// kept: the SDK Zone table and the S3-compatible region table.
var qiniuRegionMap = map[string]qiniuRegionEntry{
	"z0":             {zoneKey: "z0", s3Region: "cn-east-1", upHost: "up.qiniup.com"},
	"cn-east-1":      {zoneKey: "z0", s3Region: "cn-east-1", upHost: "up.qiniup.com"},
	"z1":             {zoneKey: "z1", s3Region: "cn-north-1", upHost: "up-z1.qiniup.com"},
	"cn-north-1":     {zoneKey: "z1", s3Region: "cn-north-1", upHost: "up-z1.qiniup.com"},
	"z2":             {zoneKey: "z2", s3Region: "cn-south-1", upHost: "up-z2.qiniup.com"},
	"cn-south-1":     {zoneKey: "z2", s3Region: "cn-south-1", upHost: "up-z2.qiniup.com"},
	"na0":            {zoneKey: "na0", s3Region: "us-north-1", upHost: "up-na0.qiniup.com"},
	"us-north-1":     {zoneKey: "na0", s3Region: "us-north-1", upHost: "up-na0.qiniup.com"},
	"as0":            {zoneKey: "as0", s3Region: "ap-southeast-1", upHost: "up-as0.qiniup.com"},
	"ap-southeast-1": {zoneKey: "as0", s3Region: "ap-southeast-1", upHost: "up-as0.qiniup.com"},
	"cn-east-2":      {zoneKey: "cn-east-2", s3Region: "cn-east-2", upHost: "up-cn-east-2.qiniup.com"},
	"zhejiang2":      {zoneKey: "cn-east-2", s3Region: "cn-east-2", upHost: "up-cn-east-2.qiniup.com"},
}

// qiniuRegionCandidates is the ordered host-scan list for the endpoint-derived
// region fallback, mirroring the old repo's QiniuS3Region scan.
var qiniuRegionCandidates = []string{
	"z0", "z1", "z2", "na0", "as0",
	"cn-east-1", "cn-north-1", "cn-south-1",
	"us-north-1", "ap-southeast-1", "cn-east-2",
}

// lookupQiniuRegion resolves an accepted zone label. ok=false for an illegal
// region.
func lookupQiniuRegion(region string) (qiniuRegionEntry, bool) {
	entry, ok := qiniuRegionMap[strings.ToLower(strings.TrimSpace(region))]
	return entry, ok
}

// QiniuS3Region folds the zone label to its S3-compatible region; "" when the
// label is illegal. When region is blank the endpoint host is scanned for a
// zone candidate, mirroring the old repo's region fallback.
func QiniuS3Region(region, endpoint string) string {
	if entry, ok := lookupQiniuRegion(region); ok {
		return entry.s3Region
	}
	if strings.TrimSpace(region) == "" {
		host := strings.ToLower(endpoint)
		for _, candidate := range qiniuRegionCandidates {
			if strings.Contains(host, candidate) {
				return qiniuRegionMap[candidate].s3Region
			}
		}
	}
	return ""
}

// QiniuZoneKey folds the zone label to its canonical SDK Zone key; "" when the
// label is illegal.
func QiniuZoneKey(region string) string {
	entry, ok := lookupQiniuRegion(region)
	if !ok {
		return ""
	}
	return entry.zoneKey
}

// QiniuRegionValid reports whether region is one of the accepted Kodo zones.
func QiniuRegionValid(region string) bool {
	_, ok := lookupQiniuRegion(region)
	return ok
}

// qiniuPutPolicy is the upload policy serialized into the Kodo upload token.
// Only the fields the old repo used are carried: the bucket:key scope and the
// deadline (Unix seconds).
type qiniuPutPolicy struct {
	Scope    string `json:"scope"`
	Deadline int64  `json:"deadline"`
}

// qiniuStatusError carries a non-2xx Kodo response classification: the HTTP
// status and a trimmed error body detail.
type qiniuStatusError struct {
	statusCode int
	detail     string
}

func (e *qiniuStatusError) Error() string {
	return fmt.Sprintf("Kodo %d: %s", e.statusCode, e.detail)
}

// Unwrap keeps the driver error family reachable through errors.Is.
func (e *qiniuStatusError) Unwrap() error { return ErrQiniuKodo }

// QiniuStore adapts Qiniu Kodo to the ObjectStore port. Uploads go through the
// Kodo FormUploader flow: a PutPolicy is hand-signed with the standard library
// (HMAC-SHA1 + URL-safe Base64) into an upload token, then posted as a
// multipart form. Private reads use either the Kodo private-domain MakePrivateURLv2
// signature or the S3-compatible SigV4 presigned URL; the SigV4 path reuses the
// existing minio client, so no second SigV4 implementation is copied. It holds
// only immutable configuration, so one instance is safe for concurrent use.
type QiniuStore struct {
	upHost         string
	bucket         string
	ak             string
	sk             string
	zoneKey        string
	s3Region       string
	cdnBase        string
	client         *minio.Client
	httpc          *http.Client
	errorBodyLimit int64
}

// NewQiniuStore validates the Kodo block and freezes the configuration with the
// default tuning (no transfer timeout, 64 KiB error body ceiling). No network
// call is made here; endpoint/credential problems surface on the first IO call.
// The constructor receives an explicit config struct and never reads the
// process environment.
func NewQiniuStore(cfg QiniuConfig) (*QiniuStore, error) {
	return newQiniuStore(cfg, StorageTuning{})
}

// newQiniuStore is the tuning-aware constructor used by NewStorage. Tuning is
// frozen at construction: there is deliberately no post-construction setter.
func newQiniuStore(cfg QiniuConfig, tuning StorageTuning) (*QiniuStore, error) {
	switch {
	case strings.TrimSpace(cfg.AccessKeyID) == "":
		return nil, fmt.Errorf("%w: Qiniu.AccessKeyID is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.SecretAccessKey) == "":
		return nil, fmt.Errorf("%w: Qiniu.SecretAccessKey is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.Bucket) == "":
		return nil, fmt.Errorf("%w: Qiniu.Bucket is required", ErrInvalidConfig)
	case strings.TrimSpace(cfg.Region) == "":
		return nil, fmt.Errorf("%w: Qiniu.Region is required", ErrInvalidConfig)
	}
	entry, ok := lookupQiniuRegion(cfg.Region)
	if !ok {
		return nil, fmt.Errorf("%w: Qiniu.Region %q is not a recognized Kodo zone", ErrInvalidConfig, cfg.Region)
	}

	upHost := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if upHost == "" {
		upHost = entry.upHost
	}
	if !strings.HasPrefix(upHost, "http://") && !strings.HasPrefix(upHost, "https://") {
		upHost = "https://" + upHost
	}

	// The S3-compatible host is bucket.s3.<region>.qiniucs.com (virtual-hosted
	// style). The minio client is forced to DNS/virtual-host lookup so the
	// presigned GET keeps the verified old-repo host shape; SigV4 itself is
	// minio's, not a copied second implementation.
	s3Endpoint := "s3." + entry.s3Region + ".qiniucs.com"
	client, err := minio.New(s3Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		Secure:       true,
		Region:       entry.s3Region,
		BucketLookup: minio.BucketLookupDNS,
	})
	if err != nil {
		return nil, fmt.Errorf("%w: build Kodo S3 client: %v", ErrQiniuKodo, err)
	}

	return &QiniuStore{
		upHost:         upHost,
		bucket:         strings.TrimSpace(cfg.Bucket),
		ak:             strings.TrimSpace(cfg.AccessKeyID),
		sk:             cfg.SecretAccessKey,
		zoneKey:        entry.zoneKey,
		s3Region:       entry.s3Region,
		cdnBase:        strings.TrimRight(strings.TrimSpace(cfg.CDNBaseURL), "/"),
		client:         client,
		httpc:          tuning.transferHTTPClient(),
		errorBodyLimit: tuning.errorBodyLimit(qiniuErrorBodyLimit),
	}, nil
}

// uploadToken signs one PutPolicy the Kodo FormUploader accepts:
//
//	token = <AccessKey>:<urlsafeBase64(HMAC-SHA1(SecretKey, encodedPolicy))>:<encodedPolicy>
//
// The policy bytes are serialized compactly; expiry is supplied by the caller.
func (s *QiniuStore) uploadToken(key string, expiresAt time.Time) (string, error) {
	policy := qiniuPutPolicy{Scope: s.bucket + ":" + key, Deadline: expiresAt.Unix()}
	policyJSON, err := json.Marshal(policy)
	if err != nil {
		return "", fmt.Errorf("%w: marshal put policy: %v", ErrQiniuKodo, err)
	}
	encodedPolicy := base64.URLEncoding.EncodeToString(policyJSON)
	mac := hmac.New(sha1.New, []byte(s.sk))
	_, _ = mac.Write([]byte(encodedPolicy))
	sign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	return s.ak + ":" + sign + ":" + encodedPolicy, nil
}

// Put writes one object through the Kodo multipart FormUploader flow. The form
// carries the upload token, the object key, the MIME type and the file bytes;
// the upload host is the configured endpoint or the zone's default upload host.
func (s *QiniuStore) Put(ctx context.Context, key string, data []byte) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	token, err := s.uploadToken(key, time.Now().Add(qiniuUploadTokenTTL))
	if err != nil {
		return err
	}

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.WriteField("token", token)
	_ = writer.WriteField("key", key)
	_ = writer.WriteField("mimeType", "application/octet-stream")
	filePart, err := writer.CreateFormFile("file", key)
	if err != nil {
		return fmt.Errorf("%w: form file: %v", ErrQiniuKodo, err)
	}
	if _, err := filePart.Write(data); err != nil {
		return fmt.Errorf("%w: form body: %v", ErrQiniuKodo, err)
	}
	_ = writer.Close()

	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(s.upHost, "/")+"/", body)
	if err != nil {
		return fmt.Errorf("%w: build request: %v", ErrQiniuKodo, err)
	}
	req = req.WithContext(ctx)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := s.httpc.Do(req)
	if err != nil {
		return fmt.Errorf("%w: put %q: %v", ErrQiniuKodo, key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, s.errorBodyLimit))
		return &qiniuStatusError{statusCode: resp.StatusCode, detail: strings.TrimSpace(string(detail))}
	}
	return nil
}

// Delete removes one object through the S3-compatible origin. A missing object
// is not an error: a backing-store response whose error text reports "no such"
// / "not found" is treated as a successful idempotent delete, matching the old
// repo's Kodo delete semantics.
func (s *QiniuStore) Delete(ctx context.Context, key string) error {
	if err := validateObjectKey(key); err != nil {
		return fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		resp := minio.ToErrorResponse(err)
		lower := strings.ToLower(err.Error())
		if resp.Code == minio.NoSuchKey ||
			strings.Contains(lower, "no such") || strings.Contains(lower, "not found") {
			return nil
		}
		return fmt.Errorf("%w: delete %q: %w", ErrQiniuKodo, key, err)
	}
	return nil
}

// Join concatenates part objects into the destination object. Each part is
// fetched in order; the joined object is assembled in memory and written with
// Put. An empty part list is rejected.
func (s *QiniuStore) Join(ctx context.Context, destKey string, partKeys []string) error {
	if err := validateObjectKey(destKey); err != nil {
		return fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if len(partKeys) == 0 {
		return fmt.Errorf("%w: no parts to join", ErrQiniuKodo)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var joined bytes.Buffer
	for _, pk := range partKeys {
		if err := validateObjectKey(pk); err != nil {
			return fmt.Errorf("%w: %w", ErrQiniuKodo, err)
		}
		part, err := s.Read(ctx, pk)
		if err != nil {
			return fmt.Errorf("%w: read part %q: %w", ErrQiniuKodo, pk, err)
		}
		joined.Write(part)
	}
	return s.Put(ctx, destKey, joined.Bytes())
}

// Read returns the whole object from the S3-compatible origin. When no private
// domain is bound, this origin read is the backend proxy-read path; the
// browser does not open an S3-compatible address directly.
func (s *QiniuStore) Read(ctx context.Context, key string) ([]byte, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("%w: get %q: %w", ErrQiniuKodo, key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(obj)
	if err != nil {
		return nil, fmt.Errorf("%w: read %q: %w", ErrQiniuKodo, key, err)
	}
	return data, nil
}

// ReadHead returns at most limit leading bytes of the object. It issues a
// Range GET and wraps the body in a client-side LimitReader so the bound holds
// even when the endpoint ignores the Range header and returns the whole object
// as 200. limit must be positive. The body is always closed.
func (s *QiniuStore) ReadHead(ctx context.Context, key string, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("%w: read limit %d must be positive", ErrQiniuKodo, limit)
	}
	if err := validateObjectKey(key); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	opts := minio.GetObjectOptions{}
	if err := opts.SetRange(0, limit-1); err != nil {
		return nil, fmt.Errorf("%w: range: %v", ErrQiniuKodo, err)
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, opts)
	if err != nil {
		return nil, fmt.Errorf("%w: get head %q: %w", ErrQiniuKodo, key, err)
	}
	defer obj.Close()
	data, err := io.ReadAll(io.LimitReader(obj, limit))
	if err != nil {
		return nil, fmt.Errorf("%w: read head %q: %w", ErrQiniuKodo, key, err)
	}
	return data, nil
}

// ReadStream opens a Range GET over the Kodo object. StatObject supplies the
// whole size; the range is clamped and sent through SetRange. The returned
// body streams the requested window without buffering the whole object.
func (s *QiniuStore) ReadStream(ctx context.Context, key string, start, length int64) (io.ReadCloser, int64, error) {
	if err := validateObjectKey(key); err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		return nil, -1, fmt.Errorf("%w: stat %q: %w", ErrQiniuKodo, key, err)
	}
	size := info.Size
	start, length, ok := clampRange(start, length, size)
	if !ok {
		return nil, size, fmt.Errorf("%w: %w: range start %d past the %d-byte object", ErrQiniuKodo, ErrS3RangeNotSatisfiable, start, size)
	}
	opts := minio.GetObjectOptions{}
	if err := opts.SetRange(start, start+length-1); err != nil {
		return nil, size, fmt.Errorf("%w: range: %v", ErrQiniuKodo, err)
	}
	obj, err := s.client.GetObject(ctx, s.bucket, key, opts)
	if err != nil {
		resp := minio.ToErrorResponse(err)
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable || resp.Code == "InvalidRange" {
			return nil, size, fmt.Errorf("%w: %w: stream %q", ErrQiniuKodo, ErrS3RangeNotSatisfiable, key)
		}
		return nil, size, fmt.Errorf("%w: get stream %q: %w", ErrQiniuKodo, key, err)
	}
	return obj, size, nil
}

// Verify writes the probe sample, reads it back, compares the bytes and drops
// the probe object. A read-back mismatch reports ok=false; a backing-store
// failure is returned as a classified error. The probe object is removed on
// every path so the bucket holds no test residue.
func (s *QiniuStore) Verify(ctx context.Context, key string, sample []byte) (bool, string, int64, error) {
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
// Kodo driver is a remote backend.
func (s *QiniuStore) IsLocalBackend() bool { return false }

// ClassifyReason maps a backing-store failure onto a stable probe reason token
// for the admin self-check. An unrecognized failure returns "" (generic
// unavailable); the cause is never fabricated.
func (s *QiniuStore) ClassifyReason(err error) string {
	if err == nil {
		return ""
	}
	var se *qiniuStatusError
	if errors.As(err, &se) {
		switch se.statusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "credentials_invalid"
		case http.StatusNotFound:
			return "bucket_not_found"
		}
	}
	// Fall through to the shared minio/S3 classification for SigV4 read/delete
	// failures (AccessDenied, NoSuchBucket, network markers).
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "access denied"),
		strings.Contains(lower, "invalid access key"),
		strings.Contains(lower, "signature does not match"),
		strings.Contains(lower, "forbidden"):
		return "credentials_invalid"
	case strings.Contains(lower, "no such bucket"),
		strings.Contains(lower, "notfound"),
		strings.Contains(lower, "not found"):
		return "bucket_not_found"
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

// PresignedGET builds an S3-compatible SigV4 presigned GET URL against the Kodo
// S3 host (bucket.s3.<region>.qiniucs.com), reusing the minio presign path.
// The response-cache-control and response-content-disposition overrides are
// appended as S3 query parameters.
func (s *QiniuStore) PresignedGET(ctx context.Context, key string, expiresIn time.Duration, opts SignOptions) (string, error) {
	if err := validateObjectKey(key); err != nil {
		return "", fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if expiresIn <= 0 {
		return "", fmt.Errorf("%w: signature expiry must be positive", ErrQiniuKodo)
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
		return "", fmt.Errorf("%w: presign %q: %v", ErrQiniuKodo, key, err)
	}
	return u.String(), nil
}

// PrivateURL returns a browser-facing URL for the object. When a private CDN /
// bound domain is configured it signs the Kodo private-domain URL v2
// (MakePrivateURLv2, Deadline in seconds); otherwise it falls back to the
// S3-compatible SigV4 presigned URL, matching the old repo behavior where an
// unbound private domain is read through the backend/S3 origin rather than a
// browser direct link.
func (s *QiniuStore) PrivateURL(ctx context.Context, key string, expiresIn time.Duration, opts SignOptions) (string, error) {
	if err := validateObjectKey(key); err != nil {
		return "", fmt.Errorf("%w: %w", ErrQiniuKodo, err)
	}
	if s.cdnBase == "" {
		return s.PresignedGET(ctx, key, expiresIn, opts)
	}
	deadline := time.Now().Add(expiresIn).Unix()
	return s.makePrivateURLv2(key, deadline), nil
}

// makePrivateURLv2 signs one Kodo private-domain URL. The signed string is the
// base URL + "/" + key + "?e=<deadline>"; the final URL appends
// "token=<AccessKey>:<urlsafeBase64(HMAC-SHA1(SecretKey, signSource))>".
func (s *QiniuStore) makePrivateURLv2(key string, deadline int64) string {
	return SignQiniuPrivateCDNURL(s.ak, s.sk, s.cdnBase, key, deadline)
}

// PublicURL returns the optional CDN base URL joined to the object key. It
// returns "" when no CDN base URL is configured; it never issues a signed Kodo
// URL.
func (s *QiniuStore) PublicURL(key string) string {
	if s.cdnBase == "" {
		return ""
	}
	return s.cdnBase + "/" + strings.TrimLeft(key, "/")
}
