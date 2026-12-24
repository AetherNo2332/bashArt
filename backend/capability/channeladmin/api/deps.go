package api

import (
	"context"
	"time"
)

// UpstreamFetcher lists upstream models for a channel through the hardened
// outbound client. The capability itself never opens net/http; the assembly
// adapter owns the SSRF checks, timeout and body caps from foundation/outbound.
type UpstreamFetcher interface {
	FetchModelList(ctx context.Context, creds ChannelCredentials) ([]UpstreamModelCandidate, error)
}

// UpstreamProbe runs a neutral upstream connection/model probe for one channel
// model. It is injected by assembly; an unwired port fails closed.
type UpstreamProbe interface {
	Probe(ctx context.Context, channelModelID string) (ProbeResult, error)
}

// Deps is the complete dependency statement of capability/channeladmin.
type Deps struct {
	Store Store
	Audit Audit
	Now   func() time.Time
	NewID func() (string, error)
	// Fetch and Probe are the injected neutral outbound ports. They may be nil
	// (fail closed); the capability never substitutes a direct HTTP call.
	Fetch UpstreamFetcher
	Probe UpstreamProbe
	// Media locates and reads the produced media attached to a call log. It may
	// be nil (fail closed); the capability never opens a direct asset lookup.
	Media CallLogMediaSource
	// AllowInsecureBaseURL and AllowedProxyHosts are explicit construction-time
	// policy values (default false/empty). They exist so a composition root can
	// test or run an internal gateway without weakening the default URL policy.
	AllowInsecureBaseURL bool
	AllowedProxyHosts    []string
	// AllowedProtocols optionally overrides the built-in registry-derived
	// protocol allowlist used by batch protocol updates. When empty the
	// capability's closed default set applies (fail closed).
	AllowedProtocols []string
}
