package infra

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// plainReader is a non-seekable io.Reader: it deliberately has no Seek method,
// so putObject takes the bounded-read path instead of streaming the seeker
// straight through.
type plainReader struct {
	data []byte
	pos  int
}

func (r *plainReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func TestResolveS3Config_PresetDefaults(t *testing.T) {
	cases := []struct {
		name      string
		preset    string
		region    string
		endpoint  string
		wantRegion string
		wantEP    string
		wantStyle bool
	}{
		{"aws fills official endpoint and virtual-hosted", s3PresetAWS, "", "", "us-east-1", "https://s3.us-east-1.amazonaws.com", false},
		{"r2 keeps account-specific endpoint and virtual-hosted", s3PresetR2, "auto", "", "auto", "", false},
		{"b2 fills regional endpoint and virtual-hosted", s3PresetB2, "", "", "us-west-004", "https://s3.us-west-004.backblazeb2.com", false},
		{"rustfs defaults to path-style", s3PresetRustFS, "", "", "us-east-1", "http://127.0.0.1:9000", true},
		{"custom applies no preset endpoint", s3PresetCustom, "", "https://s3.example.com", DefaultS3Region, "https://s3.example.com", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := resolveS3Config(S3Config{
				Preset:    tc.preset,
				Region:    tc.region,
				Endpoint:  tc.endpoint,
				AccessKeyID: "ak",
				SecretAccessKey: "sk",
			})
			if err != nil {
				t.Fatalf("resolveS3Config: %v", err)
			}
			if got.Region != tc.wantRegion {
				t.Fatalf("Region = %q, want %q", got.Region, tc.wantRegion)
			}
			if got.Endpoint != tc.wantEP {
				t.Fatalf("Endpoint = %q, want %q", got.Endpoint, tc.wantEP)
			}
			if got.PathStyle != tc.wantStyle {
				t.Fatalf("PathStyle = %v, want %v", got.PathStyle, tc.wantStyle)
			}
		})
	}
}

func TestResolveS3Config_RejectsUnknownPreset(t *testing.T) {
	_, err := resolveS3Config(S3Config{Preset: "ftp", AccessKeyID: "ak", SecretAccessKey: "sk"})
	if !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("err = %v, want ErrInvalidConfig", err)
	}
}

func TestResolveS3Config_PathStyleDefaultAndOverride(t *testing.T) {
	t.Run("AWS official endpoint defaults to virtual-hosted", func(t *testing.T) {
		got, err := resolveS3Config(S3Config{Endpoint: "https://s3.us-east-1.amazonaws.com", AccessKeyID: "ak", SecretAccessKey: "sk"})
		if err != nil {
			t.Fatalf("resolveS3Config: %v", err)
		}
		if got.PathStyle {
			t.Fatal("PathStyle = true, want virtual-hosted for an AWS official endpoint")
		}
	})

	t.Run("non-AWS endpoint defaults to path-style", func(t *testing.T) {
		got, err := resolveS3Config(S3Config{Endpoint: "https://s3.example.com", AccessKeyID: "ak", SecretAccessKey: "sk"})
		if err != nil {
			t.Fatalf("resolveS3Config: %v", err)
		}
		if !got.PathStyle {
			t.Fatal("PathStyle = false, want path-style for a non-AWS endpoint")
		}
	})

	t.Run("explicit override wins over preset", func(t *testing.T) {
		got, err := resolveS3Config(S3Config{
			Preset:            s3PresetAWS,
			PathStyle:         true,
			PathStyleExplicit: true,
			AccessKeyID:       "ak",
			SecretAccessKey:   "sk",
		})
		if err != nil {
			t.Fatalf("resolveS3Config: %v", err)
		}
		if !got.PathStyle {
			t.Fatal("PathStyle = false, want explicit true override kept")
		}
	})

	t.Run("explicit virtual-hosted wins on a non-AWS endpoint", func(t *testing.T) {
		got, err := resolveS3Config(S3Config{
			Endpoint:          "https://s3.example.com",
			PathStyle:         false,
			PathStyleExplicit: true,
			AccessKeyID:       "ak",
			SecretAccessKey:   "sk",
		})
		if err != nil {
			t.Fatalf("resolveS3Config: %v", err)
		}
		if got.PathStyle {
			t.Fatal("PathStyle = true, want explicit false override kept")
		}
	})
}

