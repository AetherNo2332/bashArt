package assets

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/outbound"
)

type MediaCORSStatus string

const (
	MediaCORSUnknown MediaCORSStatus = ""
	MediaCORSBlocked MediaCORSStatus = "blocked"
	MediaCORSAllowed MediaCORSStatus = "allowed"
)

type MediaCORSResult struct {
	Status      MediaCORSStatus
	AllowOrigin string
	HTTPStatus  int

	urlDigest     [sha256.Size]byte
	browserOrigin string
}

func (r MediaCORSResult) allows(upstreamURL, browserOrigin string) bool {
	return r.Status == MediaCORSAllowed && r.urlDigest == sha256.Sum256([]byte(upstreamURL)) && r.browserOrigin == browserOrigin
}

// ProbeMediaCORS checks an unauthenticated HEAD at the exact delivery URL.
// Redirects and inconclusive responses require the store path. The browser
// fetch must omit credentials and custom headers.
func ProbeMediaCORS(ctx context.Context, rawURL, browserOrigin string) MediaCORSResult {
	upstream := mediaHTTPURL(rawURL)
	origin := mediaBrowserOrigin(browserOrigin)
	if upstream == nil || origin == nil || ctx.Err() != nil {
		return MediaCORSResult{}
	}
	if (origin.Scheme == "https" && upstream.Scheme == "http") || outbound.AllowedPrivateUpstreamHost(upstream.Hostname()) {
		return MediaCORSResult{Status: MediaCORSBlocked}
	}
	if _, err := outbound.ValidateOutboundURL(rawURL); err != nil {
		return MediaCORSResult{}
	}

	return probeMediaCORS(ctx, outbound.OutboundHTTPClient(5*time.Second), rawURL, browserOrigin)
}

func mediaBrowserOrigin(raw string) *url.URL {
	origin := mediaHTTPURL(raw)
	if origin == nil || origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || origin.String() != raw {
		return nil
	}
	return origin
}

func probeMediaCORS(ctx context.Context, client *http.Client, rawURL, browserOrigin string) MediaCORSResult {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return MediaCORSResult{}
	}
	outbound.ApplyDefaultOutboundHeaders(req)
	req.Header.Set("Origin", browserOrigin)
	probeClient := *client
	probeClient.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return MediaCORSResult{}
	}
	defer resp.Body.Close()

	result := MediaCORSResult{
		Status:        MediaCORSBlocked,
		HTTPStatus:    resp.StatusCode,
		urlDigest:     sha256.Sum256([]byte(rawURL)),
		browserOrigin: browserOrigin,
	}
	values := resp.Header.Values("Access-Control-Allow-Origin")
	if len(values) == 1 {
		value := strings.Trim(values[0], " \t")
		if value == "*" || value == "null" || mediaBrowserOrigin(value) != nil {
			result.AllowOrigin = value
		}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 &&
		(result.AllowOrigin == "*" || result.AllowOrigin == browserOrigin) {
		result.Status = MediaCORSAllowed
	}
	return result
}
