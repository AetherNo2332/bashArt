// Assembly adapters for capability/providercatalog. They translate the
// capability's neutral ports onto the hardened outbound client and the
// channeladmin / protocol api surfaces without either capability importing an
// implementation from the other.
package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	channeladminapi "bashart/backend/capability/channeladmin/api"
	providercatalogapi "bashart/backend/capability/providercatalog/api"
	"bashart/backend/foundation/outbound"
)

// providerCatalogFetch reads the hosted static catalog JSON through the
// hardened outbound client. https-only enforcement and body bounds belong to
// outbound; the catalog capability enforces its own MaxCatalogBytes on parse.
type providerCatalogFetch struct {
	client *outbound.Client
}

func (a providerCatalogFetch) Fetch(ctx context.Context, req providercatalogapi.CatalogRequest) (providercatalogapi.CatalogResponse, error) {
	if strings.TrimSpace(req.URL) == "" {
		return providercatalogapi.CatalogResponse{}, fmt.Errorf("%w: catalog URL is not configured", providercatalogapi.ErrUnavailable)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return providercatalogapi.CatalogResponse{}, fmt.Errorf("%w: %v", providercatalogapi.ErrUnavailable, err)
	}
	if req.ETag != "" {
		httpReq.Header.Set("If-None-Match", req.ETag)
	}
	resp, err := a.client.Do(ctx, httpReq)
	if err != nil {
		return providercatalogapi.CatalogResponse{}, fmt.Errorf("%w: %v", providercatalogapi.ErrUnavailable, err)
	}
	return providercatalogapi.CatalogResponse{
		Status: resp.Status,
		ETag:   resp.Header.Get("ETag"),
		Body:   resp.Body,
	}, nil
}

// providerCatalogUpstream validates an administrator API key against a
// provider's OpenAI-compatible /models endpoint and returns the upstream model
// keys. Credentials travel only in the Authorization header and never enter a
// log or a display DTO.
type providerCatalogUpstream struct {
	client *outbound.Client
}

func (a providerCatalogUpstream) ValidateKey(ctx context.Context, baseURL, apiKey string) ([]string, error) {
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(apiKey) == "" {
		return nil, providercatalogapi.ErrInvalidInput
	}
	endpoint := strings.TrimRight(baseURL, "/") + "/models"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", providercatalogapi.ErrUpstreamUnavailable, err)
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := a.client.Do(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", providercatalogapi.ErrUpstreamUnavailable, err)
	}
	switch {
	case resp.Status == http.StatusUnauthorized || resp.Status == http.StatusForbidden:
		return nil, providercatalogapi.ErrInvalidCredentials
	case resp.Status < 200 || resp.Status >= 300:
		return nil, fmt.Errorf("%w: upstream status %d", providercatalogapi.ErrUpstreamUnavailable, resp.Status)
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("%w: invalid upstream model listing", providercatalogapi.ErrUpstreamUnavailable)
	}
	keys := make([]string, 0, len(payload.Data)+len(payload.Models))
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			keys = append(keys, id)
		}
	}
	for _, item := range payload.Models {
		if id := strings.TrimSpace(item.ID); id != "" {
			keys = append(keys, id)
		}
	}
	return keys, nil
}

// providerCatalogInstaller translates one neutral install command into
// channeladmin api write calls. All business validation stays in channeladmin;
// no table or credential is read directly here.
type providerCatalogInstaller struct {
	admin channeladminapi.Admin
}