func TestAllowedPrivateHTTPHost_Matrix(t *testing.T) {
	allowList := []string{"repo.internal", "*.svc"}
	allowed := []string{
		"localhost",
		"localhost:9000",
		"127.0.0.1",
		"::1",
		"10.20.30.40",
		"172.16.5.4",
		"172.31.9.8",
		"192.168.100.1",
		"repo.internal",
	}
	for _, host := range allowed {
		if !allowedPrivateHTTPHost(host, allowList) {
			t.Errorf("allowedPrivateHTTPHost(%q) = false, want true", host)
		}
	}

	denied := []string{
		"",
		"s3.example.com",
		"8.8.8.8",
		"169.254.1.1", // link-local metadata range, not a private upload host
		"repo.internal", // missing from the allow-list in this run
	}
	for _, host := range denied {
		if allowedPrivateHTTPHost(host, nil) {
			t.Errorf("allowedPrivateHTTPHost(%q) = true, want false", host)
		}
	}
}

func TestValidateS3EndpointLocation_HTTPWhitelistAndRootShape(t *testing.T) {
	allowed := []string{
		"http://localhost:9000",
		"http://127.0.0.1:9000",
		"http://[::1]:9000",
		"http://10.0.0.5:9000",
		"https://s3.example.com",
		"127.0.0.1:9000", // scheme-less: Secure override decides; host is not rejected as public HTTP
	}
	for _, endpoint := range allowed {
		cfg := S3Config{Endpoint: endpoint, AccessKeyID: "ak", SecretAccessKey: "sk"}
		if err := validateS3EndpointLocation(cfg); err != nil {
			t.Errorf("validateS3EndpointLocation(%q) = %v, want nil", endpoint, err)
		}
	}

	denied := []struct {
		endpoint string
		reason   string
	}{
		{"http://s3.example.com", "plain HTTP to a public host"},
		{"http://user:pass@127.0.0.1:9000", "embedded credentials"},
		{"http://127.0.0.1:9000/bucket", "non-root path"},
		{"http://127.0.0.1:9000?x=1", "query string"},
		{"http://127.0.0.1:9000#frag", "fragment"},
		{"://not-a-url", "malformed"},
	}
	for _, tc := range denied {
		cfg := S3Config{Endpoint: tc.endpoint, AccessKeyID: "ak", SecretAccessKey: "sk"}
		if err := validateS3EndpointLocation(cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("validateS3EndpointLocation(%q) = %v, want ErrInvalidConfig (%s)", tc.endpoint, err, tc.reason)
		}
	}
}

func TestIsAWSOfficialEndpoint(t *testing.T) {
	official := []string{
		"s3.amazonaws.com",
		"s3.us-east-1.amazonaws.com",
		"s3.cn-north-1.amazonaws.com.cn",
		"s3-us-west-2.amazonaws.com",
	}
	for _, host := range official {
		if !isAWSOfficialEndpoint(host) {
			t.Errorf("isAWSOfficialEndpoint(%q) = false, want true", host)
		}
	}
	nonOfficial := []string{
		"r2.cloudflarestorage.com",
		"s3.example.com",
		"tos-s3-cn-beijing.volces.com",
		"s3.us-west-004.backblazeb2.com",
	}
	for _, host := range nonOfficial {
		if isAWSOfficialEndpoint(host) {
			t.Errorf("isAWSOfficialEndpoint(%q) = true, want false", host)
		}
	}
}

func TestReadBoundedBody_SuccessAndBounds(t *testing.T) {
	const max = 16

	body := &plainReader{data: []byte("hello")}
	got, err := readBoundedBody(body, 5, max)
	if err != nil {
		t.Fatalf("readBoundedBody: %v", err)
	}
	if string(got) != "hello" {
		t.Fatalf("body = %q, want %q", got, "hello")
	}

	// Unknown size, body above the cap: fails closed instead of buffering unbounded.
	oversized := &plainReader{data: bytes.Repeat([]byte("x"), max+5)}
	if _, err := readBoundedBody(oversized, -1, max); err == nil {
		t.Fatal("readBoundedBody oversized = nil, want a bounded-upload error")
	}

	// Declared length mismatch: reader shorter than declared size.
	short := &plainReader{data: []byte("abc")}
	if _, err := readBoundedBody(short, 9, max); err == nil {
		t.Fatal("readBoundedBody mismatch = nil, want a length mismatch error")
	}

	// Reader longer than the declared size: over the tightened cap.
	long := &plainReader{data: bytes.Repeat([]byte("y"), 10)}
	if _, err := readBoundedBody(long, 5, max); err == nil {
		t.Fatal("readBoundedBody over declared size = nil, want a bounded-upload error")
	}
}

