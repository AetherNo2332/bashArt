// 充值计价货币设置：管理员选择默认充值货币（默认 USD），新建商品默认使用它，用户端优先展示该货币的商品。
// 每个商品仍保存自己的货币，切换默认货币不会改写已有商品价格。
//
// 支付渠道按自己的结算货币收款（易支付可配置，其余官方渠道为 CNY）。商品货币与渠道结算货币不同时，
// 下单按管理员配置的 USD/CNY 汇率换算实收金额并写入订单快照；未配置汇率时拒绝跨币种下单。
// 解析、格式化和换算规则在 internal/payment。

package app

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
)

type PaymentSettings = payment.Settings

func (s *Service) paymentSettings() (PaymentSettings, error) {
	return payment.LoadSettings(s.repo)
}

func (s *Service) paymentRateMicros() (int64, error) {
	settings, err := s.paymentSettings()
	if err != nil {
		return 0, err
	}
	return payment.ParseRate(settings.UsdCnyRate)
}

func (s *Service) AdminPaymentSettings(actor *model.User) (PaymentSettings, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return PaymentSettings{}, err
	}
	return s.paymentSettings()
}

// PublicPaymentSettings 返回用户端充值面板需要的默认货币和汇率（用于预估跨币种实付金额）。
func (s *Service) PublicPaymentSettings(actor *model.User) (PaymentSettings, error) {
	if actor == nil {
		return PaymentSettings{}, Unauthorized("请先登录")
	}
	return s.paymentSettings()
}

// UpdatePaymentSettings 整体替换充值设置；调用方需同时提交默认货币与汇率。
func (s *Service) UpdatePaymentSettings(actor *model.User, req PaymentSettings) (PaymentSettings, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return PaymentSettings{}, err
	}
	next, err := payment.SaveSettings(s.repo, req, actor.ID)
	if err != nil {
		return PaymentSettings{}, err
	}
	if err := s.appendAdminAudit(actor, "payment_settings.update", "system_setting", payment.SettingsKey, "更新充值货币与汇率", next); err != nil {
		return PaymentSettings{}, err
	}
	return next, nil
}

func convertPaymentAmount(amountFen int64, from, to string, rateMicros int64) (int64, int64, error) {
	return payment.ConvertAmount(amountFen, from, to, rateMicros)
}

func parsePaymentRate(value string) (int64, error) {
	return payment.ParseRate(value)
}

func formatPaymentRate(micros int64) string {
	return payment.FormatRate(micros)
}

func normalizePaymentSettings(value PaymentSettings) (PaymentSettings, error) {
	return payment.NormalizeSettings(value)
}
