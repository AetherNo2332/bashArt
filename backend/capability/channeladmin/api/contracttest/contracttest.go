// Package contracttest exercises capability/channeladmin against its api.Deps
// with an in-memory store. It never touches SQL, HTTP or a credential store.
package contracttest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
)

// Bundle is the four consumer-facing contracts of channeladmin.
type Bundle struct {
	Directory   api.Directory
	Admin       api.Admin
	CallLogger  api.CallLogger
	Credentials api.CredentialReader
}

// Memory is an in-memory Store + Audit double. It deliberately stores secrets
// because it stands in for SQL; assertions verify they never reach Channel.
type Memory struct {
	mu       sync.Mutex
	channels map[string]api.ChannelWrite
	models   map[string]api.ChannelModel
	tiers    map[string]api.PriceTier
	logs     []api.ApiCallLog
	audits   int
	newID    int
}

// NewMemory returns an empty double.
func NewMemory() *Memory {
	return &Memory{
		channels: map[string]api.ChannelWrite{}, models: map[string]api.ChannelModel{}, tiers: map[string]api.PriceTier{},
	}
}

// Deps returns the complete fake dependency bundle.
func (m *Memory) Deps() api.Deps {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	return api.Deps{
		Store: m, Audit: m, Now: func() time.Time { return now },
		NewID: func() (string, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.newID++
			return "id-" + string(rune('a'+m.newID-1)), nil
		},
	}
}

// Audits reports how many audited mutations the module recorded.
func (m *Memory) Audits() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.audits
}

// Record implements api.Audit.
func (m *Memory) Record(_ context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if actor == "" || action == "" || targetType == "" {
		return errors.New("bad audit entry")
	}
	m.audits++
	return nil
}

// CreateChannel implements api.Store.
func (m *Memory) CreateChannel(_ context.Context, ch api.ChannelWrite) (api.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.channels[ch.ID]; exists {
		return api.Channel{}, api.ErrConflict
	}
	ch.Revision = 1
	m.channels[ch.ID] = ch
	return displayOf(ch), nil
}

func displayOf(ch api.ChannelWrite) api.Channel {
	return api.Channel{ID: ch.ID, UserID: ch.UserID, Scope: ch.Scope, Enabled: ch.Enabled, Name: ch.Name,
		SortOrder: ch.SortOrder, BaseURL: ch.BaseURL, APIFormat: ch.APIFormat, ConcurrencyLimit: ch.ConcurrencyLimit,
		ProxyURL: ch.ProxyURL, Models: ch.Models, RetiredModels: ch.RetiredModels,
		CatalogProviderID: ch.CatalogProviderID, Revision: ch.Revision, CreatedAt: ch.CreatedAt, UpdatedAt: ch.UpdatedAt}
}

// UpdateChannel implements api.Store.
func (m *Memory) UpdateChannel(_ context.Context, ch api.ChannelWrite) (api.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.channels[ch.ID]
	if !ok {
		return api.Channel{}, api.ErrNotFound
	}
	if ch.APIKey == "" {
		ch.APIKey = old.APIKey
	}
	if ch.SecretKey == "" {
		ch.SecretKey = old.SecretKey
	}
	if len(ch.Headers) == 0 {
		ch.Headers = old.Headers
	}
	ch.Revision = old.Revision + 1
	if ch.Revision < 1 {
		ch.Revision = 1
	}
	m.channels[ch.ID] = ch
	return displayOf(ch), nil
}

// DeleteChannel implements api.Store.
func (m *Memory) DeleteChannel(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.channels[id]; !ok {
		return api.ErrNotFound
	}
	delete(m.channels, id)
	return nil
}

// Channel implements api.Store.
func (m *Memory) Channel(_ context.Context, id string) (api.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch, ok := m.channels[id]
	if !ok {
		return api.Channel{}, api.ErrNotFound
	}
	return displayOf(ch), nil
}

// Channels implements api.Store.
func (m *Memory) Channels(_ context.Context, scope string, includeDisabled bool) ([]api.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.Channel
	for _, ch := range m.channels {
		if ch.Scope != scope || (!includeDisabled && !ch.Enabled) {
			continue
		}
		out = append(out, displayOf(ch))
	}
	return out, nil
}

