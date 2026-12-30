package channeladmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/calllog"
	"bashart/backend/capability/channeladmin/channels"
	"bashart/backend/capability/channeladmin/pricingtier"
	"bashart/backend/capability/channeladmin/protocol"
	"bashart/backend/capability/channeladmin/transfer"
)

// Module is the channeladmin aggregate. All mutable facts live behind the
// injected Store; the URL policy and pure rule objects are immutable.
type Module struct {
	store         api.Store
	audit         api.Audit
	now           func() time.Time
	newID         func() (string, error)
	fetch         api.UpstreamFetcher
	probe         api.UpstreamProbe
	media         api.CallLogMediaSource
	billingOrders api.BillingOrderReader
	taskFacts     api.TaskFactsReader
	userNames     api.CallLogUserNameReader
	modelNames    api.CallLogModelNameReader
	mediaRecovery api.CallLogMediaRecoveryAdmin
	channels      *channels.T
	pricing       *pricingtier.T
	logs          *calllog.T
	transfer      *transfer.T
	protocol      *protocol.T
}

// New is the only constructor of capability/channeladmin.
func New(deps api.Deps) (*Module, error) {
	if deps.Store == nil || deps.Audit == nil || deps.Now == nil || deps.NewID == nil {
		return nil, fmt.Errorf("channeladmin: Store, Audit, Now and NewID are required")
	}
	ch, err := channels.New(channels.Deps{AllowInsecure: deps.AllowInsecureBaseURL, AllowPrivate: deps.AllowPrivateBaseURL, AllowedProxyHosts: deps.AllowedProxyHosts})
	if err != nil {
		return nil, err
	}
	pr, err := pricingtier.New(pricingtier.Deps{})
	if err != nil {
		return nil, err
	}
	cl, err := calllog.New(calllog.Deps{})
	if err != nil {
		return nil, err
	}
	tr, err := transfer.New(transfer.Deps{})
	if err != nil {
		return nil, err
	}
	proto, err := protocol.New(protocol.Deps{IDs: deps.AllowedProtocols})
	if err != nil {
		return nil, err
	}
	return &Module{store: deps.Store, audit: deps.Audit, now: deps.Now, newID: deps.NewID,
		fetch: deps.Fetch, probe: deps.Probe, media: deps.Media,
		billingOrders: deps.BillingOrders, taskFacts: deps.TaskFacts, userNames: deps.UserNames,
		modelNames:    deps.ModelNames,
		mediaRecovery: deps.MediaRecovery,
		channels:      ch, pricing: pr, logs: cl, transfer: tr, protocol: proto}, nil
}

func (m *Module) stamp() time.Time {
	return m.now().UTC()
}

func (m *Module) record(ctx context.Context, actor, action, targetID, summary string, metadata map[string]string) error {
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("%w: actor is required", api.ErrInvalidChannel)
	}
	if err := m.audit.Record(ctx, actor, action, "channel", targetID, summary, metadata); err != nil {
		return fmt.Errorf("channeladmin: audit: %w", err)
	}
	return nil
}

func requireActor(actor string) error {
	if strings.TrimSpace(actor) == "" {
		return fmt.Errorf("%w: actor is required", api.ErrInvalidChannel)
	}
	return nil
}

// CreateChannel validates and persists one system channel.
func (m *Module) CreateChannel(ctx context.Context, actor string, channel api.ChannelWrite) (api.Channel, error) {
	if strings.TrimSpace(actor) == "" {
		return api.Channel{}, fmt.Errorf("%w: actor is required", api.ErrInvalidChannel)
	}
	if strings.TrimSpace(channel.Scope) == "" {
		channel.Scope = api.ScopeSystem
	}
	if err := m.channels.Validate(channel); err != nil {
		return api.Channel{}, err
	}
	if strings.TrimSpace(channel.APIKey) == "" {
		return api.Channel{}, api.ErrSecretRequired
	}
	if strings.TrimSpace(channel.ID) == "" {
		id, err := m.newID()
		if err != nil {
			return api.Channel{}, err
		}
		channel.ID = id
	}
	now := m.stamp()
	channel.CreatedAt, channel.UpdatedAt = now, now
	created, err := m.store.CreateChannel(ctx, channel)
	if err != nil {
		return api.Channel{}, err
	}
	if err := m.record(ctx, actor, "channel.create", created.ID, "created system channel", map[string]string{"scope": created.Scope}); err != nil {
		return api.Channel{}, err
	}
	return created, nil
}

// UpdateChannel validates and updates one system channel.
func (m *Module) UpdateChannel(ctx context.Context, actor string, channel api.ChannelWrite) (api.Channel, error) {
	if err := requireActor(actor); err != nil {
		return api.Channel{}, err
	}
	if strings.TrimSpace(channel.ID) == "" {
		return api.Channel{}, fmt.Errorf("%w: id is required", api.ErrInvalidChannel)
	}
	if strings.TrimSpace(channel.Scope) == "" {
		channel.Scope = api.ScopeSystem
	}
	if err := m.channels.Validate(channel); err != nil {
		return api.Channel{}, err
	}
	channel.UpdatedAt = m.stamp()
	if channel.CreatedAt.IsZero() {
		channel.CreatedAt = channel.UpdatedAt
	}
	updated, err := m.store.UpdateChannel(ctx, channel)
	if err != nil {
		return api.Channel{}, err
	}
	if err := m.record(ctx, actor, "channel.update", updated.ID, "updated system channel", nil); err != nil {
		return api.Channel{}, err
	}
	return updated, nil
}

// DeleteChannel soft-deletes a system channel.
func (m *Module) DeleteChannel(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", api.ErrInvalidChannel)
	}
	if err := m.store.DeleteChannel(ctx, id, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "channel.delete", id, "deleted system channel", nil)
}

// UpdateChannelEnabled toggles a channel.
func (m *Module) UpdateChannelEnabled(ctx context.Context, actor, id string, enabled bool) (api.Channel, error) {
	if err := requireActor(actor); err != nil {
		return api.Channel{}, err
	}
	updated, err := m.store.UpdateChannelEnabled(ctx, id, enabled, m.stamp())
	if err != nil {
		return api.Channel{}, err
	}
	if err := m.record(ctx, actor, "channel.enabled", id, "changed channel enabled state", map[string]string{"enabled": fmt.Sprint(enabled)}); err != nil {
		return api.Channel{}, err
	}
	return updated, nil
}

