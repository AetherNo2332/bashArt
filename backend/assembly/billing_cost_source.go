package assembly

import (
	"context"
	"errors"

	billingapi "bashart/backend/capability/billing/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	providercatalogapi "bashart/backend/capability/providercatalog/api"
)

// priceTierMatcher is the narrow channeladmin surface the cost source needs.
// *channeladmin.Module satisfies it while tests can inject a fake matcher.
type priceTierMatcher interface {
	MatchPriceTier(ctx context.Context, channelModelID string, selector channeladminapi.PriceTierSelector) (channeladminapi.PriceTier, error)
}

// channelAdminHolder bridges billing's earlier construction to channeladmin.
// The workbench graph creates this local pointer before BuildSlice1 and fills
// channel once channeladmin exists; no package-level state or capability
// post-construction injection is involved.
type channelAdminHolder struct {
	channel priceTierMatcher
}

// billingCostSource resolves the channel/catalog upstream cost snapshot frozen
// on a billing reserve. Every unknown answer is the zero snapshot (all nil
// legs = unknown cost), never a fabricated free zero.
type billingCostSource struct {
	holder *channelAdminHolder
}

func (s billingCostSource) CostSnapshot(ctx context.Context, req billingapi.CostSnapshotRequest) (billingapi.CostSnapshot, error) {
	if s.holder == nil || s.holder.channel == nil || req.ChannelModelID == "" {
		return billingapi.CostSnapshot{}, nil
	}
	tier, err := s.holder.channel.MatchPriceTier(ctx, req.ChannelModelID, channeladminapi.PriceTierSelector{
		Resolution:       req.Resolution,
		VideoSeconds:     int(req.VideoSeconds),
		ProviderModelKey: req.ModelKey,
		BillingMode:      req.BillingMode,
	})
	if err != nil {
		if errors.Is(err, channeladminapi.ErrPriceTierNotFound) {
			return billingapi.CostSnapshot{}, nil
		}
		return billingapi.CostSnapshot{}, err
	}
	if !tier.CostConfigured {
		return billingapi.CostSnapshot{}, nil
	}
	return billingapi.CostSnapshot{
		InputTokenPriceMicrocredits:      int64Ptr(tier.CostInputTokenPriceMicrocredits),
		OutputTokenPriceMicrocredits:     int64Ptr(tier.CostOutputTokenPriceMicrocredits),
		CachedTokenPriceMicrocredits:     int64Ptr(tier.CostCachedTokenPriceMicrocredits),
		CacheWriteTokenPriceMicrocredits: int64Ptr(tier.CostCacheWriteTokenPriceMicrocredits),
		UnitPriceMicrocredits:            int64Ptr(tier.CostUnitPriceMicrocredits),
		Currency:                         "CNY",
		CurrencyRateMicrocredits:         int64Ptr(providercatalogapi.MicrocreditsPerYuan),
	}, nil
}

// int64Ptr returns a non-nil pointer to v; cost legs stay nil only on the
// unknown-cost paths above, never fabricated from a zero value.
func int64Ptr(v int64) *int64 { return &v }
