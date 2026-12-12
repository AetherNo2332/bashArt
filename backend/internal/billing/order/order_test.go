package order

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/billing/video"
	"yingce/backend/internal/model"
)

func TestEstimateTaskTokensIsConservative(t *testing.T) {
	estimate := EstimateTaskTokens(map[string]any{"prompt": "abcd", "max_tokens": 8})
	if estimate.InputTokens < 1 || estimate.OutputTokens != 8 {
		t.Fatalf("estimate = %+v", estimate)
	}
}

func TestNewDraftDoesNotRequireConsumerIdentity(t *testing.T) {
	draft, err := NewDraft(DraftInput{
		ID:             "order-1",
		UserID:         "user-1",
		IdempotencyKey: "idem-1",
		ChannelID:      "channel-1",
		ChannelModelID: "model-1",
		Model:          "public-model",
		Capability:     "text",
		Scene:          "quote",
		Quote: Quote{
			BillingMode:           "fixed_request",
			PriceVersion:          3,
			Quantity:              1,
			AmountMicrocredits:    250_000,
			UnitPriceMicrocredits: 250_000,
			MultiplierBasisPoints: 10_000,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if draft.TaskID != "" {
		t.Fatalf("billing draft leaked a consumer task identity: %q", draft.TaskID)
	}
	if draft.Status != model.BillingStatusReserved || draft.AmountMicrocredits != 250_000 || draft.ReservedAmountMicrocredits != 250_000 {
		t.Fatalf("draft = %+v", draft)
	}
}

func TestFailureBackoffIsBoundedAndExpires(t *testing.T) {
	backoff := NewFailureBackoff(1)
	now := time.Now()
	backoff.RecordFailure("a", now)
	if backoff.RetryAllowed("a", now.Add(time.Minute)) {
		t.Fatal("retry allowed during cooldown")
	}
	if !backoff.RetryAllowed("a", now.Add(3*time.Minute)) {
		t.Fatal("retry remains blocked after cooldown")
	}
	backoff.RecordFailure("b", now)
	backoff.RecordFailure("c", now)
	backoff.mu.Lock()
	count := len(backoff.failures)
	backoff.mu.Unlock()
	if count != 1 {
		t.Fatalf("bounded failures=%d", count)
	}
}

func TestFailureFactsFailClosed(t *testing.T) {
	if FailureRequiresReview(FailureFacts{}) {
		t.Fatal("clean facts required review")
	}
	for _, facts := range []FailureFacts{
		{OrderUnreadable: true},
		{OrderMissing: true},
		{OrderUncertain: true},
		{ConnectionFailureUncertain: true},
		{SuccessfulBillableCall: true},
		{BillableCallLookupFailed: true},
	} {
		if !FailureRequiresReview(facts) {
			t.Fatalf("fact did not fail closed: %+v", facts)
		}
	}
}

type ledgerStub struct {
	running, settled, refunded, uncertain int
	order                                 *model.BillingOrder
	readErr                               error
}

func (s *ledgerStub) MarkBillingRunning(string) error                  { s.running++; return nil }
func (s *ledgerStub) SettleBillingOrder(string, string) error          { s.settled++; return nil }
func (s *ledgerStub) RestoreRefundedBillingOrder(string, string) error { return nil }
func (s *ledgerStub) RefundBillingOrder(string, string) error          { s.refunded++; return nil }
func (s *ledgerStub) MarkBillingUncertain(string, string) error        { s.uncertain++; return nil }
func (s *ledgerStub) BillingOrder(string) (*model.BillingOrder, error) { return s.order, s.readErr }

func TestLifecycleEmptyOrderIsNoOp(t *testing.T) {
	store := &ledgerStub{}
	lifecycle := NewLifecycle(store)
	if err := lifecycle.MarkRunning(""); err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.Settle("", ""); err != nil {
		t.Fatal(err)
	}
	if store.running != 0 || store.settled != 0 {
		t.Fatalf("empty order reached ledger: %+v", store)
	}
}

func TestLedgerStateMachineRejectsIllegalEdges(t *testing.T) {
	if !CanTransition(model.BillingStatusReserved, model.BillingStatusRunning) {
		t.Fatal("reserved -> running rejected")
	}
	if CanTransition(model.BillingStatusRefunded, model.BillingStatusRunning) {
		t.Fatal("refunded -> running accepted")
	}
	if CanResolve(model.BillingStatusSettled) {
		t.Fatal("settled order entered manual resolution")
	}
}

func TestLifecycleRetryEligibilityFailsClosed(t *testing.T) {
	lifecycle := NewLifecycle(&ledgerStub{readErr: errors.New("db down")})
	if err := lifecycle.CheckRetryEligibility("order-1"); err == nil {
		t.Fatal("unreadable order was allowed")
	}
	lifecycle = NewLifecycle(&ledgerStub{})
	if err := lifecycle.CheckRetryEligibility("order-1"); err == nil {
		t.Fatal("missing order was allowed")
	}
	lifecycle = NewLifecycle(&ledgerStub{order: &model.BillingOrder{Status: model.BillingStatusUncertain}})
	if err := lifecycle.CheckRetryEligibility("order-1"); !errors.Is(err, ErrBillingReview) {
		t.Fatalf("uncertain error=%v", err)
	}
}

func TestBillingOrderQuantityRejectsMissingVideoDuration(t *testing.T) {
	item := &model.ChannelModel{Capability: "video", ReferenceVideoBilling: true}
	tier := &model.ChannelModelPriceTier{BillingMode: "per_second"}
	references := video.ReferenceVideoUsage{Count: 1, Measure: func() (int64, error) {
		return 0, errors.New("probe failed")
	}}
	if _, _, err := BillingOrderQuantity(item, tier, "video", 5, TokenEstimate{}, true, references); err == nil {
		t.Fatal("unknown reference duration accepted")
	}
}
