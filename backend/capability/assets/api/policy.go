// axis: assets.api.policy | root: AssetsPolicy

package api

import "context"

// KeyAssetsPolicy is the single JSON document holding the assets runtime
// policy: object-storage transfer/URL/buffer/error-body limits and the
// recycle-bin retention window. The document is owned by the assets
// capability; persistence and CAS are supplied through the injected
// PolicyStore port.
const KeyAssetsPolicy = "assets.policy"

// Defaults and bounds of the assets runtime policy document. They mirror the
// legacy storage/resource policy caliber so an unpinned deployment
// behaves as before.
const (
	DefaultTransferTimeoutSeconds int = 120
	MinTransferTimeoutSeconds     int = 10
	MaxTransferTimeoutSeconds     int = 3600

	DefaultAccessURLTTLSeconds int = 14_400
	MinAccessURLTTLSeconds     int = 60
	MaxAccessURLTTLSeconds     int = 86_400

	DefaultProviderAccessURLTTLSeconds int = 14_400
	MinProviderAccessURLTTLSeconds     int = 300
	MaxProviderAccessURLTTLSeconds     int = 86_400

	DefaultNonSeekableBufferMB int = 64
	MinNonSeekableBufferMB     int = 1
	MaxNonSeekableBufferMB     int = 999

	DefaultErrorBodyKB int = 1
	MinErrorBodyKB     int = 1
	MaxErrorBodyKB     int = 1024

	DefaultRecycleBinRetentionDays int = 30
	MinRecycleBinRetentionDays     int = 0
	MaxRecycleBinRetentionDays     int = 365
)

// AssetsPolicy is the assets runtime policy document. Every leaf carries a
// snake_case JSON tag. RecycleBinRetentionDays is a pointer so an absent leaf
// (nil) falls back to the default while a deliberate zero ("never clean up")
// stays distinguishable.
type AssetsPolicy struct {
	TransferTimeoutSeconds      int  `json:"transfer_timeout_seconds"`
	AccessURLTTLSeconds         int  `json:"access_url_ttl_seconds"`
	ProviderAccessURLTTLSeconds int  `json:"provider_access_url_ttl_seconds"`
	NonSeekableBufferMB         int  `json:"non_seekable_buffer_mb"`
	ErrorBodyKB                 int  `json:"error_body_kb"`
	RecycleBinRetentionDays     *int `json:"recycle_bin_retention_days,omitempty"`
}

// AssetsPolicyAdmin is the administrator read/write contract of the assets runtime
// policy document. Reads return the normalized document plus its revision;
// writes validate ranges and persist under CAS.
type AssetsPolicyAdmin interface {
	GetPolicy(ctx context.Context) (AssetsPolicy, int64, error)
	SavePolicy(ctx context.Context, actorID string, policy AssetsPolicy, expectedRevision int64) (int64, error)
	ResetPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}