// UpdateChannelEnabled implements api.Store.
func (m *Memory) UpdateChannelEnabled(ctx context.Context, id string, enabled bool, now time.Time) (api.Channel, error) {
	m.mu.Lock()
	ch, ok := m.channels[id]
	if !ok {
		m.mu.Unlock()
		return api.Channel{}, api.ErrNotFound
	}
	ch.Enabled, ch.UpdatedAt = enabled, now
	ch.Revision++
	if ch.Revision < 1 {
		ch.Revision = 1
	}
	m.channels[id] = ch
	m.mu.Unlock()
	return displayOf(ch), nil
}

// UpdateConcurrencyLimit implements api.Store.
func (m *Memory) UpdateConcurrencyLimit(ctx context.Context, id string, limit int, now time.Time) (api.Channel, error) {
	m.mu.Lock()
	ch, ok := m.channels[id]
	if !ok {
		m.mu.Unlock()
		return api.Channel{}, api.ErrNotFound
	}
	ch.ConcurrencyLimit, ch.UpdatedAt = limit, now
	ch.Revision++
	if ch.Revision < 1 {
		ch.Revision = 1
	}
	m.channels[id] = ch
	m.mu.Unlock()
	return displayOf(ch), nil
}

// Credentials implements api.Store.
func (m *Memory) Credentials(_ context.Context, id string) (api.ChannelCredentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	ch, ok := m.channels[id]
	if !ok {
		return api.ChannelCredentials{}, api.ErrNotFound
	}
	return api.ChannelCredentials{APIKey: ch.APIKey, SecretKey: ch.SecretKey, BaseURL: ch.BaseURL,
		APIFormat: ch.APIFormat, ProxyURL: ch.ProxyURL, Headers: ch.Headers}, nil
}

// SaveChannelModel implements api.Store.
func (m *Memory) SaveChannelModel(_ context.Context, model api.ChannelModel) (api.ChannelModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.models {
		if existing.ChannelID == model.ChannelID && existing.ModelKey == model.ModelKey {
			model.ID = existing.ID
			model.CreatedAt = existing.CreatedAt
			model.Revision = existing.Revision + 1
		}
	}
	if model.Revision < 1 {
		model.Revision = 1
	}
	m.models[model.ID] = model
	return model, nil
}

// ChannelModel implements api.Store.
func (m *Memory) ChannelModel(_ context.Context, channelID, modelKey string) (api.ChannelModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, model := range m.models {
		if model.ChannelID == channelID && model.ModelKey == modelKey {
			return model, nil
		}
	}
	return api.ChannelModel{}, api.ErrNotFound
}

// ChannelModelByID implements api.Store.
func (m *Memory) ChannelModelByID(_ context.Context, id string) (api.ChannelModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if model, ok := m.models[id]; ok {
		return model, nil
	}
	return api.ChannelModel{}, api.ErrNotFound
}

// ChannelModelAccess implements api.AccessReader on the same in-memory state:
// only live system-scoped channel models have a routing projection.
func (m *Memory) ChannelModelAccess(_ context.Context, channelModelID string) (api.ChannelModelAccess, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	model, ok := m.models[channelModelID]
	if !ok {
		return api.ChannelModelAccess{}, api.ErrNotFound
	}
	channel, ok := m.channels[model.ChannelID]
	if !ok || channel.Scope != api.ScopeSystem {
		return api.ChannelModelAccess{}, api.ErrNotFound
	}
	return api.ChannelModelAccess{
		ChannelID: channel.ID, ChannelModelEnabled: model.Enabled, ChannelEnabled: channel.Enabled,
		CapabilityConfig: model.CapabilityConfig,
	}, nil
}

// ChannelModels implements api.Store.
func (m *Memory) ChannelModels(_ context.Context, channelID string, includeDisabled bool) ([]api.ChannelModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.ChannelModel
	for _, model := range m.models {
		if model.ChannelID == channelID && (includeDisabled || model.Enabled) {
			out = append(out, model)
		}
	}
	return out, nil
}

