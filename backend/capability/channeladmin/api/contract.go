// Package api is the contract of capability/channeladmin: the system-channel
// directory, channel models, declarative price tiers and the redacted call log.
// The W1 scope is exclusively ScopeSystem; custom relay channels and model
// probing are deliberately absent.
package api

import (
	"context"
	"time"
)

// ScopeSystem is the only channel scope this capability accepts in W1.
const ScopeSystem = "system"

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
	ModelsJSON        string    `json:"models_json,omitempty"`
	RetiredModelsJSON string    `json:"retired_models_json,omitempty"`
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
	ID                string    `json:"id,omitempty"`
	UserID            string    `json:"user_id,omitempty"`
	Scope             string    `json:"scope,omitempty"`
	Enabled           bool      `json:"enabled"`
	Name              string    `json:"name"`
	SortOrder         int       `json:"sort_order"`
	BaseURL           string    `json:"base_url"`
	APIKey            string    `json:"api_key,omitempty"`
	SecretKey         string    `json:"secret_key,omitempty"`
	APIFormat         string    `json:"api_format,omitempty"`
	ConcurrencyLimit  int       `json:"concurrency_limit"`
	ProxyURL          string    `json:"proxy_url,omitempty"`
	ModelsJSON        string    `json:"models_json,omitempty"`
	RetiredModelsJSON string    `json:"retired_models_json,omitempty"`
	HeadersJSON       string    `json:"headers_json,omitempty"`
	CatalogProviderID string    `json:"catalog_provider_id,omitempty"`
	Revision          int64     `json:"revision,omitempty"`
	CreatedAt         time.Time `json:"-"`
	UpdatedAt         time.Time `json:"-"`
}

// ChannelCredentials is returned only to the trusted assembly execution
// adapter through CredentialReader. It is never a display DTO.
type ChannelCredentials struct {
	APIKey      string
	SecretKey   string
	BaseURL     string
	APIFormat   string
	ProxyURL    string
	HeadersJSON string
}

// ChannelModel is one model offered by a system channel.
type ChannelModel struct {
	ID                               string    `json:"id"`
	ChannelID                        string    `json:"channel_id"`
	ModelKey                         string    `json:"model_key"`
	ProviderModelKey                 string    `json:"provider_model_key"`
	DisplayName                      string    `json:"display_name"`
	ChannelLabel                     string    `json:"channel_label"`
	TagsJSON                         string    `json:"tags_json,omitempty"`
	Description                      string    `json:"description,omitempty"`
	SortOrder                        int       `json:"sort_order"`
	Icon                             string    `json:"icon,omitempty"`
	Capability                       string    `json:"capability"`
	Protocol                         string    `json:"protocol"`
	BillingMode                      string    `json:"billing_mode"`
	UnitPriceMicrocredits            int64     `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64     `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64     `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64     `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64     `json:"cache_write_token_price_microcredits"`
	PriceConfigured                  bool      `json:"price_configured"`
	Enabled                          bool      `json:"enabled"`
	PriceVersion                     int64     `json:"price_version"`
	PriceCurrency                    string    `json:"price_currency"`
	CapabilityConfigJSON             string    `json:"capability_config_json,omitempty"`
	CapabilityVersion                int64     `json:"capability_version"`
	CatalogModelKey                  string    `json:"catalog_model_key,omitempty"`
	ReferenceVideoBilling            string    `json:"reference_video_billing,omitempty"`
	Revision                         int64     `json:"revision"`
	CreatedAt                        time.Time `json:"created_at"`
	UpdatedAt                        time.Time `json:"updated_at"`
}

// ChannelModelAccess is the secret-free routing projection of one channel
// model: the channel it belongs to and whether the live channel and model rows
// are enabled. It is returned only for live channels in ScopeSystem.
type ChannelModelAccess struct {
	ChannelID           string `json:"channel_id"`
	ChannelModelEnabled bool   `json:"channel_model_enabled"`
	ChannelEnabled      bool   `json:"channel_enabled"`
}

