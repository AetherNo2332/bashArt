package assets

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	testMediaURL    = "https://cdn.example.com/result.png?signature=token"
	testMediaOrigin = "https://canvas.example.com"
)

func TestDecideInlineMedia(t *testing.T) {
	result := Decide(MediaCandidate{
		Bytes:           []byte("inline"),
		UpstreamURL:     testMediaURL,
		RequiresHeaders: true,
	}, IngestPolicy{}, time.Now())
	if result.Mode != MediaOriginDirect || result.Store != nil || result.Direct == nil ||
		string(result.Direct.Bytes) != "inline" || result.Direct.URL != "" {
		t.Fatalf("unexpected inline plan: %+v", result)
	}
}

func TestSignedAzureReadMediaExpiry(t *testing.T) {
	const base = "https://account.blob.core.windows.net/media/image.png?sv=2024-11-04&sig=fixture&se=2027-01-01T01%3A00%3A00Z&sp="
	want := time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC)
	if got, ok := signedMediaURLExpiry(base + "r"); !ok || !got.Equal(want) {
		t.Fatalf("read expiry = %v, %v", got, ok)
	}
	if _, ok := signedMediaURLExpiry(base + "w"); ok {
		t.Fatal("write SAS is not a browser download")
	}
}

func TestDecideSignedURL(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	candidate := signedMediaCandidate(now)
	for _, ttl := range []time.Duration{10 * time.Minute, 30 * time.Minute} {
		result := Decide(candidate, IngestPolicy{BrowserOrigin: testMediaOrigin, URLTTL: ttl}, now)
		wantExpiry := now.Add(min(ttl, 20*time.Minute))
		if result.Mode != MediaOriginDirect || result.Store != nil || result.Direct == nil ||
			result.Direct.URL != testMediaURL || !result.Direct.ExpiresAt.Equal(wantExpiry) {
			t.Fatalf("unexpected signed URL plan for ttl %v: %+v", ttl, result)
		}
		wire, err := json.Marshal(result)
		if err != nil || strings.Contains(string(wire), testMediaURL) {
			t.Fatalf("unexpected serialized plan: %s, %v", wire, err)
		}
	}
}

func TestDecideFallsBackToStore(t *testing.T) {
	now := time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		change func(*MediaCandidate, *IngestPolicy)
		want   StoreReason
	}{
		{"invalid URL", func(c *MediaCandidate, _ *IngestPolicy) { c.UpstreamURL = "data:image/png;base64,eA==" }, StoreInvalidCandidate},
		{"header auth", func(c *MediaCandidate, _ *IngestPolicy) { c.RequiresHeaders = true }, StoreHeaderAuth},
		{"private origin", func(c *MediaCandidate, _ *IngestPolicy) { c.PrivateOrigin = true }, StorePrivateOrigin},
		{"query alone is not proof of a signature", func(c *MediaCandidate, _ *IngestPolicy) { c.URLSigned = false }, StoreUnsignedURL},
		{"missing probe", func(c *MediaCandidate, _ *IngestPolicy) { c.CORS = MediaCORSResult{} }, StoreCORSUnavailable},
		{"blocked probe", func(c *MediaCandidate, _ *IngestPolicy) { c.CORS.Status = MediaCORSBlocked }, StoreCORSUnavailable},
		{"different URL", func(c *MediaCandidate, _ *IngestPolicy) { c.UpstreamURL += "&download=1" }, StoreCORSUnavailable},
		{"different browser origin", func(_ *MediaCandidate, p *IngestPolicy) { p.BrowserOrigin = "https://other.example.com" }, StoreCORSUnavailable},
		{"expired at wire precision", func(c *MediaCandidate, _ *IngestPolicy) { c.UpstreamExpiry = now.Add(time.Microsecond) }, StoreURLExpiry},
		{"unknown expiry without TTL", func(c *MediaCandidate, _ *IngestPolicy) { c.UpstreamExpiry = time.Time{} }, StoreURLExpiry},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := signedMediaCandidate(now)
			policy := IngestPolicy{BrowserOrigin: testMediaOrigin}
			tc.change(&candidate, &policy)
			result := Decide(candidate, policy, now)
			if result.Mode != MediaOriginStore || result.Direct != nil || result.Store == nil || result.Store.Reason != tc.want {
				t.Fatalf("decision = %+v, want store for %q", result, tc.want)
			}
		})
	}
}

func signedMediaCandidate(now time.Time) MediaCandidate {
	return MediaCandidate{
		UpstreamURL:    testMediaURL,
		UpstreamExpiry: now.Add(20 * time.Minute),
		URLSigned:      true,
		CORS: MediaCORSResult{
			Status:        MediaCORSAllowed,
			AllowOrigin:   testMediaOrigin,
			urlDigest:     sha256.Sum256([]byte(testMediaURL)),
			browserOrigin: testMediaOrigin,
		},
	}
}

func TestProbeMediaCORSChecksACAO(t *testing.T) {
	for _, tc := range []struct {
		name    string
		headers []string
		status  int
		want    MediaCORSStatus
	}{
		{"exact", []string{testMediaOrigin}, 200, MediaCORSAllowed},
		{"wildcard", []string{"*"}, 204, MediaCORSAllowed},
		{"missing", nil, 200, MediaCORSBlocked},
		{"other origin", []string{"https://other.example.com"}, 200, MediaCORSBlocked},
		{"opaque origin", []string{"null"}, 200, MediaCORSBlocked},
		{"multiple fields", []string{testMediaOrigin, testMediaOrigin}, 200, MediaCORSBlocked},
		{"combined origins", []string{testMediaOrigin + ", *"}, 200, MediaCORSBlocked},
		{"redirect", []string{"*"}, 302, MediaCORSBlocked},
		{"head rejected", []string{"*"}, 405, MediaCORSBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: mediaProbeTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodHead || req.URL.String() != testMediaURL ||
					req.Header.Get("Origin") != testMediaOrigin || req.Body != nil ||
					req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
					t.Fatalf("unexpected probe request: %v", req)
				}
				response := &http.Response{StatusCode: tc.status, Header: http.Header{}, Body: http.NoBody}
				for _, value := range tc.headers {
					response.Header.Add("Access-Control-Allow-Origin", value)
				}
				if tc.status == http.StatusFound {
					response.Header.Set("Location", "https://other.example.com/result.png")
				}
				return response, nil
			})}
			result := probeMediaCORS(context.Background(), client, testMediaURL, testMediaOrigin)
			if result.Status != tc.want || result.HTTPStatus != tc.status {
				t.Fatalf("probe = %+v, want %q and status %d", result, tc.want, tc.status)
			}
		})
	}
}

func TestProbeMediaCORSRejectsInvalidTargetsBeforeRequest(t *testing.T) {
	t.Setenv("CANVAS_ALLOW_PRIVATE_UPSTREAMS", "")
	t.Setenv("CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS", "")
	for _, tc := range []struct{ url, origin string }{
		{testMediaURL, testMediaOrigin + "/"},
		{testMediaURL, "null"},
		{"https://user:secret@cdn.example.com/image", testMediaOrigin},
		{"https://127.0.0.1/image", testMediaOrigin},
		{"http://cdn.example.com/image", testMediaOrigin},
	} {
		result := ProbeMediaCORS(context.Background(), tc.url, tc.origin)
		if result.Status == MediaCORSAllowed || result.HTTPStatus != 0 {
			t.Fatalf("invalid target reached HTTP: %+v", result)
		}
	}
}

type mediaProbeTransport func(*http.Request) (*http.Response, error)

func (f mediaProbeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}
