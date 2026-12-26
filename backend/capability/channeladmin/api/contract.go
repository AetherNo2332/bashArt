// Package api is the contract of capability/channeladmin: the system-channel
// directory, channel models, declarative price tiers and the redacted call log.
// The W1 scope is exclusively ScopeSystem; custom relay channels and model
// probing are deliberately absent.
package api

import (
	"context"
	"encoding/json"
	"time"

	"bashart/backend/foundation/httpx"
	"bashart/backend/foundation/pricing"
)

// ModelTag is one display label attached to a channel model. It mirrors the
// frontend label shape: free text plus an optional color key.
type ModelTag struct {
	Text  string `json:"text"`
	Color string `json:"color"`
}

// ScopeSystem is the only channel scope this capability accepts in W1.
const ScopeSystem = "system"

// Price currency legal values. An empty client currency defaults to credits.
const (
	PriceCurrencyCredits = "credits"
	PriceCurrencyUSD     = "USD"
	PriceCurrencyCNY     = "CNY"
)

// Channel is the display snapshot. It deliberately has no secret fields and no
// free-form headers: credentials are available only through CredentialReader.
type Channel struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id,omitempty"`
	Scope             string    `json:"scope"`
	Enabled           bool      `json:"enabled"`
	Name              string    `json:"name"`
	SortOrder         int       `json:"sort_order"`
	BaseURL           string    `json:"base_url"`
	APIFormat         string    `json:"api_format"`
	ConcurrencyLimit  int       `json:"concurrency_limit"`
	ProxyURL          string    `json:"proxy_url,omitempty"`
	Models            []string  `json:"models,omitempty"`
	RetiredModels     []string  `json:"retired_models,omitempty"`
	CatalogProviderID string    `json:"catalog_provider_id,omitempty"`
	Revision          int64     `json:"revision"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// ChannelSnapshot is the explicit name of the secret-free display projection
// emitted by the store and directory. It is an alias so both names cannot drift.
type ChannelSnapshot = Channel

// ChannelWrite is the internal write shape. Only the Admin path and the SQL
// store may carry credentials; projections returned to callers use Channel.
type ChannelWrite struct {
	ID                string            `json:"id,omitempty"`
	UserID            string            `json:"user_id,omitempty"`
	Scope             string            `json:"scope,omitempty"`
	Enabled           bool              `json:"enabled"`
	Name              string            `json:"name"`
	SortOrder         int               `json:"sort_order"`
	BaseURL           string            `json:"base_url"`
	APIKey            string            `json:"api_key,omitempty"`
	SecretKey         string            `json:"secret_key,omitempty"`
	APIFormat         string            `json:"api_format,omitempty"`
	ConcurrencyLimit  int               `json:"concurrency_limit"`
	ProxyURL          string            `json:"proxy_url,omitempty"`
	Models            []string          `json:"models,omitempty"`
	RetiredModels     []string          `json:"retired_models,omitempty"`
	Headers           map[string]string `json:"headers,omitempty"`
	CatalogProviderID string            `json:"catalog_provider_id,omitempty"`
	Revision          int64             `json:"revision,omitempty"`
	CreatedAt         time.Time         `json:"-"`
	UpdatedAt         time.Time         `json:"-"`
}

// ChannelCredentials is returned only to the trusted assembly execution
// adapter through CredentialReader. It is never a display DTO.
type ChannelCredentials struct {
	APIKey    string
	SecretKey string
	BaseURL   string
	APIFormat string
	ProxyURL  string
	Headers   map[string]string
}

// ChannelModel is one model offered by a system channel.
type ChannelModel struct {
	ID                               string          `json:"id"`
	ChannelID                        string          `json:"channel_id"`
	ModelKey                         string          `json:"model_key"`
	ProviderModelKey                 string          `json:"provider_model_key"`
	DisplayName                      string          `json:"display_name"`
	ChannelLabel                     string          `json:"channel_label"`
	Tags                             []ModelTag      `json:"tags,omitempty"`
	Description                      string          `json:"description,omitempty"`
	SortOrder                        int             `json:"sort_order"`
	Icon                             string          `json:"icon,omitempty"`
	Capability                       string          `json:"capability"`
	Protocol                         string          `json:"protocol"`
	BillingMode                      string          `json:"billing_mode"`
	UnitPriceMicrocredits            int64           `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64           `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64           `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64           `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64           `json:"cache_write_token_price_microcredits"`
	PriceConfigured                  bool            `json:"price_configured"`
	Enabled                          bool            `json:"enabled"`
	PriceVersion                     int64           `json:"price_version"`
	PriceCurrency                    string          `json:"price_currency"`
	CapabilityConfig                 json.RawMessage `json:"capability_config,omitempty"`
	CapabilityVersion                int64           `json:"capability_version"`
	CatalogModelKey                  string          `json:"catalog_model_key,omitempty"`
	ReferenceVideoBilling            string          `json:"reference_video_billing,omitempty"`
	Revision                         int64           `json:"revision"`
	CreatedAt                        time.Time       `json:"created_at"`
	UpdatedAt                        time.Time       `json:"updated_at"`
}

// ChannelModelWrite is the admin request DTO for creating or updating one
// channel model. It carries only the editable facts; the server-managed
// identity, revision, timestamps and version facts (id, revision, created_at,
// updated_at, price_version, capability_version) are never read from the
// client body.
type ChannelModelWrite struct {
	ChannelID                        string          `json:"channel_id"`
	ModelKey                         string          `json:"model_key"`
	ProviderModelKey                 string          `json:"provider_model_key,omitempty"`
	DisplayName                      string          `json:"display_name"`
	ChannelLabel                     string          `json:"channel_label,omitempty"`
	Tags                             []ModelTag      `json:"tags,omitempty"`
	Description                      string          `json:"description,omitempty"`
	SortOrder                        int             `json:"sort_order"`
	Icon                             string          `json:"icon,omitempty"`
	Capability                       string          `json:"capability"`
	Protocol                         string          `json:"protocol"`
	BillingMode                      string          `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits            int64           `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64           `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64           `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64           `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64           `json:"cache_write_token_price_microcredits"`
	PriceConfigured                  bool            `json:"price_configured"`
	Enabled                          bool            `json:"enabled"`
	PriceCurrency                    string          `json:"price_currency,omitempty"`
	CapabilityConfig                 json.RawMessage `json:"capability_config,omitempty"`
	CatalogModelKey                  string          `json:"catalog_model_key,omitempty"`
	ReferenceVideoBilling            string          `json:"reference_video_billing,omitempty"`
}

