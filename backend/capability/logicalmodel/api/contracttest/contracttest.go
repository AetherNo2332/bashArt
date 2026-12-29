// Package contracttest runs the logicalmodel contract against an in-memory
// Store. It depends only on api/ and proves revision immutability, route
// selection, group bounds and the uncertain-dispatch guard.
package contracttest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/tx"
)

// Bundle is the consumer-facing contract set.
type Bundle struct {
	Directory api.Directory
	Admin     api.Admin
	Router    api.Router
	Groups    api.Groups
	Rules     api.GroupRules
	Attempts  api.Attempts
	Defaults  api.Defaults
}

type channelModel struct {
	channelID, id        string
	modelEnabled         bool
	channelEnabled       bool
	capabilityConfig     json.RawMessage
}

// Memory is an in-memory Store + Audit double.
type Memory struct {
	mu              sync.Mutex
	models          map[string]api.LogicalModel
	revisions       map[string]api.Revision
	routes          map[string]api.Route
	skus            map[string]api.PriceSKU
	groups          map[string]api.UserGroup
	grants          map[string][]string
	attempts        map[string]api.RouteAttempt
	channelModels   map[string]channelModel
	defaults        map[string]api.ModelDefault
	groupUserCounts map[string]int
	groupUsersErr   error
	audits          int
	seq             int
}

// NewMemory builds an empty double.
func NewMemory() *Memory {
	return &Memory{models: map[string]api.LogicalModel{}, revisions: map[string]api.Revision{}, routes: map[string]api.Route{},
		skus: map[string]api.PriceSKU{}, groups: map[string]api.UserGroup{}, grants: map[string][]string{},
		attempts: map[string]api.RouteAttempt{}, channelModels: map[string]channelModel{},
		defaults: map[string]api.ModelDefault{}, groupUserCounts: map[string]int{}}
}

var _ api.DefaultStore = (*Memory)(nil)
var _ api.GroupUserCounter = (*Memory)(nil)

// defaultKey encodes the model-default storage key used by the fake store.
func defaultKey(scope, scopeID, capability string) string {
	return scope + "|" + scopeID + "|" + capability
}

// BindChannelModel registers channel-side facts used by the candidate join.
// capabilityConfig is optional; when supplied it is projected verbatim
// into ChannelAccess as the read-only capability fact snapshot. Existing
// callers that omit it keep the zero value.
func (m *Memory) BindChannelModel(channelModelID, channelID string, modelEnabled, channelEnabled bool, capabilityConfig ...json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cm := channelModel{channelID: channelID, id: channelModelID, modelEnabled: modelEnabled, channelEnabled: channelEnabled}
	if len(capabilityConfig) > 0 {
		cm.capabilityConfig = capabilityConfig[0]
	}
	m.channelModels[channelModelID] = cm
}

// Deps returns the fake dependency bundle.
func (m *Memory) Deps() api.Deps {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	return api.Deps{Store: m, Audit: m, Channels: m, GroupUsers: m, Now: func() time.Time { return now },
		DefaultStore: m, ValidateModel: m.ValidateModel,
		NewID: func() (string, error) {
			m.mu.Lock()
			defer m.mu.Unlock()
			m.seq++
			return fmt.Sprintf("id-%d", m.seq), nil
		}}
}

// ChannelAccess implements api.ChannelDirectory. Unbound channel models are
// ErrNotFound, matching an absent, deleted, or out-of-scope channel model.
func (m *Memory) ChannelAccess(_ context.Context, channelModelID string) (api.ChannelAccess, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cm, ok := m.channelModels[channelModelID]
	if !ok {
		return api.ChannelAccess{}, api.ErrNotFound
	}
	return api.ChannelAccess{
		ChannelID: cm.channelID, ChannelEnabled: cm.channelEnabled, ChannelModelEnabled: cm.modelEnabled,
		CapabilityConfig: cm.capabilityConfig,
	}, nil
}

// Audits reports recorded mutations.
func (m *Memory) Audits() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.audits
}

// Record implements api.Audit.
func (m *Memory) Record(_ context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	return m.RecordTx(context.Background(), nil, actor, action, targetType, targetID, summary, metadata)
}

// RecordTx implements api.Audit for transactional writes.
func (m *Memory) RecordTx(_ context.Context, _ tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if actor == "" || action == "" || targetType == "" {
		return errors.New("bad audit entry")
	}
	m.audits++
	return nil
}

// ValidateModel is the injected catalog predicate used by Defaults.Set and
// Resolve. It fails closed on absent, archived, disabled or mismatched models.
func (m *Memory) ValidateModel(_ context.Context, modelID, capability string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	model, ok := m.models[modelID]
	if !ok || !model.ArchivedAt.IsZero() || !model.Enabled {
		return false, nil
	}
	return strings.EqualFold(strings.TrimSpace(model.Capability), strings.TrimSpace(capability)), nil
}

