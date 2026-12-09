package app

import (
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/payment"
	"yingce/backend/internal/repository"
)

// preparePaymentOrder 只做适配：商品、渠道启用状态、汇率与未支付上限的判定都经
// payment 域包完成，这里提供仓储、插件运行时和设置读取。
func (s *Service) preparePaymentOrder(userID, productID, providerID, idempotencyKey, requestedMethod string) (*model.PaymentOrder, payment.Provider, payment.Config, error) {
	deps := payment.OrderDeps{
		Product:               s.repo.TopupProduct,
		RequireCreditsFeature: func() error { return s.Platform().RequireFeature(FeatureCredits) },
		Provider:              func(id string) (payment.Provider, bool) { return s.paymentRegistry.Get(id) },
		ProviderState: func(descriptor payment.Descriptor) (payment.ProviderState, error) {
			view, config, err := s.paymentProviderView(descriptor)
			if err != nil {
				return payment.ProviderState{}, err
			}
			return payment.ProviderState{Enabled: view.Enabled, Configured: view.Configured, Config: config}, nil
		},
		DecryptConfig:   s.decryptPaymentConfig,
		ProviderOptions: s.paymentProviderOptions,
		RateMicros:      s.paymentRateMicros,
		ActiveOrders:    s.repo.ActivePaymentOrderCount,
		NewID:           newID,
		Now:             time.Now,
	}
	return payment.PrepareOrder(deps, payment.OrderInput{
		UserID: userID, ProductID: productID, ProviderID: providerID,
		IdempotencyKey: idempotencyKey, RequestedMethod: requestedMethod,
	})
}

func paymentCreateRequest(order *model.PaymentOrder, description string, values payment.Config, configID string) payment.CreateRequest {
	return payment.CreateRequestFor(order, description, values, configID)
}

func resolvePaymentMethod(methods []PaymentMethodView, requested string) (string, error) {
	return payment.ResolveMethod(methods, requested)
}

// paymentRepository adapts the GORM repository to the payment domain port. It
// only translates the evidence struct; every other method is delegated as is.
type paymentRepository struct {
	*repository.Repository
}

func (r paymentRepository) CompletePaymentOrder(providerID, merchantOrderNo string, evidence payment.Evidence) (*model.PaymentOrder, bool, error) {
	return r.Repository.CompletePaymentOrder(providerID, merchantOrderNo, repository.PaymentEvidence{
		ProviderTradeNo: evidence.ProviderTradeNo, ProviderStatus: evidence.ProviderStatus,
		AmountFen: evidence.AmountFen, Currency: evidence.Currency, PaidAt: evidence.PaidAt,
	})
}

func (s *Service) paymentResultStore() payment.ResultStore {
	return paymentRepository{Repository: s.repo}
}

func (s *Service) paymentCreditHooks() payment.CreditHooks {
	return payment.CreditHooks{AfterStorageGranted: s.afterStorageOrderGranted, ReferralCommission: s.grantReferralCommission}
}
