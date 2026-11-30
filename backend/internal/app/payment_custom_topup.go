package app

import "yingce/backend/internal/model"

const directCreditProductID = "studio-direct-credit"

func validateCustomTopupAmount(productID string, amountFen int64) error {
	if productID == directCreditProductID {
		if amountFen < 100 || amountFen > 1_000_000 {
			return BadAuthRequest("充值金额须为 1 至 10,000 元，最多两位小数")
		}
	} else if amountFen != 0 {
		return BadAuthRequest("固定套餐不接受自定义金额")
	}
	return nil
}

func directCreditProduct(amountFen int64) (*model.TopupProduct, error) {
	if err := validateCustomTopupAmount(directCreditProductID, amountFen); err != nil {
		return nil, err
	}
	// Ledger units stay unchanged: 1 CNY = 1,000,000 microcredits = 1,000 platform Tokens.
	return &model.TopupProduct{
		ID: directCreditProductID, Name: "自定义平台 Token 充值", Kind: model.TopupProductKindCredits,
		Currency: model.PriceCurrencyCNY, AmountFen: amountFen, CreditsMicrocredits: amountFen * (CreditScale / 100),
		Enabled: true, SaleStrategy: model.TopupSaleStrategyUnlimited,
	}, nil
}

func (s *Service) paymentTopupProduct(productID string, amountFen int64) (*model.TopupProduct, error) {
	if productID == directCreditProductID {
		return directCreditProduct(amountFen)
	}
	return s.repo.TopupProduct(productID)
}

func (s *Service) createPricedPaymentOrder(order *model.PaymentOrder) (*model.PaymentOrder, bool, error) {
	if order.ProductID == directCreditProductID {
		return s.repo.CreateDirectCreditPaymentOrder(order)
	}
	return s.repo.CreatePaymentOrderWithProductReservation(order)
}

func paymentOrderMatchesRequest(order *model.PaymentOrder, productID, providerID, method string, amountFen int64) bool {
	return order.ProductID == productID && order.ProviderID == providerID &&
		(method == "" || order.PaymentMethod == method) &&
		(productID != directCreditProductID || order.AmountFen == amountFen)
}
