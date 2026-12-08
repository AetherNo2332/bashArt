package assets

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

// MediaIngestor connects the context-free decision to an optional browser CORS probe.
type MediaIngestor struct {
	browserOrigin string
	maxURLTTL     time.Duration
}

func NewMediaIngestor(browserOrigin string, maxURLTTL time.Duration) *MediaIngestor {
	origin := mediaHTTPURL(browserOrigin)
	if origin == nil {
		return &MediaIngestor{}
	}
	return &MediaIngestor{browserOrigin: origin.Scheme + "://" + origin.Host, maxURLTTL: maxURLTTL}
}

func (i *MediaIngestor) Plan(ctx context.Context, candidate MediaCandidate, browserDelivery bool, now time.Time) IngestDecision {
	policy := IngestPolicy{RequireStore: i == nil || !browserDelivery}
	if i == nil || !browserDelivery {
		return Decide(candidate, policy, now)
	}
	policy.BrowserOrigin, policy.URLTTL = i.browserOrigin, i.maxURLTTL
	if len(candidate.Bytes) == 0 && !candidate.RequiresHeaders && !candidate.PrivateOrigin {
		candidate.UpstreamExpiry, candidate.URLSigned = signedMediaURLExpiry(candidate.UpstreamURL)
		if candidate.URLSigned && i.browserOrigin != "" && candidate.UpstreamExpiry.After(now) {
			candidate.CORS = ProbeMediaCORS(ctx, candidate.UpstreamURL, i.browserOrigin)
		}
	}
	return Decide(candidate, policy, now)
}

func signedMediaURLExpiry(value string) (time.Time, bool) {
	u := mediaHTTPURL(value)
	if u == nil || u.Scheme != "https" {
		return time.Time{}, false
	}
	query := u.Query()
	// S3-compatible v4 signature. Require the signed URL to carry its own expiry.
	if query.Get("X-Amz-Signature") != "" && query.Get("X-Amz-Credential") != "" {
		signedAt, dateErr := time.Parse("20060102T150405Z", query.Get("X-Amz-Date"))
		seconds, durationErr := strconv.ParseInt(query.Get("X-Amz-Expires"), 10, 32)
		if dateErr == nil && durationErr == nil && seconds > 0 && seconds <= 7*24*3600 {
			return signedAt.Add(time.Duration(seconds) * time.Second), true
		}
	}
	// OSS v1 presigned object download.
	if query.Get("OSSAccessKeyId") != "" && query.Get("Signature") != "" {
		seconds, err := strconv.ParseInt(query.Get("Expires"), 10, 64)
		if err == nil && seconds > 0 {
			return time.Unix(seconds, 0), true
		}
	}
	// Qiniu private links combine an absolute expiry and AK:signature token.
	if ak, sig, ok := strings.Cut(query.Get("token"), ":"); ok && ak != "" && sig != "" {
		seconds, err := strconv.ParseInt(query.Get("e"), 10, 64)
		if err == nil && seconds > 0 {
			return time.Unix(seconds, 0), true
		}
	}
	if strings.HasSuffix(strings.ToLower(u.Hostname()), ".blob.core.windows.net") {
		return azureReadSASExpiry(query)
	}
	return time.Time{}, false
}

func azureReadSASExpiry(query url.Values) (time.Time, bool) {
	if query.Get("sig") == "" || query.Get("sv") == "" || !strings.Contains(query.Get("sp"), "r") {
		return time.Time{}, false
	}
	expiry, err := time.Parse(time.RFC3339, query.Get("se"))
	return expiry, err == nil
}

func StoredMediaDescriptor(resource *model.Resource) MediaDescriptor {
	size := resource.Size
	return MediaDescriptor{
		Origin: MediaOriginStore, ResourceID: resource.ID, MimeType: resource.MimeType, SizeBytes: &size,
	}
}