// UpdateConcurrencyLimit updates the channel concurrency limit.
func (m *Module) UpdateConcurrencyLimit(ctx context.Context, actor, id string, limit int) (api.Channel, error) {
	if err := requireActor(actor); err != nil {
		return api.Channel{}, err
	}
	if limit < 0 {
		return api.Channel{}, fmt.Errorf("%w: concurrency limit cannot be negative", api.ErrInvalidChannel)
	}
	updated, err := m.store.UpdateConcurrencyLimit(ctx, id, limit, m.stamp())
	if err != nil {
		return api.Channel{}, err
	}
	if err := m.record(ctx, actor, "channel.concurrency_limit", id, "updated concurrency limit", map[string]string{"limit": fmt.Sprint(limit)}); err != nil {
		return api.Channel{}, err
	}
	return updated, nil
}

// SaveChannelModel inserts or updates one model row for a system channel. The
// price/capability versions are server-managed: a price-related change bumps
// price_version, a capability_config change bumps capability_version for the
// text/image/video capabilities, and other edits leave the versions untouched.
func (m *Module) SaveChannelModel(ctx context.Context, actor string, write api.ChannelModelWrite) (api.ChannelModel, error) {
	if strings.TrimSpace(actor) == "" {
		return api.ChannelModel{}, fmt.Errorf("%w: actor is required", api.ErrInvalidModel)
	}
	if strings.TrimSpace(write.ChannelID) == "" || strings.TrimSpace(write.ModelKey) == "" || strings.TrimSpace(write.Capability) == "" || strings.TrimSpace(write.Protocol) == "" {
		return api.ChannelModel{}, fmt.Errorf("%w: channel_id, model_key, capability and protocol are required", api.ErrInvalidModel)
	}
	channel, err := m.store.Channel(ctx, write.ChannelID)
	if err != nil {
		return api.ChannelModel{}, err
	}
	if channel.Scope != api.ScopeSystem {
		return api.ChannelModel{}, api.ErrScopeForbidden
	}
	if write.UnitPriceMicrocredits < 0 || write.InputTokenPriceMicrocredits < 0 || write.OutputTokenPriceMicrocredits < 0 ||
		write.CachedTokenPriceMicrocredits < 0 || write.CacheWriteTokenPriceMicrocredits < 0 {
		return api.ChannelModel{}, fmt.Errorf("%w: prices must be non-negative", api.ErrInvalidModel)
	}
	currency, err := normalizePriceCurrency(write.PriceCurrency)
	if err != nil {
		return api.ChannelModel{}, err
	}

	model := api.ChannelModel{
		ChannelID:                        write.ChannelID,
		ModelKey:                         write.ModelKey,
		ProviderModelKey:                 write.ProviderModelKey,
		DisplayName:                      write.DisplayName,
		ChannelLabel:                     write.ChannelLabel,
		Tags:                             write.Tags,
		Description:                      write.Description,
		SortOrder:                        write.SortOrder,
		Icon:                             write.Icon,
		Capability:                       write.Capability,
		Protocol:                         write.Protocol,
		BillingMode:                      write.BillingMode,
		UnitPriceMicrocredits:            write.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:      write.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     write.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:     write.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: write.CacheWriteTokenPriceMicrocredits,
		PriceConfigured:                  write.PriceConfigured,
		Enabled:                          write.Enabled,
		PriceCurrency:                    currency,
		CapabilityConfig:                 write.CapabilityConfig,
		CatalogModelKey:                  write.CatalogModelKey,
		ReferenceVideoBilling:             write.ReferenceVideoBilling,
	}

	existing, lookupErr := m.store.ChannelModel(ctx, write.ChannelID, write.ModelKey)
	now := m.stamp()
	switch {
	case lookupErr == nil:
		model.ID = existing.ID
		model.CreatedAt = existing.CreatedAt
		model.Revision = existing.Revision + 1
		model.PriceVersion = existing.PriceVersion
		if priceChanged(existing, model) {
			model.PriceVersion = existing.PriceVersion + 1
		}
		model.CapabilityVersion = existing.CapabilityVersion
		if isConfigCapability(model.Capability) {
			if !bytes.Equal(normalizeRawMessage(existing.CapabilityConfig), normalizeRawMessage(model.CapabilityConfig)) {
				model.CapabilityVersion = existing.CapabilityVersion + 1
			}
		} else {
			model.CapabilityVersion = 0
		}
	case errors.Is(lookupErr, api.ErrNotFound):
		id, idErr := m.newID()
		if idErr != nil {
			return api.ChannelModel{}, idErr
		}
		model.ID = id
		model.PriceVersion = 1
		model.CapabilityVersion = 0
		model.CreatedAt, model.UpdatedAt = now, now
	default:
		return api.ChannelModel{}, lookupErr
	}

	saved, err := m.store.SaveChannelModel(ctx, model)
	if err != nil {
		return api.ChannelModel{}, err
	}
	if err := m.record(ctx, actor, "channel_model.save", saved.ID, "saved channel model", map[string]string{"channel_id": saved.ChannelID, "model_key": saved.ModelKey}); err != nil {
		return api.ChannelModel{}, err
	}
	return saved, nil
}

// normalizePriceCurrency trims and validates the price currency. An empty
// value defaults to credits; the closed legal set is credits / USD / CNY.
func normalizePriceCurrency(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "", "CREDITS":
		return api.PriceCurrencyCredits, nil
	case api.PriceCurrencyUSD:
		return api.PriceCurrencyUSD, nil
	case api.PriceCurrencyCNY:
		return api.PriceCurrencyCNY, nil
	default:
		return "", fmt.Errorf("%w: invalid price currency %q", api.ErrInvalidModel, raw)
	}
}

// priceChanged reports whether the update touches any price leg, billing mode,
// price-configured flag or currency, which is what bumps price_version.
func priceChanged(existing, next api.ChannelModel) bool {
	return existing.UnitPriceMicrocredits != next.UnitPriceMicrocredits ||
		existing.InputTokenPriceMicrocredits != next.InputTokenPriceMicrocredits ||
		existing.OutputTokenPriceMicrocredits != next.OutputTokenPriceMicrocredits ||
		existing.CachedTokenPriceMicrocredits != next.CachedTokenPriceMicrocredits ||
		existing.CacheWriteTokenPriceMicrocredits != next.CacheWriteTokenPriceMicrocredits ||
		existing.BillingMode != next.BillingMode ||
		existing.PriceConfigured != next.PriceConfigured ||
		existing.PriceCurrency != next.PriceCurrency
}