// ChannelModelAccess is the secret-free routing projection of one channel
// model: the channel it belongs to, whether the live channel and model rows are
// enabled, and CapabilityConfig as a read-only capability fact snapshot
// copied verbatim from the channel model (the sole source of capability facts).
// It never carries credentials (APIKey/SecretKey/Headers and friends) and is
// returned only for live channels in ScopeSystem.
type ChannelModelAccess struct {
	ChannelID           string          `json:"channel_id"`
	ChannelModelEnabled bool            `json:"channel_model_enabled"`
	ChannelEnabled      bool            `json:"channel_enabled"`
	CapabilityConfig    json.RawMessage `json:"capability_config,omitempty"`
}

// PriceTier is one declarative selector-addressed price override.
type PriceTier struct {
	ID                               string            `json:"id"`
	ChannelModelID                   string            `json:"channel_model_id"`
	SelectorKey                      string            `json:"selector_key"`
	Selector                         PriceTierSelector `json:"selector"`
	Resolution                       string            `json:"resolution,omitempty"`
	VideoSeconds                     int               `json:"video_seconds,omitempty"`
	ProviderModelKey                 string            `json:"provider_model_key,omitempty"`
	BillingMode                      string            `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits            int64             `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64             `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64             `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64             `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64             `json:"cache_write_token_price_microcredits"`
	// Cost legs are the provider-side upstream cost in microcredits, distinct
	// from the billing price legs above. They are only meaningful when
	// CostConfigured is true.
	CostUnitPriceMicrocredits            int64 `json:"cost_unit_price_microcredits"`
	CostInputTokenPriceMicrocredits      int64 `json:"cost_input_token_price_microcredits"`
	CostOutputTokenPriceMicrocredits     int64 `json:"cost_output_token_price_microcredits"`
	CostCachedTokenPriceMicrocredits     int64 `json:"cost_cached_token_price_microcredits"`
	CostCacheWriteTokenPriceMicrocredits int64 `json:"cost_cache_write_token_price_microcredits"`
	// CostConfigured marks whether the upstream cost is known for this tier.
	// FALSE means the cost is unknown: the five cost legs must all be 0 and must
	// not be read as "free". TRUE means the five legs are real cost figures
	// (a leg may still be 0 = free).
	CostConfigured                             bool            `json:"cost_configured"`
	TokenPriceRulesEnabled                     bool            `json:"token_price_rules_enabled"`
	TokenPriceRules                            json.RawMessage `json:"token_price_rules,omitempty"`
	ReferenceVideoUnitPriceMicrocredits        int64           `json:"reference_video_unit_price_microcredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64           `json:"reference_video_output_token_price_microcredits"`
	PriceConfigured                            bool            `json:"price_configured"`
	Enabled                                    bool            `json:"enabled"`
	PriceVersion                               int64           `json:"price_version"`
	CreatedAt                                  time.Time       `json:"created_at"`
	UpdatedAt                                  time.Time       `json:"updated_at"`
}

// PriceTierSelector is the canonical selector used to match a tier. The shared
// pure-value shape lives in foundation/pricing; this alias keeps the api export
// name stable.
type PriceTierSelector = pricing.PriceTierSelector

