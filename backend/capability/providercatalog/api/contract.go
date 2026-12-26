// axis: catalog-contract | root: CatalogView
// Package api is the contract of capability/providercatalog: the admin
// provider directory wizard. It owns the snake_case wire DTOs, the source
// state vocabulary, the catalog bounds and the classified error sentinels.
// All ports are declared in deps.go and wired by assembly/.
package api

import (
	"time"

	"bashart/backend/foundation/pricing"
)

const (
	// Catalog source states. "live" is only reported when this request
	// actually fetched and parsed the remote catalog successfully.
	SourceLive        = "live"
	SourceCache       = "cache"
	SourceUnavailable = "unavailable"
	SourceDisabled    = "disabled"

	// SchemaVersion is the only accepted remote catalog schema version.
	SchemaVersion = 1
	// MaxRecommendedModels bounds the recommended models of one provider.
	MaxRecommendedModels = 5
	// MaxProviders bounds the number of providers in one catalog.
	MaxProviders = 200
	// MaxCatalogBytes is the hard cap for a remote catalog body (2 MiB).
	MaxCatalogBytes = 2 << 20
	// MicrocreditsPerYuan is the conversion basis: 1 CNY = 1 credit = 1e6 microcredits.
	MicrocreditsPerYuan = 1_000_000
	// MaxMarkupPercent bounds the administrator markup percentage.
	MaxMarkupPercent = 1000
	// CatalogTTL is how long a fetched snapshot is considered fresh for GET.
	CatalogTTL = 5 * time.Minute

	// UnsupportedProtocolReason is reported for a catalog model whose protocol
	// is not supported by the current build.
	UnsupportedProtocolReason = "当前版本不支持该模型协议"
)

// CatalogView is the wire body of GET /admin/provider-catalog and
// POST /admin/provider-catalog/refresh.
type CatalogView struct {
	Source    string     `json:"source"`
	Notice    string     `json:"notice,omitempty"`
	UpdatedAt string     `json:"updated_at,omitempty"`
	FetchedAt string     `json:"fetched_at,omitempty"`
	Tags      []Tag      `json:"tags"`
	Providers []Provider `json:"providers"`
}

// Tag is one provider category badge in the catalog.
type Tag struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Tone  string `json:"tone"`
}

// CatalogSnapshot is the normalized, cost-converted catalog produced by the
// parser. It holds no cache state and no credentials.
type CatalogSnapshot struct {
	UpdatedAt string
	Tags      []Tag
	Providers []Provider
}

// Provider is one catalog entry in the wire body.
type Provider struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Tags           []string `json:"tags"`
	Logo           string   `json:"logo"`
	Summary        string   `json:"summary"`
	Website        string   `json:"website"`
	StartsAt       string   `json:"starts_at"`
	EndsAt         string   `json:"ends_at"`
	Permanent      bool     `json:"permanent"`
	BaseURL        string   `json:"base_url"`
	KeyGuide       KeyGuide `json:"key_guide"`
	Models         []Model  `json:"models"`
	InstalledCount int      `json:"installed_count"`
}

// KeyGuide tells the administrator how to obtain an upstream API key.
type KeyGuide struct {
	URL        string   `json:"url"`
	Steps      []string `json:"steps"`
	KeyPattern string   `json:"key_pattern"`
	Promo      string   `json:"promo"`
}

// Model is one recommended model of a catalog provider.
type Model struct {
	ModelKey          string      `json:"model_key"`
	ProviderModelKey  string      `json:"provider_model_key"`
	DisplayName       string      `json:"display_name"`
	Capability        string      `json:"capability"`
	Protocol          string      `json:"protocol"`
	Description       string      `json:"description"`
	Icon              string      `json:"icon"`
	Supported         bool        `json:"supported"`
	UnsupportedReason string      `json:"unsupported_reason"`
	PriceTiers        []PriceTier `json:"price_tiers"`
}