// isConfigCapability reports whether the capability carries a validated
// capability_config (text / image / video); other capabilities keep the
// capability version at zero.
func isConfigCapability(capability string) bool {
	switch capability {
	case "text", "image", "video":
		return true
	}
	return false
}

// normalizeRawMessage makes an empty/absent capability config comparable: nil
// and an empty JSON document are treated as equal.
func normalizeRawMessage(raw json.RawMessage) []byte {
	if len(raw) == 0 {
		return nil
	}
	return bytes.TrimSpace(raw)
}

// DeleteChannelModel soft-deletes a channel model.
func (m *Module) DeleteChannelModel(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", api.ErrInvalidModel)
	}
	if err := m.store.DeleteChannelModel(ctx, id, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "channel_model.delete", id, "deleted channel model", nil)
}

// ToggleChannelModel enables or disables one live channel model.
func (m *Module) ToggleChannelModel(ctx context.Context, actor, channelModelID string, enabled bool) (api.ChannelModel, error) {
	if err := requireActor(actor); err != nil {
		return api.ChannelModel{}, err
	}
	if strings.TrimSpace(channelModelID) == "" {
		return api.ChannelModel{}, fmt.Errorf("%w: id is required", api.ErrInvalidModel)
	}
	updated, err := m.store.ToggleChannelModelEnabled(ctx, channelModelID, enabled, m.stamp())
	if err != nil {
		return api.ChannelModel{}, err
	}
	if err := m.record(ctx, actor, "channel_model.toggle", updated.ID, "changed channel model enabled state",
		map[string]string{"enabled": fmt.Sprint(enabled)}); err != nil {
		return api.ChannelModel{}, err
	}
	return updated, nil
}

// ReorderChannels replaces the display order of every active system channel.
func (m *Module) ReorderChannels(ctx context.Context, actor string, ids []string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	cleaned := normalizeIDOrder(ids)
	if len(cleaned) == 0 {
		return fmt.Errorf("%w: ids are required", api.ErrInvalidChannel)
	}
	if err := m.store.ReorderChannels(ctx, cleaned, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "channel.reorder", "", "reordered channels",
		map[string]string{"count": fmt.Sprint(len(cleaned))})
}

// ReorderChannelModels replaces the display order of every active model of a channel.
func (m *Module) ReorderChannelModels(ctx context.Context, actor, channelID string, ids []string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(channelID) == "" {
		return fmt.Errorf("%w: channel_id is required", api.ErrInvalidModel)
	}
	cleaned := normalizeIDOrder(ids)
	if len(cleaned) == 0 {
		return fmt.Errorf("%w: ids are required", api.ErrInvalidModel)
	}
	if err := m.store.ReorderChannelModels(ctx, channelID, cleaned, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "channel_model.reorder", channelID, "reordered channel models",
		map[string]string{"count": fmt.Sprint(len(cleaned))})
}

// FetchUpstreamModels lists upstream model candidates through the injected
// neutral outbound fetcher. It never opens a direct connection.
func (m *Module) FetchUpstreamModels(ctx context.Context, actor, channelID string) ([]api.UpstreamModelCandidate, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	if m.fetch == nil {
		return nil, api.ErrOutboundUnavailable
	}
	if strings.TrimSpace(channelID) == "" {
		return nil, fmt.Errorf("%w: channel_id is required", api.ErrInvalidChannel)
	}
	creds, err := m.store.Credentials(ctx, channelID)
	if err != nil {
		return nil, err
	}
	candidates, err := m.fetch.FetchModelList(ctx, creds)
	if err != nil {
		return nil, err
	}
	_ = m.record(ctx, actor, "channel.upstream.fetch", channelID, "listed upstream models",
		map[string]string{"count": fmt.Sprint(len(candidates))})
	return candidates, nil
}

