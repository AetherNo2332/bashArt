package app

import (
	"context"
	"testing"

	"yingce/backend/internal/model"
)

func TestDirectCreditAmountRejectsInvalidRequestsBeforeOrderCreation(t *testing.T) {
	s := &Service{}
	user := &model.User{ID: "test"}
	for _, amount := range []int64{-1, 0, 99, 1_000_001, 1 << 62} {
		_, err := s.CreatePaymentOrder(context.Background(), user, CreatePaymentOrderRequest{ProductID: directCreditProductID, ProviderID: "wechat-native", IdempotencyKey: "key", AmountFen: amount})
		if err == nil {
			t.Fatalf("accepted invalid amount %d", amount)
		}
	}
	_, err := s.CreatePaymentOrder(context.Background(), user, CreatePaymentOrderRequest{ProductID: "normal-product", IdempotencyKey: "key", AmountFen: 100})
	if err == nil {
		t.Fatal("accepted client amount for a fixed-price product")
	}
}

func TestDirectCreditPriceIsCalculatedByServer(t *testing.T) {
	for _, tc := range []struct{ fen, credits int64 }{{100, 1_000_000}, {650, 6_500_000}, {20_000, 200_000_000}, {1_000_000, 10_000_000_000}} {
		product, err := directCreditProduct(tc.fen)
		if err != nil || product.AmountFen != tc.fen || product.CreditsMicrocredits != tc.credits {
			t.Fatalf("amount %d: product=%+v err=%v", tc.fen, product, err)
		}
		if product.Currency != "CNY" {
			t.Fatal("custom recharge must be denominated in RMB")
		}
	}
}

func TestCustomTopupIdempotencyIncludesAmountAndMethod(t *testing.T) {
	order := &model.PaymentOrder{ProductID: directCreditProductID, ProviderID: "wechat-native", PaymentMethod: "wechat", AmountFen: 2000}
	if !paymentOrderMatchesRequest(order, directCreditProductID, "wechat-native", "", 2000) {
		t.Fatal("retry of same amount must match")
	}
	if paymentOrderMatchesRequest(order, directCreditProductID, "wechat-native", "", 2100) ||
		paymentOrderMatchesRequest(order, directCreditProductID, "wechat-native", "alipay", 2000) ||
		paymentOrderMatchesRequest(order, "fixed", "wechat-native", "", 2000) {
		t.Fatal("changed purchase must not reuse an order, including racing retries")
	}
}