func (a providerCatalogInstaller) Install(ctx context.Context, req providercatalogapi.ChannelInstallRequest) (providercatalogapi.ChannelInstallResult, error) {
	channel, err := a.admin.CreateChannel(ctx, req.Actor, channeladminapi.ChannelWrite{
		Scope:             channeladminapi.ScopeSystem,
		Enabled:           req.Enabled,
		Name:              req.Name,
		BaseURL:           req.BaseURL,
		APIKey:            req.APIKey,
		APIFormat:         req.APIFormat,
		CatalogProviderID: req.ProviderID,
	})
	if err != nil {
		return providercatalogapi.ChannelInstallResult{}, err
	}
	installed := 0
	for _, model := range req.Models {
		saved, err := a.admin.SaveChannelModel(ctx, req.Actor, channeladminapi.ChannelModel{
			ChannelID:        channel.ID,
			ModelKey:         model.ModelKey,
			ProviderModelKey: model.ProviderModelKey,
			DisplayName:      model.DisplayName,
			Capability:       model.Capability,
			Protocol:         model.Protocol,
			Enabled:          true,
			CatalogModelKey:  model.ModelKey,
		})
		if err != nil {
			return providercatalogapi.ChannelInstallResult{}, err
		}
		for _, tier := range model.PriceTiers {
			_, err = a.admin.SavePriceTier(ctx, req.Actor, channeladminapi.PriceTier{
				ChannelModelID:                       saved.ID,
				Selector:                             priceTierSelectorFromMap(tier.Selector),
				BillingMode:                          tier.BillingMode,
				UnitPriceMicrocredits:                tier.Sale.Unit,
				InputTokenPriceMicrocredits:          tier.Sale.Input,
				OutputTokenPriceMicrocredits:         tier.Sale.Output,
				CachedTokenPriceMicrocredits:         tier.Sale.Cached,
				CacheWriteTokenPriceMicrocredits:     tier.Sale.CacheWrite,
				CostUnitPriceMicrocredits:            tier.Cost.Unit,
				CostInputTokenPriceMicrocredits:      tier.Cost.Input,
				CostOutputTokenPriceMicrocredits:     tier.Cost.Output,
				CostCachedTokenPriceMicrocredits:     tier.Cost.Cached,
				CostCacheWriteTokenPriceMicrocredits: tier.Cost.CacheWrite,
				CostConfigured:                       tier.PriceConfigured,
				PriceConfigured:                      tier.PriceConfigured,
				Enabled:                              tier.Enabled,
			})
			if err != nil {
				return providercatalogapi.ChannelInstallResult{}, err
			}
		}
		installed++
	}
	return providercatalogapi.ChannelInstallResult{
		ChannelID:           channel.ID,
		ChannelName:         channel.Name,
		InstalledModelCount: installed,
	}, nil
}

// providerCatalogProtocols projects the installed protocol registry onto the
// catalog's narrow support predicate.
type providerCatalogProtocols struct {
	registry interface {
		IsCapability(id string, capability string) bool
	}
}

func (a providerCatalogProtocols) Supported(protocol, capability string) bool {
	return a.registry.IsCapability(protocol, capability)
}

// providerCatalogInstalled counts installed channels by their catalog provider
// provenance through channeladmin's read-only directory port.
type providerCatalogInstalled struct {
	directory channeladminapi.Directory
}

func (a providerCatalogInstalled) Counts(ctx context.Context, providerIDs []string) (map[string]int, error) {
	channels, err := a.directory.Channels(ctx, channeladminapi.ScopeSystem, true)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(providerIDs))
	for _, id := range providerIDs {
		wanted[id] = true
	}
	counts := make(map[string]int, len(providerIDs))
	for _, channel := range channels {
		if wanted[channel.CatalogProviderID] {
			counts[channel.CatalogProviderID]++
		}
	}
	return counts, nil
}

// priceTierSelectorFromMap projects the provider catalog's neutral selector
// map onto channeladmin's typed selector. Known selector keys are copied into
// their explicit fields; every unrecognized key is preserved under Attributes
// rather than silently dropped.
func priceTierSelectorFromMap(raw map[string]any) channeladminapi.PriceTierSelector {
	selector := channeladminapi.PriceTierSelector{}
	for key, value := range raw {
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "resolution":
			selector.Resolution = selectorString(value)
		case "video_seconds", "videoseconds":
			selector.VideoSeconds = selectorInt(value)
		case "provider_model_key", "providermodelkey":
			selector.ProviderModelKey = selectorString(value)
		case "billing_mode", "billingmode":
			selector.BillingMode = selectorString(value)
		case "reference_video", "referencevideo":
			selector.ReferenceVideo = selectorBool(value)
		case "reference_seconds", "referenceseconds":
			selector.ReferenceSeconds = selectorInt(value)
		case "attributes":
			if attributes, ok := value.(map[string]any); ok {
				if selector.Attributes == nil {
					selector.Attributes = map[string]any{}
				}
				for attrKey, attrValue := range attributes {
					selector.Attributes[attrKey] = attrValue
				}
			}
		default:
			if selector.Attributes == nil {
				selector.Attributes = map[string]any{}
			}
			selector.Attributes[key] = value
		}
	}
	return selector
}

func selectorString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func selectorInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	default:
		return 0
	}
}

func selectorBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}