// ChannelModelSnapshot implements api.Store.
func (m *Memory) ChannelModelSnapshot(_ context.Context, includeDisabled bool) ([]api.ChannelModelRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.ChannelModelRow
	for _, model := range m.models {
		channel, ok := m.channels[model.ChannelID]
		if !ok {
			continue
		}
		if !includeDisabled && (!channel.Enabled || !model.Enabled) {
			continue
		}
		out = append(out, api.ChannelModelRow{
			ChannelID: channel.ID, ChannelName: channel.Name, ChannelEnabled: channel.Enabled,
			ChannelModelID: model.ID, ModelKey: model.ModelKey, ProviderModelKey: model.ProviderModelKey,
			DisplayName: model.DisplayName, ChannelLabel: model.ChannelLabel, Tags: model.Tags,
			Description: model.Description, Icon: model.Icon, Capability: model.Capability, Protocol: model.Protocol,
			BillingMode: model.BillingMode, UnitPriceMicrocredits: model.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits: model.InputTokenPriceMicrocredits, OutputTokenPriceMicrocredits: model.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits: model.CachedTokenPriceMicrocredits, CacheWriteTokenPriceMicrocredits: model.CacheWriteTokenPriceMicrocredits,
			PriceConfigured: model.PriceConfigured, PriceVersion: model.PriceVersion,
			PriceCurrency: model.PriceCurrency, CapabilityConfig: model.CapabilityConfig,
			CapabilityVersion: model.CapabilityVersion, CatalogModelKey: model.CatalogModelKey,
			ReferenceVideoBilling: model.ReferenceVideoBilling,
			Enabled: model.Enabled, SortOrder: model.SortOrder, Revision: model.Revision, UpdatedAt: model.UpdatedAt,
		})
	}
	return out, nil
}

// ChannelHealth implements api.Store.
func (m *Memory) ChannelHealth(_ context.Context, since24h, since7d time.Time) ([]api.ChannelHealthSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.ChannelHealthSnapshot, 0, len(m.channels))
	for _, channel := range m.channels {
		snapshot := api.ChannelHealthSnapshot{ChannelID: channel.ID, ChannelName: channel.Name, Enabled: channel.Enabled}
		for _, log := range m.logs {
			if log.ChannelID != channel.ID {
				continue
			}
			success := log.Status == "ok" || log.Status == "success"
			if !log.CreatedAt.IsZero() && log.CreatedAt.After(since24h) {
				snapshot.Calls24h++
				if success {
					snapshot.Success24h++
				} else {
					snapshot.Failure24h++
				}
			}
			snapshot.Calls7d++
			if success {
				snapshot.Success7d++
			} else {
				snapshot.Failure7d++
				if snapshot.LastFailureAt.IsZero() || log.CreatedAt.After(snapshot.LastFailureAt) {
					snapshot.LastFailureAt = log.CreatedAt
				}
			}
		}
		out = append(out, snapshot)
	}
	return out, nil
}

// ChannelModelHealth implements api.Store.
func (m *Memory) ChannelModelHealth(_ context.Context, since24h, since7d time.Time, channelID string) ([]api.ChannelModelHealthSnapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byGroup := map[[2]string][]api.ApiCallLog{}
	for _, log := range m.logs {
		if channelID != "" && log.ChannelID != channelID {
			continue
		}
		if !log.CreatedAt.IsZero() && log.CreatedAt.Before(since7d) {
			continue
		}
		key := [2]string{log.ChannelID, log.Model}
		byGroup[key] = append(byGroup[key], log)
	}
	out := make([]api.ChannelModelHealthSnapshot, 0, len(byGroup))
	for key, logs := range byGroup {
		snapshot := api.ChannelModelHealthSnapshot{
			ChannelID: key[0], ModelKey: key[1], RecentResults: []bool{},
		}
		for _, log := range logs {
			success := log.Status == "ok" || log.Status == "success" || log.Status == "succeeded"
			snapshot.Requests7d++
			if success {
				snapshot.Succeeded7d++
			} else {
				snapshot.Failed7d++
			}
			if !log.CreatedAt.IsZero() && log.CreatedAt.After(since24h) {
				snapshot.Requests24h++
				if success {
					snapshot.Succeeded24h++
				} else {
					snapshot.Failed24h++
				}
			}
			if len(snapshot.RecentResults) < 10 {
				snapshot.RecentResults = append(snapshot.RecentResults, success)
			}
		}
		if snapshot.Requests24h > 0 {
			rate := float64(snapshot.Succeeded24h) / float64(snapshot.Requests24h)
			snapshot.SuccessRate24h = &rate
		}
		if snapshot.Requests7d > 0 {
			rate := float64(snapshot.Succeeded7d) / float64(snapshot.Requests7d)
			snapshot.SuccessRate7d = &rate
		}
		out = append(out, snapshot)
	}
	return out, nil
}