// ImportUpstreamModels upserts the selected upstream candidates as channel models.
func (m *Module) ImportUpstreamModels(ctx context.Context, actor, channelID string, candidates []api.UpstreamModelCandidate) ([]api.ChannelModel, error) {
	if err := requireActor(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(channelID) == "" {
		return nil, fmt.Errorf("%w: channel_id is required", api.ErrInvalidChannel)
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("%w: candidates are required", api.ErrInvalidModel)
	}
	channel, err := m.store.Channel(ctx, channelID)
	if err != nil {
		return nil, err
	}
	if channel.Scope != api.ScopeSystem {
		return nil, api.ErrScopeForbidden
	}
	saved := make([]api.ChannelModel, 0, len(candidates))
	for _, candidate := range candidates {
		candidate.ModelKey = strings.TrimSpace(candidate.ModelKey)
		capability := strings.TrimSpace(candidate.Capability)
		protocol := strings.TrimSpace(candidate.Protocol)
		if candidate.ModelKey == "" {
			return nil, fmt.Errorf("%w: model_key is required", api.ErrInvalidModel)
		}
		if capability == "" || protocol == "" {
			return nil, fmt.Errorf("%w: capability and protocol are required", api.ErrInvalidModel)
		}
		now := m.stamp()
		id, err := m.newID()
		if err != nil {
			return nil, err
		}
		model := api.ChannelModel{
			ID: id, ChannelID: channelID, ModelKey: candidate.ModelKey,
			DisplayName: candidate.DisplayName, Capability: capability, Protocol: protocol,
			Enabled: true, PriceCurrency: "credits",
			CreatedAt: now, UpdatedAt: now,
		}
		stored, err := m.store.SaveChannelModel(ctx, model)
		if err != nil {
			return nil, err
		}
		saved = append(saved, stored)
	}
	if err := m.record(ctx, actor, "channel.upstream.import", channelID, "imported upstream models",
		map[string]string{"count": fmt.Sprint(len(saved))}); err != nil {
		return nil, err
	}
	return saved, nil
}

// TestChannelModel runs a neutral upstream probe for one channel model.
func (m *Module) TestChannelModel(ctx context.Context, actor, channelModelID string) (api.ProbeResult, error) {
	if err := requireActor(actor); err != nil {
		return api.ProbeResult{}, err
	}
	if m.probe == nil {
		return api.ProbeResult{}, api.ErrOutboundUnavailable
	}
	if strings.TrimSpace(channelModelID) == "" {
		return api.ProbeResult{}, fmt.Errorf("%w: id is required", api.ErrInvalidModel)
	}
	if _, err := m.store.ChannelModelByID(ctx, channelModelID); err != nil {
		return api.ProbeResult{}, err
	}
	result, err := m.probe.Probe(ctx, channelModelID)
	if err != nil {
		return api.ProbeResult{}, err
	}
	_ = m.record(ctx, actor, "channel_model.probe", channelModelID, "probed channel model",
		map[string]string{"ok": fmt.Sprint(result.OK)})
	return result, nil
}

// normalizeIDOrder trims, drops empty entries and removes duplicates while
// preserving first-seen order.
func normalizeIDOrder(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// SavePriceTier normalizes the selector, validates and persists one tier.
func (m *Module) SavePriceTier(ctx context.Context, actor string, tier api.PriceTier) (api.PriceTier, error) {
	if strings.TrimSpace(actor) == "" {
		return api.PriceTier{}, fmt.Errorf("%w: actor is required", api.ErrInvalidPriceTier)
	}
	if _, err := m.store.ChannelModelByID(ctx, tier.ChannelModelID); err != nil {
		return api.PriceTier{}, err
	}
	selector, err := mergePriceTierSelector(tier)
	if err != nil {
		return api.PriceTier{}, err
	}
	key, err := m.pricing.Normalize(selector)
	if err != nil {
		return api.PriceTier{}, err
	}
	tier.SelectorKey = key
	tier.Selector = selector
	if err := m.pricing.Validate(tier); err != nil {
		return api.PriceTier{}, err
	}
	if strings.TrimSpace(tier.ID) == "" {
		id, err := m.newID()
		if err != nil {
			return api.PriceTier{}, err
		}
		tier.ID = id
	}
	now := m.stamp()
	tier.CreatedAt, tier.UpdatedAt = now, now
	saved, err := m.store.SavePriceTier(ctx, tier)
	if err != nil {
		return api.PriceTier{}, err
	}
	if err := m.record(ctx, actor, "price_tier.save", saved.ID, "saved price tier", map[string]string{"channel_model_id": saved.ChannelModelID, "selector_key": saved.SelectorKey}); err != nil {
		return api.PriceTier{}, err
	}
	return saved, nil
}

// DeletePriceTier soft-deletes one price tier.
func (m *Module) DeletePriceTier(ctx context.Context, actor, id string) error {
	if err := requireActor(actor); err != nil {
		return err
	}
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: id is required", api.ErrInvalidPriceTier)
	}
	if err := m.store.DeletePriceTier(ctx, id, m.stamp()); err != nil {
		return err
	}
	return m.record(ctx, actor, "price_tier.delete", id, "deleted price tier", nil)
}

// mergePriceTierSelector overlays the non-zero top-level tier columns onto the
// typed selector and validates selector attributes and seconds. Unknown keys
// are rejected by the strict JSON decoder at the HTTP boundary; this function
// only guards the selector shape.
func mergePriceTierSelector(tier api.PriceTier) (api.PriceTierSelector, error) {
	selector := tier.Selector
	if strings.TrimSpace(tier.Resolution) != "" {
		selector.Resolution = tier.Resolution
	}
	if tier.VideoSeconds > 0 {
		selector.VideoSeconds = tier.VideoSeconds
	}
	if strings.TrimSpace(tier.ProviderModelKey) != "" {
		selector.ProviderModelKey = tier.ProviderModelKey
	}
	if strings.TrimSpace(tier.BillingMode) != "" {
		selector.BillingMode = tier.BillingMode
	}
	if tier.ReferenceVideoUnitPriceMicrocredits > 0 || tier.ReferenceVideoOutputTokenPriceMicrocredits > 0 || selector.ReferenceSeconds > 0 {
		selector.ReferenceVideo = true
	}
	for key, value := range selector.Attributes {
		trimmed := bytes.TrimSpace(value)
		if strings.TrimSpace(key) == "" || len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return api.PriceTierSelector{}, fmt.Errorf("%w: selector attribute keys and values are required", api.ErrInvalidPriceTier)
		}
	}
	if selector.ReferenceSeconds < 0 || selector.VideoSeconds < 0 {
		return api.PriceTierSelector{}, fmt.Errorf("%w: selector seconds cannot be negative", api.ErrInvalidPriceTier)
	}
	return selector, nil
}

// Channel returns one display snapshot.
func (m *Module) Channel(ctx context.Context, id string) (api.Channel, error) {
	return m.store.Channel(ctx, id)
}

// Channels lists system channels in display form.
func (m *Module) Channels(ctx context.Context, scope string, includeDisabled bool) ([]api.Channel, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		scope = api.ScopeSystem
	}
	if scope != api.ScopeSystem {
		return nil, api.ErrScopeForbidden
	}
	return m.store.Channels(ctx, scope, includeDisabled)
}

// ChannelModel resolves one active model by its channel key.
func (m *Module) ChannelModel(ctx context.Context, channelID, modelKey string) (api.ChannelModel, error) {
	return m.store.ChannelModel(ctx, channelID, modelKey)
}

// ChannelModelByID resolves one model by id.
func (m *Module) ChannelModelByID(ctx context.Context, id string) (api.ChannelModel, error) {
	return m.store.ChannelModelByID(ctx, id)
}

// ChannelModelAccess projects the live access facts routing applies to one
// channel model. An absent or soft-deleted channel model or channel, or a
// channel outside ScopeSystem, is ErrNotFound; storage errors propagate as is.
func (m *Module) ChannelModelAccess(ctx context.Context, channelModelID string) (api.ChannelModelAccess, error) {
	model, err := m.store.ChannelModelByID(ctx, channelModelID)
	if err != nil {
		return api.ChannelModelAccess{}, err
	}
	channel, err := m.store.Channel(ctx, model.ChannelID)
	if err != nil {
		return api.ChannelModelAccess{}, err
	}
	if channel.Scope != api.ScopeSystem {
		return api.ChannelModelAccess{}, api.ErrNotFound
	}
	return api.ChannelModelAccess{
		ChannelID: channel.ID, ChannelModelEnabled: model.Enabled, ChannelEnabled: channel.Enabled,
		CapabilityConfig: model.CapabilityConfig,
	}, nil
}

// ChannelModels lists models of a channel.
func (m *Module) ChannelModels(ctx context.Context, channelID string, includeDisabled bool) ([]api.ChannelModel, error) {
	return m.store.ChannelModels(ctx, channelID, includeDisabled)
}