// OperationStatusResult is the shared success receipt for a write that returns
// only an action status. The shape lives in foundation/httpx; this alias keeps
// the capability receipt name on the wire.
type OperationStatusResult = httpx.StatusResult

// ApiCallLog is one redacted upstream call record. It has no headers, cookies
// or URL query field; ErrorSummary is sanitized before insert.
//
// The record deliberately never persists request/response bodies: they may
// carry secrets or personal data. Only metadata and a sanitized error summary
// are retained (see migrations/00062_channeladmin.sql).
//
// Read-time projection matrix (B5/B6/B7/B8; no amount, cost, price or name is
// copied onto the log row):
//
//   - Billing order fields below are projected on demand through the injected
//     BillingOrderReader. A nil port, an empty order id, a missing order or a
//     port that returned no row leaves every billing pointer nil — unknown is
//     never fabricated as 0. When the resolved order has usage_available=false,
//     actual/token projections stay nil while reserved and billing_status still
//     come from the order snapshot; when usage_available=true the whole usage
//     snapshot projects. CostMicrocredits is the billing-derived read-time cost
//     projection (nil = unknown; a refund is not a cost) and maps independently
//     of the usage gate. Amounts are the order snapshot only; the read axis
//     never re-prices from current config.
//   - TaskStatus / MediaStage / ProviderStatus / PollCount are detail-only: the
//     list axis does not backfill them to avoid an N+1 read.
//   - ChannelName / UserDisplayName project on both list and detail through one
//     batch read per page; UpstreamBaseURL and the media projection are
//     detail-only.
//   - ModelName / ModelCode are read-time catalog facts (P8): resolved per page
//     through the injected model-name port, never persisted on the log row. An
//     unmatched or unknown model id leaves both empty; no name is fabricated.
type ApiCallLog struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id,omitempty"`
	TraceID           string    `json:"trace_id,omitempty"`
	RequestID         string    `json:"request_id,omitempty"`
	ChannelID         string    `json:"channel_id,omitempty"`
	TaskID            string    `json:"task_id,omitempty"`
	ProviderRequestID string    `json:"provider_request_id,omitempty"`
	Capability        string           `json:"capability,omitempty"`
	Protocol          string           `json:"protocol,omitempty"`
	Model             string           `json:"model,omitempty"`
	Operation         CallLogOperation `json:"operation,omitempty"`
	Method            string    `json:"method,omitempty"`
	EndpointPath      string    `json:"endpoint_path,omitempty"`
	Status            string    `json:"status"`
	HTTPStatus        int       `json:"http_status"`
	LatencyMS         int64     `json:"latency_ms"`
	ErrorSummary      string    `json:"error_summary,omitempty"`
	CreatedAt         time.Time `json:"created_at"`

	// BillingOrderID links the log to its billing order. Persisted column =
	// billing_order_id (migrations/00086_channeladmin.sql); the wire key is the
	// single billing_order_id — there is no second synonym key. Amounts, costs,
	// prices and order names are never stored on this row.
	BillingOrderID string `json:"billing_order_id,omitempty"`

	// Billing projection (read-time, never persisted). Pointers are nil when
	// unknown / no projection. ReservedMicrocredits is the order hold;
	// ActualMicrocredits and the token snapshot are usage-derived and stay nil
	// when the order reports usage_available=false.
	//
	// CostMicrocredits carries the billing read-time cost projection; nil means
	// unknown. It maps before the usage gate; ActualMicrocredits or the refund
	// must never be mapped onto it (a refund is not a cost).
	ReservedMicrocredits *int64  `json:"reserved_microcredits,omitempty"`
	ActualMicrocredits   *int64  `json:"actual_microcredits,omitempty"`
	CostMicrocredits     *int64  `json:"cost_microcredits,omitempty"`
	BillingStatus        *string `json:"billing_status,omitempty"`
	UsageAvailable       *bool   `json:"usage_available,omitempty"`
	InputTokens          *int64  `json:"input_tokens,omitempty"`
	OutputTokens         *int64  `json:"output_tokens,omitempty"`
	CachedTokens         *int64  `json:"cached_tokens,omitempty"`
	CacheWriteTokens     *int64  `json:"cache_write_tokens,omitempty"`

	// Task facts (detail-only read-time projection; nil when unknown).
	TaskStatus     *string `json:"task_status,omitempty"`
	MediaStage     *string `json:"media_stage,omitempty"`
	ProviderStatus *string `json:"provider_status,omitempty"`
	PollCount      *int    `json:"poll_count,omitempty"`

	// ChannelName / UserDisplayName project on list and detail through one
	// batch read per page; empty falls back to the id on the client.
	ChannelName     string `json:"channel_name,omitempty"`
	UserDisplayName string `json:"user_display_name,omitempty"`
	// ModelName / ModelCode are read-time catalog projections (P8). They are
	// never persisted on the log row: the read axis resolves them per page
	// through the injected model-name port. An unmatched or unknown model id
	// leaves both empty; the projection never fabricates a name.
	ModelName string `json:"model_name,omitempty"`
	ModelCode string `json:"model_code,omitempty"`
	// UpstreamBaseURL is the desensitized scheme + host (+ path) of the channel
	// base URL; detail-only. Credentials are never projected.
	UpstreamBaseURL string `json:"upstream_base_url,omitempty"`

	// MediaResourceID / MediaKind / MediaName are read-time projections only.
	// They are never persisted (see migrations/00062_channeladmin.sql): the
	// detail read resolves them from the task snapshot and assets on demand.
	// The list axis deliberately does not backfill them to avoid an N+1 read.
	MediaResourceID string `json:"media_resource_id,omitempty"`
	MediaKind       string `json:"media_kind,omitempty"`
	MediaName       string `json:"media_name,omitempty"`
}