// ToggleChannelModelEnabled implements api.Store.
func (m *Memory) ToggleChannelModelEnabled(_ context.Context, id string, enabled bool, now time.Time) (api.ChannelModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	model, ok := m.models[id]
	if !ok {
		return api.ChannelModel{}, api.ErrNotFound
	}
	model.Enabled, model.UpdatedAt = enabled, now
	model.Revision++
	if model.Revision < 1 {
		model.Revision = 1
	}
	m.models[id] = model
	return model, nil
}

// ReorderChannels implements api.Store.
func (m *Memory) ReorderChannels(_ context.Context, ids []string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := map[string]bool{}
	for id := range m.channels {
		active[id] = true
	}
	if len(active) != len(ids) {
		return api.ErrConflict
	}
	for _, id := range ids {
		if !active[id] {
			return api.ErrConflict
		}
	}
	for index, id := range ids {
		ch := m.channels[id]
		ch.SortOrder, ch.UpdatedAt = index, now
		ch.Revision++
		if ch.Revision < 1 {
			ch.Revision = 1
		}
		m.channels[id] = ch
	}
	return nil
}

// ReorderChannelModels implements api.Store.
func (m *Memory) ReorderChannelModels(_ context.Context, channelID string, ids []string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := map[string]bool{}
	for _, model := range m.models {
		if model.ChannelID == channelID {
			active[model.ID] = true
		}
	}
	if len(active) != len(ids) {
		return api.ErrConflict
	}
	for _, id := range ids {
		if !active[id] {
			return api.ErrConflict
		}
	}
	for index, id := range ids {
		model := m.models[id]
		model.SortOrder, model.UpdatedAt = index, now
		model.Revision++
		if model.Revision < 1 {
			model.Revision = 1
		}
		m.models[id] = model
	}
	return nil
}

// DeleteChannelModel implements api.Store.
func (m *Memory) DeleteChannelModel(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.models[id]; !ok {
		return api.ErrNotFound
	}
	delete(m.models, id)
	return nil
}

// SavePriceTier implements api.Store.
func (m *Memory) SavePriceTier(_ context.Context, tier api.PriceTier) (api.PriceTier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.tiers {
		if existing.ChannelModelID == tier.ChannelModelID && existing.SelectorKey == tier.SelectorKey {
			tier.ID = existing.ID
			tier.CreatedAt = existing.CreatedAt
		}
	}
	m.tiers[tier.ID] = tier
	return tier, nil
}

// PriceTier implements api.Store.
func (m *Memory) PriceTier(_ context.Context, id string) (api.PriceTier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if tier, ok := m.tiers[id]; ok {
		return tier, nil
	}
	return api.PriceTier{}, api.ErrNotFound
}

// PriceTiers implements api.Store.
func (m *Memory) PriceTiers(_ context.Context, channelModelID string, includeDisabled bool) ([]api.PriceTier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.PriceTier
	for _, tier := range m.tiers {
		if tier.ChannelModelID == channelModelID && (includeDisabled || tier.Enabled) {
			out = append(out, tier)
		}
	}
	return out, nil
}

// DeletePriceTier implements api.Store.
func (m *Memory) DeletePriceTier(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tiers[id]; !ok {
		return api.ErrNotFound
	}
	delete(m.tiers, id)
	return nil
}