// ChannelModelSnapshot returns the cross-channel aggregate projection used by
// the admin channel directory. It never carries credentials.
func (m *Module) ChannelModelSnapshot(ctx context.Context, includeDisabled bool) ([]api.ChannelModelRow, error) {
	return m.store.ChannelModelSnapshot(ctx, includeDisabled)
}

// ChannelHealth returns the on-read health aggregate across channels. Figures
// are computed from stored call logs; no background polling is introduced.
func (m *Module) ChannelHealth(ctx context.Context) ([]api.ChannelHealthSnapshot, error) {
	now := m.stamp()
	return m.store.ChannelHealth(ctx, now.Add(-24*time.Hour), now.Add(-7*24*time.Hour))
}

// ChannelModelHealth returns the on-read per-model health aggregate. Figures
// are computed from stored call logs; no background polling is introduced.
func (m *Module) ChannelModelHealth(ctx context.Context, channelID string) ([]api.ChannelModelHealthSnapshot, error) {
	now := m.stamp()
	return m.store.ChannelModelHealth(ctx, now.Add(-24*time.Hour), now.Add(-7*24*time.Hour), channelID)
}

// PriceTier returns one tier by id.
func (m *Module) PriceTier(ctx context.Context, id string) (api.PriceTier, error) {
	return m.store.PriceTier(ctx, id)
}

// PriceTiers lists tiers of one channel model.
func (m *Module) PriceTiers(ctx context.Context, channelModelID string, includeDisabled bool) ([]api.PriceTier, error) {
	return m.store.PriceTiers(ctx, channelModelID, includeDisabled)
}

// MatchPriceTier picks the effective tier for a selector.
func (m *Module) MatchPriceTier(ctx context.Context, channelModelID string, selector api.PriceTierSelector) (api.PriceTier, error) {
	tiers, err := m.store.PriceTiers(ctx, channelModelID, false)
	if err != nil {
		return api.PriceTier{}, err
	}
	return m.pricing.Select(tiers, selector)
}

// Credentials is the protected route used only by the trusted execution adapter.
func (m *Module) Credentials(ctx context.Context, channelID string) (api.ChannelCredentials, error) {
	return m.store.Credentials(ctx, channelID)
}

// Log sanitizes and persists one upstream call log row.
func (m *Module) Log(ctx context.Context, entry api.ApiCallLog) error {
	sanitized, err := m.logs.Sanitize(entry)
	if err != nil {
		return err
	}
	if strings.TrimSpace(sanitized.ID) == "" {
		id, idErr := m.newID()
		if idErr != nil {
			return idErr
		}
		sanitized.ID = id
	}
	if sanitized.CreatedAt.IsZero() {
		sanitized.CreatedAt = m.stamp()
	}
	return m.store.InsertCallLog(ctx, sanitized)
}

// CallLogs returns one filtered page of upstream call logs. The shared
// near-30-day default window and the 366-day upper bound are applied here; the
// list axis does not project task facts (detail-only).
func (m *Module) CallLogs(ctx context.Context, filter api.CallLogQuery) (api.CallLogPage, error) {
	from, to, err := normalizeCallLogWindow(filter.From, filter.To, m.stamp())
	if err != nil {
		return api.CallLogPage{}, err
	}
	filter.From, filter.To = from, to
	items, total, err := m.store.CallLogs(ctx, filter)
	if err != nil {
		return api.CallLogPage{}, err
	}
	items, err = m.projectCallLogs(ctx, items, false)
	if err != nil {
		return api.CallLogPage{}, err
	}
	page := filter.Page
	if page < 1 {
		page = 1
	}
	return api.CallLogPage{Items: items, Total: total, Page: page}, nil
}

// CallLogByID returns one call log by id. The detail axis projects the task
// facts, channel name, user display name, billing snapshot and the desensitized
// upstream base URL in addition to the produced media. A nil optional port
// leaves its projection fields empty; a non-nil port error propagates.
func (m *Module) CallLogByID(ctx context.Context, id string) (api.ApiCallLog, error) {
	entry, err := m.store.CallLogByID(ctx, id)
	if err != nil {
		return entry, err
	}
	projected, err := m.projectCallLogs(ctx, []api.ApiCallLog{entry}, true)
	if err != nil {
		return api.ApiCallLog{}, err
	}
	entry = projected[0]
	if channel, channelErr := m.store.Channel(ctx, entry.ChannelID); channelErr == nil {
		entry.UpstreamBaseURL = displayBaseURL(channel.BaseURL)
	}
	if m.media != nil {
		if ref, locateErr := m.media.LocateLogMedia(ctx, entry); locateErr == nil {
			entry.MediaResourceID = ref.ResourceID
			entry.MediaKind = ref.Kind
			entry.MediaName = ref.Name
		}
	}
	return entry, nil
}

// CallLogMedia resolves and reads the produced media for one call log. A nil
// media source fails closed; owner mismatches and missing resources surface
// ErrNotFound through the source. The metadata is an internal seam; the
// handler streams the raw bytes directly.
func (m *Module) CallLogMedia(ctx context.Context, id string) (api.CallLogMediaMeta, []byte, error) {
	if m.media == nil {
		return api.CallLogMediaMeta{}, nil, api.ErrOutboundUnavailable
	}
	entry, err := m.store.CallLogByID(ctx, id)
	if err != nil {
		return api.CallLogMediaMeta{}, nil, err
	}
	ref, err := m.media.LocateLogMedia(ctx, entry)
	if err != nil {
		return api.CallLogMediaMeta{}, nil, err
	}
	data, err := m.media.ReadLogMedia(ctx, ref)
	if err != nil {
		return api.CallLogMediaMeta{}, nil, err
	}
	return api.CallLogMediaMeta{Kind: ref.Kind, Name: ref.Name, MimeType: ref.MimeType}, data, nil
}

// CallLogStats aggregates the filtered call log. The shared near-30-day
// default window and the 366-day upper bound apply here as well.
func (m *Module) CallLogStats(ctx context.Context, filter api.CallLogQuery) (api.CallLogStats, error) {
	from, to, err := normalizeCallLogWindow(filter.From, filter.To, m.stamp())
	if err != nil {
		return api.CallLogStats{}, err
	}
	filter.From, filter.To = from, to
	return m.store.CallLogStats(ctx, filter)
}

