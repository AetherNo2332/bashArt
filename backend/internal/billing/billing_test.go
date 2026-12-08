package billing

import "testing"

func TestFacadeKeepsCreditArithmetic(t *testing.T) {
	amount, err := CreditAmount(1, 1, 10_001)
	if err != nil || amount != 2 {
		t.Fatalf("CreditAmount() = %d, %v", amount, err)
	}
}

func TestFacadeDraftReturnsStorageNeutralOrder(t *testing.T) {
	order, err := NewBillingOrderDraft(BillingOrderDraftInput{
		ID:             "order-1",
		UserID:         "user-1",
		IdempotencyKey: "idem-1",
		ChannelID:      "channel-1",
		ChannelModelID: "model-1",
		Model:          "model",
		Capability:     "text",
		Scene:          "quote",
		Quote:          OrderQuote{BillingMode: "fixed_request", Quantity: 1, AmountMicrocredits: 100},
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.TaskID != "" || order.AmountMicrocredits != 100 {
		t.Fatalf("order = %+v", order)
	}
}
