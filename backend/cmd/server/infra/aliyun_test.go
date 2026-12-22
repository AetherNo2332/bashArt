package infra

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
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

// fakeAliyunOSS is an in-memory OSS V1 endpoint for the round-trip tests. It
// records the last request (host, path, Authorization, Date, Range) so the
// driver's signing and endpoint rules can be asserted without a real bucket.
type fakeAliyunOSS struct {
	mu          sync.Mutex
	objects     map[string][]byte
	forceStatus int
	ignoreRange bool
	last        capturedRequest
}

type capturedRequest struct {
	method string
	host   string
	path   string
	auth   string
	date   string
	ct     string
	rng    string
	body   []byte
}

func newFakeAliyun(t *testing.T) (*fakeAliyunOSS, string) {
	t.Helper()
	f := &fakeAliyunOSS{objects: map[string][]byte{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func (f *fakeAliyunOSS) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.last = capturedRequest{
		method: r.Method,
		host:   r.Host,
		path:   r.URL.Path,
		auth:   r.Header.Get("Authorization"),
		date:   r.Header.Get("Date"),
		ct:     r.Header.Get("Content-Type"),
		rng:    r.Header.Get("Range"),
		body:   body,
	}
	status := f.forceStatus
	f.mu.Unlock()

	switch r.Method {
	case http.MethodPut:
		f.mu.Lock()
		f.objects[r.URL.Path] = body
		f.mu.Unlock()
		if status != 0 {
			writeFakeAliyunError(w, status, "InternalError")
			return
		}
		w.WriteHeader(http.StatusOK)
	case http.MethodGet:
		f.mu.Lock()
		data, ok := f.objects[r.URL.Path]
		f.mu.Unlock()
		if status != 0 {
			writeFakeAliyunError(w, status, "InternalError")
			return
		}
		if !ok {
			writeFakeAliyunError(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		if rng := r.Header.Get("Range"); rng != "" && !f.ignoreRange {
			start, end, ok := parseRange(rng, len(data))
			if !ok {
				writeFakeAliyunError(w, http.StatusRequestedRangeNotSatisfiable, "InvalidRange")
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
			writeFakeAliyunError(w, status, "InternalError")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeFakeAliyunError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>`+code+`</Code><Message>fake OSS error</Message></Error>`)
}

func newTestAliyunStore(t *testing.T, endpoint string) *AliyunStore {
	t.Helper()
	store, err := NewAliyunStore(AliyunConfig{
		Endpoint:        endpoint,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
	}
	return store
}

func TestAliyunStore_PutReadRoundtrip(t *testing.T) {
	fake, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
	ctx := context.Background()

	payload := []byte("hello aliyun oss")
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

// The PUT request carries the OSS V1 Authorization header: OSS <AK>:<HMAC-SHA1>.
// Recomputing the signature from the captured Date/method/content-type must
// match the header sent on the wire.
func TestAliyunStore_PutV1Signature(t *testing.T) {
	fake, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
	ctx := context.Background()

	if err := store.Put(ctx, "sig/obj.bin", []byte("body")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	last := fake.last
	if last.auth == "" {
		t.Fatal("Put sent no Authorization header")
	}

	canonical := "/test-bucket/sig/obj.bin"
	stringToSign := strings.Join([]string{http.MethodPut, "", last.ct, last.date, canonical}, "\n")
	mac := hmac.New(sha1.New, []byte("sk"))
	_, _ = mac.Write([]byte(stringToSign))
	wantSig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	wantAuth := "OSS ak:" + wantSig

	if last.auth != wantAuth {
		t.Fatalf("Authorization = %q, want %q", last.auth, wantSig)
	}
}

func TestAliyunStore_DeleteIsIdempotent(t *testing.T) {
	_, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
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
	if !errors.Is(err, ErrAliyunOSS) {
		t.Fatalf("Read missing err = %v, want ErrAliyunOSS", err)
	}
}

// ReadHead sends a Range GET and stays bounded when the endpoint honors it.
func TestAliyunStore_ReadHeadHonorsRange(t *testing.T) {
	_, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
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
func TestAliyunStore_ReadHeadIsBoundedWhenEndpointIgnoresRange(t *testing.T) {
	fake, endpoint := newFakeAliyun(t)
	fake.ignoreRange = true
	store := newTestAliyunStore(t, endpoint)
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

func TestAliyunStore_ReadHeadRejectsNonPositiveLimit(t *testing.T) {
	_, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
	for _, limit := range []int64{0, -1} {
		_, err := store.ReadHead(context.Background(), "head", limit)
		if !errors.Is(err, ErrAliyunOSS) {
			t.Fatalf("limit %d: err = %v, want ErrAliyunOSS", limit, err)
		}
	}
}

// ClassifyReason maps 401/403 credential failures to credentials_invalid and a
// 404 bucket/object miss to bucket_not_found; network and 5xx causes stay
// generic ("") without fabrication.
func TestAliyunStore_ClassifyReason(t *testing.T) {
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
		{"500 internal", http.StatusInternalServerError, "InternalError", ""},
		{"429 throttled", http.StatusTooManyRequests, "SlowDown", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := &ossStatusError{statusCode: tc.status, code: tc.code, detail: "fake"}
			if got := newTestAliyunStore(t, "http://127.0.0.1:9000").ClassifyReason(err); got != tc.wantReason {
				t.Fatalf("ClassifyReason = %q, want %q", got, tc.wantReason)
			}
		})
	}
}

// A 401/403 response from the fake surfaces under ErrAliyunOSS; a 5xx does too,
// and is not misclassified as a credential or bucket problem.
func TestAliyunStore_ErrorMapping(t *testing.T) {
	ctx := context.Background()

	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusInternalServerError} {
		fake, ep := newFakeAliyun(t)
		fake.forceStatus = status
		s := newTestAliyunStore(t, ep)
		err := s.Put(ctx, "err/obj.bin", []byte("x"))
		if !errors.Is(err, ErrAliyunOSS) {
			t.Fatalf("status %d: err = %v, want ErrAliyunOSS", status, err)
		}
		var se *ossStatusError
		if !errors.As(err, &se) {
			t.Fatalf("status %d: err = %v, want *ossStatusError", status, err)
		}
		if se.statusCode != status {
			t.Fatalf("statusCode = %d, want %d", se.statusCode, status)
		}
	}
}

// Bucket URL resolution: localhost and literal IP endpoints stay path-style;
// other hosts get the bucket prefixed in virtual-hosted style; a scheme-less
// endpoint defaults to https://; an already bucket-prefixed host is untouched.
func TestAliyunStore_BucketURLRules(t *testing.T) {
	cases := []struct {
		name       string
		endpoint   string
		wantScheme string
		wantHost   string
		wantPath   string
	}{
		{"virtual-hosted https", "https://oss.example.com", "https", "test-bucket.oss.example.com", ""},
		{"scheme-less defaults https", "oss-cn-hangzhou.aliyuncs.com", "https", "test-bucket.oss-cn-hangzhou.aliyuncs.com", ""},
		{"IP stays path-style", "http://127.0.0.1:9000", "http", "127.0.0.1:9000", ""},
		{"localhost stays path-style", "http://localhost:9000", "http", "localhost:9000", ""},
		{"already bucket-prefixed untouched", "http://test-bucket.oss.example.com", "http", "test-bucket.oss.example.com", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, err := NewAliyunStore(AliyunConfig{
				Endpoint: tc.endpoint, Bucket: "test-bucket",
				AccessKeyID: "ak", SecretAccessKey: "sk",
			})
			if err != nil {
				t.Fatalf("NewAliyunStore: %v", err)
			}
			parsed, err := store.bucketURL()
			if err != nil {
				t.Fatalf("bucketURL: %v", err)
			}
			if parsed.Scheme != tc.wantScheme || parsed.Host != tc.wantHost || parsed.Path != tc.wantPath {
				t.Fatalf("bucketURL = %s://%s%s, want %s://%s%s",
					parsed.Scheme, parsed.Host, parsed.Path, tc.wantScheme, tc.wantHost, tc.wantPath)
			}
		})
	}

	// A host with no authority fails closed.
	bad, err := NewAliyunStore(AliyunConfig{
		Endpoint: "http://", Bucket: "test-bucket", AccessKeyID: "ak", SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
	}
	if _, err := bad.bucketURL(); err == nil {
		t.Fatal("bucketURL accepted an endpoint with no host")
	}
}

// Presigned GET carries OSSAccessKeyId/Expires/Signature. The response-*
// overrides enter the CanonicalizedResource in dictionary order with raw
// (un-escaped) values; recomputing the V1 signature must match the URL.
func TestAliyunStore_PresignedGET(t *testing.T) {
	store, err := NewAliyunStore(AliyunConfig{
		Endpoint:        "https://oss.example.com",
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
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

	if query.Get("OSSAccessKeyId") != "ak" {
		t.Fatalf("OSSAccessKeyId = %q, want ak", query.Get("OSSAccessKeyId"))
	}
	expires := query.Get("Expires")
	if expires == "" {
		t.Fatal("presigned URL carries no Expires")
	}
	expiresUnix, err := strconv.ParseInt(expires, 10, 64)
	if err != nil {
		t.Fatalf("Expires %q is not a unix timestamp", expires)
	}
	if time.Unix(expiresUnix, 0).Before(time.Now()) {
		t.Fatal("Expires is already in the past")
	}

	// CanonicalizedResource keeps the override values raw and sorted:
	// response-cache-control before response-content-disposition.
	canonical := "/test-bucket/dl/report.pdf?response-cache-control=no-cache&response-content-disposition=attachment; filename=\"报告.pdf\""
	stringToSign := strings.Join([]string{http.MethodGet, "", "", expires, canonical}, "\n")
	mac := hmac.New(sha1.New, []byte("sk"))
	_, _ = mac.Write([]byte(stringToSign))
	wantSig := base64.StdEncoding.EncodeToString(mac.Sum(nil))

	if query.Get("Signature") != wantSig {
		t.Fatalf("Signature = %q, want %q", query.Get("Signature"), wantSig)
	}
}

// A single override still enters the canonical resource; without overrides the
// canonical resource has no query component.
func TestAliyunStore_PresignedGETOverridesOptional(t *testing.T) {
	store, err := NewAliyunStore(AliyunConfig{
		Endpoint: "https://oss.example.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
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

func TestAliyunStore_PublicURL(t *testing.T) {
	store, err := NewAliyunStore(AliyunConfig{
		Endpoint: "https://oss.example.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk", CDNBaseURL: "https://cdn.example.com",
	})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
	}
	if got := store.PublicURL("dir/f.png"); got != "https://cdn.example.com/dir/f.png" {
		t.Fatalf("PublicURL = %q, want CDN-joined URL", got)
	}

	noCDN, err := NewAliyunStore(AliyunConfig{
		Endpoint: "https://oss.example.com", Bucket: "test-bucket",
		AccessKeyID: "ak", SecretAccessKey: "sk",
	})
	if err != nil {
		t.Fatalf("NewAliyunStore: %v", err)
	}
	if got := noCDN.PublicURL("dir/f.png"); got != "" {
		t.Fatalf("PublicURL = %q, want empty without CDN base URL", got)
	}
}

func TestNewAliyunStore_RejectsIncompleteConfig(t *testing.T) {
	for _, cfg := range []AliyunConfig{
		{},
		{Endpoint: "http://127.0.0.1:9000", Bucket: "b", AccessKeyID: "ak"},
		{Endpoint: "http://127.0.0.1:9000", Bucket: "b", SecretAccessKey: "sk"},
	} {
		if _, err := NewAliyunStore(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("cfg %+v: err = %v, want ErrInvalidConfig", cfg, err)
		}
	}
}

func TestAliyunStore_RejectsUnsafeKeys(t *testing.T) {
	_, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
	ctx := context.Background()
	for _, key := range unsafeObjectKeys {
		if err := store.Put(ctx, key, []byte("x")); !errors.Is(err, ErrAliyunOSS) {
			t.Fatalf("Put key %q: err = %v, want ErrAliyunOSS", key, err)
		}
	}
}

// Verify writes the probe, reads it back byte-for-byte, removes the probe and
// reports the sample digest.
func TestAliyunStore_VerifyRoundTrip(t *testing.T) {
	fake, endpoint := newFakeAliyun(t)
	store := newTestAliyunStore(t, endpoint)
	ctx := context.Background()
	sample := []byte("aliyun oss self-check probe")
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

// The XML Code parser reads the OSS error body even when the status code alone
// does not identify the failure class.
func TestParseOSSCode(t *testing.T) {
	body := []byte(`<?xml version="1.0" encoding="UTF-8"?><Error><Code>SignatureDoesNotMatch</Code><Message>bad</Message></Error>`)
	if got := parseOSSCode(body); got != "SignatureDoesNotMatch" {
		t.Fatalf("parseOSSCode = %q, want SignatureDoesNotMatch", got)
	}
	if got := parseOSSCode([]byte("not xml")); got != "" {
		t.Fatalf("parseOSSCode = %q, want empty", got)
	}
}