// CallLogQuery is the admin read-axis query DTO for upstream call logs. Every
// field is optional; an empty query lists all logs newest-first. From/To are
// RFC3339Nano wall-clock bounds parsed by the surface; the generator emits
// them as optional strings.
type CallLogQuery struct {
	UserID     string           `json:"user_id,omitempty"`
	ChannelID  string           `json:"channel_id,omitempty"`
	Model      string           `json:"model,omitempty"`
	Capability string           `json:"capability,omitempty"`
	Status     string           `json:"status,omitempty"`
	Operation  CallLogOperation `json:"operation,omitempty"`
	Keyword    string           `json:"keyword,omitempty"`
	From       time.Time        `json:"from,omitempty"`
	To         time.Time        `json:"to,omitempty"`
	Page       int              `json:"page,omitempty"`
	PageSize   int              `json:"page_size,omitempty"`
}

// CallLogStats is the aggregate summary of the filtered call log.
type CallLogStats struct {
	Total        int64 `json:"total"`
	Succeeded    int64 `json:"succeeded"`
	Failed       int64 `json:"failed"`
	AvgLatencyMS int64 `json:"avg_latency_ms"`
}

// CallLogPage is one filtered page of call logs plus the total row count.
type CallLogPage struct {
	Items []ApiCallLog `json:"items"`
	Total int64        `json:"total"`
	Page  int          `json:"page"`
}

// ChannelModelRow is the cross-channel aggregate projection for the admin
// channel directory. It never exposes channel credentials or secrets. The
// price / capability / label fields are the projection needed to prefill the
// admin model editor without a second per-model read.
type ChannelModelRow struct {
	ChannelID                        string          `json:"channel_id"`
	ChannelName                      string          `json:"channel_name"`
	ChannelEnabled                   bool            `json:"channel_enabled"`
	ChannelModelID                   string          `json:"channel_model_id"`
	ModelKey                         string          `json:"model_key"`
	ProviderModelKey                 string          `json:"provider_model_key"`
	DisplayName                      string          `json:"display_name"`
	ChannelLabel                     string          `json:"channel_label"`
	Tags                             []ModelTag      `json:"tags,omitempty"`
	Description                      string          `json:"description,omitempty"`
	Icon                             string          `json:"icon,omitempty"`
	Capability                       string          `json:"capability"`
	Protocol                         string          `json:"protocol"`
	BillingMode                      string          `json:"billing_mode"`
	UnitPriceMicrocredits            int64           `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64           `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64           `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64           `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64           `json:"cache_write_token_price_microcredits"`
	PriceConfigured                  bool            `json:"price_configured"`
	PriceVersion                    int64           `json:"price_version"`
	PriceCurrency                    string          `json:"price_currency"`
	CapabilityConfig                 json.RawMessage `json:"capability_config,omitempty"`
	CapabilityVersion                int64           `json:"capability_version"`
	CatalogModelKey                 string          `json:"catalog_model_key,omitempty"`
	ReferenceVideoBilling            string          `json:"reference_video_billing,omitempty"`
	Enabled                          bool            `json:"enabled"`
	SortOrder                        int             `json:"sort_order"`
	Revision                         int64           `json:"revision"`
	UpdatedAt                        time.Time       `json:"updated_at"`
}

// RecentCallFailure is one recent failure entry attached to a channel health
// snapshot. The summary is the sanitized redacted call-log text.
type RecentCallFailure struct {
	ModelKey    string    `json:"model_key"`
	FailureCode string    `json:"failure_code"`
	Summary     string    `json:"summary"`
	CreatedAt   time.Time `json:"created_at"`
}

// ChannelHealthSnapshot is the on-read health aggregate for one channel. No
// background polling: figures are computed from stored call logs whenever the
// admin directory is read.
type ChannelHealthSnapshot struct {
	ChannelID      string              `json:"channel_id"`
	ChannelName    string              `json:"channel_name"`
	Enabled        bool                `json:"enabled"`
	Calls24h       int                 `json:"calls_24h"`
	Success24h     int                 `json:"success_24h"`
	Failure24h     int                 `json:"failure_24h"`
	Calls7d        int                 `json:"calls_7d"`
	Success7d      int                 `json:"success_7d"`
	Failure7d      int                 `json:"failure_7d"`
	LastFailureAt  time.Time           `json:"last_failure_at"`
	RecentFailures []RecentCallFailure `json:"recent_failures"`
}

