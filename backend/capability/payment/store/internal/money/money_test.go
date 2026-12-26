package money_test

import (
	"math"
	"testing"

	"bashart/backend/capability/payment/store/internal/money"
)

func TestEncode_AcceptsNonNegativeBigintRange(t *testing.T) {
	cases := []int64{0, 1, 1_000_000, math.MaxInt64}
	for _, amount := range cases {
		got, err := money.Encode(amount)
		if err != nil {
			t.Fatalf("Encode(%d) err = %v, want nil", amount, err)
		}
		if got != amount {
			t.Fatalf("Encode(%d) = %d, want round-trip", amount, got)
		}
	}
}

func TestEncode_RejectsNegative(t *testing.T) {
	for _, amount := range []int64{-1, -1_000_000, math.MinInt64} {
		got, err := money.Encode(amount)
		if err == nil {
			t.Fatalf("Encode(%d) = %d, want negative amount to be refused", amount, got)
		}
		if got != 0 {
			t.Fatalf("Encode(%d) returned %d on error, want 0", amount, got)
		}
	}
}
