package internal

import (
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/payment/api"
)

func TestNextNotifyAttempt_Budget(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

	next, ok := NextNotifyAttempt(0, now)
	if !ok || !next.Equal(now.Add(NotifyRetryInterval)) {
		t.Fatalf("next = %v, ok=%v", next, ok)
	}
	if _, ok := NextNotifyAttempt(MaxNotifyAttempts, now); ok {
		t.Fatal("exhausted budget still reports an attempt")
	}
	if _, ok := NextNotifyAttempt(MaxNotifyAttempts+3, now); ok {
		t.Fatal("above budget still reports an attempt")
	}
	next, ok = NextNotifyAttempt(-1, now)
	if !ok || !next.Equal(now.Add(NotifyRetryInterval)) {
		t.Fatalf("negative attempts clamped: next=%v ok=%v", next, ok)
	}
}

func TestExpired_PendingWindow(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	old := api.PaymentOrder{Status: StatusPending, CreatedAt: now.Add(-31 * time.Minute)}
	fresh := api.PaymentOrder{Status: StatusPending, CreatedAt: now.Add(-5 * time.Minute)}
	paid := api.PaymentOrder{Status: StatusPaid, CreatedAt: now.Add(-time.Hour)}
	zero := api.PaymentOrder{Status: StatusPending}

	if !Expired(old, now) {
		t.Fatal("pending order past the window is not expired")
	}
	if Expired(fresh, now) {
		t.Fatal("pending order inside the window is expired")
	}
	if Expired(paid, now) {
		t.Fatal("paid order is expired")
	}
	if Expired(zero, now) {
		t.Fatal("order with zero createdAt is expired")
	}
}

func TestValidateDay(t *testing.T) {
	if err := ValidateDay("2026-12-17"); err != nil {
		t.Fatalf("valid day: %v", err)
	}
	for _, bad := range []string{"", "2026/12/17", "2026-13-01", "12-17-2026"} {
		if err := ValidateDay(bad); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("day %q err = %v, want ErrInvalidRequest", bad, err)
		}
	}
}

func TestClassify_EachKind(t *testing.T) {
	paid := api.PaymentOrder{ID: "order-1", Status: StatusPaid, AmountCents: 100, Currency: "CNY", TradeNo: "t-1"}
	settlement := api.PaymentOrder{ProviderOrderID: "prov-1", AmountCents: 100, Currency: "CNY", TradeNo: "t-1", Status: StatusPaid}

	if item, mismatch := Classify(paid, settlement); mismatch || !strings.HasPrefix(item, KindMatched+"|order-1|") {
		t.Fatalf("matched: item=%q mismatch=%v", item, mismatch)
	}

	missingOrder := api.PaymentOrder{}
	if item, mismatch := Classify(missingOrder, settlement); !mismatch || !strings.HasPrefix(item, KindMissingOrder+"|") {
		t.Fatalf("missing_order: item=%q mismatch=%v", item, mismatch)
	}

	unpaid := paid
	unpaid.Status = StatusPending
	if item, mismatch := Classify(unpaid, settlement); !mismatch || !strings.HasPrefix(item, KindMissingCredit+"|order-1|") {
		t.Fatalf("missing_credit: item=%q mismatch=%v", item, mismatch)
	}

	amount := settlement
	amount.AmountCents = 200
	if item, mismatch := Classify(paid, amount); !mismatch || !strings.HasPrefix(item, KindAmountMismatch+"|order-1|") {
		t.Fatalf("amount mismatch: item=%q mismatch=%v", item, mismatch)
	}

	currency := settlement
	currency.Currency = "USD"
	if item, mismatch := Classify(paid, currency); !mismatch || !strings.HasPrefix(item, KindCurrencyMismatch+"|order-1|") {
		t.Fatalf("currency mismatch: item=%q mismatch=%v", item, mismatch)
	}

	tradeNo := settlement
	tradeNo.TradeNo = "t-2"
	if item, mismatch := Classify(paid, tradeNo); !mismatch || !strings.HasPrefix(item, KindTradeNoMismatch+"|order-1|") {
		t.Fatalf("trade_no mismatch: item=%q mismatch=%v", item, mismatch)
	}

	status := settlement
	status.Status = "closed"
	if item, mismatch := Classify(paid, status); !mismatch || !strings.HasPrefix(item, KindStatusMismatch+"|order-1|") {
		t.Fatalf("status mismatch: item=%q mismatch=%v", item, mismatch)
	}
}

