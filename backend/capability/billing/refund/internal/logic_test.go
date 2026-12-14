package internal

import (
	"errors"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// TestRecoverable_IsTheEligibilityTable is the refund rule.
func TestRecoverable_IsTheEligibilityTable(t *testing.T) {
	cases := []struct {
		name     string
		incident api.Incident
		want     bool
	}{
		{"failed", api.Incident{TaskStatus: "failed"}, true},
		{"canceled", api.Incident{TaskStatus: "canceled"}, true},
		{"cancelled spelling", api.Incident{TaskStatus: "Cancelled"}, true},
		{"failed with restored media", api.Incident{TaskStatus: "failed", MediaRestored: true}, false},
		{"succeeded", api.Incident{TaskStatus: "succeeded"}, false},
		{"running", api.Incident{TaskStatus: "running"}, false},
		{"unknown", api.Incident{TaskStatus: "unknown"}, false},
		{"absent", api.Incident{}, false},
	}
	for _, tc := range cases {
		if got := Recoverable(tc.incident); got != tc.want {
			t.Errorf("%s: recoverable = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestRemaining_IsReservedMinusActualMinusRefunded keeps the cap arithmetic.
func TestRemaining_IsReservedMinusActualMinusRefunded(t *testing.T) {
	order := api.Order{ID: "o1"}
	order.ReservedMicrocredits = bigOf(500)
	order.ActualMicrocredits = bigOf(200)
	order.RefundedMicrocredits = bigOf(100)
	if got := Remaining(order); got.Int64() != 200 {
		t.Fatalf("remaining = %s, want 200", got.String())
	}
	if err := CheckCap(order, bigOf(200)); err != nil {
		t.Fatalf("refund at the cap rejected: %v", err)
	}
	if err := CheckCap(order, bigOf(201)); !errors.Is(err, api.ErrRefundExceeds) {
		t.Fatalf("want ErrRefundExceeds, got %v", err)
	}
	if err := CheckCap(order, bigOf(0)); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("zero refund accepted: %v", err)
	}
}

// TestBackoff_DoublesUntilTheCeiling is the retry window table.
func TestBackoff_DoublesUntilTheCeiling(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		prior time.Time
		found bool
		want  time.Duration
	}{
		{"first failure", time.Time{}, false, 30 * time.Second},
		{"expired window restarts", now.Add(-time.Second), true, 30 * time.Second},
		{"inside the window doubles", now.Add(25 * time.Second), true, 50 * time.Second},
		{"far future is capped", now.Add(20 * time.Minute), true, 30 * time.Minute},
	}
	for _, tc := range cases {
		if got := Backoff(now, tc.prior, tc.found); got != tc.want {
			t.Errorf("%s: backoff = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestBackoffKey_IsStable keeps the KV namespace documented.
func TestBackoffKey_IsStable(t *testing.T) {
	if got := BackoffKey("o1"); got != "bashart:billing:refund_backoff:o1" {
		t.Fatalf("key = %q", got)
	}
}

// TestThresholds_FallBackToTheContractDefaults keeps the 40m default injectable.
func TestThresholds_FallBackToTheContractDefaults(t *testing.T) {
	if got := Thresholds(nil, "video"); got.AutoRefundCutoff != 40*time.Minute {
		t.Fatalf("default cutoff = %v", got.AutoRefundCutoff)
	}
	override := func(string) api.Thresholds { return api.Thresholds{AutoRefundCutoff: time.Minute} }
	if got := Thresholds(override, "video"); got.AutoRefundCutoff != time.Minute {
		t.Fatalf("override ignored: %v", got.AutoRefundCutoff)
	}
}

// TestValidateRequest_RequiresBothSides keeps a half request out.
func TestValidateRequest_RequiresBothSides(t *testing.T) {
	if err := ValidateRequest("o1", bigOf(1)); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if err := ValidateRequest(" ", bigOf(1)); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("empty order accepted: %v", err)
	}
	if err := ValidateRequest("o1", bigOf(0)); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("zero amount accepted: %v", err)
	}
}

// TestInFlightStatuses_MatchesThePatrol keeps the two scans aligned.
func TestInFlightStatuses_MatchesThePatrol(t *testing.T) {
	statuses := InFlightStatuses()
	if len(statuses) != 3 {
		t.Fatalf("statuses = %v", statuses)
	}
	for _, want := range []string{"reserved", "running", "uncertain"} {
		found := false
		for _, status := range statuses {
			if status == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("%q missing from the in-flight set", want)
		}
	}
}

// TestStoreError_IsClassified keeps the sentinel stable.
func TestStoreError_IsClassified(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil must stay nil")
	}
	if !errors.Is(StoreError(errors.New("boom")), api.ErrStoreUnavailable) {
		t.Fatal("store error is unclassified")
	}
	if StoreError(api.ErrStoreUnavailable) != api.ErrStoreUnavailable {
		t.Fatal("already-classified error re-wrapped")
	}
}