// ChannelModelHealthSnapshot is the on-read health aggregate for one channel model.
// Computed from stored call logs on read; no background polling.
type ChannelModelHealthSnapshot struct {
	ChannelID       string    `json:"channel_id"`
	ChannelName     string    `json:"channel_name"`
	ModelKey        string    `json:"model_key"`
	Requests24h     int       `json:"requests_24h"`
	Succeeded24h    int       `json:"succeeded_24h"`
	Failed24h       int       `json:"failed_24h"`
	SuccessRate24h  *float64  `json:"success_rate_24h,omitempty"` // nil when no requests
	Requests7d      int       `json:"requests_7d"`
	Succeeded7d     int       `json:"succeeded_7d"`
	Failed7d        int       `json:"failed_7d"`
	SuccessRate7d   *float64  `json:"success_rate_7d,omitempty"`
	P95LatencyMs24h int64     `json:"p95_latency_ms_24h"`
	RecentResults   []bool    `json:"recent_results"` // newest first, capped
	LastErrorCode   string    `json:"last_error_code,omitempty"`
	LastFailedAt    time.Time `json:"last_failed_at,omitempty"`
	LastCalledAt    time.Time `json:"last_called_at,omitempty"`
}

// UpstreamModelCandidate is a neutral upstream model listing entry returned
// before import. The capability does not depend on a vendor wire shape here.
type UpstreamModelCandidate struct {
	ModelKey    string `json:"model_key"`
	DisplayName string `json:"display_name"`
	Capability  string `json:"capability"`
	Protocol    string `json:"protocol"`
}

// ProbeResult is a neutral upstream connection/model probe outcome.
type ProbeResult struct {
	OK       bool      `json:"ok"`
	Detail   string    `json:"detail"`
	ProbedAt time.Time `json:"probed_at"`
}

// ---- Configuration transfer (export / import) constants -------------------

const (
	// FormatBashart is the envelope format emitted by this deployment.
	FormatBashart = "bashart.system-channels"
	// FormatLegacyYingce is the label emitted by the legacy deployment. The
	// format field is a provenance hint on import, not a validation gate.
	FormatLegacyYingce = "yingce.system-channels"
	// TransferVersion is the current envelope schema version.
	TransferVersion = 1
	// MaxTransferChannels bounds a single import.
	MaxTransferChannels = 200
	// MaxTransferModelsPerChannel bounds models inside one imported channel.
	MaxTransferModelsPerChannel = 500
)

// ---- Configuration transfer (export / import) wire shapes -----------------
//
// These DTOs are the portable JSON envelope for moving system channels between
// deployments. Tags / capability config / selector / token price rules are
// carried as structured JSON values, never as serialized strings. No credential
// field (apiKey / secretKey / headers) is part of the envelope: exports omit
// them and imports can only create channels with an empty key that an admin
// fills later.

// ChannelTransferFile is the top-level export/import envelope.
type ChannelTransferFile struct {
	Format     string                   `json:"format"`
	Version    int                      `json:"version"`
	ExportedAt time.Time                `json:"exported_at"`
	Channels   []ChannelTransferChannel `json:"channels"`
}

// ChannelTransferChannel is one channel in the envelope, carrying its models.
type ChannelTransferChannel struct {
	Name              string                 `json:"name"`
	BaseURL           string                 `json:"base_url"`
	APIFormat         string                 `json:"api_format,omitempty"`
	SortOrder         int                    `json:"sort_order"`
	Enabled           bool                   `json:"enabled"`
	ConcurrencyLimit  int                    `json:"concurrency_limit"`
	ProxyURL          string                 `json:"proxy_url,omitempty"`
	CatalogProviderID string                 `json:"catalog_provider_id,omitempty"`
	Models            []ChannelTransferModel `json:"models"`
}

// ChannelTransferModel is one channel model in the envelope, carrying tiers.
type ChannelTransferModel struct {
	ModelKey                                   string                `json:"model_key"`
	ProviderModelKey                           string                `json:"provider_model_key,omitempty"`
	DisplayName                                string                `json:"display_name"`
	ChannelLabel                               string                `json:"channel_label,omitempty"`
	Tags                                       []ModelTag            `json:"tags,omitempty"`
	Description                                string                `json:"description,omitempty"`
	Icon                                       string                `json:"icon,omitempty"`
	SortOrder                                  int                   `json:"sort_order"`
	Capability                                 string                `json:"capability"`
	Protocol                                   string                `json:"protocol"`
	BillingMode                                string                `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits                      int64                 `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits                int64                 `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits               int64                 `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits               int64                 `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits           int64                 `json:"cache_write_token_price_microcredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                 `json:"reference_video_unit_price_microcredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                 `json:"reference_video_output_token_price_microcredits"`
	PriceConfigured                            bool                  `json:"price_configured"`
	Enabled                                    bool                  `json:"enabled"`
	PriceCurrency                              string                `json:"price_currency,omitempty"`
	CapabilityConfig                           json.RawMessage       `json:"capability_config,omitempty"`
	ReferenceVideoBilling                      string                `json:"reference_video_billing,omitempty"`
	Tiers                                      []ChannelTransferTier `json:"price_tiers,omitempty"`
}

