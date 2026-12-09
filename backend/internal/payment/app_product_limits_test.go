package payment

import "testing"

func TestTopupProductCreditAmountStaysWithinSafeLimit(t *testing.T) {
	if _, err := ProductFromRequest("product", "admin", TopupProductRequest{
		Name: "过大积分商品", AmountFen: 1, CreditsMicrocredits: MaxCreditsMicrocredits + 1,
	}, ProductStock{}); err == nil {
		t.Fatal("expected oversized top-up credits to be rejected")
	}
	if _, err := ProductFromRequest("product", "admin", TopupProductRequest{
		Name: "有效积分商品", AmountFen: 1, CreditsMicrocredits: MaxCreditsMicrocredits,
	}, ProductStock{}); err != nil {
		t.Fatalf("maximum safe top-up credits: %v", err)
	}
}
