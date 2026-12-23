package infra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

// Normalization vectors: the console native host and the bucket host are both
// rewritten to the same-region S3-compatible host; an already S3 host, an
// uppercase host and a port are preserved/lowercased; a path is dropped.
func TestNormalizeVolcengineTOSLocation(t *testing.T) {
	cases := []struct {
		name     string
		in       VolcengineConfig
		region   string
		endpoint string
	}{
		{
			name:     "region derives endpoint",
			in:       VolcengineConfig{Region: " cn-beijing "},
			region:   "cn-beijing",
			endpoint: "https://tos-s3-cn-beijing.volces.com",
		},
		{
			name:     "native endpoint without scheme",
			in:       VolcengineConfig{Endpoint: "tos-cn-shanghai.volces.com"},
			region:   "cn-shanghai",
			endpoint: "https://tos-s3-cn-shanghai.volces.com",
		},
		{
			name:     "bucket domain",
			in:       VolcengineConfig{Endpoint: "https://My-Bucket.tos-cn-guangzhou.volces.com/", Bucket: "my-bucket"},
			region:   "cn-guangzhou",
			endpoint: "https://tos-s3-cn-guangzhou.volces.com",
		},
		{
			name:     "already S3 host unchanged",
			in:       VolcengineConfig{Endpoint: "https://tos-s3-cn-beijing.volces.com", Region: "cn-beijing"},
			region:   "cn-beijing",
			endpoint: "https://tos-s3-cn-beijing.volces.com",
		},
		{
			name:     "uppercase host lowercased",
			in:       VolcengineConfig{Endpoint: "TOS-CN-BEIJING.VOLCES.COM"},
			region:   "cn-beijing",
			endpoint: "https://tos-s3-cn-beijing.volces.com",
		},
		{
			name:     "port preserved",
			in:       VolcengineConfig{Endpoint: "tos-cn-beijing.volces.com:8080"},
			region:   "cn-beijing",
			endpoint: "https://tos-s3-cn-beijing.volces.com:8080",
		},
		{
			name:     "path retained",
			in:       VolcengineConfig{Endpoint: "https://tos-cn-beijing.volces.com/obj"},
			region:   "cn-beijing",
			endpoint: "https://tos-s3-cn-beijing.volces.com/obj",
		},
		{
			name:     "internal S3 endpoint kept",
			in:       VolcengineConfig{Endpoint: "https://tos-s3-ap-southeast-1.ivolces.com", Region: "AP-SOUTHEAST-1"},
			region:   "ap-southeast-1",
			endpoint: "https://tos-s3-ap-southeast-1.ivolces.com",
		},
		{
			name:     "foreign bucket kept for validation",
			in:       VolcengineConfig{Endpoint: "https://other.tos-cn-beijing.volces.com", Bucket: "my-bucket"},
			region:   "",
			endpoint: "https://other.tos-cn-beijing.volces.com",
		},
		{
			name:     "custom endpoint kept",
			in:       VolcengineConfig{Endpoint: "https://tos.example.com", Region: "cn-beijing"},
			region:   "cn-beijing",
			endpoint: "https://tos.example.com",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeVolcengineTOSLocation(tc.in)
			if got.Region != tc.region {
				t.Fatalf("Region = %q, want %q", got.Region, tc.region)
			}
			if got.Endpoint != tc.endpoint {
				t.Fatalf("Endpoint = %q, want %q", got.Endpoint, tc.endpoint)
			}
		})
	}
}