// headerCapture records the SigV4 request headers the client sends.
type headerCapture struct {
	mu      sync.Mutex
	headers http.Header
}

func (h *headerCapture) handler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.headers = r.Header.Clone()
		h.mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusOK)
	}
}

func TestS3Store_SessionTokenReachesSignedRequest(t *testing.T) {
	capture := &headerCapture{}
	srv := httptest.NewServer(capture.handler())
	t.Cleanup(srv.Close)

	store, err := NewS3Store(S3Config{
		Endpoint:        srv.URL,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		SessionToken:    "sts-token-abc-123",
		Secure:          false,
		PathStyle:       true,
		PathStyleExplicit: true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}

	if err := store.Put(context.Background(), "tok/obj", []byte("x")); err != nil {
		t.Fatalf("Put: %v", err)
	}
	capture.mu.Lock()
	defer capture.mu.Unlock()
	if got := capture.headers.Get("X-Amz-Security-Token"); got != "sts-token-abc-123" {
		t.Fatalf("X-Amz-Security-Token = %q, want the session token", got)
	}
	auth := capture.headers.Get("Authorization")
	if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256") {
		t.Fatalf("Authorization = %q, want a SigV4 signed header", auth)
	}

	// A long-term AK/SK pair sends no session token header.
	plainCapture := &headerCapture{}
	plainSrv := httptest.NewServer(plainCapture.handler())
	t.Cleanup(plainSrv.Close)
	plain, err := NewS3Store(S3Config{
		Endpoint:        plainSrv.URL,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Secure:          false,
		PathStyle:       true,
		PathStyleExplicit: true,
	})
	if err != nil {
		t.Fatalf("NewS3Store plain: %v", err)
	}
	if err := plain.Put(context.Background(), "plain/obj", []byte("x")); err != nil {
		t.Fatalf("Put plain: %v", err)
	}
	plainCapture.mu.Lock()
	defer plainCapture.mu.Unlock()
	if got := plainCapture.headers.Get("X-Amz-Security-Token"); got != "" {
		t.Fatalf("X-Amz-Security-Token = %q, want empty for long-term AK/SK", got)
	}
}

func TestS3Store_ReadHeadRangeNotSatisfiable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>InvalidRange</Code><Message>Range not satisfiable.</Message></Error>`)
	}))
	t.Cleanup(srv.Close)

	store, err := NewS3Store(S3Config{
		Endpoint:        srv.URL,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Secure:          false,
		PathStyle:       true,
		PathStyleExplicit: true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}

	_, err = store.ReadHead(context.Background(), "small", 100)
	if !errors.Is(err, ErrS3RangeNotSatisfiable) {
		t.Fatalf("ReadHead err = %v, want ErrS3RangeNotSatisfiable", err)
	}
	if !errors.Is(err, ErrObjectStorage) {
		t.Fatalf("ReadHead err = %v, want it wrapped by ErrObjectStorage", err)
	}
}

func TestS3Store_DeleteNotFoundIsIdempotent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>NoSuchKey</Code><Message>The specified key does not exist.</Message></Error>`)
	}))
	t.Cleanup(srv.Close)

	store, err := NewS3Store(S3Config{
		Endpoint:        srv.URL,
		Bucket:          "test-bucket",
		AccessKeyID:     "ak",
		SecretAccessKey: "sk",
		Secure:          false,
		PathStyle:       true,
		PathStyleExplicit: true,
	})
	if err != nil {
		t.Fatalf("NewS3Store: %v", err)
	}

	if err := store.Delete(context.Background(), "missing"); err != nil {
		t.Fatalf("Delete missing = %v, want nil (404 idempotent)", err)
	}
}