// CallLogAnalytics resolves the shared default time window, validates it and
// delegates the aggregate read to the analytics store. A store that does not
// implement the narrow analytics port fails closed with ErrOutboundUnavailable
// (503).
func (m *Module) CallLogAnalytics(ctx context.Context, filter api.CallLogQuery) (api.CallLogAnalytics, error) {
	store, ok := m.store.(api.CallLogAnalyticsStore)
	if !ok {
		return api.CallLogAnalytics{}, fmt.Errorf("channeladmin: analytics store is not wired: %w", api.ErrOutboundUnavailable)
	}
	from, to, err := normalizeCallLogWindow(filter.From, filter.To, m.stamp())
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	filter.From, filter.To = from, to
	out, err := store.CallLogAnalytics(ctx, filter)
	if err != nil {
		return api.CallLogAnalytics{}, err
	}
	if err := m.projectAnalyticsUserNames(ctx, out.Users); err != nil {
		return api.CallLogAnalytics{}, err
	}
	return out, nil
}

// ExportChannels builds a credential-free portable envelope for the selected
// channels (all system channels when ids is empty). It reads only display DTOs
// and price tiers; Credentials is never consulted.
func (m *Module) ExportChannels(ctx context.Context, actor string, ids []string) (api.ChannelTransferFile, error) {
	if err := requireActor(actor); err != nil {
		return api.ChannelTransferFile{}, err
	}
	channels, err := m.store.Channels(ctx, api.ScopeSystem, true)
	if err != nil {
		return api.ChannelTransferFile{}, err
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			wanted[id] = true
		}
	}
	payload := api.ChannelTransferFile{Format: api.FormatBashart, Version: api.TransferVersion, ExportedAt: m.stamp()}
	for _, channel := range channels {
		if len(wanted) > 0 && !wanted[channel.ID] {
			continue
		}
		models, err := m.store.ChannelModels(ctx, channel.ID, true)
		if err != nil {
			return api.ChannelTransferFile{}, err
		}
		entry := exportChannel(channel)
		entry.Models = make([]api.ChannelTransferModel, 0, len(models))
		for _, model := range models {
			item := exportModel(model)
			tiers, err := m.store.PriceTiers(ctx, model.ID, true)
			if err != nil {
				return api.ChannelTransferFile{}, err
			}
			item.Tiers = make([]api.ChannelTransferTier, 0, len(tiers))
			for _, tier := range tiers {
				item.Tiers = append(item.Tiers, exportTier(tier))
			}
			entry.Models = append(entry.Models, item)
		}
		payload.Channels = append(payload.Channels, entry)
	}
	if err := m.transfer.ValidateEnvelope(payload); err != nil {
		return api.ChannelTransferFile{}, err
	}
	if err := m.record(ctx, actor, "channel.export", "", "exported system channels",
		map[string]string{"count": fmt.Sprint(len(payload.Channels))}); err != nil {
		return api.ChannelTransferFile{}, err
	}
	return payload, nil
}

// ImportChannels upserts a validated envelope. Rules are enforced by the
// transfer sub-package (format/version/size/identity); URL safety reuses the
// channels validator; price tiers reuse the pricing normalizer. Per-item
// failures are collected rather than aborting the whole import.
func (m *Module) ImportChannels(ctx context.Context, actor string, payload api.ChannelTransferFile) (api.ChannelTransferResult, error) {
	if err := requireActor(actor); err != nil {
		return api.ChannelTransferResult{}, err
	}
	if err := m.transfer.ValidateEnvelope(payload); err != nil {
		return api.ChannelTransferResult{}, err
	}
	existing, err := m.store.Channels(ctx, api.ScopeSystem, true)
	if err != nil {
		return api.ChannelTransferResult{}, err
	}
	byName := map[string]api.Channel{}
	for _, channel := range existing {
		if _, dup := byName[channel.Name]; !dup {
			byName[channel.Name] = channel
		}
	}
	result := api.ChannelTransferResult{CreatedChannels: []string{}, UpdatedChannels: []string{}, Errors: []string{}}
	for _, imported := range payload.Channels {
		name := strings.TrimSpace(imported.Name)
		channelID, created, err := m.importOneChannel(ctx, name, imported, byName)
		if err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("channel %s: %v", name, err))
			continue
		}
		if created {
			result.CreatedChannels = append(result.CreatedChannels, name)
		} else {
			result.UpdatedChannels = append(result.UpdatedChannels, name)
		}
		for _, importedModel := range imported.Models {
			saved, err := m.importOneModel(ctx, channelID, importedModel)
			if err != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("channel %s model %s: %v", name, importedModel.ModelKey, err))
				continue
			}
			result.SavedModels++
			for ti, tier := range importedModel.Tiers {
				if err := m.importOneTier(ctx, saved.ID, tier); err != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("channel %s model %s tier %d: %v", name, importedModel.ModelKey, ti, err))
					continue
				}
				result.SavedTiers++
			}
		}
	}
	if err := m.record(ctx, actor, "channel.import", "", "imported system channels", map[string]string{
		"created": fmt.Sprint(len(result.CreatedChannels)),
		"updated": fmt.Sprint(len(result.UpdatedChannels)),
		"models":  fmt.Sprint(result.SavedModels),
		"errors":  fmt.Sprint(len(result.Errors)),
	}); err != nil {
		return api.ChannelTransferResult{}, err
	}
	return result, nil
}

// importOneChannel creates or updates one channel. Imported envelopes carry no
// credentials: new channels get an empty key (admin fills it later), updates
// preserve the stored key through store.UpdateChannel's merge semantics.
func (m *Module) importOneChannel(ctx context.Context, name string, imported api.ChannelTransferChannel, byName map[string]api.Channel) (string, bool, error) {
	write := api.ChannelWrite{
		Scope: api.ScopeSystem, Enabled: imported.Enabled, Name: name,
		SortOrder: imported.SortOrder, BaseURL: imported.BaseURL, APIFormat: imported.APIFormat,
		ConcurrencyLimit: imported.ConcurrencyLimit, ProxyURL: imported.ProxyURL,
		CatalogProviderID: imported.CatalogProviderID,
	}
	// Reuse URL/name validation without the secret requirement: the envelope is
	// intentionally credential-free.
	if err := m.channels.Validate(write); err != nil {
		return "", false, err
	}
	if existing, ok := byName[name]; ok {
		write.ID = existing.ID
		updated, err := m.store.UpdateChannel(ctx, write)
		if err != nil {
			return "", false, err
		}
		return updated.ID, false, nil
	}
	id, err := m.newID()
	if err != nil {
		return "", false, err
	}
	now := m.stamp()
	write.ID = id
	write.CreatedAt, write.UpdatedAt = now, now
	created, err := m.store.CreateChannel(ctx, write)
	if err != nil {
		return "", false, err
	}
	byName[name] = created
	return created.ID, true, nil
}

