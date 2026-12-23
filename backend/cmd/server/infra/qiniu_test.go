package infra

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// fakeQiniuUp is an in-process Kodo FormUploader endpoint for the upload tests.
// It records the last multipart form so the token, key, MIME type and file
// bytes can be asserted without a real bucket.
type fakeQiniuUp struct {
	mu          sync.Mutex
	objects     map[string][]byte
	lastFields  map[string]string
	forceStatus int
}

func newFakeQiniuUp() *fakeQiniuUp {
	return &fakeQiniuUp{objects: map[string][]byte{}, lastFields: map[string]string{}}
}

func (f *fakeQiniuUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	mediaType := r.Header.Get("Content-Type")
	if !strings.HasPrefix(mediaType, "multipart/form-data") {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	reader := multipart.NewReader(r.Body, strings.TrimPrefix(mediaType, "multipart/form-data; boundary="))
	form := map[string]string{}
	var fileKey string
	var fileBytes []byte
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data, _ := io.ReadAll(part)
		if part.FileName() != "" {
			fileKey = part.FormName()
			fileBytes = data
		} else {
			form[part.FormName()] = string(data)
		}
	}
	f.mu.Lock()
	f.lastFields = form
	if fileKey == "file" {
		f.objects[form["key"]] = fileBytes
	}
	status := f.forceStatus
	f.mu.Unlock()

	if status != 0 {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"code":401,"error":"bad token"}`)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{"hash":"fake-hash","key":"`+form["key"]+`"}`)
}

// newTestQiniuStore builds a store from the given block; the S3-compatible
// client is left at the derived Kodo S3 host. Tests that exercise the S3 read
// path swap store.client for an in-process fake below.
func newTestQiniuStore(t *testing.T, cfg QiniuConfig) *QiniuStore {
	t.Helper()
	store, err := NewQiniuStore(cfg)
	if err != nil {
		t.Fatalf("NewQiniuStore: %v", err)
	}
	return store
}

func testQiniuBaseConfig() QiniuConfig {
	return QiniuConfig{
		Region:          "z0",
		Bucket:          "btest",
		AccessKeyID:     "ak-test",
		SecretAccessKey: "sk-test",
	}
}

// decodeQiniuToken splits an upload token into access key, urlsafe base64
// HMAC-SHA1 sign and the encoded PutPolicy.
func decodeQiniuToken(t *testing.T, token string) (ak, sign, encodedPolicy string) {
	t.Helper()
	parts := strings.Split(token, ":")
	if len(parts) != 3 {
		t.Fatalf("token = %q, want AK:sign:policy", token)
	}
	return parts[0], parts[1], parts[2]
}

// TestQiniuUploadTokenMatchesVector verifies the upload-token structure against
// an independently recomputed HMAC-SHA1 vector: token = AK:sign:encodedPolicy,
// sign = urlsafeBase64(HMAC-SHA1(SK, encodedPolicy)), policy = scope + deadline.
func TestQiniuUploadTokenMatchesVector(t *testing.T) {
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	deadline := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	token, err := store.uploadToken("users/u-1/img.png", deadline)
	if err != nil {
		t.Fatal(err)
	}
	ak, sign, encodedPolicy := decodeQiniuToken(t, token)
	if ak != "ak-test" {
		t.Fatalf("token AK = %q", ak)
	}

	policyJSON, err := base64.URLEncoding.DecodeString(encodedPolicy)
	if err != nil {
		t.Fatalf("decode policy: %v", err)
	}
	var policy qiniuPutPolicy
	if err := json.Unmarshal(policyJSON, &policy); err != nil {
		t.Fatalf("unmarshal policy: %v", err)
	}
	if policy.Scope != "btest:users/u-1/img.png" {
		t.Fatalf("policy scope = %q", policy.Scope)
	}
	if policy.Deadline != deadline.Unix() {
		t.Fatalf("policy deadline = %d, want %d", policy.Deadline, deadline.Unix())
	}

	mac := hmac.New(sha1.New, []byte("sk-test"))
	_, _ = mac.Write([]byte(encodedPolicy))
	wantSign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	if sign != wantSign {
		t.Fatalf("token sign = %q, want %q", sign, wantSign)
	}
}

