// Package internal holds the pure commission rules; these tests lock the
// floor division and the int64 overflow guard.
package internal

import (
	"errors"
	"math"
	"testing"

	"bashart/backend/capability/affiliate/api"
)

func TestCommission_FloorDivision(t *testing.T) {
	cases := []struct {
		name string
		base int64
		bps  int64
		want int64
	}{
		{"exact", 500, 1500, 75},
		{"floor truncates remainder", 101, 1000, 10},
		{"zero rate", 500, 0, 0},
		{"zero base", 0, 1500, 0},
		{"hundred percent", 500, api.MaxCommissionBPS, 500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Commission(tc.base, tc.bps)
			if err != nil {
				t.Fatalf("Commission(%d, %d) error = %v", tc.base, tc.bps, err)
			}
			if got != tc.want {
				t.Fatalf("Commission(%d, %d) = %d, want %d", tc.base, tc.bps, got, tc.want)
			}
		})
	}
}

func TestCommission_RejectsInvalidInputs(t *testing.T) {
	cases := []struct {
		name string
		base int64
		bps  int64
	}{
		{"negative base", -1, 1000},
		{"negative bps", 100, -1},
		{"bps above ceiling", 100, api.MaxCommissionBPS + 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Commission(tc.base, tc.bps)
			if !errors.Is(err, api.ErrInvalidRequest) {
				t.Fatalf("error = %v, want ErrInvalidRequest", err)
			}
		})
	}
}

func TestCommission_OverflowsAreFailClosed(t *testing.T) {
	maxBPS := api.MaxCommissionBPS
	// The product base*bps must stay within int64. The largest fitting base
	// for the ceiling rate is MaxInt64/maxBPS; one more overflows.
	fitting := math.MaxInt64 / maxBPS
	if _, err := Commission(fitting, maxBPS); err != nil {
		t.Fatalf("fitting base %d must not overflow: %v", fitting, err)
	}

	overflowing := fitting + 1
	got, err := Commission(overflowing, maxBPS)
	if !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("overflow error = %v, want ErrInvalidRequest", err)
	}
	if got != 0 {
		t.Fatalf("overflow result = %d, want zero", got)
	}

	// A base at MaxInt64 with a rate above 1 cannot be represented as a
	// product; it must fail closed rather than wrap to a negative amount.
	if _, err := Commission(math.MaxInt64, 2); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("MaxInt64 product error = %v, want ErrInvalidRequest", err)
	}
}

func TestValidateRejectsNegativeBase(t *testing.T) {
	if err := ValidateCommission(api.CommissionRequest{
		ReferrerUserID: "a", ReferredUserID: "b", OrderID: "o",
		BaseMicrocredits: -1, CommissionBPS: 1000,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("ValidateCommission = %v, want ErrInvalidRequest", err)
	}
	if err := ValidateForOrder(api.CommissionForOrderRequest{
		OrderID: "o", ReferredUserID: "b", BaseMicrocredits: -1,
	}); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("ValidateForOrder = %v, want ErrInvalidRequest", err)
	}
}