// PriceTier is one declarative price tier with cost prices in microcredits.
// Selector uses the shared foundation/pricing pure-value vocabulary; the
// source parser normalizes the external flat catalog selector into it.
type PriceTier struct {
	Selector                   pricing.PriceTierSelector `json:"selector"`
	BillingMode                string         `json:"billing_mode"`
	CostUnitMicrocredits       int64          `json:"cost_unit_microcredits"`
	CostInputMicrocredits      int64          `json:"cost_input_microcredits"`
	CostOutputMicrocredits     int64          `json:"cost_output_microcredits"`
	CostCachedMicrocredits     int64          `json:"cost_cached_microcredits"`
	CostCacheWriteMicrocredits int64          `json:"cost_cache_write_microcredits"`
}

// CostMicrocredits is a neutral tuple of microcredit prices for one tier.
// It carries both cost and markup-adjusted sale prices for channel installation.
type CostMicrocredits struct {
	Unit       int64
	Input      int64
	Output     int64
	Cached     int64
	CacheWrite int64
}

// VerifyRequest is the body of POST /admin/provider-catalog/{id}/verify.
type VerifyRequest struct {
	APIKey string `json:"api_key"`
}

// VerifyResult is the body of POST /admin/provider-catalog/{id}/verify.
type VerifyResult struct {
	UpstreamModelCount int      `json:"upstream_model_count"`
	AvailableModels    []string `json:"available_models"`
	MissingModels      []string `json:"missing_models"`
}

// InstallRequest is the body of POST /admin/provider-catalog/{id}/install.
type InstallRequest struct {
	Name          string         `json:"name"`
	APIKey        string         `json:"api_key"`
	MarkupPercent float64        `json:"markup_percent"`
	Models        []InstallModel `json:"models"`
	Enabled       bool           `json:"enabled"`
}

// InstallModel is one selected recommended model with an optional markup override.
type InstallModel struct {
	ModelKey      string   `json:"model_key"`
	MarkupPercent *float64 `json:"markup_percent"`
}

// InstallResult is the body of POST /admin/provider-catalog/{id}/install.
type InstallResult struct {
	ChannelID           string `json:"channel_id"`
	ChannelName         string `json:"channel_name"`
	InstalledModelCount int    `json:"installed_model_count"`
}

// CatalogRequest is the neutral outbound catalog fetch request. The URL comes
// exclusively from assembly configuration; https-only enforcement, size caps
// and timeouts belong to the injected implementation.
type CatalogRequest struct {
	URL  string
	ETag string
}

// CatalogResponse is the neutral outbound catalog fetch outcome.
// Status == 304 means the previously parsed snapshot is still current.
type CatalogResponse struct {
	Status int
	ETag   string
	Body   []byte
}

// ChannelPriceTier is one price tier with both cost and marked-up sale prices,
// handed to the channeladmin write port by the assembly adapter.
type ChannelPriceTier struct {
	Selector        pricing.PriceTierSelector
	BillingMode     string
	Cost            CostMicrocredits
	Sale            CostMicrocredits
	PriceConfigured bool
	Enabled         bool
}

// ChannelInstallModel is one model to persist on the installed channel.
type ChannelInstallModel struct {
	ModelKey         string
	ProviderModelKey string
	DisplayName      string
	Capability       string
	Protocol         string
	PriceTiers       []ChannelPriceTier
}

// ChannelInstallRequest is the neutral write command translated by assembly
// into channeladmin's api.Admin create-channel / save-model / save-tier calls.
type ChannelInstallRequest struct {
	Actor      string
	ProviderID string
	Name       string
	BaseURL    string
	APIKey     string
	APIFormat  string
	Enabled    bool
	Models     []ChannelInstallModel
}

// ChannelInstallResult is the neutral outcome of a channel installation.
type ChannelInstallResult struct {
	ChannelID           string
	ChannelName         string
	InstalledModelCount int
}
