package repository

import (
	"errors"
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestDirectCreditOrderRetryAndPaymentEvidence(t *testing.T) {
	db := openPaymentTestDB(t)
	repo := New(db)
	newOrder := func(id string) *model.PaymentOrder {
		return &model.PaymentOrder{ID: id, UserID: "direct-user", IdempotencyKey: "direct-retry", MerchantOrderNo: "merchant-" + id,
			ProductID: "studio-direct-credit", ProductKind: model.TopupProductKindCredits, ProductName: "Token 充值", ProviderID: "wechat-native",
			AmountFen: 2000, Currency: "CNY", ChargeAmountFen: 2000, ChargeCurrency: "CNY", CreditsMicrocredits: 20_000_000, Status: model.PaymentOrderPending, ExpiresAt: time.Now().Add(time.Hour)}
	}
	first, created, err := repo.CreateDirectCreditPaymentOrder(newOrder("first"))
	if err != nil || !created {
		t.Fatalf("first creation: %v, created=%v", err, created)
	}
	retry, created, err := repo.CreateDirectCreditPaymentOrder(newOrder("retry"))
	if err != nil || created || retry.ID != first.ID {
		t.Fatalf("retry: %v, created=%v, order=%+v", err, created, retry)
	}
	bad := PaymentEvidence{ProviderTradeNo: "trade", ProviderStatus: "SUCCESS", AmountFen: 1999, Currency: "CNY"}
	if _, _, err := repo.CompletePaymentOrder("wechat-native", first.MerchantOrderNo, bad); !errors.Is(err, ErrPaymentEvidenceMismatch) {
		t.Fatalf("wrong amount: %v", err)
	}
	good := PaymentEvidence{ProviderTradeNo: "trade", ProviderStatus: "SUCCESS", AmountFen: 2000, Currency: "CNY", PaidAt: time.Now()}
	if _, granted, err := repo.CompletePaymentOrder("wechat-native", first.MerchantOrderNo, good); err != nil || !granted {
		t.Fatalf("completion: %v, granted=%v", err, granted)
	}
	if _, granted, err := repo.CompletePaymentOrder("wechat-native", first.MerchantOrderNo, good); err != nil || granted {
		t.Fatalf("duplicate: %v, granted=%v", err, granted)
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "direct-user").Error; err != nil || account.AvailableMicrocredits != 20_000_000 {
		t.Fatalf("balance: %+v, %v", account, err)
	}
}
