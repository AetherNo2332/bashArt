package channeladmin

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/channeladmin/api/contracttest"
)

type actorCountingStore struct {
	api.Store
	calls int
}

func (s *actorCountingStore) UpdateChannel(ctx context.Context, channel api.ChannelWrite) (api.Channel, error) {
	s.calls++
	return s.Store.UpdateChannel(ctx, channel)
}
func (s *actorCountingStore) DeleteChannel(ctx context.Context, id string, now time.Time) error {
	s.calls++
	return s.Store.DeleteChannel(ctx, id, now)
}
func (s *actorCountingStore) UpdateChannelEnabled(ctx context.Context, id string, enabled bool, now time.Time) (api.Channel, error) {
	s.calls++
	return s.Store.UpdateChannelEnabled(ctx, id, enabled, now)
}
func (s *actorCountingStore) UpdateConcurrencyLimit(ctx context.Context, id string, limit int, now time.Time) (api.Channel, error) {
	s.calls++
	return s.Store.UpdateConcurrencyLimit(ctx, id, limit, now)
}
func (s *actorCountingStore) DeleteChannelModel(ctx context.Context, id string, now time.Time) error {
	s.calls++
	return s.Store.DeleteChannelModel(ctx, id, now)
}
func (s *actorCountingStore) DeletePriceTier(ctx context.Context, id string, now time.Time) error {
	s.calls++
	return s.Store.DeletePriceTier(ctx, id, now)
}

func bundle(m *Module) contracttest.Bundle {
	return contracttest.Bundle{Directory: m, Admin: m, CallLogger: m, Credentials: m}
}

func TestChannelAdminContractThroughModule(t *testing.T) {
	contracttest.Run(t, New, bundle)
}

func TestNewRejectsMissingPorts(t *testing.T) {
	deps := contracttest.NewMemory().Deps()
	deps.Store = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil store accepted")
	}
	deps = contracttest.NewMemory().Deps()
	deps.Audit = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil audit accepted")
	}
}

var _ api.Admin = (*Module)(nil)

func TestWriteActorIsCheckedBeforeStore(t *testing.T) {
	memory := contracttest.NewMemory()
	store := &actorCountingStore{Store: memory}
	deps := memory.Deps()
	deps.Store = store
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := module.UpdateChannel(ctx, " ", api.ChannelWrite{ID: "c1"}); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("update channel empty actor = %v", err)
	}
	if err := module.DeleteChannel(ctx, "", "c1"); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("delete channel empty actor = %v", err)
	}
	if _, err := module.UpdateChannelEnabled(ctx, "", "c1", true); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("enable channel empty actor = %v", err)
	}
	if _, err := module.UpdateConcurrencyLimit(ctx, "", "c1", 1); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("concurrency empty actor = %v", err)
	}
	if err := module.DeleteChannelModel(ctx, "", "m1"); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("delete model empty actor = %v", err)
	}
	if err := module.DeletePriceTier(ctx, "", "t1"); !errors.Is(err, api.ErrInvalidChannel) {
		t.Fatalf("delete tier empty actor = %v", err)
	}
	if store.calls != 0 {
		t.Fatalf("store was called %d times before rejecting an empty actor", store.calls)
	}
}

