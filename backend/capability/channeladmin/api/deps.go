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
	// BillingOrders projects the billing order snapshot onto call logs. It may be
	// nil: a nil port leaves every billing projection field nil and never blocks
	// the main log read. A non-nil port that returns an error propagates that
	// error; the read axis does not silently downgrade to an empty projection.
	BillingOrders BillingOrderReader
	// TaskFacts projects the task snapshot onto the call-log detail. It may be
	// nil: a nil port leaves the task fact fields empty. A non-nil port error
	// propagates to the caller.
	TaskFacts TaskFactsReader
	// UserNames resolves user display names for the list/detail projection. It
	// may be nil: a nil port leaves UserDisplayName empty and the client falls
	// back to user_id. A non-nil port error propagates to the caller.
	UserNames CallLogUserNameReader
	// ModelNames projects the catalog model code/name onto the call-log row
	// (P8). It may be nil: a nil port leaves ModelName/ModelCode empty and never
	// blocks the main log read. A non-nil port that returns an error propagates
	// that error; the read axis does not silently downgrade to an empty
	// projection.
	ModelNames CallLogModelNameReader
	// MediaRecovery forwards the admin recovery/query write to the task-owned
	// recovery axis. It may be nil (fail closed): a nil port returns
	// ErrOutboundUnavailable (503) on every recovery/query route instead of
	// opening a direct task/billing call.
	MediaRecovery CallLogMediaRecoveryAdmin
	// AllowInsecureBaseURL and AllowedProxyHosts are explicit construction-time
	// policy values (default false/empty). They exist so a composition root can
	// test or run an internal gateway without weakening the default URL policy.
	AllowInsecureBaseURL bool
	AllowPrivateBaseURL  bool
	AllowedProxyHosts    []string
	// AllowedProtocols optionally overrides the built-in registry-derived
	// protocol allowlist used by batch protocol updates. When empty the
	// capability's closed default set applies (fail closed).
	AllowedProtocols []string
}
