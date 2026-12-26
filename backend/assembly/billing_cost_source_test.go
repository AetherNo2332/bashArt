package assembly

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"testing"

	billingapi "bashart/backend/capability/billing/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	providercatalogapi "bashart/backend/capability/providercatalog/api"
	"bashart/backend/foundation/pricing"
)

type fakePriceTierMatcher struct {
	tier        channeladminapi.PriceTier
	err         error
	calls       int
	gotModelID  string
	gotSelector channeladminapi.PriceTierSelector
}

func (f *fakePriceTierMatcher) MatchPriceTier(_ context.Context, channelModelID string, selector channeladminapi.PriceTierSelector) (channeladminapi.PriceTier, error) {
	f.calls++
	f.gotModelID = channelModelID
	f.gotSelector = selector
	return f.tier, f.err
}

func TestBillingCostSource_MapsConfiguredCostLegsAndSelector(t *testing.T) {
	matcher := &fakePriceTierMatcher{tier: channeladminapi.PriceTier{
		ID:                                   "tier-1",
		CostUnitPriceMicrocredits:            0,
		CostInputTokenPriceMicrocredits:      11,
		CostOutputTokenPriceMicrocredits:     22,
		CostCachedTokenPriceMicrocredits:     33,
		CostCacheWriteTokenPriceMicrocredits: 44,
		CostConfigured:                       true,
	}}
	source := billingCostSource{holder: &channelAdminHolder{channel: matcher}}
	got, err := source.CostSnapshot(context.Background(), billingapi.CostSnapshotRequest{
		Capability: "video", BillingMode: "token", ModelKey: "provider-model-1",
		ChannelModelID: "channel-model-1", Resolution: "720p", VideoSeconds: 5,
	})
	if err != nil {
		t.Fatalf("CostSnapshot error = %v", err)
	}
	if matcher.gotModelID != "channel-model-1" {
		t.Fatalf("MatchPriceTier model id = %q, want channel-model-1", matcher.gotModelID)
	}
	wantSelector := channeladminapi.PriceTierSelector{
		Resolution: "720p", VideoSeconds: 5, ProviderModelKey: "provider-model-1", BillingMode: "token",
	}
	if !reflect.DeepEqual(matcher.gotSelector, wantSelector) {
		t.Fatalf("selector = %+v, want %+v", matcher.gotSelector, wantSelector)
	}
	legs := map[string]struct {
		got  *big.Int
		want int64
	}{
		"unit":        {got.UnitPriceMicrocredits, 0},
		"input":       {got.InputTokenPriceMicrocredits, 11},
		"output":      {got.OutputTokenPriceMicrocredits, 22},
		"cached":      {got.CachedTokenPriceMicrocredits, 33},
		"cache_write": {got.CacheWriteTokenPriceMicrocredits, 44},
	}
	for name, leg := range legs {
		if leg.got == nil {
			t.Fatalf("%s cost leg is nil, want non-nil zero/configured amount", name)
		}
		if leg.got.Int64() != leg.want {
			t.Fatalf("%s cost leg = %s, want %d", name, leg.got, leg.want)
		}
	}
	if got.Currency != "CNY" {
		t.Fatalf("currency = %q, want CNY", got.Currency)
	}
	if got.CurrencyRateMicrocredits == nil || got.CurrencyRateMicrocredits.Int64() != providercatalogapi.MicrocreditsPerYuan {
		t.Fatalf("currency rate = %v, want %d", got.CurrencyRateMicrocredits, providercatalogapi.MicrocreditsPerYuan)
	}
}

func TestBillingCostSource_UnknownAnswersReturnZeroSnapshot(t *testing.T) {
	configuredTier := channeladminapi.PriceTier{
		CostUnitPriceMicrocredits: 100, CostConfigured: true,
	}
	tests := []struct {
		name      string
		source    billingCostSource
		req       billingapi.CostSnapshotRequest
		wantCalls int
	}{
		{
			name:      "nil holder",
			source:    billingCostSource{},
			req:       billingapi.CostSnapshotRequest{ChannelModelID: "cm-1"},
			wantCalls: 0,
		},
		{
			name:      "nil channel",
			source:    billingCostSource{holder: &channelAdminHolder{}},
			req:       billingapi.CostSnapshotRequest{ChannelModelID: "cm-1"},
			wantCalls: 0,
		},
		{
			name:      "empty channel model id",
			source:    billingCostSource{holder: &channelAdminHolder{channel: &fakePriceTierMatcher{tier: configuredTier}}},
			req:       billingapi.CostSnapshotRequest{ChannelModelID: ""},
			wantCalls: 0,
		},
		{
			name: "tier not found",
			source: billingCostSource{holder: &channelAdminHolder{channel: &fakePriceTierMatcher{
				err: channeladminapi.ErrPriceTierNotFound,
			}}},
			req:       billingapi.CostSnapshotRequest{ChannelModelID: "cm-1"},
			wantCalls: 1,
		},
		{
			name: "cost not configured",
			source: billingCostSource{holder: &channelAdminHolder{channel: &fakePriceTierMatcher{
				tier: channeladminapi.PriceTier{CostUnitPriceMicrocredits: 999, CostConfigured: false},
			}}},
			req:       billingapi.CostSnapshotRequest{ChannelModelID: "cm-1"},
			wantCalls: 1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.source.CostSnapshot(context.Background(), tc.req)
			if err != nil {
				t.Fatalf("CostSnapshot error = %v, want nil", err)
			}
			if !reflect.DeepEqual(got, billingapi.CostSnapshot{}) {
				t.Fatalf("snapshot = %+v, want zero snapshot", got)
			}
			if matcher, ok := tc.source.holder.matcher(); ok && matcher.calls != tc.wantCalls {
				t.Fatalf("MatchPriceTier calls = %d, want %d", matcher.calls, tc.wantCalls)
			}
		})
	}
}