func TestItem_SanitizesPipeAndNewline(t *testing.T) {
	item := Item(KindMatched, "order-1", "detail|with\nnewline")
	if strings.Contains(item, "|with") || strings.Contains(item, "\n") {
		t.Fatalf("item kept a separator or newline: %q", item)
	}
}

func TestSentinels_WrapClassifiedErrors(t *testing.T) {
	if err := Invalid("boom"); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("Invalid wraps ErrInvalidRequest: %v", err)
	}
	if err := LimitExceeded("boom"); !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("LimitExceeded wraps ErrLimitExceeded: %v", err)
	}
	if err := NotFound("boom"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("NotFound wraps ErrNotFound: %v", err)
	}

	unknown := errors.New("driver down")
	if err := StoreError(unknown); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("StoreError wraps unknown in ErrStoreUnavailable: %v", err)
	}
	if err := StoreError(api.ErrNotFound); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("StoreError passes a classified sentinel through: %v", err)
	}
	if StoreError(nil) != nil {
		t.Fatal("StoreError(nil) must be nil")
	}
}

// TestValidateGatewayOrder_OnlyConfirmsOrDeniesThisOrder proves a provider
// answer may confirm or deny the exact order it was asked about (including the
// zero "provider does not know it" answer), while an answer for another order,
// another provider or an unknown status is a classified bad request.
func TestValidateGatewayOrder_OnlyConfirmsOrDeniesThisOrder(t *testing.T) {
	order := api.PaymentOrder{ID: "order-1", Provider: "testpay", ProviderOrderID: "prov-1"}
	for _, settled := range []api.PaymentOrder{
		{},
		{Status: StatusPending},
		{ProviderOrderID: "prov-1", Provider: "testpay", Status: StatusPaid},
		{Status: StatusClosed},
		{Status: StatusFailed},
	} {
		if err := ValidateGatewayOrder(order, settled); err != nil {
			t.Fatalf("valid gateway answer %+v err = %v", settled, err)
		}
	}
	for _, settled := range []api.PaymentOrder{
		{ProviderOrderID: "prov-someone-else", Status: StatusPaid},
		{Provider: "otherpay", Status: StatusClosed},
		{Status: "mystery"},
	} {
		if err := ValidateGatewayOrder(order, settled); !errors.Is(err, api.ErrInvalidRequest) {
			t.Fatalf("invalid gateway answer %+v err = %v, want ErrInvalidRequest", settled, err)
		}
	}
}

// TestGatewayUnavailable_ClassifiesProviderFailures proves a nil provider error
// stays nil and any real provider failure (even a misclassified one) becomes
// ErrGatewayUnavailable, never a "not paid" answer.
func TestGatewayUnavailable_ClassifiesProviderFailures(t *testing.T) {
	if err := GatewayUnavailable(nil); err != nil {
		t.Fatalf("GatewayUnavailable(nil) = %v, want nil", err)
	}
	if err := GatewayUnavailable(errors.New("timeout")); !errors.Is(err, api.ErrGatewayUnavailable) {
		t.Fatalf("wrapped timeout err = %v, want ErrGatewayUnavailable", err)
	}
	already := GatewayUnavailable(api.ErrGatewayUnavailable)
	if !errors.Is(already, api.ErrGatewayUnavailable) {
		t.Fatalf("already classified err = %v", already)
	}
}

// TestSafeFailureSummary_TruncatesSingleLine proves the failure summary strips
// newlines, caps at the shared 1024-rune diagnostic limit, and never slices a
// multibyte character in half.
func TestSafeFailureSummary_TruncatesSingleLine(t *testing.T) {
	if got := safeFailureSummary(nil); got != "" {
		t.Fatalf("nil summary = %q, want empty", got)
	}

	multiline := "line one\nline two\rline three"
	if got := safeFailureSummary(errors.New(multiline)); strings.ContainsAny(got, "\r\n") {
		t.Fatalf("summary keeps a newline: %q", got)
	}

	long := strings.Repeat("界", 1100)
	got := safeFailureSummary(errors.New(long))
	if runes := []rune(got); len(runes) != maxFailureSummaryLen {
		t.Fatalf("summary runes = %d, want %d", len(runes), maxFailureSummaryLen)
	}
	for _, r := range got {
		if r != '界' {
			t.Fatalf("summary is not valid truncated multibyte text: %q", got)
			break
		}
	}
}