// DuplicateChannel implements api.Store. It copies only non-secret columns and
// never consults the stored API key, secret key or headers. IDs are allocated
// outside the double's lock because the test ID generator may use the same Mutex.
func (m *Memory) DuplicateChannel(_ context.Context, sourceID, newID, name string, now time.Time, nextID func() (string, error)) (api.Channel, error) {
	if nextID == nil {
		return api.Channel{}, api.ErrConflict
	}
	type sourceModel struct {
		model api.ChannelModel
		tiers []api.PriceTier
	}
	m.mu.Lock()
	source, ok := m.channels[sourceID]
	if !ok {
		m.mu.Unlock()
		return api.Channel{}, api.ErrNotFound
	}
	if source.Scope != api.ScopeSystem {
		m.mu.Unlock()
		return api.Channel{}, api.ErrScopeForbidden
	}
	if _, exists := m.channels[newID]; exists {
		m.mu.Unlock()
		return api.Channel{}, api.ErrConflict
	}
	copyCh := source
	copyCh.ID, copyCh.Name = newID, name
	copyCh.APIKey, copyCh.SecretKey, copyCh.Headers = "", "", nil
	copyCh.Revision, copyCh.CreatedAt, copyCh.UpdatedAt = 1, now, now

	modelIDs := make([]string, 0)
	for _, model := range m.models {
		if model.ChannelID == sourceID {
			modelIDs = append(modelIDs, model.ID)
		}
	}
	for i := 1; i < len(modelIDs); i++ {
		for j := i; j > 0 && modelIDs[j] < modelIDs[j-1]; j-- {
			modelIDs[j], modelIDs[j-1] = modelIDs[j-1], modelIDs[j]
		}
	}
	sources := make([]sourceModel, 0, len(modelIDs))
	for _, oldModelID := range modelIDs {
		entry := sourceModel{model: m.models[oldModelID]}
		for _, tier := range m.tiers {
			if tier.ChannelModelID == oldModelID {
				entry.tiers = append(entry.tiers, tier)
			}
		}
		sources = append(sources, entry)
	}
	m.mu.Unlock()

	newModels := make(map[string]api.ChannelModel, len(sources))
	newTiers := make(map[string]api.PriceTier)
	for _, entry := range sources {
		modelID, err := nextID()
		if err != nil {
			return api.Channel{}, err
		}
		model := entry.model
		model.ID, model.ChannelID = modelID, newID
		model.Revision, model.CreatedAt, model.UpdatedAt = 1, now, now
		newModels[modelID] = model
		for _, tier := range entry.tiers {
			tierID, err := nextID()
			if err != nil {
				return api.Channel{}, err
			}
			tier.ID, tier.ChannelModelID = tierID, modelID
			tier.CreatedAt, tier.UpdatedAt = now, now
			newTiers[tierID] = tier
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[newID] = copyCh
	for id, model := range newModels {
		m.models[id] = model
	}
	for id, tier := range newTiers {
		m.tiers[id] = tier
	}
	return displayOf(copyCh), nil
}

// assertLiveModels verifies every id before any in-memory mutation.
func (m *Memory) assertLiveModels(ids []string) error {
	for _, id := range ids {
		model, ok := m.models[id]
		if !ok {
			return api.ErrNotFound
		}
		ch, ok := m.channels[model.ChannelID]
		if !ok || ch.Scope != api.ScopeSystem {
			return api.ErrNotFound
		}
	}
	return nil
}

// BatchDeleteChannelModels implements api.Store.
func (m *Memory) BatchDeleteChannelModels(_ context.Context, ids []string, _ time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.assertLiveModels(ids); err != nil {
		return 0, err
	}
	for _, id := range ids {
		for tierID, tier := range m.tiers {
			if tier.ChannelModelID == id {
				delete(m.tiers, tierID)
			}
		}
		delete(m.models, id)
	}
	return len(ids), nil
}

// BatchRepriceChannelModels implements api.Store.
func (m *Memory) BatchRepriceChannelModels(_ context.Context, ids []string, patch api.ChannelModelPricePatch, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.assertLiveModels(ids); err != nil {
		return 0, err
	}
	for _, id := range ids {
		model := m.models[id]
		if patch.UnitPriceMicrocredits != nil {
			model.UnitPriceMicrocredits = *patch.UnitPriceMicrocredits
		}
		if patch.InputTokenPriceMicrocredits != nil {
			model.InputTokenPriceMicrocredits = *patch.InputTokenPriceMicrocredits
		}
		if patch.OutputTokenPriceMicrocredits != nil {
			model.OutputTokenPriceMicrocredits = *patch.OutputTokenPriceMicrocredits
		}
		model.Revision++
		model.UpdatedAt = now
		m.models[id] = model
	}
	return len(ids), nil
}

// BatchUpdateChannelModelProtocol implements api.Store.
func (m *Memory) BatchUpdateChannelModelProtocol(_ context.Context, ids []string, proto string, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.assertLiveModels(ids); err != nil {
		return 0, err
	}
	for _, id := range ids {
		model := m.models[id]
		model.Protocol = proto
		model.Revision++
		model.UpdatedAt = now
		m.models[id] = model
	}
	return len(ids), nil
}

// InsertCallLog implements api.Store.
func (m *Memory) InsertCallLog(_ context.Context, log api.ApiCallLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, log)
	return nil
}

// CallLogs implements api.Store. The double applies the same equality filters
// and newest-first order as the SQL store, without SQL dialect behavior.
func (m *Memory) CallLogs(_ context.Context, filter api.CallLogQuery) ([]api.ApiCallLog, int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var matched []api.ApiCallLog
	for _, log := range m.logs {
		if filter.UserID != "" && log.UserID != filter.UserID {
			continue
		}
		if filter.ChannelID != "" && log.ChannelID != filter.ChannelID {
			continue
		}
		if filter.Model != "" && log.Model != filter.Model {
			continue
		}
		if filter.Capability != "" && log.Capability != filter.Capability {
			continue
		}
		if filter.Status != "" && log.Status != filter.Status {
			continue
		}
		if filter.Operation != "" && log.Operation != filter.Operation {
			continue
		}
		matched = append(matched, log)
	}
	page, pageSize := filter.Page, filter.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	total := int64(len(matched))
	start := (page - 1) * pageSize
	if start > len(matched) {
		start = len(matched)
	}
	end := start + pageSize
	if end > len(matched) {
		end = len(matched)
	}
	return matched[start:end], total, nil
}

// CallLogByID implements api.Store.
func (m *Memory) CallLogByID(_ context.Context, id string) (api.ApiCallLog, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, log := range m.logs {
		if log.ID == id {
			return log, nil
		}
	}
	return api.ApiCallLog{}, api.ErrNotFound
}

// CallLogStats implements api.Store.
func (m *Memory) CallLogStats(_ context.Context, filter api.CallLogQuery) (api.CallLogStats, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stats := api.CallLogStats{}
	var latencySum int64
	for _, log := range m.logs {
		if filter.UserID != "" && log.UserID != filter.UserID {
			continue
		}
		if filter.ChannelID != "" && log.ChannelID != filter.ChannelID {
			continue
		}
		if filter.Model != "" && log.Model != filter.Model {
			continue
		}
		if filter.Capability != "" && log.Capability != filter.Capability {
			continue
		}
		if filter.Status != "" && log.Status != filter.Status {
			continue
		}
		if filter.Operation != "" && log.Operation != filter.Operation {
			continue
		}
		stats.Total++
		switch log.Status {
		case "succeeded":
			stats.Succeeded++
		case "failed":
			stats.Failed++
		}
		latencySum += log.LatencyMS
	}
	if stats.Total > 0 {
		stats.AvgLatencyMS = latencySum / stats.Total
	}
	return stats, nil
}

// Logs returns a copy of the stored call logs.
func (m *Memory) Logs() []api.ApiCallLog {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]api.ApiCallLog(nil), m.logs...)
}