func (m *Module) importOneModel(ctx context.Context, channelID string, imported api.ChannelTransferModel) (api.ChannelModel, error) {
	id, err := m.newID()
	if err != nil {
		return api.ChannelModel{}, err
	}
	now := m.stamp()
	currency := imported.PriceCurrency
	if currency == "" {
		currency = "credits"
	}
	model := api.ChannelModel{
		ID: id, ChannelID: channelID, ModelKey: strings.TrimPrefix(strings.TrimSpace(imported.ModelKey), "models/"),
		ProviderModelKey: imported.ProviderModelKey, DisplayName: imported.DisplayName, ChannelLabel: imported.ChannelLabel,
		Tags: imported.Tags, Description: imported.Description, Icon: imported.Icon, SortOrder: imported.SortOrder,
		Capability: imported.Capability, Protocol: imported.Protocol, BillingMode: imported.BillingMode,
		UnitPriceMicrocredits: imported.UnitPriceMicrocredits, InputTokenPriceMicrocredits: imported.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits: imported.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: imported.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: imported.CacheWriteTokenPriceMicrocredits,
		PriceConfigured:                  imported.PriceConfigured, Enabled: imported.Enabled, PriceCurrency: currency,
		CapabilityConfig: imported.CapabilityConfig, ReferenceVideoBilling: imported.ReferenceVideoBilling,
		CreatedAt: now, UpdatedAt: now,
	}
	return m.store.SaveChannelModel(ctx, model)
}

func (m *Module) importOneTier(ctx context.Context, channelModelID string, imported api.ChannelTransferTier) error {
	selector := imported.Selector
	if imported.Resolution != "" {
		selector.Resolution = imported.Resolution
	}
	if imported.VideoSeconds > 0 {
		selector.VideoSeconds = imported.VideoSeconds
	}
	if imported.ProviderModelKey != "" {
		selector.ProviderModelKey = imported.ProviderModelKey
	}
	if imported.BillingMode != "" {
		selector.BillingMode = imported.BillingMode
	}
	key, err := m.pricing.Normalize(selector)
	if err != nil {
		return err
	}
	now := m.stamp()
	id, err := m.newID()
	if err != nil {
		return err
	}
	tier := api.PriceTier{
		ID: id, ChannelModelID: channelModelID, SelectorKey: key,
		Selector: selector, Resolution: selector.Resolution, VideoSeconds: selector.VideoSeconds,
		ProviderModelKey: selector.ProviderModelKey, BillingMode: selector.BillingMode,
		UnitPriceMicrocredits: imported.UnitPriceMicrocredits, InputTokenPriceMicrocredits: imported.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits: imported.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: imported.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:     imported.CacheWriteTokenPriceMicrocredits,
		CostUnitPriceMicrocredits:            imported.CostUnitPriceMicrocredits,
		CostInputTokenPriceMicrocredits:      imported.CostInputTokenPriceMicrocredits,
		CostOutputTokenPriceMicrocredits:     imported.CostOutputTokenPriceMicrocredits,
		CostCachedTokenPriceMicrocredits:     imported.CostCachedTokenPriceMicrocredits,
		CostCacheWriteTokenPriceMicrocredits: imported.CostCacheWriteTokenPriceMicrocredits,
		CostConfigured:                       imported.CostConfigured,
		TokenPriceRulesEnabled:               imported.TokenPriceRulesEnabled, TokenPriceRules: imported.TokenPriceRules,
		ReferenceVideoUnitPriceMicrocredits:        imported.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: imported.ReferenceVideoOutputTokenPriceMicrocredits,
		PriceConfigured: imported.PriceConfigured, Enabled: imported.Enabled, PriceVersion: imported.PriceVersion,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := m.pricing.Validate(tier); err != nil {
		return err
	}
	_, err = m.store.SavePriceTier(ctx, tier)
	return err
}

func exportChannel(channel api.Channel) api.ChannelTransferChannel {
	return api.ChannelTransferChannel{
		Name: channel.Name, BaseURL: channel.BaseURL, APIFormat: channel.APIFormat,
		SortOrder: channel.SortOrder, Enabled: channel.Enabled, ConcurrencyLimit: channel.ConcurrencyLimit,
		ProxyURL: channel.ProxyURL, CatalogProviderID: channel.CatalogProviderID,
	}
}

func exportModel(model api.ChannelModel) api.ChannelTransferModel {
	return api.ChannelTransferModel{
		ModelKey: model.ModelKey, ProviderModelKey: model.ProviderModelKey, DisplayName: model.DisplayName,
		ChannelLabel: model.ChannelLabel, Tags: model.Tags, Description: model.Description, Icon: model.Icon,
		SortOrder: model.SortOrder, Capability: model.Capability, Protocol: model.Protocol, BillingMode: model.BillingMode,
		UnitPriceMicrocredits: model.UnitPriceMicrocredits, InputTokenPriceMicrocredits: model.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits: model.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: model.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: model.CacheWriteTokenPriceMicrocredits,
		PriceConfigured:                  model.PriceConfigured, Enabled: model.Enabled, PriceCurrency: model.PriceCurrency,
		CapabilityConfig: model.CapabilityConfig, ReferenceVideoBilling: model.ReferenceVideoBilling,
	}
}

func exportTier(tier api.PriceTier) api.ChannelTransferTier {
	return api.ChannelTransferTier{
		Selector: tier.Selector, Resolution: tier.Resolution, VideoSeconds: tier.VideoSeconds,
		ProviderModelKey: tier.ProviderModelKey, BillingMode: tier.BillingMode,
		UnitPriceMicrocredits: tier.UnitPriceMicrocredits, InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:     tier.CacheWriteTokenPriceMicrocredits,
		CostUnitPriceMicrocredits:            tier.CostUnitPriceMicrocredits,
		CostInputTokenPriceMicrocredits:      tier.CostInputTokenPriceMicrocredits,
		CostOutputTokenPriceMicrocredits:     tier.CostOutputTokenPriceMicrocredits,
		CostCachedTokenPriceMicrocredits:     tier.CostCachedTokenPriceMicrocredits,
		CostCacheWriteTokenPriceMicrocredits: tier.CostCacheWriteTokenPriceMicrocredits,
		CostConfigured:                       tier.CostConfigured,
		TokenPriceRulesEnabled:               tier.TokenPriceRulesEnabled, TokenPriceRules: tier.TokenPriceRules,
		ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
		PriceConfigured: tier.PriceConfigured, Enabled: tier.Enabled, PriceVersion: tier.PriceVersion,
	}
}

// DuplicateChannel copies one system channel's non-secret configuration, its
// models and their price tiers in a single transaction. Credentials are never
// read or copied; the new channel is created with empty API/secret keys.
func (m *Module) DuplicateChannel(ctx context.Context, actor, id string) (api.Channel, error) {
	if err := requireActor(actor); err != nil {
		return api.Channel{}, err
	}
	if strings.TrimSpace(id) == "" {
		return api.Channel{}, fmt.Errorf("%w: id is required", api.ErrInvalidChannel)
	}
	source, err := m.store.Channel(ctx, id)
	if err != nil {
		return api.Channel{}, err
	}
	if source.Scope != api.ScopeSystem {
		return api.Channel{}, api.ErrScopeForbidden
	}
	newID, err := m.newID()
	if err != nil {
		return api.Channel{}, err
	}
	name := duplicateChannelName(source.Name)
	created, err := m.store.DuplicateChannel(ctx, id, newID, name, m.stamp(), m.newID)
	if err != nil {
		return api.Channel{}, err
	}
	if err := m.record(ctx, actor, "channel.duplicate", created.ID, "duplicated system channel",
		map[string]string{"source_channel_id": id, "name": name}); err != nil {
		return api.Channel{}, err
	}
	return created, nil
}

// duplicateChannelName derives a short, unique-by-convention display name
// without exceeding the channel name length limit.
func duplicateChannelName(source string) string {
	const suffix = " (copy)"
	const maxRunes = 160
	base := strings.TrimSpace(source)
	if runes := []rune(base); len(runes)+len(suffix) > maxRunes {
		base = string(runes[:maxRunes-len(suffix)])
	}
	return strings.TrimSpace(base) + suffix
}

// validateBatchIDs rejects empty or blank ids (400) and conflicting duplicate
// selections (409) before any store write is attempted.
func validateBatchIDs(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: ids are required", api.ErrInvalidModel)
	}
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			return nil, fmt.Errorf("%w: id cannot be empty", api.ErrInvalidModel)
		}
		if seen[id] {
			return nil, fmt.Errorf("%w: duplicate channel model id %q", api.ErrConflict, id)
		}
		seen[id] = true
		out = append(out, id)
	}
	return out, nil
}

