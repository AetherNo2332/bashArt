package credit

import (
	"math"
	"testing"

	"yingce/backend/internal/model"
)

type memorySettings map[string]model.SystemSetting

func (m memorySettings) SystemSettingOptional(key string) (*model.SystemSetting, error) {
	setting, ok := m[key]
	if !ok {
		return nil, nil
	}
	copy := setting
	return &copy, nil
}

func (m memorySettings) SaveSystemSetting(setting *model.SystemSetting) error {
	m[setting.Key] = *setting
	return nil
}

func TestPolicyRoundTripUsesFailSafeDefaults(t *testing.T) {
	store := memorySettings{}
	policy, err := LoadPolicy(store)
	if err != nil {
		t.Fatal(err)
	}
	if policy.DefaultMultiplierBPS != 10_000 || policy.SignupBonusMicrocredits != 0 {
		t.Fatalf("default policy = %+v", policy)
	}
	policy.SignupBonusMicrocredits = 2 * CreditScale
	policy.CheckinBonusMicrocredits = CreditScale / 2
	policy.ModelMultiplierBPS["text-model"] = 12_500
	saved, err := SavePolicy(store, "admin", policy)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadPolicy(store)
	if err != nil {
		t.Fatal(err)
	}
	if saved.SignupBonusMicrocredits != loaded.SignupBonusMicrocredits ||
		loaded.ModelMultiplierBPS["text-model"] != 12_500 {
		t.Fatalf("saved=%+v loaded=%+v", saved, loaded)
	}
}

func TestPolicyRejectsUnsafeRewards(t *testing.T) {
	policy := DefaultPolicy()
	policy.SignupBonusMicrocredits = -1
	if err := ValidatePolicy(policy); err == nil {
		t.Fatal("negative reward accepted")
	}
	policy = DefaultPolicy()
	policy.DefaultMultiplierBPS = 0
	if err := ValidatePolicy(policy); err == nil {
		t.Fatal("zero multiplier accepted")
	}
}

func TestAmountRoundsUpAndRejectsOverflow(t *testing.T) {
	amount, err := Amount(1, 1, 10_001)
	if err != nil || amount != 2 {
		t.Fatalf("Amount() = %d, %v", amount, err)
	}
	if _, err := Amount(math.MaxInt64, 2, 10_000); err == nil {
		t.Fatal("overflow accepted")
	}
	if _, err := Amount(1, 0, 10_000); err == nil {
		t.Fatal("zero quantity accepted")
	}
}

func TestBillingCostUsesSettledSnapshotOnly(t *testing.T) {
	order := model.BillingOrder{
		Status:     model.BillingStatusSettled,
		Capability: "text",
		BillingCostSnapshot: model.BillingCostSnapshot{
			CostBillingMode: "fixed_request",
			CostQuantity:    1,
			CostPricing:     model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 90_000},
		},
	}
	cost, err := BillingCost(order)
	if err != nil || cost == nil || *cost != 90_000 {
		t.Fatalf("cost=%v err=%v", cost, err)
	}
	order.Status = model.BillingStatusReserved
	cost, err = BillingCost(order)
	if err != nil || cost != nil {
		t.Fatalf("unsettled cost=%v err=%v", cost, err)
	}
}