func TestBillingCostSource_PropagatesUnexpectedMatchError(t *testing.T) {
	boom := errors.New("channeladmin store unavailable")
	matcher := &fakePriceTierMatcher{err: boom}
	source := billingCostSource{holder: &channelAdminHolder{channel: matcher}}
	if _, err := source.CostSnapshot(context.Background(), billingapi.CostSnapshotRequest{ChannelModelID: "cm-1"}); !errors.Is(err, boom) {
		t.Fatalf("CostSnapshot error = %v, want original error identity", err)
	}
}

func (h *channelAdminHolder) matcher() (*fakePriceTierMatcher, bool) {
	if h == nil {
		return nil, false
	}
	matcher, ok := h.channel.(*fakePriceTierMatcher)
	return matcher, ok
}

type recordingProviderCatalogAdmin struct {
	channeladminapi.Admin
	saved channeladminapi.PriceTier
}

func (r *recordingProviderCatalogAdmin) CreateChannel(_ context.Context, _ string, _ channeladminapi.ChannelWrite) (channeladminapi.Channel, error) {
	return channeladminapi.Channel{ID: "ch-1", Name: "Installed"}, nil
}

func (r *recordingProviderCatalogAdmin) SaveChannelModel(_ context.Context, _ string, _ channeladminapi.ChannelModelWrite) (channeladminapi.ChannelModel, error) {
	return channeladminapi.ChannelModel{ID: "cm-1"}, nil
}

func (r *recordingProviderCatalogAdmin) SavePriceTier(_ context.Context, _ string, tier channeladminapi.PriceTier) (channeladminapi.PriceTier, error) {
	r.saved = tier
	return tier, nil
}

func TestProviderCatalogInstaller_PersistsCacheWriteAndCostLegs(t *testing.T) {
	admin := &recordingProviderCatalogAdmin{}
	installer := providerCatalogInstaller{admin: admin}
	_, err := installer.Install(context.Background(), providercatalogapi.ChannelInstallRequest{
		Actor: "admin-1", ProviderID: "provider-1", Name: "Installed", BaseURL: "https://upstream.example", APIKey: "sk-test",
		Models: []providercatalogapi.ChannelInstallModel{{
			ModelKey: "model-1", ProviderModelKey: "provider-model-1", DisplayName: "Model 1",
			Capability: "image", Protocol: "image.openai",
			PriceTiers: []providercatalogapi.ChannelPriceTier{{
				Selector:        pricing.PriceTierSelector{Resolution: "1024x1024", ProviderModelKey: "provider-model-1"},
				BillingMode:     "fixed",
				Cost:            providercatalogapi.CostMicrocredits{Unit: 400, Input: 11, Output: 22, Cached: 33, CacheWrite: 44},
				Sale:            providercatalogapi.CostMicrocredits{Unit: 1000, Input: 101, Output: 102, Cached: 103, CacheWrite: 104},
				PriceConfigured: true,
				Enabled:         true,
			}},
		}},
	})
	if err != nil {
		t.Fatalf("Install error = %v", err)
	}
	saved := admin.saved
	if saved.ChannelModelID != "cm-1" ||
		saved.UnitPriceMicrocredits != 1000 || saved.InputTokenPriceMicrocredits != 101 ||
		saved.OutputTokenPriceMicrocredits != 102 || saved.CachedTokenPriceMicrocredits != 103 ||
		saved.CacheWriteTokenPriceMicrocredits != 104 {
		t.Fatalf("saved sale snapshot = %+v", saved)
	}
	if saved.CostUnitPriceMicrocredits != 400 || saved.CostInputTokenPriceMicrocredits != 11 ||
		saved.CostOutputTokenPriceMicrocredits != 22 || saved.CostCachedTokenPriceMicrocredits != 33 ||
		saved.CostCacheWriteTokenPriceMicrocredits != 44 || !saved.CostConfigured {
		t.Fatalf("saved cost snapshot = %+v, want all five legs and CostConfigured=true", saved)
	}
	if !saved.PriceConfigured || !saved.Enabled || saved.BillingMode != "fixed" {
		t.Fatalf("saved tier flags/mode = %+v", saved)
	}
	if saved.Selector.Resolution != "1024x1024" || saved.Selector.ProviderModelKey != "provider-model-1" {
		t.Fatalf("saved selector = %+v", saved.Selector)
	}
}