// Default implements api.DefaultStore.
func (m *Memory) Default(_ context.Context, scope, scopeID, capability string) (api.ModelDefault, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.defaults[defaultKey(scope, scopeID, capability)]
	if !ok {
		return api.ModelDefault{}, api.ErrDefaultNotFound
	}
	return row, nil
}

// Defaults implements api.DefaultStore.
func (m *Memory) Defaults(_ context.Context, scope, scopeID string) ([]api.ModelDefault, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prefix := scope + "|" + scopeID + "|"
	out := make([]api.ModelDefault, 0)
	for key, row := range m.defaults {
		if strings.HasPrefix(key, prefix) {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Capability < out[j].Capability })
	return out, nil
}

// SaveDefault implements api.DefaultStore with revision CAS. The then callback
// runs before the row is committed, so a callback error leaves the row intact.
func (m *Memory) SaveDefault(_ context.Context, row api.ModelDefault, expectedRevision int64, then func(tx.Tx) error) (api.ModelDefault, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := defaultKey(row.Scope, row.ScopeID, row.Capability)
	current, exists := m.defaults[key]
	if !exists && expectedRevision != 0 {
		return api.ModelDefault{}, api.ErrDefaultRevisionConflict
	}
	if exists && current.Revision != expectedRevision {
		return api.ModelDefault{}, api.ErrDefaultRevisionConflict
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.ModelDefault{}, err
		}
	}
	row.Revision = expectedRevision + 1
	m.defaults[key] = row
	return row, nil
}

// DeleteDefault implements api.DefaultStore.
func (m *Memory) DeleteDefault(_ context.Context, scope, scopeID, capability string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := defaultKey(scope, scopeID, capability)
	if _, ok := m.defaults[key]; !ok {
		return api.ErrDefaultNotFound
	}
	delete(m.defaults, key)
	return nil
}

// Model implements api.Store.
func (m *Memory) Model(_ context.Context, id string) (api.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if model, ok := m.models[id]; ok {
		return model, nil
	}
	return api.LogicalModel{}, api.ErrNotFound
}

// ModelByCode implements api.Store.
func (m *Memory) ModelByCode(_ context.Context, code string) (api.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, model := range m.models {
		if model.Code == code && model.ArchivedAt.IsZero() {
			return model, nil
		}
	}
	return api.LogicalModel{}, api.ErrNotFound
}

// ModelByLegacyID implements api.Store.
func (m *Memory) ModelByLegacyID(_ context.Context, legacyID string) (api.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, model := range m.models {
		if model.ArchivedAt.IsZero() {
			for _, id := range model.LegacyModelIDs {
				if id == legacyID {
					return model, nil
				}
			}
		}
	}
	return api.LogicalModel{}, api.ErrNotFound
}

// Models implements api.Store.
func (m *Memory) Models(_ context.Context, includeArchived bool) ([]api.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.LogicalModel
	for _, model := range m.models {
		if includeArchived || model.ArchivedAt.IsZero() {
			out = append(out, model)
		}
	}
	return out, nil
}