// TestQiniuPutFormFields posts one object to the in-process upload endpoint and
// asserts the multipart form carries the token, key, MIME type and file bytes.
func TestQiniuPutFormFields(t *testing.T) {
	up := newFakeQiniuUp()
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)

	cfg := testQiniuBaseConfig()
	cfg.Endpoint = srv.URL
	store := newTestQiniuStore(t, cfg)

	sample := []byte("hello qiniu")
	if err := store.Put(context.Background(), "users/u-1/img.png", sample); err != nil {
		t.Fatalf("Put: %v", err)
	}

	up.mu.Lock()
	defer up.mu.Unlock()
	if up.lastFields["key"] != "users/u-1/img.png" {
		t.Fatalf("form key = %q", up.lastFields["key"])
	}
	if up.lastFields["mimeType"] != "application/octet-stream" {
		t.Fatalf("form mimeType = %q", up.lastFields["mimeType"])
	}
	if up.lastFields["token"] == "" {
		t.Fatal("form token is empty")
	}
	if !bytes.Equal(up.objects["users/u-1/img.png"], sample) {
		t.Fatalf("stored bytes = %q", up.objects["users/u-1/img.png"])
	}

	// The recorded token must decode to a policy scoped to bucket:key.
	_, _, encodedPolicy := decodeQiniuToken(t, up.lastFields["token"])
	policyJSON, _ := base64.URLEncoding.DecodeString(encodedPolicy)
	var policy qiniuPutPolicy
	if err := json.Unmarshal(policyJSON, &policy); err != nil {
		t.Fatalf("unmarshal policy: %v", err)
	}
	if policy.Scope != "btest:users/u-1/img.png" {
		t.Fatalf("policy scope = %q", policy.Scope)
	}
}

// TestQiniuPrivateURLv2SignatureVector signs one Kodo private-domain URL and
// recomputes the HMAC-SHA1 vector independently: token = AK:urlsafeBase64(HMAC-
// SHA1(SK, base/key?e=<deadline>)).
func TestQiniuPrivateURLv2SignatureVector(t *testing.T) {
	cfg := testQiniuBaseConfig()
	cfg.CDNBaseURL = "https://media.example.com"
	store := newTestQiniuStore(t, cfg)

	deadline := time.Now().Add(time.Hour).Unix()
	private := store.makePrivateURLv2("users/u-1/a b.png", deadline)

	parsed, err := url.Parse(private)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	if query.Get("e") != strconv.FormatInt(deadline, 10) {
		t.Fatalf("e = %q", query.Get("e"))
	}
	token := query.Get("token")
	parts := strings.SplitN(token, ":", 2)
	if len(parts) != 2 || parts[0] != "ak-test" {
		t.Fatalf("token = %q", token)
	}

	signSource := "https://media.example.com/users/u-1/a b.png?e=" + strconv.FormatInt(deadline, 10)
	mac := hmac.New(sha1.New, []byte("sk-test"))
	_, _ = mac.Write([]byte(signSource))
	wantSign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	if parts[1] != wantSign {
		t.Fatalf("private sign = %q, want %q", parts[1], wantSign)
	}
	if strings.Contains(private, "sk-test") {
		t.Fatal("private URL leaked the secret key")
	}
}