// PriceTier is one declarative selector-addressed price override.
type PriceTier struct {
	ID                                         string    `json:"id"`
	ChannelModelID                             string    `json:"channel_model_id"`
	SelectorKey                                string    `json:"selector_key"`
	SelectorJSON                               string    `json:"selector_json"`
	Resolution                                 string    `json:"resolution,omitempty"`
	VideoSeconds                               int       `json:"video_seconds,omitempty"`
	ProviderModelKey                           string    `json:"provider_model_key,omitempty"`
	BillingMode                                string    `json:"billing_mode,omitempty"`
	UnitPriceMicrocredits                      int64     `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits                int64     `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits               int64     `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits               int64     `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits           int64     `json:"cache_write_token_price_microcredits"`
	TokenPriceRulesEnabled                     bool      `json:"token_price_rules_enabled"`
	TokenPriceRulesJSON                        string    `json:"token_price_rules_json,omitempty"`
	ReferenceVideoUnitPriceMicrocredits        int64     `json:"reference_video_unit_price_microcredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64     `json:"reference_video_output_token_price_microcredits"`
	PriceConfigured                            bool      `json:"price_configured"`
	Enabled                                    bool      `json:"enabled"`
	PriceVersion                               int64     `json:"price_version"`
	CreatedAt                                  time.Time `json:"created_at"`
	UpdatedAt                                  time.Time `json:"updated_at"`
}

// PriceTierSelector is the canonical selector used to match a tier.
type PriceTierSelector struct {
	Resolution       string         `json:"resolution,omitempty"`
	VideoSeconds     int            `json:"videoSeconds,omitempty"`
	ProviderModelKey string         `json:"providerModelKey,omitempty"`
	BillingMode      string         `json:"billingMode,omitempty"`
	ReferenceVideo   bool           `json:"referenceVideo,omitempty"`
	ReferenceSeconds int            `json:"referenceSeconds,omitempty"`
	Attributes       map[string]any `json:"attributes,omitempty"`
}

// ApiCallLog is one redacted upstream call record. It has no headers, cookies
// or URL query field; ErrorSummary is sanitized before insert.
//
// The record deliberately never persists request/response bodies: they may
// carry secrets or personal data. Only metadata and a sanitized error summary
// are retained (see migrations/00062_channeladmin.sql).
type ApiCallLog struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id,omitempty"`
	TraceID           string    `json:"trace_id,omitempty"`
	RequestID         string    `json:"request_id,omitempty"`
	ChannelID         string    `json:"channel_id,omitempty"`
	TaskID            string    `json:"task_id,omitempty"`
	ProviderRequestID string    `json:"provider_request_id,omitempty"`
	Capability        string    `json:"capability,omitempty"`
	Protocol          string    `json:"protocol,omitempty"`
	Model             string    `json:"model,omitempty"`
	Operation         string    `json:"operation,omitempty"`
	Method            string    `json:"method,omitempty"`
	EndpointPath      string    `json:"endpoint_path,omitempty"`
	Status            string    `json:"status"`
	HTTPStatus        int       `json:"http_status"`
	LatencyMS         int64     `json:"latency_ms"`
	ErrorSummary      string    `json:"error_summary,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

// CallLogFilter is the admin read-axis filter for upstream call logs. Every
// field is optional; an empty filter lists all logs newest-first.
type CallLogFilter struct {
	UserID     string
	ChannelID  string
	Model      string
	Capability string
	Status     string
	Keyword    string
	From       time.Time
	To         time.Time
	Page       int
	PageSize   int
}

// CallLogStats is the aggregate summary of the filtered call log.
type CallLogStats struct {
	Total       int64 `json:"total"`
	Succeeded   int64 `json:"succeeded"`
	Failed      int64 `json:"failed"`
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
	ChannelID                        string    `json:"channel_id"`
	ChannelName                      string    `json:"channel_name"`
	ChannelEnabled                   bool      `json:"channel_enabled"`
	ChannelModelID                   string    `json:"channel_model_id"`
	ModelKey                         string    `json:"model_key"`
	ProviderModelKey                 string    `json:"provider_model_key"`
	DisplayName                      string    `json:"display_name"`
	ChannelLabel                     string    `json:"channel_label"`
	TagsJSON                         string    `json:"tags_json,omitempty"`
	Description                      string    `json:"description,omitempty"`
	Icon                             string    `json:"icon,omitempty"`
	Capability                       string    `json:"capability"`
	Protocol                         string    `json:"protocol"`
	BillingMode                      string    `json:"billing_mode"`
	UnitPriceMicrocredits            int64     `json:"unit_price_microcredits"`
	InputTokenPriceMicrocredits      int64     `json:"input_token_price_microcredits"`
	OutputTokenPriceMicrocredits     int64     `json:"output_token_price_microcredits"`
	CachedTokenPriceMicrocredits     int64     `json:"cached_token_price_microcredits"`
	CacheWriteTokenPriceMicrocredits int64     `json:"cache_write_token_price_microcredits"`
	PriceConfigured                  bool      `json:"price_configured"`
	CapabilityConfigJSON              string    `json:"capability_config_json,omitempty"`
	Enabled                          bool      `json:"enabled"`
	SortOrder                        int       `json:"sort_order"`
	Revision                         int64     `json:"revision"`
	UpdatedAt                        time.Time `json:"updated_at"`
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

// Directory is the read-only system-channel directory.
type Directory interface {
	Channel(ctx context.Context, id string) (Channel, error)
	Channels(ctx context.Context, scope string, includeDisabled bool) ([]Channel, error)
	ChannelModel(ctx context.Context, channelID, modelKey string) (ChannelModel, error)
	ChannelModelByID(ctx context.Context, id string) (ChannelModel, error)
	ChannelModels(ctx context.Context, channelID string, includeDisabled bool) ([]ChannelModel, error)
	ChannelModelSnapshot(ctx context.Context, includeDisabled bool) ([]ChannelModelRow, error)
	ChannelHealth(ctx context.Context) ([]ChannelHealthSnapshot, error)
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
	SaveChannelModel(ctx context.Context, actor string, model ChannelModel) (ChannelModel, error)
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
}

// CallLogger writes the redacted upstream call log.
type CallLogger interface {
	Log(ctx context.Context, log ApiCallLog) error
}

// CallLogReader is the admin read axis for upstream call logs.
type CallLogReader interface {
	CallLogs(ctx context.Context, filter CallLogFilter) (CallLogPage, error)
	CallLogByID(ctx context.Context, id string) (ApiCallLog, error)
	CallLogStats(ctx context.Context, filter CallLogFilter) (CallLogStats, error)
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
	ToggleChannelModelEnabled(ctx context.Context, id string, enabled bool, now time.Time) (ChannelModel, error)
	ReorderChannels(ctx context.Context, ids []string, now time.Time) error
	ReorderChannelModels(ctx context.Context, channelID string, ids []string, now time.Time) error
	DeleteChannelModel(ctx context.Context, id string, now time.Time) error
	SavePriceTier(ctx context.Context, tier PriceTier) (PriceTier, error)
	PriceTier(ctx context.Context, id string) (PriceTier, error)
	PriceTiers(ctx context.Context, channelModelID string, includeDisabled bool) ([]PriceTier, error)
	DeletePriceTier(ctx context.Context, id string, now time.Time) error
	InsertCallLog(ctx context.Context, log ApiCallLog) error
	CallLogs(ctx context.Context, filter CallLogFilter) ([]ApiCallLog, int64, error)
	CallLogByID(ctx context.Context, id string) (ApiCallLog, error)
	CallLogStats(ctx context.Context, filter CallLogFilter) (CallLogStats, error)
}

// Audit is the narrow audit sink adapted by assembly to audit.Recorder.
type Audit interface {
	Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error
}