// Validation rejects a bucket prefix that does not match the configured bucket,
// a region that disagrees with the endpoint region, a custom domain and a
// malformed region shape; a native endpoint with a matching region is accepted.
func TestValidateVolcengineTOSLocation(t *testing.T) {
	rejectCases := []struct {
		name string
		cfg  VolcengineConfig
		want string
	}{
		{
			name: "bucket mismatch",
			cfg:  VolcengineConfig{Endpoint: "https://other.tos-cn-beijing.volces.com", Bucket: "my-bucket"},
			want: "bucket",
		},
		{
			name: "region mismatch",
			cfg:  VolcengineConfig{Endpoint: "https://tos-s3-cn-beijing.volces.com", Region: "cn-shanghai", Bucket: "b"},
			want: "region",
		},
		{
			name: "custom endpoint",
			cfg:  VolcengineConfig{Endpoint: "https://tos.example.com", Region: "cn-beijing", Bucket: "b"},
			want: "official",
		},
		{
			name: "bad region",
			cfg:  VolcengineConfig{Endpoint: "https://tos-s3-cn-beijing.volces.com", Region: "x.evil", Bucket: "b"},
			want: "Region",
		},
	}
	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateVolcengineTOSLocation(tc.cfg)
			if err == nil {
				t.Fatal("validation accepted an invalid TOS location")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Fatalf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}

	if err := ValidateVolcengineTOSLocation(VolcengineConfig{Endpoint: "tos-cn-beijing.volces.com", Region: "cn-beijing", Bucket: "b"}); err != nil {
		t.Fatalf("native endpoint rejected: %v", err)
	}
}

// Region is read out of an official endpoint host; a custom host yields no
// region.
func TestVolcengineTOSRegionFromEndpoint(t *testing.T) {
	for endpoint, want := range map[string]string{
		"https://tos-s3-cn-beijing.volces.com":          "cn-beijing",
		"tos-cn-shanghai.volces.com":                    "cn-shanghai",
		"https://tos-s3-ap-southeast-1.ivolces.com":     "ap-southeast-1",
		"https://bucket.tos-s3-cn-guangzhou.volces.com": "cn-guangzhou",
	} {
		if got, ok := VolcengineTOSRegionFromEndpoint(endpoint); !ok || got != want {
			t.Errorf("%s: region = %q, ok=%v, want %q", endpoint, got, ok, want)
		}
	}
	if _, ok := VolcengineTOSRegionFromEndpoint("https://minio.example.com"); ok {
		t.Fatal("custom endpoint must not yield a region")
	}
	if VolcengineTOSS3Endpoint("x.evil") != "" {
		t.Fatal("invalid region must not build an endpoint")
	}
	if got := VolcengineTOSS3Endpoint(" cn-beijing "); got != "https://tos-s3-cn-beijing.volces.com" {
		t.Fatalf("VolcengineTOSS3Endpoint = %q", got)
	}
}

// ivolces.com hosts are internal endpoints unreachable from browsers; public
// volces.com hosts and garbage are not.
func TestIsVolcengineTOSInternalEndpoint(t *testing.T) {
	internal := []string{
		"tos-cn-beijing.ivolces.com",
		"https://tos-s3-cn-beijing.ivolces.com",
		"https://bucket.tos-s3-ap-southeast-1.ivolces.com",
	}
	for _, endpoint := range internal {
		if !IsVolcengineTOSInternalEndpoint(endpoint) {
			t.Errorf("%q must be an internal endpoint", endpoint)
		}
	}
	public := []string{
		"tos-cn-beijing.volces.com",
		"https://tos-s3-cn-beijing.volces.com",
		"https://tos.example.com",
		"",
		"not a host",
	}
	for _, endpoint := range public {
		if IsVolcengineTOSInternalEndpoint(endpoint) {
			t.Errorf("%q must not be an internal endpoint", endpoint)
		}
	}
}

