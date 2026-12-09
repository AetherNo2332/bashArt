package payment

import (
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type PaymentSettings = Settings

func (s *AppService) paymentSettings() (PaymentSettings, error) {
	return LoadSettings(s.store)
}

func (s *AppService) paymentRateMicros() (int64, error) {
	settings, err := s.paymentSettings()
	if err != nil {
		return 0, err
	}
	return ParseRate(settings.UsdCnyRate)
}

func (s *AppService) AdminPaymentSettings(actor *model.User) (PaymentSettings, error) {
	if err := s.ready(); err != nil {
		return PaymentSettings{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return PaymentSettings{}, err
	}
	return s.paymentSettings()
}

func (s *AppService) PublicPaymentSettings(actor *model.User) (PaymentSettings, error) {
	if err := s.ready(); err != nil {
		return PaymentSettings{}, err
	}
	if actor == nil {
		return PaymentSettings{}, kernel.Unauthorized("请先登录")
	}
	return s.paymentSettings()
}

func (s *AppService) UpdatePaymentSettings(actor *model.User, req PaymentSettings) (PaymentSettings, error) {
	if err := s.ready(); err != nil {
		return PaymentSettings{}, err
	}
	if err := s.deps.RequireAdmin(actor); err != nil {
		return PaymentSettings{}, err
	}
	next, err := SaveSettings(s.store, req, actor.ID)
	if err != nil {
		return PaymentSettings{}, err
	}
	if err := s.appendAdminAudit(actor, "payment_settings.update", "system_setting", SettingsKey, "更新充值货币与汇率", next); err != nil {
		return PaymentSettings{}, err
	}
	return next, nil
}
