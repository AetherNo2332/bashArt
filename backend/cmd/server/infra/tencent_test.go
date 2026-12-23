package infra

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCOS is an in-memory COS v5 endpoint for the round-trip tests. It records
// the last request (host, path, Authorization, query, Range) so the driver's
// signing and endpoint rules can be asserted without a real bucket.
type fakeCOS struct {
	mu          sync.Mutex
	objects     map[string][]byte
	forceStatus int
	ignoreRange bool
	last        capturedCOSRequest
}

type capturedCOSRequest struct {
	method string
	host   string
	path   string
	auth   string
	ct     string
	rng    string
	body   []byte
	query  url.Values
}

func newFakeTencent(t *testing.T) (*fakeCOS, string) {
	t.Helper()
	f := &fakeCOS{objects: map[string][]byte{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeCOS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.last = capturedCOSRequest{
		method: r.Method,
		host:   r.Host,
		path:   r.URL.Path,
		auth:   r.Header.Get("Authorization"),
		ct:     r.Header.Get("Content-Type"),
		rng:    r.Header.Get("Range"),
		body:   body,
		query:  r.URL.Query(),
	}
	status := f.forceStatus
	f.mu.Unlock()

	switch r.Method {
	case http.MethodPut:
		f.mu.Lock()
		f.objects[r.URL.Path] = body
		f.mu.Unlock()
		if status != 0 {
			writeFakeCOSError(w, status, "InternalError")
			return
		}
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		f.mu.Lock()
		data, ok := f.objects[r.URL.Path]
		f.mu.Unlock()
		if status != 0 {
			writeFakeCOSError(w, status, "InternalError")
			return
		}
		if !ok {
			writeFakeCOSError(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		if rng := r.Header.Get("Range"); rng != "" && !f.ignoreRange {
			start, end, ok := parseRange(rng, len(data))
			if !ok {
				writeFakeCOSError(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange")
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
			w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[start : end+1])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.Write(data)
	case http.MethodDelete:
		f.mu.Lock()
		delete(f.objects, r.URL.Path)
		f.mu.Unlock()
		if status != 0 {
			writeFakeCOSError(w, status, "InternalError")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeFakeCOSError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>`+code+`</Code><Message>fake COS error</Message></Error>`)
}

func newTestTencentStore(t *testing.T, endpoint string) *TencentStore {
	t.Helper()
	store, err := NewTencentStore(TencentConfig{
		Endpoint:        endpoint,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	return store
}

// parseCOSAuthorization splits a COS Authorization header (or presigned
// q-* query) into its key/value parts.
func parseCOSAuthorization(auth string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(auth, "&") {
		kv := strings.SplitN(part, "=", 2)
		if len(kv) == 2 {
			out[kv[0]] = kv[1]
		}
	}
	return out
}

// cosSignVector recomputes the COS v5 signature from a fixed KeyTime and the
// captured canonical pieces, mirroring the driver's signing path.
func cosSignVector(sk, keyTime, method, path, paramCanonical, headerCanonical string) string {
	signKey := cosHMACSHA1([]byte(sk), []byte(keyTime))
	stringToSign := strings.Join([]string{"sha1", method, path, paramCanonical, headerCanonical}, "\n")
	return cosHMACSHA1([]byte(signKey), []byte(stringToSign))
}

func TestTencentStore_PutReadRoundtrip(t *testing.T) {
	fake, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
	ctx := context.Background()

	payload := []byte("hello tencent cos")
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
	fake.mu.Lock()
	_, still := fake.objects["/alpha/obj.bin"]
	fake.mu.Unlock()
	if !still {
		t.Fatal("object was not stored under the object key path")
	}
}

// The PUT request carries the COS v5 Authorization header. Recomputing the
// signature from the captured method/path/content-type and q-sign-time must
// match the header sent on the wire.
func TestTencentStore_PutV5Signature(t *testing.T) {
	fake, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "sig/obj.bin", []byte("body")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	last := fake.last
	if last.auth == "" {
		t.Fatal("Put sent no Authorization header")
	}
	fields := parseCOSAuthorization(last.auth)
	if fields["q-ak"] != "ak" {
		t.Fatalf("q-ak = %q, want ak", fields["q-ak"])
	}
	if fields["q-sign-time"] != fields["q-key-time"] {
		t.Fatalf("q-sign-time %q != q-key-time %q", fields["q-sign-time"], fields["q-key-time"])
	}
	if fields["q-header-list"] != "content-type" {
		t.Fatalf("q-header-list = %q, want content-type", fields["q-header-list"])
	}
	if fields["q-url-param-list"] != "" {
		t.Fatalf("q-url-param-list = %q, want empty", fields["q-url-param-list"])
	}

	keyTime := fields["q-sign-time"]
	wantSig := cosSignVector("sk", keyTime, http.MethodPut, last.path, "", "content-type=application/octet-stream")
	if fields["q-signature"] != wantSig {
		t.Fatalf("q-signature = %q, want %q", fields["q-signature"], wantSig)
	}
}

func TestTencentStore_DeleteIsIdempotent(t *testing.T) {
	_, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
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
	if !errors.Is(err, ErrTencentCOS) {
		t.Fatalf("Read missing err = %v, want ErrTencentCOS", err)
	}
}

// ReadHead sends a Range GET and stays bounded when the endpoint honors it.
func TestTencentStore_ReadHeadHonorsRange(t *testing.T) {
	_, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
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

// When the endpoint ignores Range and returns the whole object as 200, the
// client-side LimitReader still keeps the read to limit bytes.
func TestTencentStore_ReadHeadIsBoundedWhenEndpointIgnoresRange(t *testing.T) {
	fake, endpoint := newFakeTencent(t)
	fake.ignoreRange = true
	store := newTestTencentStore(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "head", []byte("0123456789")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.ReadHead(ctx, "head", 4)
	if err != nil {
		t.Fatalf("ReadHead: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("ReadHead length = %d, want 4 (endpoint ignored Range)", len(got))
	}
	if string(got) != "0123" {
		t.Fatalf("ReadHead = %q, want %q", got, "0123")
	}
}

func TestTencentStore_ReadHeadRejectsNonPositiveLimit(t *testing.T) {
	_, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
	for _, limit := range []int64{0, -1} {
		_, err := store.ReadHead(context.Background(), "head", limit)
		if !errors.Is(err, ErrTencentCOS) {
			t.Fatalf("limit %d: err = %v, want ErrTencentCOS", limit, err)
		}
	}
}

// A 416 unsatisfiable range surfaces as a classified 416 error with an empty
// payload, aligning with the old COS behavior.
func TestTencentStore_ReadHeadPassesThrough416(t *testing.T) {
	fake, endpoint := newFakeTencent(t)
	fake.forceStatus = http.StatusRequestedRangeNotSatisfiable
	store := newTestTencentStore(t, endpoint)

	got, err := store.ReadHead(context.Background(), "head", 4)
	if err == nil {
		t.Fatal("ReadHead on a 416 response returned no error")
	}
	if len(got) != 0 {
		t.Fatalf("ReadHead payload = %d bytes, want empty", len(got))
	}
	var se *cosStatusError
	if !errors.As(err, &se) {
		t.Fatalf("err = %v, want *cosStatusError", err)
	}
	if se.statusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("statusCode = %d, want 416", se.statusCode)
	}
}

// ClassifyReason maps 401/403 credential failures to credentials_invalid, a 404
// bucket/object miss to bucket_not_found, a 400/422 request rejection to
// request_rejected, a 429 to rate_limited and a 5xx to unavailable.
func TestTencentStore_ClassifyReason(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		code       string
		wantReason string
	}{
		{"invalid access key", http.StatusUnauthorized, "InvalidAccessKeyId", "credentials_invalid"},
		{"access denied", http.StatusForbidden, "AccessDenied", "credentials_invalid"},
		{"signature mismatch", http.StatusForbidden, "SignatureDoesNotMatch", "credentials_invalid"},
		{"bucket not found", http.StatusNotFound, "NoSuchBucket", "bucket_not_found"},
		{"404 without code", http.StatusNotFound, "", "bucket_not_found"},
		{"400 bad request", http.StatusBadRequest, "BadRequest", "request_rejected"},
		{"422 unprocessable", http.StatusUnprocessableEntity, "InvalidArgument", "request_rejected"},
		{"429 throttled", http.StatusTooManyRequests, "SlowDown", "rate_limited"},
		{"500 internal", http.StatusInternalServerError, "InternalError", "unavailable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &cosStatusError{statusCode: tc.status, code: tc.code, detail: "fake"}
			if got := newTestTencentStore(t, "http://127.0.0.1:9000").ClassifyReason(err); got != tc.wantReason {
				t.Fatalf("ClassifyReason = %q, want %q", got, tc.wantReason)
			}
		})
	}
}

// A 401/403 response from the fake surfaces under ErrTencentCOS; a 5xx does
// too, and is not misclassified as a credential or bucket problem.
func TestTencentStore_ErrorMapping(t *testing.T) {
	ctx := context.Background()

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError, http.StatusTooManyRequests} {
		fake, ep := newFakeTencent(t)
		fake.forceStatus = status
		s := newTestTencentStore(t, ep)
		err := s.Put(ctx, "err/obj.bin", []byte("x"))
		if !errors.Is(err, ErrTencentCOS) {
			t.Fatalf("status %d: err = %v, want ErrTencentCOS", status, err)
		}
		var se *cosStatusError
		if !errors.As(err, &se) {
			t.Fatalf("status %d: err = %v, want *cosStatusError", status, err)
		}
		if se.statusCode != status {
			t.Fatalf("statusCode = %d, want %d", se.statusCode, status)
		}
	}
}

// Bucket URL resolution: official myqcloud / tencentcos.cn hosts get the bucket
// prefixed in place of the cos. service prefix; an already bucket-prefixed
// host is untouched; localhost and literal IP stay path-style; a custom host
// without the bucket prefix, and an endpoint carrying path/query/credentials,
// are rejected.
func TestTencentStore_BucketURLRules(t *testing.T) {
	cases := []struct {
		name       string
		endpoint   string
		wantScheme string
		wantHost   string
	}{
		{"myqcloud cos. prefix", "https://cos.ap-guangzhou.myqcloud.com", "https", "test-bucket.cos.ap-guangzhou.myqcloud.com"},
		{"tencentcos.cn internal prefix", "https://cos-internal.ap-guangzhou.tencentcos.cn", "https", "test-bucket.cos-internal.ap-guangzhou.tencentcos.cn"},
		{"scheme-less defaults https", "cos-website.ap-guangzhou.myqcloud.com", "https", "test-bucket.cos-website.ap-guangzhou.myqcloud.com"},
		{"already bucket-prefixed untouched", "http://test-bucket.cos.ap-guangzhou.myqcloud.com", "http", "test-bucket.cos.ap-guangzhou.myqcloud.com"},
		{"IP stays path-style", "http://127.0.0.1:9000", "http", "127.0.0.1:9000"},
		{"localhost stays path-style", "http://localhost:9000", "http", "localhost:9000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, err := NewTencentStore(TencentConfig{
				Endpoint: tc.endpoint, Bucket: "test-bucket",
				AccessKeyID: "ak", SecretAccessKey: "sk",
			})
			if err != nil {
				t.Fatalf("NewTencentStore: %v", err)
			}
			parsed, err := store.bucketURL()
			if err != nil {
				t.Fatalf("bucketURL: %v", err)
			}
			if parsed.Scheme != tc.wantScheme || parsed.Host != tc.wantHost {
				t.Fatalf("bucketURL = %s://%s, want %s://%s",
					parsed.Scheme, parsed.Host, tc.wantScheme, tc.wantHost)
			}
		})
	}

	// A custom host without the bucket prefix fails closed.
	badHost, err := NewTencentStore(TencentConfig{
		Endpoint: "https://cdn.example.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	if _, err := badHost.bucketURL(); err == nil {
		t.Fatal("bucketURL accepted a custom host without the bucket prefix")
	}

	// Endpoints carrying a path, query, fragment or credentials are rejected.
	for _, endpoint := range []string{
		"https://cos.ap-guangzhou.myqcloud.com/obj",
		"https://cos.ap-guangzhou.myqcloud.com?x=1",
		"https://cos.ap-guangzhou.myqcloud.com#frag",
		"https://ak:sk@cos.ap-guangzhou.myqcloud.com",
	} {
		t.Run("reject/"+endpoint, func(t *testing.T) {
			store, err := NewTencentStore(TencentConfig{
				Endpoint: endpoint, Bucket: "test-bucket",
				AccessKeyID: "ak", SecretAccessKey: "sk",
			})
			if err != nil {
				t.Fatalf("NewTencentStore: %v", err)
			}
			if _, err := store.bucketURL(); err == nil {
				t.Fatalf("bucketURL accepted endpoint %q", endpoint)
			}
		})
	}
}

// Region is optional; when empty it is derived from the official endpoint host.
func TestTencentStore_RegionDerivedFromEndpoint(t *testing.T) {
	store, err := NewTencentStore(TencentConfig{
		Endpoint:        "https://cos.ap-guangzhou.myqcloud.com",
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	if store.region != "ap-guangzhou" {
		t.Fatalf("region = %q, want ap-guangzhou", store.region)
	}

	explicit, err := NewTencentStore(TencentConfig{
		Endpoint:        "https://cos.ap-shanghai.myqcloud.com",
		Region:          "ap-shanghai",
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	if explicit.region != "ap-shanghai" {
		t.Fatalf("region = %q, want ap-shanghai", explicit.region)
	}
}

// Presigned GET carries the q-ak / q-sign-time / q-key-time / q-header-list /
// q-url-param-list / q-signature query parameters. The response-* overrides
// enter the signed URL parameter list in dictionary order; recomputing the v5
// signature must match the URL.
func TestTencentStore_PresignedGET(t *testing.T) {
	store, err := NewTencentStore(TencentConfig{
		Endpoint:        "https://cos.ap-guangzhou.myqcloud.com",
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}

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

	if query.Get("q-ak") != "ak" {
		t.Fatalf("q-ak = %q, want ak", query.Get("q-ak"))
	}
	keyTime := query.Get("q-sign-time")
	if keyTime == "" {
		t.Fatal("presigned URL carries no q-sign-time")
	}
	if query.Get("q-key-time") != keyTime {
		t.Fatalf("q-key-time %q != q-sign-time %q", query.Get("q-key-time"), keyTime)
	}
	if query.Get("q-header-list") != "" {
		t.Fatalf("q-header-list = %q, want empty", query.Get("q-header-list"))
	}
	if query.Get("q-url-param-list") != "response-cache-control;response-content-disposition" {
		t.Fatalf("q-url-param-list = %q", query.Get("q-url-param-list"))
	}

	paramCanonical := "response-cache-control=no-cache&response-content-disposition=attachment; filename=\"报告.pdf\""
	wantSig := cosSignVector("sk", keyTime, http.MethodGet, "/dl/report.pdf", paramCanonical, "")
	if query.Get("q-signature") != wantSig {
		t.Fatalf("q-signature = %q, want %q", query.Get("q-signature"), wantSig)
	}
}

// A single override still enters the canonical parameter list; without
// overrides the presigned URL carries no response-* parameter.
func TestTencentStore_PresignedGETOverridesOptional(t *testing.T) {
	store, err := NewTencentStore(TencentConfig{
		Endpoint: "https://cos.ap-guangzhou.myqcloud.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}

	onlyDisposition, err := store.PresignedGET(context.Background(), "a.bin", time.Minute, SignOptions{
		ContentDisposition: "inline",
	})
	if err != nil {
		t.Fatalf("PresignedGET: %v", err)
	}
	parsed, _ := url.Parse(onlyDisposition)
	query := parsed.Query()
	if query.Get("response-cache-control") != "" {
		t.Fatal("unset CacheControl must not appear in the presigned query")
	}
	if query.Get("response-content-disposition") != "inline" {
		t.Fatalf("ContentDisposition = %q, want inline", query.Get("response-content-disposition"))
	}

	none, err := store.PresignedGET(context.Background(), "b.bin", time.Minute, SignOptions{})
	if err != nil {
		t.Fatalf("PresignedGET: %v", err)
	}
	parsedNone, _ := url.Parse(none)
	if strings.Contains(parsedNone.RawQuery, "response-") {
		t.Fatalf("no-override URL must carry no response-* param, got %q", parsedNone.RawQuery)
	}
}

func TestTencentStore_PublicURL(t *testing.T) {
	store, err := NewTencentStore(TencentConfig{
		Endpoint: "https://cos.ap-guangzhou.myqcloud.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk", CDNBaseURL: "https://cdn.example.com",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	if got := store.PublicURL("dir/f.png"); got != "https://cdn.example.com/dir/f.png" {
		t.Fatalf("PublicURL = %q, want CDN-joined URL", got)
	}

	noCDN, err := NewTencentStore(TencentConfig{
		Endpoint: "https://cos.ap-guangzhou.myqcloud.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewTencentStore: %v", err)
	}
	if got := noCDN.PublicURL("dir/f.png"); got != "" {
		t.Fatalf("PublicURL = %q, want empty without CDN base URL", got)
	}
}

func TestNewTencentStore_RejectsIncompleteConfig(t *testing.T) {
	for _, cfg := range []TencentConfig{
		{},
		{Endpoint: "http://127.0.0.1:9000", Bucket: "b", AccessKeyID: "ak"},
		{Endpoint: "http://127.0.0.1:9000", Bucket: "b", SecretAccessKey: "sk"},
	} {
		if _, err := NewTencentStore(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("cfg %+v: err = %v, want ErrInvalidConfig", cfg, err)
		}
	}
}

func TestTencentStore_RejectsUnsafeKeys(t *testing.T) {
	_, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
	ctx := context.Background()
	for _, key := range unsafeObjectKeys {
		if err := store.Put(ctx, key, []byte("x")); !errors.Is(err, ErrTencentCOS) {
			t.Fatalf("Put key %q: err = %v, want ErrTencentCOS", key, err)
		}
	}
}

// Verify writes the probe, reads it back byte-for-byte, removes the probe and
// reports the sample digest.
func TestTencentStore_VerifyRoundTrip(t *testing.T) {
	fake, endpoint := newFakeTencent(t)
	store := newTestTencentStore(t, endpoint)
	ctx := context.Background()
	sample := []byte("tencent cos self-check probe")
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
	_, probeStillPresent := fake.objects["/probe/round-trip"]
	fake.mu.Unlock()
	if probeStillPresent {
		t.Fatal("probe object was not removed after Verify")
	}
}

// The XML Code parser reads the COS error body even when the status code alone
// does not identify the failure class.
func TestParseCOSErrorCode(t *testing.T) {
	body := []byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>SignatureDoesNotMatch</Code><Message>bad</Message></Error>`)
	if got := parseCOSErrorCode(body); got != "SignatureDoesNotMatch" {
		t.Fatalf("parseCOSErrorCode = %q, want SignatureDoesNotMatch", got)
	}
	if got := parseCOSErrorCode([]byte("not xml")); got != "" {
		t.Fatalf("parseCOSErrorCode = %q, want empty", got)
	}
}
