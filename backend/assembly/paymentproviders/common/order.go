package common

import (
	"fmt"
	"strings"

	"bashart/backend/capability/payment/api"
)

// MerchantOrderNo returns the merchant order identity used on the wire: the
// provider order id already assigned by the capability, or the order id.
func MerchantOrderNo(order api.PaymentOrder) string {
	if no := strings.TrimSpace(order.ProviderOrderID); no != "" {
		return no
	}
	return strings.TrimSpace(order.ID)
}

// ValidateOrderParams checks the fields every channel needs before Open.
func ValidateOrderParams(order api.PaymentOrder, expectedCurrency string) (string, error) {
	no := MerchantOrderNo(order)
	if no == "" || order.AmountCents <= 0 {
		return "", fmt.Errorf("payment order id and positive amount are required")
	}
	currency := strings.ToUpper(strings.TrimSpace(order.Currency))
	if currency == "" {
		currency = expectedCurrency
	}
	if currency != expectedCurrency {
		return "", fmt.Errorf("unsupported payment currency %q", currency)
	}
	return no, nil
}