// ChannelTransferTier is one declarative price tier in the envelope.
type ChannelTransferTier struct {
	Selector                         PriceTierSelector `json:"selector"`
	Resolution                       string            `json:"resolution,omitempty"`
	VideoSeconds                     int               `json:"video_seconds,omitempty"`
	ProviderModelKey                 string            `json:"provider_model_key,omitempty"`
	BillingMode                      string            `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits            int64             `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64             `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64             `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64             `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64             `json:"cache_write_token_price_microcredits"`
	// Cost legs mirror PriceTier: the provider-side upstream cost in microcredits.
	CostUnitPriceMicrocredits            int64 `json:"cost_unit_price_microcredits"`
	CostInputTokenPriceMicrocredits      int64 `json:"cost_input_token_price_microcredits"`
	CostOutputTokenPriceMicrocredits     int64 `json:"cost_output_token_price_microcredits"`
	CostCachedTokenPriceMicrocredits     int64 `json:"cost_cached_token_price_microcredits"`
	CostCacheWriteTokenPriceMicrocredits int64 `json:"cost_cache_write_token_price_microcredits"`
	// CostConfigured mirrors PriceTier: FALSE = unknown cost (legs must be 0,
	// not free); TRUE = the legs are real cost figures.
	CostConfigured                             bool            `json:"cost_configured"`
	TokenPriceRulesEnabled                     bool            `json:"token_price_rules_enabled"`
	TokenPriceRules                            json.RawMessage `json:"token_price_rules,omitempty"`
	ReferenceVideoUnitPriceMicrocredits        int64           `json:"reference_video_unit_price_microcredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64           `json:"reference_video_output_token_price_microcredits"`
	PriceConfigured                            bool            `json:"price_configured"`
	Enabled                                    bool            `json:"enabled"`
	PriceVersion                               int64           `json:"price_version,omitempty"`
}

// ChannelTransferResult reports an import outcome; per-channel errors do not
// abort the whole import, matching the best-effort semantics.
type ChannelTransferResult struct {
	CreatedChannels []string `json:"created_channels"`
	UpdatedChannels []string `json:"updated_channels"`
	SavedModels     int      `json:"saved_models"`
	SavedTiers      int      `json:"saved_tiers"`
	Errors          []string `json:"errors"`
}

// ---- Cross-channel model batch operations ---------------------------------

// ChannelModelPricePatch carries only the price columns explicitly supplied by
// an admin batch reprice. A nil pointer means "leave this column untouched";
// non-nil values must be non-negative integers.
type ChannelModelPricePatch struct {
	UnitPriceMicrocredits        *int64 `json:"unit_price_microcredits,omitempty"`
	InputTokenPriceMicrocredits  *int64 `json:"input_token_price_microcredits,omitempty"`
	OutputTokenPriceMicrocredits *int64 `json:"output_token_price_microcredits,omitempty"`
}

// ChannelModelBatchDeleteRequest selects channel models to delete in one batch.
type ChannelModelBatchDeleteRequest struct {
	IDs []string `json:"ids"`
}

// ChannelModelBatchRepriceRequest selects channel models and the price columns
// to update for every selected model in one batch.
type ChannelModelBatchRepriceRequest struct {
	IDs []string `json:"ids"`
	ChannelModelPricePatch
}

// ChannelModelBatchProtocolRequest selects channel models and the protocol id
// from the installed protocol registry to assign to every selected model.
type ChannelModelBatchProtocolRequest struct {
	IDs      []string `json:"ids"`
	Protocol string   `json:"protocol"`
}

// ChannelModelBatchResult reports how many channel models a batch mutated.
type ChannelModelBatchResult struct {
	Updated int `json:"updated"`
}

// Directory is the read-only system-channel directory.
type Directory interface {
	Channel(ctx context.Context, id string) (Channel, error)
	Channels(ctx context.Context, scope string, includeDisabled bool) ([]Channel, error)
	ChannelModel(ctx context.Context, channelID, modelKey string) (ChannelModel, error)
	ChannelModelByID(ctx context.Context, id string) (ChannelModel, error)
	ChannelModels(ctx context.Context, channelID string, includeDisabled bool) ([]ChannelModel, error)
	ChannelModelSnapshot(ctx context.Context, includeDisabled bool) ([]ChannelModelRow, error)
	ChannelHealth(ctx context.Context) ([]ChannelHealthSnapshot, error)
	ChannelModelHealth(ctx context.Context, channelID string) ([]ChannelModelHealthSnapshot, error)
	PriceTier(ctx context.Context, id string) (PriceTier, error)
	PriceTiers(ctx context.Context, channelModelID string, includeDisabled bool) ([]PriceTier, error)
	MatchPriceTier(ctx context.Context, channelModelID string, selector PriceTierSelector) (PriceTier, error)
}

