package payment

import (
	"context"
	"errors"
	"yingce/backend/internal/model"
)

func (s *AppService) processPaymentNotification(notification *model.PaymentNotification) error {
	return s.mapPaymentError(ProcessNotification(s.paymentNotificationStore(), s.paymentCreditHooks(), notification))
}

func (s *AppService) queryPaymentOrder(ctx context.Context, order *model.PaymentOrder) error {
	runtime, err := s.paymentRuntimeForOrder(order)
	if err != nil {
		return err
	}
	_, err = QueryAndApply(ctx, QueryDeps{
		Runtime: runtime, Store: s.paymentResultStore(), Hooks: s.paymentCreditHooks(),
	}, order)
	return s.mapPaymentError(err)
}

func (s *AppService) closePaymentOrder(ctx context.Context, order *model.PaymentOrder) error {
	err := CloseOrder(ctx, CloseDeps{
		Runtime: s.paymentRuntimeForOrder,
		Store:   s.paymentResultStore(),
		Apply:   s.applyPaymentResult,
	}, order)
	return s.mapPaymentError(err)
}

func (s *AppService) applyPaymentResult(providerID string, result Result) (*model.PaymentOrder, bool, error) {
	order, granted, err := ApplyResult(s.paymentResultStore(), s.paymentCreditHooks(), providerID, result)
	return order, granted, s.mapPaymentError(err)
}

func (s *AppService) paymentRuntimeForOrder(order *model.PaymentOrder) (Runtime, error) {
	if order == nil {
		return Runtime{}, errors.New("支付订单不存在")
	}
	provider, ok := s.RegistrySnapshot().Get(order.ProviderID)
	if !ok {
		return Runtime{}, errors.New("支付宿主适配器不存在")
	}
	config, err := s.store.PaymentProviderConfig(order.ProviderConfigID)
	if err != nil {
		return Runtime{}, err
	}
	if err := CheckOrderConfig(order, config); err != nil {
		return Runtime{}, s.mapPaymentError(err)
	}
	values, err := s.decryptPaymentConfig(config)
	return Runtime{Provider: provider, Config: config, Values: values}, err
}

func (s *AppService) paymentNotificationStore() NotificationStore {
	return s.store
}