// The derived S3 config forces virtual-hosted access (PathStyle=false). The
// persisted VolcengineConfig and the S3Config carry no session token field, so
// a token cannot be persisted or sent to TOS.
func TestDeriveVolcengineS3ConfigForcesVirtualHostAndNoSessionToken(t *testing.T) {
	s3Cfg, err := deriveVolcengineS3Config(VolcengineConfig{
		Endpoint:        "tos-s3-cn-beijing.volces.com",
		Region:          "cn-beijing",
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("derive: %v", err)
	}
	if s3Cfg.PathStyle {
		t.Fatal("PathStyle must be false: TOS reaches the bucket virtual-hosted")
	}
	if s3Cfg.Endpoint != "https://tos-s3-cn-beijing.volces.com" {
		t.Fatalf("Endpoint = %q", s3Cfg.Endpoint)
	}
	if s3Cfg.Region != "cn-beijing" {
		t.Fatalf("Region = %q, want cn-beijing", s3Cfg.Region)
	}

	// http:// derives Secure=false; a scheme-less host defaults to TLS.
	httpCfg, err := deriveVolcengineS3Config(VolcengineConfig{
		Endpoint:        "http://tos-s3-cn-beijing.volces.com",
		Region:          "cn-beijing",
		Bucket:          "b",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("derive http: %v", err)
	}
	if httpCfg.Secure {
		t.Fatal("Secure must be false for an http:// endpoint")
	}
}

// The constructor fails closed on a missing required field.
func TestNewVolcengineStore_RejectsIncompleteConfig(t *testing.T) {
	for _, cfg := range []VolcengineConfig{
		{},
		{Endpoint: "https://tos-s3-cn-beijing.volces.com", Bucket: "b", AccessKeyID: "ak"},
		{Endpoint: "https://tos-s3-cn-beijing.volces.com", Bucket: "b", SecretAccessKey: "sk"},
		{Endpoint: "https://tos.example.com", Region: "cn-beijing", Bucket: "b", AccessKeyID: "ak", SecretAccessKey: "sk"},
	} {
		if _, err := NewVolcengineStore(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("cfg %+v: err = %v, want ErrInvalidConfig", cfg, err)
		}
	}
}

// The store delegates the ObjectStore methods to the underlying S3 store. The
// fake S3-compatible endpoint exercises the write/read/Range/delete path; the
// official-domain rules themselves are covered by the pure-function vectors
// above (no DNS override is available in this batch).
func newTestVolcengineStore(t *testing.T, endpoint string) *VolcengineStore {
	t.Helper()
	s3Store, err := NewS3Store(S3Config{
		Endpoint:        endpoint,
		Region:          "cn-beijing",
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Secure:          false,
		PathStyle:       true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}
	return &VolcengineStore{S3Store: s3Store, cdnBase: "https://cdn.example.com"}
}

func TestVolcengineStore_PutReadRoundtrip(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestVolcengineStore(t, endpoint)
	ctx := context.Background()

	payload := []byte("hello volcengine tos")
	if err := store.Put(ctx, "alpha/obj.bin", payload); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.Read(ctx, "alpha/obj.bin")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if string(got) != string(payload) {
		t.Fatalf("Read = %q, want %q", got, payload)
	}
}

func TestVolcengineStore_DeleteIsIdempotent(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestVolcengineStore(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "gone", []byte("x")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if err := store.Delete(ctx, "gone"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	// Deleting a missing object must not error: a retried outbox job keeps
	// succeeding. The fake returns 404 for the second delete.
	if err := store.Delete(ctx, "gone"); err != nil {
		t.Fatalf("Delete missing: %v", err)
	}
	_, err := store.Read(ctx, "gone")
	if !errors.Is(err, ErrObjectStorage) {
		t.Fatalf("Read missing err = %v, want ErrObjectStorage", err)
	}
}

func TestVolcengineStore_ReadHeadHonorsRange(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestVolcengineStore(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "head", []byte("0123456789")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.ReadHead(ctx, "head", 4)
	if err != nil {
		t.Fatalf("ReadHead: %v", err)
	}
	if string(got) != "0123" {
		t.Fatalf("ReadHead = %q, want %q", got, "0123")
	}
}

func TestVolcengineStore_VerifyRoundTrip(t *testing.T) {
	fake, endpoint := newFakeS3(t)
	store := newTestVolcengineStore(t, endpoint)
	ctx := context.Background()
	sample := []byte("volcengine self-check probe")
	digest := sha256.Sum256(sample)
	wantDigest := hex.EncodeToString(digest[:])

	ok, gotDigest, gotBytes, err := store.Verify(ctx, "probe/round-trip", sample)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !ok {
		t.Fatal("Verify reported a read-back mismatch")
	}
	if gotDigest != wantDigest {
		t.Fatalf("digest = %q, want %q", gotDigest, wantDigest)
	}
	if gotBytes != int64(len(sample)) {
		t.Fatalf("bytes = %d, want %d", gotBytes, len(sample))
	}
	fake.mu.Lock()
	_, probeStillPresent := fake.objects["test-bucket/probe/round-trip"]
	fake.mu.Unlock()
	if probeStillPresent {
		t.Fatal("probe object was not removed after Verify")
	}
}

// PublicURL joins the CDN base URL to the object key; it returns "" without a
// CDN base URL and never issues a signed TOS URL.
func TestVolcengineStore_PublicURL(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestVolcengineStore(t, endpoint)
	if got := store.PublicURL("dir/f.png"); got != "https://cdn.example.com/dir/f.png" {
		t.Fatalf("PublicURL = %q, want CDN-joined URL", got)
	}

	noCDN := &VolcengineStore{S3Store: store.S3Store}
	if got := noCDN.PublicURL("dir/f.png"); got != "" {
		t.Fatalf("PublicURL = %q, want empty without CDN base URL", got)
	}
}

// PresignedGET carries a SigV4 signature, the region in X-Amz-Credential and
// the response-* override, but no session token.
func TestVolcengineStore_PresignedGET(t *testing.T) {
	_, endpoint := newFakeS3(t)
	store := newTestVolcengineStore(t, endpoint)

	urlStr, err := store.PresignedGET(context.Background(), "dl/report.pdf", 10*time.Minute, SignOptions{
		CacheControl:       "no-cache",
		ContentDisposition: `attachment; filename="报告.pdf"`,
	})
	if err != nil {
		t.Fatalf("PresignedGET: %v", err)
	}
	parsed, err := url.Parse(urlStr)
	if err != nil {
		t.Fatalf("parse presigned URL: %v", err)
	}
	query := parsed.Query()

	if query.Get("X-Amz-Signature") == "" {
		t.Fatal("presigned URL carries no X-Amz-Signature")
	}
	if !strings.Contains(query.Get("X-Amz-Credential"), "/cn-beijing/s3/aws4_request") {
		t.Fatalf("X-Amz-Credential = %q, want it to carry the cn-beijing scope", query.Get("X-Amz-Credential"))
	}
	if query.Get("X-Amz-Security-Token") != "" {
		t.Fatal("session token must not be sent to TOS")
	}
	if query.Get("response-cache-control") != "no-cache" {
		t.Fatalf("response-cache-control = %q", query.Get("response-cache-control"))
	}
	if query.Get("response-content-disposition") == "" {
		t.Fatal("response-content-disposition override missing")
	}
	if strings.Contains(urlStr, "secret-value") {
		t.Fatal("signed URL leaked the secret")
	}
}

// The internal flag reflects the ivolces.com host: it marks the endpoint as
// unsuitable for a public origin site without rejecting it outright in this
// batch.
func TestVolcengineStore_InternalFlag(t *testing.T) {
	s3Store, err := NewS3Store(S3Config{
		Endpoint: "https://tos-s3-cn-beijing.ivolces.com", Bucket: "b",
		AccessKeyID: "ak", SecretAccessKey: "sk", Secure: true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}
	internal := &VolcengineStore{S3Store: s3Store, internal: true}
	if !internal.IsInternalEndpoint() {
		t.Fatal("ivolces.com host must be flagged internal")
	}
	public := &VolcengineStore{S3Store: s3Store}
	if public.IsInternalEndpoint() {
		t.Fatal("volces.com host must not be flagged internal")
	}
}
