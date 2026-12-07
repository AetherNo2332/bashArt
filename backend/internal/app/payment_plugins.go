package app

import (
	"yingce/backend/internal/payment"
	"yingce/backend/internal/protocol"
)

// 宿主支付插件与渠道 ID；清单与渠道规则由 internal/payment 维护，这里只保留
// app 侧调用点使用的稳定常量别名。
const (
	PaymentPluginWeChatNative = payment.PluginWeChatNative
	PaymentPluginAlipayPage   = payment.PluginAlipayPage
	PaymentPluginXunHuPay     = payment.PluginXunHuPay
	PaymentPluginZhiFuFM      = payment.PluginZhiFuFM
	PaymentPluginEpay         = payment.PluginEpay
	PaymentProviderWeChat     = payment.ProviderWeChat
	PaymentProviderAlipay     = payment.ProviderAlipay
	PaymentProviderXunHuPay   = payment.ProviderXunHuPay
	PaymentProviderZhiFuFM    = payment.ProviderZhiFuFM
	PaymentProviderEpay       = payment.ProviderEpay
)

func bundledPaymentPluginManifests() []protocol.Manifest {
	return payment.BundledPluginManifests()
}