// BatchDeleteChannelModels soft-deletes the selected models and their tiers in
// one transaction; a missing id aborts the whole batch.
func (m *Module) BatchDeleteChannelModels(ctx context.Context, actor string, ids []string) (int, error) {
	if err := requireActor(actor); err != nil {
		return 0, err
	}
	cleaned, err := validateBatchIDs(ids)
	if err != nil {
		return 0, err
	}
	updated, err := m.store.BatchDeleteChannelModels(ctx, cleaned, m.stamp())
	if err != nil {
		return 0, err
	}
	if err := m.record(ctx, actor, "channel_model.batch_delete", "", "deleted channel models",
		map[string]string{"count": fmt.Sprint(updated)}); err != nil {
		return 0, err
	}
	return updated, nil
}

// BatchRepriceChannelModels updates only the explicitly supplied non-negative
// price columns across the selected models in one transaction.
func (m *Module) BatchRepriceChannelModels(ctx context.Context, actor string, req api.ChannelModelBatchRepriceRequest) (int, error) {
	if err := requireActor(actor); err != nil {
		return 0, err
	}
	cleaned, err := validateBatchIDs(req.IDs)
	if err != nil {
		return 0, err
	}
	patch := req.ChannelModelPricePatch
	if patch.UnitPriceMicrocredits == nil && patch.InputTokenPriceMicrocredits == nil && patch.OutputTokenPriceMicrocredits == nil {
		return 0, fmt.Errorf("%w: at least one price field is required", api.ErrInvalidModel)
	}
	for _, value := range []*int64{patch.UnitPriceMicrocredits, patch.InputTokenPriceMicrocredits, patch.OutputTokenPriceMicrocredits} {
		if value != nil && *value < 0 {
			return 0, fmt.Errorf("%w: prices must be non-negative", api.ErrInvalidModel)
		}
	}
	updated, err := m.store.BatchRepriceChannelModels(ctx, cleaned, patch, m.stamp())
	if err != nil {
		return 0, err
	}
	if err := m.record(ctx, actor, "channel_model.batch_reprice", "", "repriced channel models",
		map[string]string{"count": fmt.Sprint(updated)}); err != nil {
		return 0, err
	}
	return updated, nil
}

// BatchUpdateChannelModelProtocol assigns a protocol from the installed
// protocol registry to every selected model in one transaction.
func (m *Module) BatchUpdateChannelModelProtocol(ctx context.Context, actor string, req api.ChannelModelBatchProtocolRequest) (int, error) {
	if err := requireActor(actor); err != nil {
		return 0, err
	}
	cleaned, err := validateBatchIDs(req.IDs)
	if err != nil {
		return 0, err
	}
	protocolID := strings.TrimSpace(req.Protocol)
	if protocolID == "" || !m.protocol.IsSupported(protocolID) {
		return 0, fmt.Errorf("%w: unsupported protocol %q", api.ErrInvalidModel, req.Protocol)
	}
	updated, err := m.store.BatchUpdateChannelModelProtocol(ctx, cleaned, protocolID, m.stamp())
	if err != nil {
		return 0, err
	}
	if err := m.record(ctx, actor, "channel_model.batch_protocol", "", "changed channel model protocol",
		map[string]string{"count": fmt.Sprint(updated), "protocol": protocolID}); err != nil {
		return 0, err
	}
	return updated, nil
}

var (
	_ api.Directory              = (*Module)(nil)
	_ api.Admin                  = (*Module)(nil)
	_ api.CallLogger             = (*Module)(nil)
	_ api.CallLogReader          = (*Module)(nil)
	_ api.CredentialReader       = (*Module)(nil)
	_ api.AccessReader           = (*Module)(nil)
	_ api.CallLogMediaReader     = (*Module)(nil)
	_ api.CallLogAnalyticsReader = (*Module)(nil)
	_ api.CallLogRecoveryAdmin   = (*Module)(nil)
)
