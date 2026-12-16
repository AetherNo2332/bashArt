package channeladmin

import (
	"context"
	"errors"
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

func TestSavePriceTierMergesSelectorJSONAttributesAndReferenceSeconds(t *testing.T) {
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
	model, err := module.SaveChannelModel(ctx, "admin", api.ChannelModel{ChannelID: channel.ID, ModelKey: "video-1", Capability: "video", Protocol: "video.ark", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	tier, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, Resolution: "1080p", VideoSeconds: 8, BillingMode: "unit",
		SelectorJSON: `{"attributes":{"voice":"nova","lang":"zh"},"reference_seconds":5}`,
		Enabled:      true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save tier: %v", err)
	}
	for _, want := range []string{`"attributes":{"lang":"zh","voice":"nova"}`, `"referenceSeconds":5`, `"referenceVideo":true`} {
		if !strings.Contains(tier.SelectorKey, want) {
			t.Fatalf("selector key ignored SelectorJSON content: missing %s in %s", want, tier.SelectorKey)
		}
		if !strings.Contains(tier.SelectorJSON, want) {
			t.Fatalf("canonical selector JSON missing %s: %s", want, tier.SelectorJSON)
		}
	}
	selected, err := module.MatchPriceTier(ctx, model.ID, api.PriceTierSelector{
		Resolution: "1080p", VideoSeconds: 8, BillingMode: "unit",
		ReferenceVideo: true, ReferenceSeconds: 5,
		Attributes: map[string]any{"voice": "nova", "lang": "zh"},
	})
	if err != nil || selected.ID != tier.ID {
		t.Fatalf("matching selector = %+v err=%v", selected, err)
	}
	if _, err := module.SavePriceTier(ctx, "admin", api.PriceTier{
		ChannelModelID: model.ID, SelectorJSON: `{"unknownField":1}`, Enabled: true,
	}); !errors.Is(err, api.ErrInvalidPriceTier) {
		t.Fatalf("unknown selector field = %v", err)
	}
}