func TestSavePriceTierMergesSelectorAttributesAndReferenceSeconds(t *testing.T) {
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	channel, err := module.CreateChannel(ctx, "admin", api.ChannelWrite{Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.SaveChannelModel(ctx, "admin", api.ChannelModelWrite{ChannelID: channel.ID, ModelKey: "video-1", Capability: "video", Protocol: "video.ark", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	tier, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, Resolution: "1080p", VideoSeconds: 8, BillingMode: "unit",
		Selector: api.PriceTierSelector{
			Attributes:       map[string]json.RawMessage{"voice": json.RawMessage(`"nova"`), "lang": json.RawMessage(`"zh"`)},
			ReferenceSeconds: 5,
		},
		Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save tier: %v", err)
	}
	for _, want := range []string{`"attributes":{"lang":"zh","voice":"nova"}`, `"reference_seconds":5`, `"reference_video":true`} {
		if !strings.Contains(tier.SelectorKey, want) {
			t.Fatalf("selector key ignored selector content: missing %s in %s", want, tier.SelectorKey)
		}
	}
	selected, err := module.MatchPriceTier(ctx, model.ID, api.PriceTierSelector{
		Resolution: "1080p", VideoSeconds: 8, BillingMode: "unit",
		ReferenceVideo: true, ReferenceSeconds: 5,
		Attributes: map[string]json.RawMessage{"voice": json.RawMessage(`"nova"`), "lang": json.RawMessage(`"zh"`)},
	})
	if err != nil || selected.ID != tier.ID {
		t.Fatalf("matching selector = %+v err=%v", selected, err)
	}
	if _, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, Selector: api.PriceTierSelector{ReferenceSeconds: -1}, Enabled: true,
	}); !errors.Is(err, api.ErrInvalidPriceTier) {
		t.Fatalf("negative reference seconds = %v", err)
	}
}

func TestPriceTierCostRoundtripValidationAndSubsetMatch(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	channel, err := module.CreateChannel(ctx, "admin", api.ChannelWrite{Name: "P", BaseURL: "https://api.example.com", APIKey: "k", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.SaveChannelModel(ctx, "admin", api.ChannelModelWrite{ChannelID: channel.ID, ModelKey: "v1", Capability: "video", Protocol: "video.ark", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}

	// Known-cost tier roundtrips its five legs through SavePriceTier.
	known, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, Resolution: "1080p",
		Selector: api.PriceTierSelector{Resolution: "1080p"},
		Enabled:  true, PriceConfigured: true,
		CostConfigured: true, CostUnitPriceMicrocredits: 500, CostInputTokenPriceMicrocredits: 11,
		CostOutputTokenPriceMicrocredits: 22, CostCachedTokenPriceMicrocredits: 33, CostCacheWriteTokenPriceMicrocredits: 44,
	})
	if err != nil {
		t.Fatalf("save known-cost tier: %v", err)
	}
	got, err := module.PriceTier(ctx, known.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.CostConfigured || got.CostUnitPriceMicrocredits != 500 || got.CostInputTokenPriceMicrocredits != 11 ||
		got.CostOutputTokenPriceMicrocredits != 22 || got.CostCachedTokenPriceMicrocredits != 33 ||
		got.CostCacheWriteTokenPriceMicrocredits != 44 {
		t.Fatalf("cost roundtrip = %+v", got)
	}

	// Unknown upstream cost with any nonzero leg is rejected rather than read as free.
	if _, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, Selector: api.PriceTierSelector{Resolution: "720p"},
		Enabled: true, CostConfigured: false, CostInputTokenPriceMicrocredits: 1,
	}); !errors.Is(err, api.ErrInvalidPriceTier) {
		t.Fatalf("unknown-cost nonzero leg = %v", err)
	}

	// Subset match: a tier declaring resolution+video_seconds still matches a
	// request that carries an extra billing_mode field, and beats the less
	// specific resolution-only tier.
	specific, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, Selector: api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8},
		Resolution: "1080p", VideoSeconds: 8, Enabled: true, PriceVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	matched, err := module.MatchPriceTier(ctx, model.ID, api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8, BillingMode: "token"})
	if err != nil || matched.ID != specific.ID {
		t.Fatalf("subset match = %+v err=%v", matched, err)
	}

	// Unmatched selector falls through to ErrPriceTierNotFound (no wildcard tier).
	if _, err := module.MatchPriceTier(ctx, model.ID, api.PriceTierSelector{Resolution: "4k"}); !errors.Is(err, api.ErrPriceTierNotFound) {
		t.Fatalf("unmatched = %v", err)
	}
}

type scopeStubStore struct {
	api.Store
	channel api.Channel
}