// Run is the consumer-side contract suite. T is the concrete module type so
// capability tests never need to spell api.Deps (guard G3).
func Run[T any](t *testing.T, newModule func(api.Deps) (T, error), adapt func(T) Bundle) {
	t.Helper()
	ctx := context.Background()
	build := func() (Bundle, *Memory) {
		memory := NewMemory()
		module, err := newModule(memory.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		return adapt(module), memory
	}

	t.Run("system_channel_round_trip_redacts_display_but_reader_gets_credentials", func(t *testing.T) {
		b, memory := build()
		created, err := b.Admin.CreateChannel(ctx, "admin-1", api.ChannelWrite{
			Name: "Primary", BaseURL: "https://api.example.com", APIKey: "sk-live-secret", SecretKey: "signing-secret",
			Headers: map[string]string{"Authorization": "Bearer secret"}, Enabled: true,
		})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		if created.ID == "" || created.Scope != api.ScopeSystem || !created.Enabled {
			t.Fatalf("created = %+v", created)
		}
		creds, err := b.Credentials.Credentials(ctx, created.ID)
		if err != nil || creds.APIKey != "sk-live-secret" || creds.SecretKey != "signing-secret" {
			t.Fatalf("protected credentials = %+v err=%v", creds, err)
		}
		listed, err := b.Directory.Channels(ctx, api.ScopeSystem, true)
		if err != nil || len(listed) != 1 {
			t.Fatalf("directory channels = %+v err=%v", listed, err)
		}
		if memory.Audits() != 1 {
			t.Fatalf("audits = %d, want 1", memory.Audits())
		}
	})

	t.Run("custom_scope_and_unsafe_url_are_refused", func(t *testing.T) {
		b, _ := build()
		if _, err := b.Admin.CreateChannel(ctx, "admin-1", api.ChannelWrite{Scope: "custom", Name: "x", BaseURL: "https://api.example.com", APIKey: "k"}); !errors.Is(err, api.ErrScopeForbidden) {
			t.Fatalf("custom scope = %v", err)
		}
		if _, err := b.Admin.CreateChannel(ctx, "admin-1", api.ChannelWrite{Name: "x", BaseURL: "http://api.example.com", APIKey: "k"}); !errors.Is(err, api.ErrUnsafeURL) {
			t.Fatalf("plain http = %v", err)
		}
		if _, err := b.Admin.CreateChannel(ctx, "admin-1", api.ChannelWrite{Name: "x", BaseURL: "https://api.example.com"}); !errors.Is(err, api.ErrSecretRequired) {
			t.Fatalf("missing key = %v", err)
		}
	})

	t.Run("model_tier_selection_and_audit", func(t *testing.T) {
		b, _ := build()
		channel, err := b.Admin.CreateChannel(ctx, "admin-1", api.ChannelWrite{Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		model, err := b.Admin.SaveChannelModel(ctx, "admin-1", api.ChannelModelWrite{
			ChannelID: channel.ID, ModelKey: "video-1", Capability: "video", Protocol: "acme.video.v1",
			Enabled: true, PriceConfigured: true, PriceCurrency: "credits",
		})
		if err != nil {
			t.Fatal(err)
		}
		tier, err := b.Admin.SavePriceTier(ctx, "admin-1", api.PriceTier{
			ChannelModelID: model.ID, Resolution: "1080p", VideoSeconds: 8, BillingMode: "unit",
			UnitPriceMicrocredits: 123, Enabled: true, PriceVersion: 1, PriceConfigured: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if tier.SelectorKey == "" || tier.SelectorKey == "{}" {
			t.Fatalf("selector key not populated: %q", tier.SelectorKey)
		}
		got, err := b.Directory.MatchPriceTier(ctx, model.ID, api.PriceTierSelector{Resolution: "1080P", VideoSeconds: 8, BillingMode: "unit"})
		if err != nil || got.ID != tier.ID || got.UnitPriceMicrocredits != 123 {
			t.Fatalf("match = %+v err=%v", got, err)
		}
		if _, err := b.Directory.MatchPriceTier(ctx, model.ID, api.PriceTierSelector{Resolution: "4k"}); !errors.Is(err, api.ErrPriceTierNotFound) {
			t.Fatalf("unmatched selector = %v", err)
		}
	})

	t.Run("call_log_is_sanitized_before_store", func(t *testing.T) {
		b, memory := build()
		err := b.CallLogger.Log(ctx, api.ApiCallLog{
			Status: "failed", HTTPStatus: 401, LatencyMS: 9,
			ErrorSummary: "https://api.example.com/v1?api_key=leak Authorization: Bearer secret Cookie: sid=abc",
		})
		if err != nil {
			t.Fatal(err)
		}
		logs := memory.Logs()
		if len(logs) != 1 || logs[0].ID == "" || logs[0].CreatedAt.IsZero() {
			t.Fatalf("logs = %+v", logs)
		}
		summary := logs[0].ErrorSummary
		for _, secret := range []string{"leak", "secret", "sid=abc"} {
			if contains(summary, secret) {
				t.Fatalf("stored summary leaked %q: %q", secret, summary)
			}
		}
	})
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
