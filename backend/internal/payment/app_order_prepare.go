package payment

import (
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *AppService) preparePaymentOrder(userID, productID, providerID, idempotencyKey, requestedMethod string) (*model.PaymentOrder, Provider, Config, error) {
	registry := s.RegistrySnapshot()
	deps := OrderDeps{
		Product:               s.store.TopupProduct,
		RequireCreditsFeature: func() error { return s.deps.RequireCredits() },
		Provider:              func(id string) (Provider, bool) { return registry.Get(id) },
		ProviderState: func(descriptor Descriptor) (ProviderState, error) {
			view, config, err := s.paymentProviderView(descriptor)
			if err != nil {
				return ProviderState{}, err
			}
			return ProviderState{Enabled: view.Enabled, Configured: view.Configured, Config: config}, nil
		},
		DecryptConfig:   s.decryptPaymentConfig,
		ProviderOptions: s.paymentProviderOptions,
		RateMicros:      s.paymentRateMicros,
		ActiveOrders:    s.store.ActivePaymentOrderCount,
		NewID:           kernel.NewID,
		Now:             time.Now,
	}
	return PrepareOrder(deps, OrderInput{
		UserID: userID, ProductID: productID, ProviderID: providerID,
		IdempotencyKey: idempotencyKey, RequestedMethod: requestedMethod,
	})
}

func (s *AppService) paymentResultStore() ResultStore {
	return s.store
}

func (s *AppService) paymentCreditHooks() CreditHooks {
	return CreditHooks{AfterStorageGranted: s.deps.AfterStorageGranted, ReferralCommission: s.deps.ReferralCommission}
}