// ModelsByIDs implements api.Store. Archived rows are included, matching the
// SQL batch read; missing ids are absent from the result.
func (m *Memory) ModelsByIDs(_ context.Context, ids []string) ([]api.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]api.LogicalModel, 0, len(ids))
	for _, id := range ids {
		if model, ok := m.models[id]; ok {
			out = append(out, model)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Code != out[j].Code {
			return out[i].Code < out[j].Code
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// SaveModel implements api.Store.
func (m *Memory) SaveModel(_ context.Context, model api.LogicalModel) (api.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.models[model.ID] = model
	return model, nil
}

// ArchiveModel implements api.Store.
func (m *Memory) ArchiveModel(_ context.Context, id string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	model, ok := m.models[id]
	if !ok {
		return api.ErrNotFound
	}
	model.ArchivedAt, model.Enabled, model.UpdatedAt = now, false, now
	m.models[id] = model
	return nil
}

// Revision implements api.Store.
func (m *Memory) Revision(_ context.Context, id string) (api.Revision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if revision, ok := m.revisions[id]; ok {
		return revision, nil
	}
	return api.Revision{}, api.ErrNotFound
}

// RevisionsByIDs implements api.Store. Missing ids are absent from the map,
// matching the SQL store's batch-read semantics.
func (m *Memory) RevisionsByIDs(_ context.Context, ids []string) (map[string]api.Revision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]api.Revision, len(ids))
	for _, id := range ids {
		if revision, ok := m.revisions[id]; ok {
			out[id] = revision
		}
	}
	return out, nil
}

// Routes implements api.Store.
func (m *Memory) Routes(_ context.Context, revisionID string) ([]api.Route, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.Route
	for _, route := range m.routes {
		if route.LogicalModelRevisionID == revisionID {
			out = append(out, route)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Priority > out[j].Priority })
	return out, nil
}

// PriceSKUs implements api.Store.
func (m *Memory) PriceSKUs(_ context.Context, revisionID string) ([]api.PriceSKU, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.PriceSKU
	for _, sku := range m.skus {
		if sku.LogicalModelRevisionID == revisionID {
			out = append(out, sku)
		}
	}
	return out, nil
}

// PublishRevision implements api.Store.
func (m *Memory) PublishRevision(_ context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (api.Revision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	model, ok := m.models[modelID]
	if !ok || !model.ArchivedAt.IsZero() {
		return api.Revision{}, api.ErrNotFound
	}
	version := model.RevisionSequence + 1
	revision := api.Revision{ID: fmt.Sprintf("%s-r%d", modelID, version), LogicalModelID: modelID, Version: version,
		CapabilitySpec: spec, DefaultOptions: defaults, CreatedBy: actor, CreatedAt: now}
	m.revisions[revision.ID] = revision
	model.RevisionSequence, model.ActiveRevisionID, model.UpdatedAt = version, revision.ID, now
	m.models[modelID] = model
	return revision, nil
}

// SaveRoute implements api.Store.
func (m *Memory) SaveRoute(_ context.Context, route api.Route) (api.Route, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, old := range m.routes {
		if old.LogicalModelRevisionID == route.LogicalModelRevisionID && old.ChannelModelID == route.ChannelModelID {
			route.ID = old.ID
			route.CreatedAt = old.CreatedAt
		}
	}
	m.routes[route.ID] = route
	return route, nil
}

// DeleteRoute implements api.Store.
func (m *Memory) DeleteRoute(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.routes[id]; !ok {
		return api.ErrNotFound
	}
	delete(m.routes, id)
	return nil
}

// SavePriceSKU implements api.Store.
func (m *Memory) SavePriceSKU(_ context.Context, sku api.PriceSKU) (api.PriceSKU, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.skus[sku.ID] = sku
	return sku, nil
}

// DeletePriceSKU implements api.Store.
func (m *Memory) DeletePriceSKU(_ context.Context, id string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.skus[id]; !ok {
		return api.ErrNotFound
	}
	delete(m.skus, id)
	return nil
}

// Group implements api.Store.
func (m *Memory) Group(_ context.Context, code string) (api.UserGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, group := range m.groups {
		if group.Code == code {
			return group, nil
		}
	}
	return api.UserGroup{}, api.ErrGroupNotFound
}

// GroupByID implements api.Store.
func (m *Memory) GroupByID(_ context.Context, id string) (api.UserGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if group, ok := m.groups[id]; ok {
		return group, nil
	}
	return api.UserGroup{}, api.ErrGroupNotFound
}

// Groups implements api.Store.
func (m *Memory) Groups(_ context.Context) ([]api.UserGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []api.UserGroup
	for _, group := range m.groups {
		out = append(out, group)
	}
	return out, nil
}

// SaveGroup implements api.Store.
func (m *Memory) SaveGroup(_ context.Context, group api.UserGroup) (api.UserGroup, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.groups[group.ID] = group
	return group, nil
}

// DeleteGroup implements api.Store.
func (m *Memory) DeleteGroup(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.groups[id]; !ok {
		return api.ErrGroupNotFound
	}
	delete(m.groups, id)
	delete(m.grants, id)
	return nil
}

// GroupChannels implements api.Store.
func (m *Memory) GroupChannels(_ context.Context, groupID string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.grants[groupID]...), nil
}

// ReplaceGroupChannels implements api.Store.
func (m *Memory) ReplaceGroupChannels(_ context.Context, groupID string, channelIDs []string, _ time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grants[groupID] = append([]string(nil), channelIDs...)
	return nil
}

// CountUsersByGroupCode implements api.GroupUserCounter. A code with no
// registered count reads back as zero users; BindGroupUsersErr injects a read
// failure for the failure-propagation case.
func (m *Memory) CountUsersByGroupCode(_ context.Context, code string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.groupUsersErr != nil {
		return 0, m.groupUsersErr
	}
	return m.groupUserCounts[code], nil
}

// BindGroupUserCount registers the account count recorded for one group code.
func (m *Memory) BindGroupUserCount(code string, count int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.groupUserCounts[code] = count
}

// BindGroupUsersErr injects a failure returned by CountUsersByGroupCode.
func (m *Memory) BindGroupUsersErr(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.groupUsersErr = err
}

// InsertAttempt implements api.Store.
func (m *Memory) InsertAttempt(_ context.Context, attempt api.RouteAttempt) (api.RouteAttempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, old := range m.attempts {
		if old.TaskID == attempt.TaskID && old.RouteRun == attempt.RouteRun && old.AttemptNumber == attempt.AttemptNumber {
			return old, nil
		}
	}
	m.attempts[attempt.ID] = attempt
	return attempt, nil
}

// AttemptByID implements api.Store.
func (m *Memory) AttemptByID(_ context.Context, id string) (api.RouteAttempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if attempt, ok := m.attempts[id]; ok {
		return attempt, nil
	}
	return api.RouteAttempt{}, api.ErrNotFound
}

// LatestAttempt implements api.Store.
func (m *Memory) LatestAttempt(_ context.Context, taskID string, routeRun int) (api.RouteAttempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var latest api.RouteAttempt
	for _, attempt := range m.attempts {
		if attempt.TaskID == taskID && attempt.RouteRun == routeRun && attempt.AttemptNumber > latest.AttemptNumber {
			latest = attempt
		}
	}
	if latest.ID == "" {
		return api.RouteAttempt{}, api.ErrNotFound
	}
	return latest, nil
}

// UpdateAttempt implements api.Store.
func (m *Memory) UpdateAttempt(_ context.Context, attempt api.RouteAttempt, expected api.DispatchState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.attempts[attempt.ID]
	if !ok {
		return api.ErrNotFound
	}
	if current.DispatchState != expected {
		return fmt.Errorf("%w: %w: dispatch state changed concurrently", api.ErrConflict, api.ErrRouteDispatchUncertain)
	}
	m.attempts[attempt.ID] = attempt
	return nil
}

// Candidates implements api.Store. Like the SQL store it returns only the
// logicalmodel-owned route rows; routing attaches channel access through the
// ChannelDirectory port.
func (m *Memory) Candidates(_ context.Context, modelID string) ([]api.RouteCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	model, ok := m.models[modelID]
	if !ok || !model.ArchivedAt.IsZero() || !model.Enabled || model.ActiveRevisionID == "" {
		return nil, nil
	}
	revision, ok := m.revisions[model.ActiveRevisionID]
	if !ok {
		return nil, nil
	}
	var out []api.RouteCandidate
	for _, route := range m.routes {
		if route.LogicalModelRevisionID != revision.ID || !route.Enabled || route.Weight <= 0 {
			continue
		}
		out = append(out, api.RouteCandidate{Route: route, LogicalModel: model, Revision: revision,
			ChannelModelID: route.ChannelModelID, CapabilitySpec: revision.CapabilitySpec})
	}
	return out, nil
}

// Run runs the contract against any module constructor.
func Run[T any](t *testing.T, newModule func(api.Deps) (T, error), adapt func(T) Bundle) {
	t.Helper()
	ctx := context.Background()
	build := func() (Bundle, *Memory) {
		memory := NewMemory()
		memory.BindChannelModel("cm-1", "ch-1", true, true)
		module, err := newModule(memory.Deps())
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		return adapt(module), memory
	}

	t.Run("revision_is_immutable_and_old_route_snapshot_survives_republish", func(t *testing.T) {
		b, _ := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		model, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "video-x", Name: "Video X", Capability: "video", Enabled: true})
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		r1, err := b.Admin.PublishRevision(ctx, "admin", model.ID, json.RawMessage(`{"capability":"video","operations":["text_to_video"]}`), json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		route, err := b.Admin.SaveRoute(ctx, "admin", api.Route{LogicalModelRevisionID: r1.ID, ChannelModelID: "cm-1", Enabled: true, Priority: 5, Weight: 100})
		if err != nil {
			t.Fatal(err)
		}
		old, err := b.Router.Resolve(ctx, model.ID, "default", 7)
		if err != nil || old.Revision.ID != r1.ID || old.Route.ID != route.ID || old.ChannelID != "ch-1" {
			t.Fatalf("first resolve = %+v err=%v", old, err)
		}
		r2, err := b.Admin.PublishRevision(ctx, "admin", model.ID, json.RawMessage(`{"capability":"video","operations":["reference_to_video"]}`), json.RawMessage(`{}`))
		if err != nil || r2.Version != 2 || r2.ID == r1.ID {
			t.Fatalf("second publish = %+v err=%v", r2, err)
		}
		pinned, err := b.Directory.Revision(ctx, r1.ID)
		if err != nil || !bytes.Equal(pinned.CapabilitySpec, r1.CapabilitySpec) {
			t.Fatalf("old revision changed after republish: %+v err=%v", pinned, err)
		}
		if _, err := b.Router.Resolve(ctx, model.ID, "default", 7); !errors.Is(err, api.ErrNoRoute) {
			t.Fatalf("new revision without routes unexpectedly resolved: %v", err)
		}
		// Legacy model ids resolve after the public code.
		updated, _ := b.Directory.Model(ctx, model.ID)
		updated.LegacyModelIDs = []string{"legacy-video"}
		if _, err := b.Admin.UpdateModel(ctx, "admin", updated); err != nil {
			t.Fatal(err)
		}
		byLegacy, err := b.Directory.ModelByCode(ctx, "legacy-video")
		if err != nil || byLegacy.ID != model.ID {
			t.Fatalf("legacy lookup = %+v err=%v", byLegacy, err)
		}
	})

	t.Run("group_multiplier_currency_and_default_delete_protection", func(t *testing.T) {
		b, _ := build()
		def, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true,
			ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}}}); err != nil {
			t.Fatal(err)
		}
		got, err := b.Rules.EffectiveMultiplier(ctx, "vip", "video-x")
		if err != nil || got != 30000 {
			t.Fatalf("multiplier = %d err=%v", got, err)
		}
		usd, err := b.Rules.ConvertPrice(ctx, "vip", 1_000_000, "USD", "video-x")
		if err != nil || usd != 21_000_000 {
			t.Fatalf("usd conversion = %d err=%v", usd, err)
		}
		if _, err := b.Rules.EffectiveMultiplier(ctx, "vip", "none"); err != nil {
			t.Fatal(err)
		}
		if err := b.Groups.Delete(ctx, "admin", def.ID); !errors.Is(err, api.ErrDefaultGroupProtected) {
			t.Fatalf("default delete = %v", err)
		}
	})

	t.Run("group_delete_refused_when_holding_accounts", func(t *testing.T) {
		b, memory := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		vip, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}})
		if err != nil {
			t.Fatal(err)
		}
		memory.BindGroupUserCount("vip", 2)
		err = b.Groups.Delete(ctx, "admin", vip.ID)
		if !errors.Is(err, api.ErrGroupInUse) {
			t.Fatalf("delete occupied group = %v, want ErrGroupInUse", err)
		}
		if !errors.Is(err, api.ErrConflict) {
			t.Fatalf("occupied-group error = %v, want ErrConflict classification", err)
		}
		got, err := b.Groups.Group(ctx, "vip")
		if err != nil || got.ID != vip.ID {
			t.Fatalf("occupied group was deleted: %+v err=%v", got, err)
		}
	})

	t.Run("group_delete_succeeds_when_no_accounts", func(t *testing.T) {
		b, memory := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		vip, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}})
		if err != nil {
			t.Fatal(err)
		}
		memory.BindGroupUserCount("vip", 0)
		if err := b.Groups.Delete(ctx, "admin", vip.ID); err != nil {
			t.Fatalf("delete group with zero accounts = %v", err)
		}
		if _, err := b.Groups.Group(ctx, "vip"); !errors.Is(err, api.ErrGroupNotFound) {
			t.Fatalf("group after delete = %v, want ErrGroupNotFound", err)
		}
	})

	t.Run("group_delete_propagates_count_read_failure", func(t *testing.T) {
		b, memory := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		vip, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}})
		if err != nil {
			t.Fatal(err)
		}
		readErr := errors.New("identity count read failed")
		memory.BindGroupUsersErr(readErr)
		if err := b.Groups.Delete(ctx, "admin", vip.ID); !errors.Is(err, readErr) {
			t.Fatalf("count read failure = %v, want propagated error", err)
		}
		// The public Group endpoint now fails closed through the same count port;
		// verify the store row itself was not released through the memory double.
		got, err := memory.Group(ctx, "vip")
		if err != nil || got.ID != vip.ID {
			t.Fatalf("group deleted after count read failure: %+v err=%v", got, err)
		}
	})

	t.Run("group_projection_exposes_channel_default_override_and_user_facts", func(t *testing.T) {
		b, memory := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		vip, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: false,
			ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}}})
		if err != nil {
			t.Fatal(err)
		}
		memory.BindGroupUserCount("vip", 3)
		updated, err := b.Groups.UpdateChannels(ctx, "admin", vip.ID, []string{"ch-1", "ch-2"})
		if err != nil {
			t.Fatal(err)
		}
		if updated.UserCount != 3 || len(updated.ChannelIDs) != 2 || updated.ChannelIDs[0] != "ch-1" ||
			updated.ChannelIDs[1] != "ch-2" {
			t.Fatalf("update channels return = %+v", updated)
		}

		got, err := b.Groups.Group(ctx, "vip")
		if err != nil {
			t.Fatal(err)
		}
		if got.IsDefault {
			t.Fatalf("vip IsDefault = true, want false")
		}
		if got.OverrideCount != 1 {
			t.Fatalf("vip override count = %d, want 1", got.OverrideCount)
		}
		if got.UserCount != 3 {
			t.Fatalf("vip user count = %d, want 3", got.UserCount)
		}
		if len(got.ChannelIDs) != 2 || got.ChannelIDs[0] != "ch-1" || got.ChannelIDs[1] != "ch-2" {
			t.Fatalf("vip channel ids = %v", got.ChannelIDs)
		}
		// Currency rates ride side by side; there is no either/or derivation.
		if got.PointsPerUSD != 7_000_000 || got.PointsPerCNY != 1_000_000 {
			t.Fatalf("currency rates = %d/%d, want 7000000/1000000", got.PointsPerUSD, got.PointsPerCNY)
		}

		def, err := b.Groups.Group(ctx, "default")
		if err != nil {
			t.Fatal(err)
		}
		if !def.IsDefault {
			t.Fatalf("default IsDefault = false, want true")
		}
		if def.UserCount != 0 || def.OverrideCount != 0 || len(def.ChannelIDs) != 0 {
			t.Fatalf("default projection = %+v", def)
		}

		list, err := b.Groups.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 2 {
			t.Fatalf("list = %+v", list)
		}
		for _, item := range list {
			switch item.Code {
			case "vip":
				if item.IsDefault || item.UserCount != 3 || item.OverrideCount != 1 || len(item.ChannelIDs) != 2 {
					t.Fatalf("list vip projection = %+v", item)
				}
			case "default":
				if !item.IsDefault || item.UserCount != 0 || item.OverrideCount != 0 {
					t.Fatalf("list default projection = %+v", item)
				}
			}
		}
	})

	t.Run("group_badge_style_vocabulary_rejects_unknown_and_normalizes_empty", func(t *testing.T) {
		b, memory := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		// An unknown badge style fails closed and is not persisted.
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP", RatioBasisPoints: 15000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, BadgeStyle: "solid",
			ModelOverrides: []api.GroupOverride{}}); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("create with unknown badge_style = %v, want ErrInvalid", err)
		}
		if _, err := memory.Group(ctx, "vip"); !errors.Is(err, api.ErrGroupNotFound) {
			t.Fatalf("rejected group was persisted: %v", err)
		}
		// Empty badge style normalizes to none on create and reads back unchanged.
		created, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "plain", Name: "Plain", RatioBasisPoints: 10000,
			PointsPerUSD: 1, PointsPerCNY: 1, AllChannels: true, ModelOverrides: []api.GroupOverride{}})
		if err != nil {
			t.Fatal(err)
		}
		if created.BadgeStyle != api.BadgeStyleNone {
			t.Fatalf("empty badge_style = %q, want %q", created.BadgeStyle, api.BadgeStyleNone)
		}
		got, err := b.Groups.Group(ctx, "plain")
		if err != nil || got.BadgeStyle != api.BadgeStyleNone {
			t.Fatalf("read back = %+v err=%v", got, err)
		}
		// Unknown badge style on update is rejected; empty normalizes to none.
		stored, err := b.Groups.Group(ctx, "plain")
		if err != nil {
			t.Fatal(err)
		}
		bad := stored
		bad.BadgeStyle = "solid"
		if _, err := b.Groups.Update(ctx, "admin", bad); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("update with unknown badge_style = %v, want ErrInvalid", err)
		}
		cleared := stored
		cleared.BadgeStyle = ""
		updated, err := b.Groups.Update(ctx, "admin", cleared)
		if err != nil {
			t.Fatalf("update with empty badge_style: %v", err)
		}
		if updated.BadgeStyle != api.BadgeStyleNone {
			t.Fatalf("updated empty badge_style = %q, want %q", updated.BadgeStyle, api.BadgeStyleNone)
		}
	})

	t.Run("group_projection_propagates_count_read_failure", func(t *testing.T) {
		b, memory := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 1, PointsPerCNY: 1, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		readErr := errors.New("identity count read failed")
		memory.BindGroupUsersErr(readErr)
		if _, err := b.Groups.Group(ctx, "default"); !errors.Is(err, readErr) {
			t.Fatalf("group count read failure = %v, want propagated error", err)
		}
		if _, err := b.Groups.List(ctx); !errors.Is(err, readErr) {
			t.Fatalf("list count read failure = %v, want propagated error", err)
		}
	})

	t.Run("group_channel_visibility_filters_routes", func(t *testing.T) {
		b, memory := build()
		memory.BindChannelModel("cm-2", "ch-2", true, true)
		model, _ := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "vis", Name: "Vis", Capability: "image", Enabled: true})
		rev, _ := b.Admin.PublishRevision(ctx, "admin", model.ID, json.RawMessage(`{"capability":"image"}`), json.RawMessage(`{}`))
		_, _ = b.Admin.SaveRoute(ctx, "admin", api.Route{LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-1", Enabled: true, Priority: 10, Weight: 1})
		_, _ = b.Admin.SaveRoute(ctx, "admin", api.Route{LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-2", Enabled: true, Priority: 20, Weight: 1})
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "restricted", Name: "Restricted", RatioBasisPoints: 10000,
			PointsPerUSD: 1, PointsPerCNY: 1, AllChannels: false, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		group, _ := b.Groups.Group(ctx, "restricted")
		if _, err := b.Groups.UpdateChannels(ctx, "admin", group.ID, []string{"ch-1"}); err != nil {
			t.Fatal(err)
		}
		chosen, err := b.Router.Select(ctx, model.ID, "restricted", 1)
		if err != nil || chosen.ChannelID != "ch-1" {
			t.Fatalf("restricted selection = %+v err=%v", chosen, err)
		}
		all, err := b.Router.Select(ctx, model.ID, "default" /* missing default group */, 1)
		if !errors.Is(err, api.ErrGroupNotFound) {
			t.Fatalf("missing default group = %+v err=%v", all, err)
		}
	})

	t.Run("channel_access_facts_filter_disabled_and_missing_models", func(t *testing.T) {
		b, memory := build()
		memory.BindChannelModel("cm-model-off", "ch-model-off", false, true)
		memory.BindChannelModel("cm-channel-off", "ch-channel-off", true, false)
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		model, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "access", Name: "Access", Capability: "video", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		rev, err := b.Admin.PublishRevision(ctx, "admin", model.ID, json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		for _, route := range []api.Route{
			{LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-1", Enabled: true, Priority: 10, Weight: 100},
			{LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-model-off", Enabled: true, Priority: 20, Weight: 100},
			{LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-channel-off", Enabled: true, Priority: 30, Weight: 100},
			{LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-missing", Enabled: true, Priority: 40, Weight: 100},
		} {
			if _, err := b.Admin.SaveRoute(ctx, "admin", route); err != nil {
				t.Fatal(err)
			}
		}
		candidates, err := b.Router.Candidates(ctx, model.ID, "default")
		if err != nil || len(candidates) != 1 {
			t.Fatalf("candidates = %+v err=%v, want only the live enabled channel model", candidates, err)
		}
		got := candidates[0]
		if got.ChannelModelID != "cm-1" || got.ChannelID != "ch-1" || !got.ChannelEnabled || !got.ChannelModelEnabled {
			t.Fatalf("candidate channel facts = %+v", got)
		}
		chosen, err := b.Router.Select(ctx, model.ID, "default", 7)
		if err != nil || chosen.ChannelModelID != "cm-1" {
			t.Fatalf("select = %+v err=%v", chosen, err)
		}
	})

	t.Run("route_attempt_blocks_stale_worker_resend", func(t *testing.T) {
		b, _ := build()
		if _, err := b.Attempts.Start(ctx, api.RouteAttempt{ID: "a1", TaskID: "t1", RouteRun: 0, AttemptNumber: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Attempts.Advance(ctx, "a1", api.DispatchSubmissionUnknown, "", "", ""); err != nil {
			t.Fatal(err)
		}
		if _, _, err := b.Attempts.Recover(ctx, "t1", 0, 1); !errors.Is(err, api.ErrRouteDispatchUncertain) {
			t.Fatalf("ambiguous attempt recovery = %v", err)
		}
		if _, err := b.Attempts.Advance(ctx, "a1", api.DispatchAccepted, "provider-1", "", ""); err != nil {
			t.Fatal(err)
		}
		got, skip, err := b.Attempts.Recover(ctx, "t1", 0, 2)
		if err != nil || !skip || got.ProviderRequestID != "provider-1" {
			t.Fatalf("recovered = %+v skip=%v err=%v", got, skip, err)
		}
	})

	t.Run("admin_detail_projection_shares_list_facts", func(t *testing.T) {
		b, _ := build()
		if _, err := b.Groups.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default", RatioBasisPoints: 10000,
			PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000, AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
			t.Fatal(err)
		}
		model, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{
			Code: "video-x", Name: "Video X", Icon: "🎬", Description: "Short drama clip",
			Capability: "video", Enabled: true, SortOrder: 3, UnitPriceMicrocredits: 42_000,
		})
		if err != nil {
			t.Fatal(err)
		}
		rev, err := b.Admin.PublishRevision(ctx, "admin", model.ID, json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Admin.SaveRoute(ctx, "admin", api.Route{
			LogicalModelRevisionID: rev.ID, ChannelModelID: "cm-1", Enabled: true, Priority: 10, Weight: 100,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Admin.SavePriceSKU(ctx, "admin", api.PriceSKU{
			LogicalModelRevisionID: rev.ID, Code: "basic", Enabled: true,
		}); err != nil {
			t.Fatal(err)
		}

		detail, err := b.Directory.AdminModelDetail(ctx, model.ID)
		if err != nil {
			t.Fatal(err)
		}
		views, err := b.Directory.AdminModels(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var view api.AdminModelView
		for _, candidate := range views {
			if candidate.ID == model.ID {
				view = candidate
			}
		}
		if view.ID == "" {
			t.Fatalf("list view missing for %s: %+v", model.ID, views)
		}
		if view.Icon != model.Icon || view.Description != model.Description ||
			view.SortOrder != model.SortOrder || view.UnitPriceMicrocredits != model.UnitPriceMicrocredits {
			t.Fatalf("list projection lost model fields: %+v", view)
		}
		if !bytes.Equal(view.CapabilitySpec, rev.CapabilitySpec) {
			t.Fatalf("list spec = %q, want %q", view.CapabilitySpec, rev.CapabilitySpec)
		}
		if detail.RouteAvailable != view.RouteAvailable || detail.RouteError != view.RouteError ||
			detail.CapabilitySourceError != view.CapabilitySourceError || len(detail.Routes) != len(view.Routes) {
			t.Fatalf("detail = %+v, list view = %+v", detail, view)
		}
		if detail.Revision == nil || detail.Revision.ID != rev.ID ||
			len(detail.PriceSKUs) != 1 || detail.PriceSKUs[0].Code != "basic" {
			t.Fatalf("prefill facts = %+v", detail)
		}
		if len(detail.Routes) != 1 || detail.Routes[0] != view.Routes[0] {
			t.Fatalf("routes detail=%+v list=%+v", detail.Routes, view.Routes)
		}

		bare, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "bare", Name: "Bare", Capability: "video", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		empty, err := b.Directory.AdminModelDetail(ctx, bare.ID)
		if err != nil {
			t.Fatal(err)
		}
		if empty.Revision != nil || empty.Routes == nil || len(empty.Routes) != 0 ||
			empty.PriceSKUs == nil || len(empty.PriceSKUs) != 0 {
			t.Fatalf("empty detail = %+v", empty)
		}
		if empty.RouteAvailable || empty.RouteError != api.AvailabilityNoRevision ||
			empty.CapabilitySourceError != api.AvailabilityNoRevision {
			t.Fatalf("empty projection = %+v", empty)
		}
		bareViews, err := b.Directory.AdminModels(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var bareView api.AdminModelView
		for _, candidate := range bareViews {
			if candidate.ID == bare.ID {
				bareView = candidate
			}
		}
		if bareView.ID == "" || len(bareView.CapabilitySpec) != 0 {
			t.Fatalf("bare list view = %+v, want empty spec", bareView)
		}
	})

	t.Run("model_name_projection_resolves_batch_and_keeps_archived_names", func(t *testing.T) {
		b, memory := build()
		first, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "video-x", Name: "Video X", Capability: "video", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		second, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "image-y", Name: "Image Y", Capability: "image", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		// The archived model still resolves its name at read time (P8 read-time
		// projection): archived rows are included, names are not snapshotted
		// into the order/log row.
		if err := b.Admin.ArchiveModel(ctx, "admin", second.ID); err != nil {
			t.Fatal(err)
		}

		projections, err := b.Directory.ModelNamesByIDs(ctx, []string{first.ID, second.ID, "ghost"})
		if err != nil {
			t.Fatal(err)
		}
		if len(projections) != 2 {
			t.Fatalf("name projections = %d, want 2: %+v", len(projections), projections)
		}
		byID := map[string]api.ModelNameProjection{}
		for _, p := range projections {
			byID[p.ID] = p
		}
		if byID[first.ID].Code != "video-x" || byID[first.ID].Name != "Video X" {
			t.Fatalf("first projection = %+v", byID[first.ID])
		}
		if byID[second.ID].Code != "image-y" || byID[second.ID].Name != "Image Y" {
			t.Fatalf("archived projection = %+v", byID[second.ID])
		}
		if _, ok := byID["ghost"]; ok {
			t.Fatal("missing id must stay absent; no fabricated name")
		}
		empty, err := b.Directory.ModelNamesByIDs(ctx, nil)
		if err != nil || len(empty) != 0 {
			t.Fatalf("empty batch = %+v err=%v", empty, err)
		}
		// The store-level batch read still sees the archived row through Memory.
		rows, err := memory.ModelsByIDs(ctx, []string{second.ID})
		if err != nil || len(rows) != 1 || rows[0].ID != second.ID {
			t.Fatalf("store batch read = %+v err=%v", rows, err)
		}
	})

	t.Run("frontend_models_filter_enabled_active_revision_and_fails_closed", func(t *testing.T) {
		b, memory := build()
		live, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "live", Name: "Live", Capability: "video", Enabled: true, SortOrder: 2})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Admin.PublishRevision(ctx, "admin", live.ID, json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
		disabled, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "disabled", Name: "Disabled", Capability: "video", Enabled: false})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Admin.PublishRevision(ctx, "admin", disabled.ID, json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "bare", Name: "Bare", Capability: "image", Enabled: true}); err != nil {
			t.Fatal(err)
		}
		archived, err := b.Admin.CreateModel(ctx, "admin", api.LogicalModel{Code: "archived", Name: "Archived", Capability: "image", Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := b.Admin.PublishRevision(ctx, "admin", archived.ID, json.RawMessage(`{"capability":"image"}`), json.RawMessage(`{}`)); err != nil {
			t.Fatal(err)
		}
		if err := b.Admin.ArchiveModel(ctx, "admin", archived.ID); err != nil {
			t.Fatal(err)
		}

		frontend, err := b.Directory.FrontendModels(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(frontend) != 1 || frontend[0].ID != live.ID {
			t.Fatalf("frontend models = %+v, want only live", frontend)
		}
		if frontend[0].Code != "live" || frontend[0].Name != "Live" ||
			frontend[0].Capability != "video" || frontend[0].SortOrder != 2 {
			t.Fatalf("frontend summary = %+v", frontend[0])
		}

		// A pinned active revision whose row is missing fails closed instead of
		// being projected as a usable frontend model.
		stored, err := memory.Model(ctx, live.ID)
		if err != nil {
			t.Fatal(err)
		}
		stored.ActiveRevisionID = "missing-revision"
		if _, err := memory.SaveModel(ctx, stored); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Directory.FrontendModels(ctx); !errors.Is(err, api.ErrNotFound) {
			t.Fatalf("missing active revision = %v, want ErrNotFound", err)
		}
	})
}
