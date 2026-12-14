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

type transitionCase struct {
	from, to string
	legal    bool
}

// TestCanTransition_IsTheDocumentedMatrix walks every (from, to) pair.
func TestCanTransition_IsTheDocumentedMatrix(t *testing.T) {
	cases := []transitionCase{
		{StatusReserved, StatusRunning, true},
		{StatusReserved, StatusSettled, true},
		{StatusReserved, StatusUncertain, true},
		{StatusReserved, StatusRefunded, true},
		{StatusRunning, StatusSettled, true},
		{StatusRunning, StatusUncertain, true},
		{StatusRunning, StatusRefunded, true},
		{StatusRunning, StatusReserved, false},
		{StatusUncertain, StatusSettled, true},
		{StatusUncertain, StatusRefunded, true},
		{StatusUncertain, StatusRunning, false},
		{StatusSettled, StatusRefunded, true},
		{StatusSettled, StatusRunning, false},
		{StatusSettled, StatusUncertain, false},
		{StatusRefunded, StatusRefunded, true},
		{StatusRefunded, StatusSettled, false},
		{"", StatusReserved, false},
		{StatusReserved, "", false},
	}
	for _, tc := range cases {
		if got := CanTransition(tc.from, tc.to); got != tc.legal {
			t.Errorf("CanTransition(%q, %q) = %v, want %v", tc.from, tc.to, got, tc.legal)
		}
		if err := RequireTransition(tc.from, tc.to); (err == nil) != tc.legal {
			t.Errorf("RequireTransition(%q, %q) = %v", tc.from, tc.to, err)
		}
	}
	if err := RequireTransition(StatusSettled, StatusRunning); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("illegal transition is not classified: %v", err)
	}
}

// TestCheckSettle_EnforcesBothCeilings is the over-charge invariant.
func TestCheckSettle_EnforcesBothCeilings(t *testing.T) {
	order := api.Order{ID: "o1"}
	order.ReservedMicrocredits = bigOf(300)
	order.ChargeLimitMicrocredits = bigOf(200)
	cases := []struct {
		name     string
		limitSet bool
		actual   int64
		wantErr  bool
	}{
		{"inside the hold", false, 300, false},
		{"exactly the hold", false, 300, false},
		{"above the hold", false, 301, true},
		{"above the limit", true, 201, true},
		{"at the limit", true, 200, false},
		{"negative", false, -1, true},
	}
	for _, tc := range cases {
		row := order
		row.ChargeLimitSet = tc.limitSet
		err := CheckSettle(row, bigOf(tc.actual))
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", tc.name, err, tc.wantErr)
		}
		if err != nil && !errors.Is(err, api.ErrInsufficientCredits) && !errors.Is(err, api.ErrInvalidRequest) {
			t.Errorf("%s: unclassified error %v", tc.name, err)
		}
	}
}

// TestCheckRefund_EnforcesTheRemainder is the cumulative refund invariant.
func TestCheckRefund_EnforcesTheRemainder(t *testing.T) {
	order := api.Order{ID: "o1"}
	order.ReservedMicrocredits = bigOf(300)
	order.ActualMicrocredits = bigOf(200)
	order.RefundedMicrocredits = bigOf(50)
	cases := []struct {
		amount  int64
		wantErr bool
	}{
		{1, false},
		{50, false},
		{51, true},
	}
	for _, tc := range cases {
		err := CheckRefund(order, bigOf(tc.amount))
		if (err != nil) != tc.wantErr {
			t.Errorf("refund %d: err = %v", tc.amount, err)
		}
		if err != nil && !errors.Is(err, api.ErrRefundExceeds) {
			t.Errorf("refund %d: unclassified %v", tc.amount, err)
		}
	}
}

// TestThresholds_FallBackToTheContractDefaults keeps the clocks injectable but
// safe when unset.
func TestThresholds_FallBackToTheContractDefaults(t *testing.T) {
	want := api.Thresholds{ReviewStaleAfter: 15 * time.Minute, AutoRefundCutoff: 40 * time.Minute}
	if got := Thresholds(nil, "text"); got != want {
		t.Fatalf("nil resolver = %+v", got)
	}
	if got := Thresholds(func(string) api.Thresholds { return api.Thresholds{} }, "text"); got != want {
		t.Fatalf("zero override = %+v", got)
	}
	custom := func(string) api.Thresholds {
		return api.Thresholds{ReviewStaleAfter: time.Minute, AutoRefundCutoff: 2 * time.Minute}
	}
	if got := Thresholds(custom, "video"); got != custom("video") {
		t.Fatalf("override ignored: %+v", got)
	}
}

// TestStale_IsInclusiveAtTheBoundary pins the 15m boundary.
func TestStale_IsInclusiveAtTheBoundary(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	thresholds := Thresholds(nil, "text")
	cases := []struct {
		age  time.Duration
		want bool
	}{
		{14*time.Minute + 59*time.Second, false},
		{15 * time.Minute, true},
		{40 * time.Minute, true},
	}
	for _, tc := range cases {
		order := api.Order{UpdatedAt: now.Add(-tc.age)}
		if got := Stale(order, now, thresholds); got != tc.want {
			t.Errorf("age %s: stale = %v", tc.age, got)
		}
	}
	if Stale(api.Order{}, now, thresholds) {
		t.Error("an order without a timestamp is stale")
	}
}

// TestDeltas_KeepTheLedgerBalanced proves every movement nets into the
// documented entry type.
func TestDeltas_KeepTheLedgerBalanced(t *testing.T) {
	cases := []struct {
		name                string
		available, reserved int64
	}{
		{"reserve", -100, 100},
		{"settle", 0, -100},
		{"refund", 100, -100},
	}
	for _, tc := range cases {
		var available, reserved big.Int
		switch tc.name {
		case "reserve":
			available, reserved = ReserveDeltas(bigOf(100))
		case "settle":
			available, reserved = SettleDeltas(bigOf(100))
		case "refund":
			available, reserved = RefundDeltas(bigOf(100))
		}
		if available.Int64() != tc.available || reserved.Int64() != tc.reserved {
			t.Errorf("%s deltas = %s/%s, want %d/%d", tc.name,
				available.String(), reserved.String(), tc.available, tc.reserved)
		}
	}
}