// AccessReader is the narrow read-only projection routing consumes. It returns
// ErrNotFound when the channel model or its channel is absent or soft-deleted,
// or when the channel is outside ScopeSystem; other errors are read failures.
type AccessReader interface {
	ChannelModelAccess(ctx context.Context, channelModelID string) (ChannelModelAccess, error)
}

// Admin owns every channeladmin mutation. Every method records an audit entry.
type Admin interface {
	CreateChannel(ctx context.Context, actor string, channel ChannelWrite) (Channel, error)
	UpdateChannel(ctx context.Context, actor string, channel ChannelWrite) (Channel, error)
	DeleteChannel(ctx context.Context, actor, id string) error
	UpdateChannelEnabled(ctx context.Context, actor, id string, enabled bool) (Channel, error)
	UpdateConcurrencyLimit(ctx context.Context, actor, id string, limit int) (Channel, error)
	SaveChannelModel(ctx context.Context, actor string, model ChannelModelWrite) (ChannelModel, error)
	DeleteChannelModel(ctx context.Context, actor, id string) error
	SavePriceTier(ctx context.Context, actor string, tier PriceTier) (PriceTier, error)
	DeletePriceTier(ctx context.Context, actor, id string) error
	// ToggleChannelModel enables or disables one live channel model.
	ToggleChannelModel(ctx context.Context, actor, channelModelID string, enabled bool) (ChannelModel, error)
	// ReorderChannels replaces the display order of every active system channel.
	ReorderChannels(ctx context.Context, actor string, ids []string) error
	// ReorderChannelModels replaces the display order of every active model of a channel.
	ReorderChannelModels(ctx context.Context, actor, channelID string, ids []string) error
	// FetchUpstreamModels lists upstream model candidates through the injected
	// neutral outbound fetcher. It never opens a direct connection.
	FetchUpstreamModels(ctx context.Context, actor, channelID string) ([]UpstreamModelCandidate, error)
	// ImportUpstreamModels upserts the selected upstream candidates as channel models.
	ImportUpstreamModels(ctx context.Context, actor, channelID string, candidates []UpstreamModelCandidate) ([]ChannelModel, error)
	// TestChannelModel runs a neutral upstream probe for one channel model.
	TestChannelModel(ctx context.Context, actor, channelModelID string) (ProbeResult, error)
	// ExportChannels serializes the selected system channels (or all when ids
	// is empty) into a credential-free portable envelope.
	ExportChannels(ctx context.Context, actor string, ids []string) (ChannelTransferFile, error)
	// ImportChannels upserts channels/models/tiers from a portable envelope.
	// Format is fail-closed: only the accepted export formats are admitted.
	ImportChannels(ctx context.Context, actor string, payload ChannelTransferFile) (ChannelTransferResult, error)
	// DuplicateChannel copies one system channel's configuration, models and
	// price tiers in a single transaction. Credentials are never read or copied:
	// the new channel has an empty API key for an admin to fill in later.
	DuplicateChannel(ctx context.Context, actor, id string) (Channel, error)
	// BatchDeleteChannelModels soft-deletes the selected models and their tiers
	// in one transaction; a missing id aborts the whole batch.
	BatchDeleteChannelModels(ctx context.Context, actor string, ids []string) (int, error)
	// BatchRepriceChannelModels applies only the explicitly supplied non-negative
	// price columns to every selected model in one transaction.
	BatchRepriceChannelModels(ctx context.Context, actor string, req ChannelModelBatchRepriceRequest) (int, error)
	// BatchUpdateChannelModelProtocol assigns a protocol from the installed
	// protocol registry to every selected model in one transaction.
	BatchUpdateChannelModelProtocol(ctx context.Context, actor string, req ChannelModelBatchProtocolRequest) (int, error)
}

// CallLogger writes the redacted upstream call log.
type CallLogger interface {
	Log(ctx context.Context, log ApiCallLog) error
}

// CallLogReader is the admin read axis for upstream call logs.
type CallLogReader interface {
	CallLogs(ctx context.Context, filter CallLogQuery) (CallLogPage, error)
	CallLogByID(ctx context.Context, id string) (ApiCallLog, error)
	CallLogStats(ctx context.Context, filter CallLogQuery) (CallLogStats, error)
}

// LogMediaRef identifies the produced media attached to one call log. It is
// resolved on read from the task snapshot and the assets record; no media
// bytes or URL are persisted on the log row.
type LogMediaRef struct {
	ResourceID string
	Kind       string
	Name       string
	MimeType   string
	UserID     string
}

