package channeladmin

import (
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

type ChannelInput struct {
	MediaTransport       *generation.ReferenceMediaTransport `json:"mediaTransport"`
	Name                 string                              `json:"name"`
	SortOrder            *int                                `json:"sortOrder"`
	BaseURL              string                              `json:"baseUrl"`
	APIKey               string                              `json:"apiKey"`
	SecretKey            string                              `json:"secretKey"`
	ConcurrencyLimit     *int                                `json:"concurrencyLimit"`
	UseGlobalConcurrency *bool                               `json:"useGlobalConcurrency"`
	Models               []string                            `json:"models"`
	Headers              []outbound.OutboundHeader           `json:"headers"`
	Enabled              *bool                               `json:"enabled"`
	ProxyURL             *string                             `json:"proxyUrl"`
}

type PublicChannel struct {
	MediaTransport   *generation.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	ID               string                              `json:"id"`
	UserID           string                              `json:"userId"`
	Scope            model.ChannelScope                  `json:"scope"`
	Enabled          bool                                `json:"enabled"`
	Name             string                              `json:"name"`
	SortOrder        int                                 `json:"sortOrder"`
	BaseURL          string                              `json:"baseUrl"`
	APIKey           string                              `json:"apiKey"`
	APIFormat        string                              `json:"apiFormat"`
	ConcurrencyLimit int                                 `json:"concurrencyLimit"`
	ProxyURL         string                              `json:"proxyUrl"`
	Models           []string                            `json:"models"`
	ModelCosts       []PublicChannelPrice                `json:"modelCosts"`
	Headers          []outbound.OutboundHeader           `json:"headers,omitempty"`
	HasAPIKey        bool                                `json:"hasApiKey"`
	HasSecretKey     bool                                `json:"hasSecretKey"`
	CatalogProvider  string                              `json:"catalogProviderId,omitempty"`
	CreatedAt        time.Time                           `json:"createdAt"`
	UpdatedAt        time.Time                           `json:"updatedAt"`
}

type PublicChannelPrice struct {
	Model                            string                            `json:"model"`
	DisplayName                      string                            `json:"displayName"`
	ChannelLabel                     string                            `json:"channelLabel"`
	Tags                             []model.ChannelModelTag           `json:"tags"`
	Description                      string                            `json:"description"`
	Icon                             string                            `json:"icon"`
	Capability                       string                            `json:"capability"`
	Protocol                         model.ChannelInterfaceType        `json:"protocol"`
	BillingMode                      string                            `json:"billingMode"`
	UnitPriceMicrocredits            int64                             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64                             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64                             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64                             `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64                             `json:"cacheWriteTokenPriceMicrocredits"`
	CapabilityConfig                 *generation.ModelCapabilityConfig `json:"capabilityConfig,omitempty"`
}

type ChannelPage struct {
	Channels []PublicChannel `json:"channels"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	Limit    int             `json:"pageSize"`
}

type ChannelModelRequest struct {
	ModelKey                         string                            `json:"modelKey"`
	ProviderModelKey                 string                            `json:"providerModelKey"`
	DisplayName                      string                            `json:"displayName"`
	ChannelLabel                     string                            `json:"channelLabel"`
	Tags                             []model.ChannelModelTag           `json:"tags"`
	Description                      string                            `json:"description"`
	Icon                             string                            `json:"icon"`
	Capability                       string                            `json:"capability"`
	Protocol                         string                            `json:"protocol"`
	BillingMode                      string                            `json:"billingMode"`
	UnitPriceMicrocredits            int64                             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64                             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64                             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64                             `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64                             `json:"cacheWriteTokenPriceMicrocredits"`
	PriceConfigured                  bool                              `json:"priceConfigured"`
	PriceCurrency                    *string                           `json:"priceCurrency"`
	Enabled                          *bool                             `json:"enabled"`
	CapabilityConfig                 *generation.ModelCapabilityConfig `json:"capabilityConfig"`
	PriceTiers                       []ChannelModelPriceTierRequest    `json:"priceTiers"`
	ReferenceVideoBilling            *bool                             `json:"referenceVideoBilling"`
}

type ChannelModelPriceTierRequest struct {
	CostPricing                                model.CreditCostPricing `json:"costPricing"`
	Selector                                   map[string]string       `json:"selector"`
	Resolution                                 string                  `json:"resolution"`
	VideoSeconds                               int                     `json:"videoSeconds"`
	ProviderModelKey                           string                  `json:"providerModelKey"`
	BillingMode                                string                  `json:"billingMode"`
	UnitPriceMicrocredits                      int64                   `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                   `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                   `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                   `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                   `json:"cacheWriteTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                    `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []model.TokenPriceRule  `json:"tokenPriceRules"`
	ReferenceVideoUnitPriceMicrocredits        int64                   `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                   `json:"referenceVideoOutputTokenPriceMicrocredits"`
	PriceConfigured                            bool                    `json:"priceConfigured"`
	Enabled                                    *bool                   `json:"enabled"`
}

type AdminChannelModelFetchResult struct {
	Models []string `json:"models"`
	Added  int64    `json:"added"`
}

type AdminChannelModelImportRequest struct {
	Models []string `json:"models"`
}

type AdminChannelModelTestResult struct {
	DurationMs int64 `json:"durationMs"`
}

type ChannelModelSortRequest struct {
	SortOrder *int `json:"sortOrder"`
}

const (
	SystemChannelExportFormat  = "yingce.system-channels"
	SystemChannelExportVersion = 1
	maxImportedSystemChannels  = 200
	maxImportedChannelModels   = 500
)

type SystemChannelExport struct {
	Format     string                       `json:"format"`
	Version    int                          `json:"version"`
	ExportedAt time.Time                    `json:"exportedAt"`
	Channels   []SystemChannelExportChannel `json:"channels"`
}

type SystemChannelExportChannel struct {
	MediaTransport    *generation.ReferenceMediaTransport `json:"mediaTransport,omitempty"`
	Name              string                              `json:"name"`
	BaseURL           string                              `json:"baseUrl"`
	SortOrder         int                                 `json:"sortOrder"`
	Enabled           bool                                `json:"enabled"`
	ConcurrencyLimit  int                                 `json:"concurrencyLimit"`
	CatalogProviderID string                              `json:"catalogProviderId,omitempty"`
	Models            []SystemChannelExportModel          `json:"models"`
}

type SystemChannelExportModel struct {
	ChannelModelRequest
	SortOrder int `json:"sortOrder"`
}

type SystemChannelImportResult struct {
	CreatedChannels []string `json:"createdChannels"`
	UpdatedChannels []string `json:"updatedChannels"`
	SavedModels     int      `json:"savedModels"`
	Errors          []string `json:"errors"`
}

type StorageUsage struct {
	UsedBytes      int64      `json:"usedBytes"`
	TotalBytes     int64      `json:"totalBytes"`
	BaseBytes      int64      `json:"baseBytes"`
	PurchasedBytes int64      `json:"purchasedBytes"`
	NextExpiresAt  *time.Time `json:"nextExpiresAt,omitempty"`
	OverLimit      bool       `json:"overLimit"`
	OverLimitSince *time.Time `json:"overLimitSince,omitempty"`
	ReadOnlyAt     *time.Time `json:"readOnlyAt,omitempty"`
	ReadOnly       bool       `json:"readOnly"`
}

type AdminUserDetail struct {
	User             model.User                     `json:"user"`
	Account          model.CreditAccount            `json:"account"`
	Counts           repository.AdminUserCounts     `json:"counts"`
	StorageUsage     repository.UserStorageUsage    `json:"storageUsage"`
	StoredFileBytes  int64                          `json:"storedFileBytes"`
	DailyUploadBytes int64                          `json:"dailyUploadBytes"`
	Quota            platform.RuntimeResourcePolicy `json:"quota"`
	StorageCapacity  StorageUsage                   `json:"storageCapacity"`
}

type AdminTaskPage struct {
	Tasks []model.Task `json:"tasks"`
	Total int64        `json:"total"`
	Page  int          `json:"page"`
	Limit int          `json:"pageSize"`
}

type AdminAuditPage struct {
	Events []model.AdminAuditEvent `json:"events"`
	Total  int64                   `json:"total"`
	Page   int                     `json:"page"`
	Limit  int                     `json:"pageSize"`
}

type WalletSummary struct {
	Account model.CreditAccount       `json:"account"`
	Entries []model.CreditLedgerEntry `json:"entries"`
	Total   int64                     `json:"total"`
	Page    int                       `json:"page"`
	Limit   int                       `json:"pageSize"`
}
