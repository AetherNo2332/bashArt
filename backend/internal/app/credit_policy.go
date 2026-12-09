package app

import (
	"time"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/model"
)

const creditPolicySettingKey = billing.CreditPolicySettingKey

type CreditPolicy = billing.CreditPolicy

type PublicCreditPolicy = billing.PublicCreditPolicy

func defaultCreditPolicy() CreditPolicy {
	return billing.DefaultCreditPolicy()
}

func validateCreditPolicy(policy CreditPolicy) error {
	return billing.ValidateCreditPolicy(policy)
}

func (s *Service) creditPolicy() (CreditPolicy, error) {
	return billing.LoadCreditPolicy(s.repo)
}

func (s *Service) AdminCreditPolicy(actor *model.User) (CreditPolicy, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return CreditPolicy{}, err
	}
	return s.creditPolicy()
}

func (s *Service) UpdateCreditPolicy(actor *model.User, policy CreditPolicy) (CreditPolicy, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return CreditPolicy{}, err
	}
	saved, err := billing.SaveCreditPolicy(s.repo, actor.ID, policy)
	if err != nil {
		return CreditPolicy{}, err
	}
	if err := s.appendAdminAudit(actor, "credit_policy.update", "system_setting", creditPolicySettingKey, "更新积分策略", policy); err != nil {
		return CreditPolicy{}, err
	}
	return saved, nil
}

func (s *Service) ensureSignupBonus(userID string) error {
	enabled, err := s.Platform().FeatureEnabled(FeatureCredits)
	if err != nil || !enabled {
		return err
	}
	policy, err := s.creditPolicy()
	if err != nil || policy.SignupBonusMicrocredits == 0 {
		return err
	}
	return billing.GrantSignupBonus(s.repo, userID, policy.SignupBonusMicrocredits)
}

func (s *Service) CheckinCredits(user *model.User) (*model.CreditAccount, bool, error) {
	if user == nil {
		return nil, false, Unauthorized("请先登录")
	}
	if err := s.Platform().RequireFeature(FeatureCredits); err != nil {
		return nil, false, err
	}
	policy, err := s.creditPolicy()
	if err != nil {
		return nil, false, err
	}
	if policy.CheckinBonusMicrocredits == 0 {
		return nil, false, BadAuthRequest("当前未开启签到奖励")
	}
	return billing.GrantCheckinBonus(s.repo, user.ID, policy.CheckinBonusMicrocredits, time.Now())
}

func (s *Service) publicCreditPolicy(userID string) (PublicCreditPolicy, error) {
	policy, err := s.creditPolicy()
	if err != nil {
		return PublicCreditPolicy{}, err
	}
	checked, err := billing.CreditCheckedInToday(s.repo, userID, time.Now())
	return PublicCreditPolicy{SignupBonusMicrocredits: policy.SignupBonusMicrocredits, CheckinBonusMicrocredits: policy.CheckinBonusMicrocredits, CheckedInToday: checked}, err
}

func creditAmount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	return billing.CreditAmount(unitPrice, quantity, multiplierBPS)
}

const maxChannelModelTokenPriceMicrocredits = int64(1_000_000) * CreditScale

var (
	validateTokenPrices        = billing.ValidateTokenPrices
	ValidateChannelModelPrice  = billing.ValidateChannelModelPrice
	ValidatePriceTierPrice     = billing.ValidatePriceTierPrice
	ComputePriceConfigured     = billing.ComputePriceConfigured
	ComputeTierPriceConfigured = billing.ComputeTierPriceConfigured
	HasValidPrice              = billing.HasValidPrice
	ValidateLogicalModelPrice  = billing.ValidateLogicalModelPrice
)

func validateCreditCostPricing(capability, billingMode string, cost model.CreditCostPricing) error {
	return billing.ValidateCreditCostPricing(capability, billingMode, cost)
}

func snapshotCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, estimate tokenBillingEstimate) {
	videoFormulaTokens := int64(0)
	if estimate.Video != nil {
		videoFormulaTokens = estimate.Video.FormulaTokens
	}
	billing.SnapshotCreditCost(order, tier, quantity, videoFormulaTokens)
}

func billingCreditCost(order model.BillingOrder) (*int64, error) {
	return billing.BillingCreditCost(order)
}
