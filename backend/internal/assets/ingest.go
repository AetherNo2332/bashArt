package assets

import (
	"net/url"
	"strings"
	"time"
)

// MediaCandidate is transient provider output. The provider adapter supplies
// the authentication and expiry facts from its protocol.
type MediaCandidate struct {
	Bytes           []byte `json:"-"`
	MimeType        string
	UpstreamURL     string `json:"-"`
	UpstreamExpiry  time.Time
	URLSigned       bool
	RequiresHeaders bool
	PrivateOrigin   bool
	CORS            MediaCORSResult
}

type IngestPolicy struct {
	BrowserOrigin string
	RequireStore  bool
	// URLTTL caps delivery validity. If the provider omits expiry, a positive
	// TTL is required and limits the descriptor's validity only.
	URLTTL time.Duration
}

type DirectPlan struct {
	Bytes     []byte    `json:"-"`
	URL       string    `json:"-"`
	ExpiresAt time.Time `json:"-"`
}

type StoreReason string

const (
	StoreRequired         StoreReason = "store_required"
	StoreInvalidCandidate StoreReason = "invalid_candidate"
	StoreHeaderAuth       StoreReason = "header_auth"
	StorePrivateOrigin    StoreReason = "private_origin"
	StoreUnsignedURL      StoreReason = "unsigned_url"
	StoreCORSUnavailable  StoreReason = "cors_unavailable"
	StoreURLExpiry        StoreReason = "url_expiry"
)

type StorePlan struct {
	Reason StoreReason
}

type IngestDecision struct {
	Mode   MediaOrigin
	Direct *DirectPlan
	Store  *StorePlan
}

// Decide routes transient media without I/O. A StorePlan routes the original
// candidate to the existing server-side path, which still validates it.
func Decide(candidate MediaCandidate, policy IngestPolicy, now time.Time) IngestDecision {
	if policy.RequireStore {
		return storeMedia(StoreRequired)
	}
	if len(candidate.Bytes) > 0 {
		return IngestDecision{Mode: MediaOriginDirect, Direct: &DirectPlan{Bytes: candidate.Bytes}}
	}
	if reason := storeReason(candidate, policy); reason != "" {
		return storeMedia(reason)
	}
	expiresAt := candidate.UpstreamExpiry
	if policy.URLTTL > 0 {
		deadline := now.Add(policy.URLTTL)
		if expiresAt.IsZero() || deadline.Before(expiresAt) {
			expiresAt = deadline
		}
	}
	if expiresAt.IsZero() || expiresAt.UnixMilli() <= now.UnixMilli() {
		return storeMedia(StoreURLExpiry)
	}
	return IngestDecision{
		Mode:   MediaOriginDirect,
		Direct: &DirectPlan{URL: candidate.UpstreamURL, ExpiresAt: expiresAt},
	}
}

func storeReason(candidate MediaCandidate, policy IngestPolicy) StoreReason {
	switch {
	case mediaHTTPURL(candidate.UpstreamURL) == nil:
		return StoreInvalidCandidate
	case candidate.RequiresHeaders:
		return StoreHeaderAuth
	case candidate.PrivateOrigin:
		return StorePrivateOrigin
	case !candidate.URLSigned:
		return StoreUnsignedURL
	case !candidate.CORS.allows(candidate.UpstreamURL, policy.BrowserOrigin):
		return StoreCORSUnavailable
	default:
		return ""
	}
}

func storeMedia(reason StoreReason) IngestDecision {
	return IngestDecision{Mode: MediaOriginStore, Store: &StorePlan{Reason: reason}}
}

func mediaHTTPURL(raw string) *url.URL {
	if strings.ContainsAny(raw, "\\ \t\r\n") {
		return nil
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil
	}
	return parsed
}
