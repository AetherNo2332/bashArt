package channeladmin

import (
	"strings"
	"testing"
	"yingce/backend/internal/model"
)

func TestValidateReferenceVideoTierPrices(t *testing.T) {
	perSecond := model.ChannelModelPriceTier{BillingMode: "per_second", UnitPriceMicrocredits: 1, PriceConfigured: true, Enabled: true}
	token := model.ChannelModelPriceTier{BillingMode: "token", OutputTokenPriceMicrocredits: 1, PriceConfigured: true, Enabled: true}
	if err := validateReferenceVideoTierPrices(false, []model.ChannelModelPriceTier{perSecond, token}); err != nil {
		t.Fatalf("disabled switch must not require reference prices: %v", err)
	}
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{perSecond}); err == nil {
		t.Fatal("per-second tier without reference price must be rejected")
	}
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{token}); err == nil {
		t.Fatal("token tier without reference price must be rejected")
	}
	perSecond.ReferenceVideoUnitPriceMicrocredits, token.ReferenceVideoOutputTokenPriceMicrocredits = 2, 2
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{perSecond, token}); err != nil {
		t.Fatalf("configured reference prices rejected: %v", err)
	}
}

func TestValidateReferenceVideoTierPricesRequiresReferenceCost(t *testing.T) {
	tier := model.ChannelModelPriceTier{BillingMode: "per_second", UnitPriceMicrocredits: 1, ReferenceVideoUnitPriceMicrocredits: 2, PriceConfigured: true, Enabled: true,
		CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 1}}
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err == nil || !strings.Contains(err.Error(), "成本价") {
		t.Fatalf("missing reference cost must be rejected, got %v", err)
	}
	tier.CostPricing.ReferenceVideoUnitPriceMicrocredits = 2
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err != nil {
		t.Fatalf("configured reference cost rejected: %v", err)
	}
	tier.CostPricing = model.CreditCostPricing{UnitPriceMicrocredits: 1}
	if err := validateReferenceVideoTierPrices(true, []model.ChannelModelPriceTier{tier}); err != nil {
		t.Fatalf("unconfigured cost must not require reference cost: %v", err)
	}
}

// 视频处理的源视频在 referenceVideos 里，但不是参考素材：开关开启也不能按参考视频再计一次秒数。