// TestQiniuPrivateURLFallsBackToS3 presigned URL when no private domain is
// bound: PrivateURL returns the S3-compatible SigV4 URL rather than a private
// v2 signed URL.
func TestQiniuPrivateURLFallsBackToS3(t *testing.T) {
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	private, err := store.PrivateURL(context.Background(), "users/u-1/img.png", time.Hour, SignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(private)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "btest.s3.cn-east-1.qiniucs.com" {
		t.Fatalf("private URL host = %q", parsed.Host)
	}
	if parsed.Query().Get("token") != "" {
		t.Fatal("fallback URL must not carry a Kodo private token")
	}
}

// TestQiniuS3PresignedURL builds the S3-compatible SigV4 presigned GET URL and
// asserts the Kodo S3 host and the SigV4 query parameters.
func TestQiniuS3PresignedURL(t *testing.T) {
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	signed, err := store.PresignedGET(context.Background(), "users/u-1/img.png", time.Hour, SignOptions{
		CacheControl:       "private, max-age=3600, immutable",
		ContentDisposition: `attachment; filename="clip.mp4"`,
	})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "btest.s3.cn-east-1.qiniucs.com" {
		t.Fatalf("presigned host = %q", parsed.Host)
	}
	query := parsed.Query()
	if query.Get("X-Amz-Credential") == "" || !strings.HasPrefix(query.Get("X-Amz-Credential"), "ak-test/") {
		t.Fatalf("X-Amz-Credential = %q", query.Get("X-Amz-Credential"))
	}
	if query.Get("X-Amz-Date") == "" || query.Get("X-Amz-Signature") == "" {
		t.Fatalf("SigV4 window/signature missing: %q", signed)
	}
	if query.Get("X-Amz-Expires") != "3600" {
		t.Fatalf("X-Amz-Expires = %q", query.Get("X-Amz-Expires"))
	}
	if query.Get("response-cache-control") != "private, max-age=3600, immutable" {
		t.Fatalf("response-cache-control = %q", query.Get("response-cache-control"))
	}
	if query.Get("response-content-disposition") != `attachment; filename="clip.mp4"` {
		t.Fatalf("response-content-disposition = %q", query.Get("response-content-disposition"))
	}
}

// TestQiniuRegionMapping folds every accepted zone label to its canonical SDK
// Zone key and S3 region; illegal labels are rejected by both helpers and by
// the constructor.
func TestQiniuRegionMapping(t *testing.T) {
	cases := []struct {
		input    string
		zoneKey  string
		s3Region string
	}{
		{"z0", "z0", "cn-east-1"},
		{"cn-east-1", "z0", "cn-east-1"},
		{"z1", "z1", "cn-north-1"},
		{"cn-north-1", "z1", "cn-north-1"},
		{"z2", "z2", "cn-south-1"},
		{"cn-south-1", "z2", "cn-south-1"},
		{"na0", "na0", "us-north-1"},
		{"us-north-1", "na0", "us-north-1"},
		{"as0", "as0", "ap-southeast-1"},
		{"ap-southeast-1", "as0", "ap-southeast-1"},
		{"cn-east-2", "cn-east-2", "cn-east-2"},
		{"zhejiang2", "cn-east-2", "cn-east-2"},
	}
	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			if got := QiniuZoneKey(tc.input); got != tc.zoneKey {
				t.Fatalf("QiniuZoneKey(%q) = %q, want %q", tc.input, got, tc.zoneKey)
			}
			if got := QiniuS3Region(tc.input, ""); got != tc.s3Region {
				t.Fatalf("QiniuS3Region(%q) = %q, want %q", tc.input, got, tc.s3Region)
			}
			if !QiniuRegionValid(tc.input) {
				t.Fatalf("QiniuRegionValid(%q) = false", tc.input)
			}
		})
	}

	for _, illegal := range []string{"", "xx", "us-east-1", "mars-1"} {
		if QiniuRegionValid(illegal) {
			t.Fatalf("QiniuRegionValid(%q) = true, want false", illegal)
		}
		if QiniuZoneKey(illegal) != "" || QiniuS3Region(illegal, "") != "" {
			t.Fatalf("illegal region %q must map to empty zone/region", illegal)
		}
	}

	// Endpoint-derived fallback: a blank region scans the endpoint host for a
	// zone candidate, mirroring the old repo.
	if got := QiniuS3Region("", "https://up-z1.qiniup.com"); got != "cn-north-1" {
		t.Fatalf("endpoint-derived region = %q, want cn-north-1", got)
	}

	cfg := testQiniuBaseConfig()
	cfg.Region = "mars-1"
	if _, err := NewQiniuStore(cfg); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