// CallLogMediaSource locates and reads the produced media for one call log.
// The assembly adapter owns the task/assets wiring; an unwired port fails
// closed. Owner mismatches and missing resources surface ErrNotFound.
type CallLogMediaSource interface {
	LocateLogMedia(ctx context.Context, log ApiCallLog) (LogMediaRef, error)
	ReadLogMedia(ctx context.Context, ref LogMediaRef) ([]byte, error)
}

// CallLogMediaMeta is the media metadata seam streamed together with the raw
// bytes by CallLogMediaReader. It is an internal seam: no JSON wire tags, and
// it never rides the generated TypeScript contract. The binary endpoint serves
// the bytes directly; it is not a JSON wire shape.
type CallLogMediaMeta struct {
	Kind     string
	Name     string
	MimeType string
}

// CallLogMediaReader streams the produced media for one call log as a metadata
// seam plus raw bytes.
type CallLogMediaReader interface {
	CallLogMedia(ctx context.Context, id string) (CallLogMediaMeta, []byte, error)
}

// CredentialReader is the only credential-returning port. It is consumed by the
// trusted assembly execution adapter, never by a display or HTTP projection.
type CredentialReader interface {
	Credentials(ctx context.Context, channelID string) (ChannelCredentials, error)
}

// Store is the persistence port declared by this capability.
type Store interface {
	CreateChannel(ctx context.Context, channel ChannelWrite) (Channel, error)
	UpdateChannel(ctx context.Context, channel ChannelWrite) (Channel, error)
	DeleteChannel(ctx context.Context, id string, now time.Time) error
	Channel(ctx context.Context, id string) (Channel, error)
	Channels(ctx context.Context, scope string, includeDisabled bool) ([]Channel, error)
	UpdateChannelEnabled(ctx context.Context, id string, enabled bool, now time.Time) (Channel, error)
	UpdateConcurrencyLimit(ctx context.Context, id string, limit int, now time.Time) (Channel, error)
	Credentials(ctx context.Context, id string) (ChannelCredentials, error)
	SaveChannelModel(ctx context.Context, model ChannelModel) (ChannelModel, error)
	ChannelModel(ctx context.Context, channelID, modelKey string) (ChannelModel, error)
	ChannelModelByID(ctx context.Context, id string) (ChannelModel, error)
	ChannelModels(ctx context.Context, channelID string, includeDisabled bool) ([]ChannelModel, error)
	ChannelModelSnapshot(ctx context.Context, includeDisabled bool) ([]ChannelModelRow, error)
	ChannelHealth(ctx context.Context, since24h, since7d time.Time) ([]ChannelHealthSnapshot, error)
	ChannelModelHealth(ctx context.Context, since24h, since7d time.Time, channelID string) ([]ChannelModelHealthSnapshot, error)
	ToggleChannelModelEnabled(ctx context.Context, id string, enabled bool, now time.Time) (ChannelModel, error)
	ReorderChannels(ctx context.Context, ids []string, now time.Time) error
	ReorderChannelModels(ctx context.Context, channelID string, ids []string, now time.Time) error
	DeleteChannelModel(ctx context.Context, id string, now time.Time) error
	SavePriceTier(ctx context.Context, tier PriceTier) (PriceTier, error)
	PriceTier(ctx context.Context, id string) (PriceTier, error)
	PriceTiers(ctx context.Context, channelModelID string, includeDisabled bool) ([]PriceTier, error)
	DeletePriceTier(ctx context.Context, id string, now time.Time) error
	InsertCallLog(ctx context.Context, log ApiCallLog) error
	CallLogs(ctx context.Context, filter CallLogQuery) ([]ApiCallLog, int64, error)
	CallLogByID(ctx context.Context, id string) (ApiCallLog, error)
	CallLogStats(ctx context.Context, filter CallLogQuery) (CallLogStats, error)
	// DuplicateChannel copies one live system channel's non-secret columns, its
	// models and their price tiers in one transaction. nextID allocates a fresh
	// id for every copied model and tier; secrets are never selected or copied.
	DuplicateChannel(ctx context.Context, sourceID, newID, name string, now time.Time, nextID func() (string, error)) (Channel, error)
	// BatchDeleteChannelModels soft-deletes every selected model and its tiers
	// in one transaction; ErrNotFound aborts the batch with no partial writes.
	BatchDeleteChannelModels(ctx context.Context, ids []string, now time.Time) (int, error)
	// BatchRepriceChannelModels updates only the non-nil price columns of the
	// patch across the selected models in one transaction.
	BatchRepriceChannelModels(ctx context.Context, ids []string, patch ChannelModelPricePatch, now time.Time) (int, error)
	// BatchUpdateChannelModelProtocol updates the protocol column across the
	// selected models in one transaction.
	BatchUpdateChannelModelProtocol(ctx context.Context, ids []string, protocol string, now time.Time) (int, error)
}

// Audit is the narrow audit sink adapted by assembly to audit.Recorder.
type Audit interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}
