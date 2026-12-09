package billing

import (
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Application) CreditPolicy() (CreditPolicy, error) {
	if err := s.ready(); err != nil {
		return CreditPolicy{}, err
	}
	return LoadCreditPolicy(s.deps.Store)
}

func (s *Application) AdminCreditPolicy(actor *model.User) (CreditPolicy, error) {
	if err := s.ready(); err != nil {
		return CreditPolicy{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return CreditPolicy{}, err
	}
	return s.CreditPolicy()
}

func (s *Application) UpdateCreditPolicy(actor *model.User, policy CreditPolicy) (CreditPolicy, error) {
	if err := s.ready(); err != nil {
		return CreditPolicy{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return CreditPolicy{}, err
	}
	saved, err := SaveCreditPolicy(s.deps.Store, actor.ID, policy)
	if err != nil {
		return CreditPolicy{}, err
	}
	if err := s.appendAudit(actor, "credit_policy.update", "system_setting", CreditPolicySettingKey, "更新积分策略", policy); err != nil {
		return CreditPolicy{}, err
	}
	return saved, nil
}

func (s *Application) EnsureSignupBonus(userID string) error {
	if err := s.ready(); err != nil {
		return err
	}
	enabled, err := s.deps.Feature.FeatureEnabled("credits")
	if err != nil || !enabled {
		return err
	}
	policy, err := s.CreditPolicy()
	if err != nil || policy.SignupBonusMicrocredits == 0 {
		return err
	}
	return GrantSignupBonus(s.deps.Store, userID, policy.SignupBonusMicrocredits)
}

func (s *Application) CheckinCredits(user *model.User) (*model.CreditAccount, bool, error) {
	if err := s.ready(); err != nil {
		return nil, false, err
	}
	if user == nil {
		return nil, false, kernel.Unauthorized("请先登录")
	}
	if err := s.deps.Feature.RequireFeature("credits"); err != nil {
		return nil, false, err
	}
	policy, err := s.CreditPolicy()
	if err != nil {
		return nil, false, err
	}
	if policy.CheckinBonusMicrocredits == 0 {
		return nil, false, kernel.BadAuthRequest("当前未开启签到奖励")
	}
	return GrantCheckinBonus(s.deps.Store, user.ID, policy.CheckinBonusMicrocredits, time.Now())
}

func (s *Application) PublicCreditPolicy(userID string) (PublicCreditPolicy, error) {
	if err := s.ready(); err != nil {
		return PublicCreditPolicy{}, err
	}
	policy, err := s.CreditPolicy()
	if err != nil {
		return PublicCreditPolicy{}, err
	}
	checked, err := CreditCheckedInToday(s.deps.Store, userID, time.Now())
	return PublicCreditPolicy{SignupBonusMicrocredits: policy.SignupBonusMicrocredits, CheckinBonusMicrocredits: policy.CheckinBonusMicrocredits, CheckedInToday: checked}, err
}