// TestQiniuMissingRequiredRejected covers the empty AK/SK/bucket/region guards:
// a half-configured block fails closed at construction, not on first IO.
func TestQiniuMissingRequiredRejected(t *testing.T) {
	cases := []struct {
		name string
		mut  func(*QiniuConfig)
	}{
		{"no access key", func(c *QiniuConfig) { c.AccessKeyID = "" }},
		{"no secret key", func(c *QiniuConfig) { c.SecretAccessKey = "" }},
		{"no bucket", func(c *QiniuConfig) { c.Bucket = "" }},
		{"no region", func(c *QiniuConfig) { c.Region = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testQiniuBaseConfig()
			tc.mut(&cfg)
			if _, err := NewQiniuStore(cfg); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("err = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

// TestQiniuEmptyKeyRejected rejects empty/blank object keys on Put.
func TestQiniuEmptyKeyRejected(t *testing.T) {
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	for _, key := range []string{"", "   "} {
		if err := store.Put(context.Background(), key, []byte("x")); !errors.Is(err, ErrInvalidObjectKey) {
			t.Fatalf("Put(%q) err = %v, want ErrInvalidObjectKey", key, err)
		}
	}
}

// fakeQiniuS3 is an in-process S3-compatible endpoint for the read/delete
// round-trip tests. It stores objects by request path and honors Range GETs.
type fakeQiniuS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	del404  bool
}

func newFakeQiniuS3() *fakeQiniuS3 {
	return &fakeQiniuS3{objects: map[string][]byte{}}
}

func (f *fakeQiniuS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Method {
	case http.MethodGet:
		data, ok := f.objects[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<?xml version="1.0"?><Error><Code>NoSuchKey</Code></Error>`)
			return
		}
		w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
		if rng := r.Header.Get("Range"); rng != "" {
			start, end, ok := parseRange(rng, len(data))
			if !ok {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				return
			}
			w.Header().Set("Content-Range", formatContentRange(start, end, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[start : end+1])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	case http.MethodDelete:
		if f.del404 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":612,"error":"no such object"}`)
			return
		}
		delete(f.objects, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}
}

func formatContentRange(start, end, size int) string {
	return "bytes " + strconv.Itoa(start) + "-" + strconv.Itoa(end) + "/" + strconv.Itoa(size)
}

// attachFakeS3 swaps the store's S3-compatible client for an in-process fake so
// the read/delete paths run without public network access.
func attachFakeS3(t *testing.T, store *QiniuStore, fake *fakeQiniuS3) {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(strings.TrimPrefix(srv.URL, "http://"), "https://")
	client, err := minio.New(host, &minio.Options{
		Creds:        credentials.NewStaticV4(store.ak, store.sk, ""),
		Secure:       false,
		Region:       store.s3Region,
		BucketLookup: minio.BucketLookupPath,
	})
	if err != nil {
		t.Fatalf("fake S3 client: %v", err)
	}
	store.client = client
}

// TestQiniuReadAndRangeRoundTrip seeds the in-process S3 fake, reads the whole
// object and a leading Range slice through the store.
func TestQiniuReadAndRangeRoundTrip(t *testing.T) {
	fake := newFakeQiniuS3()
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	attachFakeS3(t, store, fake)

	sample := []byte("0123456789")
	fake.mu.Lock()
	fake.objects["/btest/users/u-1/img.png"] = sample
	fake.mu.Unlock()

	readBack, err := store.Read(context.Background(), "users/u-1/img.png")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !bytes.Equal(readBack, sample) {
		t.Fatalf("Read = %q", readBack)
	}

	head, err := store.ReadHead(context.Background(), "users/u-1/img.png", 4)
	if err != nil {
		t.Fatalf("ReadHead: %v", err)
	}
	if !bytes.Equal(head, sample[:4]) {
		t.Fatalf("ReadHead = %q, want %q", head, sample[:4])
	}
}

// TestQiniuDeleteIdempotent treats a missing object as a successful delete. A
// 404 whose body reports "no such" / "not found" must not surface as an error;
// a real failure must still surface.
func TestQiniuDeleteIdempotent(t *testing.T) {
	fake := newFakeQiniuS3()
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	attachFakeS3(t, store, fake)

	fake.del404 = true
	if err := store.Delete(context.Background(), "users/u-1/missing.png"); err != nil {
		t.Fatalf("Delete missing object: %v, want nil", err)
	}

	fake.del404 = false
	fake.mu.Lock()
	fake.objects["/btest/users/u-1/img.png"] = []byte("data")
	fake.mu.Unlock()
	if err := store.Delete(context.Background(), "users/u-1/img.png"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}

// TestQiniuPublicURL joins the optional CDN base URL to the object key, and
// returns "" when no CDN base URL is configured.
func TestQiniuPublicURL(t *testing.T) {
	store := newTestQiniuStore(t, testQiniuBaseConfig())
	if got := store.PublicURL("users/u-1/img.png"); got != "" {
		t.Fatalf("PublicURL = %q, want empty", got)
	}

	cfg := testQiniuBaseConfig()
	cfg.CDNBaseURL = "https://cdn.example.com/"
	store = newTestQiniuStore(t, cfg)
	if got := store.PublicURL("users/u-1/img.png"); got != "https://cdn.example.com/users/u-1/img.png" {
		t.Fatalf("PublicURL = %q", got)
	}
}
