package providercatalog

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
)

// ModelCatalogSource 标识创作目录来自系统渠道模型。
type ModelCatalogSource string

const (
	// ModelCatalogSourceSystem 表示目录由脱敏后的系统渠道与渠道模型组成。
	ModelCatalogSourceSystem ModelCatalogSource = "system"
)

// ModelCatalogResponse 是创作端模型选择的统一读模型。
// Channels 为唯一数据源；Models 固定为空，两个集合始终序列化为数组。
type ModelCatalogResponse struct {
	Source   ModelCatalogSource     `json:"source"`
	Models   []json.RawMessage      `json:"models"`
	Channels []PublicChannelCatalog `json:"channels"`
}

// PublicModelAvailability is the historical signal shown next to a model
// without changing the binary current availability decision above it.
// Rate24h is nil for no-data or insufficient-sample windows.
type PublicModelAvailability struct {
	Rate24h       *float64                         `json:"rate24h"`
	SampleCount   int                              `json:"sampleCount24h"`
	Trend7d       []PublicModelAvailabilityDay     `json:"trend7d"`
	RecentResults []bool                           `json:"recentResults"`
	DataState     PublicModelAvailabilityDataState `json:"dataState"`
	ComputedAt    time.Time                        `json:"computedAt"`
	DataThrough   *time.Time                       `json:"dataThrough,omitempty"`
}

type PublicModelAvailabilityDataState string

const (
	PublicModelAvailabilityReady        PublicModelAvailabilityDataState = "ready"
	PublicModelAvailabilityInsufficient PublicModelAvailabilityDataState = "insufficient"
	PublicModelAvailabilityNoData       PublicModelAvailabilityDataState = "no_data"
)

type PublicModelAvailabilityDay struct {
	Day         string                           `json:"day"`
	Rate        *float64                         `json:"rate"`
	SampleCount int                              `json:"sampleCount"`
	DataState   PublicModelAvailabilityDataState `json:"dataState"`
}

// PublicChannelCatalog 公开的渠道目录信息（脱敏）
type PublicChannelCatalog struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	DisplayName string               `json:"displayName"`
	SortOrder   int                  `json:"sortOrder"`
	Models      []PublicChannelModel `json:"models"`
}

// PublicChannelModel 公开的渠道模型信息（脱敏）
type PublicChannelModel struct {
	ID           string `json:"id"`
	ModelKey     string `json:"modelKey"`
	ChannelLabel string `json:"channelLabel"`
	// ExplicitChannelLabel 只保留管理员明确填写的公开线路名（不落 ProviderModelKey/ModelKey
	// 兜底）。它用于 Agent 的 routeLabel 投影，不作为 JSON 字段发布。
	ExplicitChannelLabel string                        `json:"-"`
	CapabilitySpec       *generation.CapabilitySpec    `json:"-"`
	Tags                 []model.ChannelModelTag       `json:"tags"`
	Description          string                        `json:"description"`
	DisplayName          string                        `json:"displayName"`
	SortOrder            int                           `json:"sortOrder"`
	Icon                 string                        `json:"icon"`
	Capability           string                        `json:"capability"`
	Protocol             model.ChannelInterfaceType    `json:"protocol"`
	TextWire             string                        `json:"textWire,omitempty"`
	CapabilityConfig     map[string]any                `json:"capabilityConfig,omitempty"`
	DefaultOptions       map[string]any                `json:"defaultOptions,omitempty"`
	PriceTiers           []PublicChannelModelPriceTier `json:"priceTiers"`
	PricingMode          string                        `json:"pricingMode"`
	DisplayPrice         *int64                        `json:"displayPrice,omitempty"`
	PriceLabel           string                        `json:"priceLabel"`
	Available            bool                          `json:"available"`
	Availability         *PublicModelAvailability      `json:"availability,omitempty"`
	// ReferenceVideoBilling 仅视频模型可能为 true：挂参考视频的请求按带参考视频价格另计费。
	ReferenceVideoBilling bool `json:"referenceVideoBilling"`
}

// PublicChannelModelPriceTier 公开的渠道模型价格档（脱敏）
type PublicChannelModelPriceTier struct {
	ID                               string            `json:"id"`
	Selector                         map[string]string `json:"selector,omitempty"`
	Resolution                       string            `json:"resolution"`
	VideoSeconds                     int               `json:"videoSeconds"`
	BillingMode                      string            `json:"billingMode"`
	UnitPriceMicrocredits            int64             `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64             `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64             `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64             `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64             `json:"cacheWriteTokenPriceMicrocredits"`
	// TokenPriceRules 是启用中的分时与上下文规则（东八区），单价与基础价同样已换算为当前分组实扣微积分。
	TokenPriceRules []model.TokenPriceRule `json:"tokenPriceRules,omitempty"`
	// 带参考视频的价格只在模型开启参考视频计费时发布，否则为 0。
	ReferenceVideoUnitPriceMicrocredits        int64 `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64 `json:"referenceVideoOutputTokenPriceMicrocredits"`
}