func (s scopeStubStore) Channel(ctx context.Context, id string) (api.Channel, error) {
	if id == s.channel.ID {
		return s.channel, nil
	}
	return s.Store.Channel(ctx, id)
}

func TestChannelModelAccess_ProjectsLiveSystemEnablement(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	channel, err := module.CreateChannel(ctx, "admin", api.ChannelWrite{
		Name: "Primary", BaseURL: "https://api.example.com", APIKey: "k", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	const fact = `{"video":{"aspect_ratio":{"values":["16:9"]}}}`
	model, err := module.SaveChannelModel(ctx, "admin", api.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "video-1", Capability: "video", Protocol: "video.ark",
		CapabilityConfig: json.RawMessage(fact), Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	access, err := module.ChannelModelAccess(ctx, model.ID)
	if err != nil || access.ChannelID != channel.ID || !access.ChannelEnabled || !access.ChannelModelEnabled {
		t.Fatalf("access = %+v err=%v", access, err)
	}
	if string(access.CapabilityConfig) != fact {
		t.Fatalf("capability fact = %q, want %q", access.CapabilityConfig, fact)
	}
	if _, err := module.UpdateChannelEnabled(ctx, "admin", channel.ID, false); err != nil {
		t.Fatal(err)
	}
	if access, err := module.ChannelModelAccess(ctx, model.ID); err != nil || access.ChannelEnabled || !access.ChannelModelEnabled {
		t.Fatalf("disabled channel access = %+v err=%v", access, err)
	}
	if _, err := module.SaveChannelModel(ctx, "admin", api.ChannelModelWrite{
		ChannelID: model.ChannelID, ModelKey: model.ModelKey, Capability: model.Capability,
		Protocol: model.Protocol, CapabilityConfig: model.CapabilityConfig, Enabled: false,
	}); err != nil {
		t.Fatal(err)
	}
	if access, err := module.ChannelModelAccess(ctx, model.ID); err != nil || access.ChannelEnabled || access.ChannelModelEnabled {
		t.Fatalf("disabled model access = %+v err=%v", access, err)
	}
	if _, err := module.ChannelModelAccess(ctx, "missing"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing model access = %v, want ErrNotFound", err)
	}
	if err := module.DeleteChannelModel(ctx, "admin", model.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := module.ChannelModelAccess(ctx, model.ID); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("deleted model access = %v, want ErrNotFound", err)
	}

	// A channel outside ScopeSystem is never exposed to routing.
	if _, err := memory.SaveChannelModel(ctx, api.ChannelModel{
		ID: "cm-custom", ChannelID: "custom-channel", ModelKey: "custom", Capability: "video", Protocol: "video.ark", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	deps := memory.Deps()
	deps.Store = scopeStubStore{Store: memory, channel: api.Channel{ID: "custom-channel", Scope: "custom", Enabled: true}}
	scoped, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.ChannelModelAccess(ctx, "cm-custom"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("non-system scope access = %v, want ErrNotFound", err)
	}
}

func TestChannelModelAccess_ProjectsCapabilityFactWithoutCredentials(t *testing.T) {
	ctx := context.Background()

	// Reflection guard: the projection DTO must stay restricted to non-secret
	// access facts. Fail loudly if a credential-like field is ever added.
	want := map[string]bool{
		"ChannelID": true, "ChannelModelEnabled": true, "ChannelEnabled": true, "CapabilityConfig": true,
	}
	typ := reflect.TypeOf(api.ChannelModelAccess{})
	if typ.NumField() != len(want) {
		t.Fatalf("ChannelModelAccess has %d fields, want %d", typ.NumField(), len(want))
	}
	secretHints := []string{"apikey", "api_key", "secret", "header", "token", "credential", "password", "authorization"}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !want[f.Name] {
			t.Fatalf("unexpected ChannelModelAccess field %q", f.Name)
		}
		tag := strings.ToLower(f.Tag.Get("json"))
		name := strings.ToLower(f.Name)
		for _, hint := range secretHints {
			if strings.Contains(tag, hint) || strings.Contains(name, hint) {
				t.Fatalf("ChannelModelAccess field %q looks like a credential (json=%q)", f.Name, f.Tag.Get("json"))
			}
		}
	}
	if f, ok := typ.FieldByName("CapabilityConfig"); !ok || f.Tag.Get("json") != "capability_config,omitempty" {
		t.Fatalf("CapabilityConfig json tag = %q, want capability_config,omitempty", f.Tag.Get("json"))
	}

	const fact = `{"video":{"aspect_ratio":{"values":["16:9","4:3"]}}}`
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	channel, err := module.CreateChannel(ctx, "admin", api.ChannelWrite{
		Name: "Primary", BaseURL: "https://api.example.com", APIKey: "must-never-leak",
		SecretKey: "must-never-leak", Headers: map[string]string{"Authorization": "must-never-leak"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.SaveChannelModel(ctx, "admin", api.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "video-fact", Capability: "video", Protocol: "video.ark",
		CapabilityConfig: json.RawMessage(fact), Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	access, err := module.ChannelModelAccess(ctx, model.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(access.CapabilityConfig) != fact {
		t.Fatalf("capability fact = %q, want %q", access.CapabilityConfig, fact)
	}
	raw, err := json.Marshal(access)
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"must-never-leak", "api_key", "secret_key", "headers", "authorization"} {
		if strings.Contains(string(raw), leaked) {
			t.Fatalf("access JSON leaks %q: %s", leaked, raw)
		}
	}

	// Fail-closed: a non-system scope is never projected, even with a valid fact.
	if _, err := memory.SaveChannelModel(ctx, api.ChannelModel{
		ID: "cm-outside", ChannelID: "outside-channel", ModelKey: "outside", Capability: "video", Protocol: "video.ark",
		CapabilityConfig: json.RawMessage(fact), Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	deps := memory.Deps()
	deps.Store = scopeStubStore{Store: memory, channel: api.Channel{ID: "outside-channel", Scope: "custom", Enabled: true}}
	scoped, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := scoped.ChannelModelAccess(ctx, "cm-outside"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("non-system scope access = %v, want ErrNotFound", err)
	}
}

func TestImportExportRoundTripLegacyFormat(t *testing.T) {
	ctx := context.Background()
	mem := contracttest.NewMemory()
	mod, err := New(mem.Deps())
	if err != nil {
		t.Fatal(err)
	}
	payload := api.ChannelTransferFile{
		Format: api.FormatLegacyYingce, Version: api.TransferVersion,
		Channels: []api.ChannelTransferChannel{{
			Name: "legacy-bridge", BaseURL: "https://api.example.com", APIFormat: "openai", Enabled: true,
			Models: []api.ChannelTransferModel{{
				ModelKey: "models/gpt-x", DisplayName: "GPT-X", Capability: "text", Protocol: "chat-completion", Enabled: true,
				Tiers: []api.ChannelTransferTier{{UnitPriceMicrocredits: 10, PriceConfigured: true, Enabled: true,
					CostConfigured: true, CostUnitPriceMicrocredits: 123, CostInputTokenPriceMicrocredits: 45}},
			}},
		}},
	}
	result, err := mod.ImportChannels(ctx, "admin-1", payload)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if len(result.CreatedChannels) != 1 || result.SavedModels != 1 || result.SavedTiers != 1 || len(result.Errors) != 0 {
		t.Fatalf("import result = %+v", result)
	}

	// New channels created from an envelope carry no secret and are still enabled.
	channels, err := mod.Channels(ctx, api.ScopeSystem, true)
	if err != nil || len(channels) != 1 || !channels[0].Enabled {
		t.Fatalf("channels = %+v err=%v", channels, err)
	}
	creds, err := mod.Credentials(ctx, channels[0].ID)
	if err != nil || creds.APIKey != "" {
		t.Fatalf("imported channel should have empty key: %+v err=%v", creds, err)
	}

	// Export emits the bashart format and never carries credentials.
	exported, err := mod.ExportChannels(ctx, "admin-1", nil)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if exported.Format != api.FormatBashart || len(exported.Channels) != 1 {
		t.Fatalf("export = %+v", exported)
	}
	// import normalizes away the "models/" prefix, matching legacy semantics
	if exported.Channels[0].Models[0].ModelKey != "gpt-x" {
		t.Fatalf("model key lost: %+v", exported.Channels[0].Models[0])
	}
	// The envelope round trip preserves the upstream-cost legs and flag.
	exportedTier := exported.Channels[0].Models[0].Tiers[0]
	if !exportedTier.CostConfigured || exportedTier.CostUnitPriceMicrocredits != 123 || exportedTier.CostInputTokenPriceMicrocredits != 45 {
		t.Fatalf("export lost cost: %+v", exportedTier)
	}
}

func TestImportAcceptsAnyFormatLabel(t *testing.T) {
	ctx := context.Background()
	mod, _ := New(contracttest.NewMemory().Deps())
	payload := api.ChannelTransferFile{
		Format: "infinite-canvas.system-channels", Version: api.TransferVersion,
		Channels: []api.ChannelTransferChannel{{Name: "x", BaseURL: "https://api.example.com", Models: []api.ChannelTransferModel{{ModelKey: "m", Capability: "text", Protocol: "p"}}}},
	}
	result, err := mod.ImportChannels(ctx, "admin-1", payload)
	if err != nil || len(result.CreatedChannels) != 1 || len(result.Errors) != 0 {
		t.Fatalf("format label should not gate import: result=%+v err=%v", result, err)
	}
}

func TestImportChannelsCollectsLocatablePartialErrors(t *testing.T) {
	ctx := context.Background()
	mod, _ := New(contracttest.NewMemory().Deps())
	payload := api.ChannelTransferFile{
		Format: api.FormatBashart, Version: api.TransferVersion,
		Channels: []api.ChannelTransferChannel{
			{
				Name: "broken-channel", BaseURL: "ftp://not-http",
				Models: []api.ChannelTransferModel{{ModelKey: "m0", Capability: "text", Protocol: "p"}},
			},
			{
				Name: "good-channel", BaseURL: "https://api.example.com",
				Models: []api.ChannelTransferModel{{
					ModelKey: "m1", Capability: "text", Protocol: "p",
					Tiers: []api.ChannelTransferTier{
						{Selector: api.PriceTierSelector{ReferenceSeconds: -1}, UnitPriceMicrocredits: 1},
						{UnitPriceMicrocredits: -1},
						{UnitPriceMicrocredits: 10, Enabled: true},
					},
				}},
			},
		},
	}
	result, err := mod.ImportChannels(ctx, "admin-1", payload)
	if err != nil {
		t.Fatalf("import should not abort on per-item failures: %v", err)
	}
	if len(result.CreatedChannels) != 1 || result.CreatedChannels[0] != "good-channel" || result.SavedModels != 1 || result.SavedTiers != 1 {
		t.Fatalf("successful items should still be saved: %+v", result)
	}
	if len(result.Errors) != 3 {
		t.Fatalf("expected 3 located errors, got %+v", result.Errors)
	}
	if !strings.HasPrefix(result.Errors[0], "channel broken-channel: ") {
		t.Fatalf("channel error missing location: %s", result.Errors[0])
	}
	if !strings.HasPrefix(result.Errors[1], "channel good-channel model m1 tier 0: ") {
		t.Fatalf("tier 0 error missing location: %s", result.Errors[1])
	}
	if !strings.HasPrefix(result.Errors[2], "channel good-channel model m1 tier 1: ") {
		t.Fatalf("tier 1 error missing location: %s", result.Errors[2])
	}
}
