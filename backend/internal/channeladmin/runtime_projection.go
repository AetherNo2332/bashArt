package channeladmin

import (
	"encoding/json"
	"time"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
)

type PublicChannelProjection struct {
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
	ModelCosts       []PublicChannelPriceProjection      `json:"modelCosts"`
	Headers          []outbound.OutboundHeader           `json:"headers,omitempty"`
	HasAPIKey        bool                                `json:"hasApiKey"`
	HasSecretKey     bool                                `json:"hasSecretKey"`
	CatalogProvider  string                              `json:"catalogProviderId,omitempty"`
	CreatedAt        time.Time                           `json:"createdAt"`
	UpdatedAt        time.Time                           `json:"updatedAt"`
}

type PublicChannelPriceProjection struct {
	Model                            string                     `json:"model"`
	DisplayName                      string                     `json:"displayName"`
	ChannelLabel                     string                     `json:"channelLabel"`
	Tags                             []model.ChannelModelTag    `json:"tags"`
	Description                      string                     `json:"description"`
	Icon                             string                     `json:"icon"`
	Capability                       string                     `json:"capability"`
	Protocol                         model.ChannelInterfaceType `json:"protocol"`
	BillingMode                      string                     `json:"billingMode"`
	UnitPriceMicrocredits            int64                      `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits      int64                      `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64                      `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64                      `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64                      `json:"cacheWriteTokenPriceMicrocredits"`
	CapabilityConfig                 json.RawMessage            `json:"capabilityConfig,omitempty"`
}

// PublicChannel projects administrator-owned channel facts and explicit model
// snapshots; credentials are masked by the existing owner before encoding.
func (s *Runtime) PublicChannel(channel model.ModelChannel, admin bool, models json.RawMessage) (*PublicChannelProjection, error) {
	if s == nil || s.Legacy == nil {
		return nil, ErrRuntimeUnavailable
	}
	rows, err := decodeModels(models, nil)
	if err != nil {
		return nil, err
	}
	public := s.Legacy.publicChannel(channel, admin, rows)
	result := &PublicChannelProjection{
		MediaTransport: public.MediaTransport, ID: public.ID, UserID: public.UserID, Scope: public.Scope, Enabled: public.Enabled, Name: public.Name, SortOrder: public.SortOrder,
		BaseURL: public.BaseURL, APIKey: public.APIKey, APIFormat: public.APIFormat, ConcurrencyLimit: public.ConcurrencyLimit, ProxyURL: public.ProxyURL, Models: public.Models,
		Headers: public.Headers, HasAPIKey: public.HasAPIKey, HasSecretKey: public.HasSecretKey, CatalogProvider: public.CatalogProvider, CreatedAt: public.CreatedAt, UpdatedAt: public.UpdatedAt,
		ModelCosts: make([]PublicChannelPriceProjection, 0, len(public.ModelCosts)),
	}
	for _, price := range public.ModelCosts {
		var raw json.RawMessage
		if price.CapabilityConfig != nil {
			encoded, encodeErr := json.Marshal(price.CapabilityConfig)
			if encodeErr != nil {
				return nil, encodeErr
			}
			raw = encoded
		}
		result.ModelCosts = append(result.ModelCosts, PublicChannelPriceProjection{Model: price.Model, DisplayName: price.DisplayName, ChannelLabel: price.ChannelLabel, Tags: price.Tags, Description: price.Description, Icon: price.Icon, Capability: price.Capability, Protocol: price.Protocol, BillingMode: price.BillingMode, UnitPriceMicrocredits: price.UnitPriceMicrocredits, InputTokenPriceMicrocredits: price.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: price.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: price.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: price.CacheWriteTokenPriceMicrocredits, CapabilityConfig: raw})
	}
	return result, nil
}

// ApplyChannelModelPriceTierSummaryRaw reuses the same summary implementation
// as normal saves. Both arguments/result carry the explicit persistence wire.
func (s *Runtime) ApplyChannelModelPriceTierSummaryRaw(item, tiers json.RawMessage) (json.RawMessage, error) {
	if s == nil {
		return nil, ErrRuntimeUnavailable
	}
	var row *modelSnapshot
	if err := decodeSnapshot(item, &row); err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrRuntimeUnavailable
	}
	source, err := decodeModels(tiers, nil)
	if err != nil {
		return nil, err
	}
	if len(source) != 1 {
		return nil, ErrRuntimeUnavailable
	}
	record := row.record()
	s.applyChannelModelPriceTierSummary(&record, source[0].PriceTiers)
	return json.Marshal(snapshotModel(record))
}
