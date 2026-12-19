package query

import (
	"math/big"
	"testing"
)

// TestMoney_RejectsAnAmountThatDoesNotFitBIGINT is the silent-truncation guard.
func TestMoney_RejectsAnAmountThatDoesNotFitBIGINT(t *testing.T) {
	if _, err := Money(*big.NewInt(0)); err != nil {
		t.Fatalf("zero rejected: %v", err)
	}
	tooBig := new(big.Int).Lsh(big.NewInt(1), 70)
	if _, err := Money(*tooBig); err == nil {
		t.Fatal("an amount above int64 was silently truncated")
	}
	if _, err := Money(*big.NewInt(-42)); err != nil {
		t.Fatalf("negative rejected: %v", err)
	}
}

// TestIn_EmptyListMatchesNothing keeps a filtered query from widening.
func TestIn_EmptyListMatchesNothing(t *testing.T) {
	clause, args := In("entry_type", 0)
	if clause != "1 = 0" || args != nil {
		t.Fatalf("empty IN = %q %v", clause, args)
	}
	clause, _ = In("entry_type", 2)
	if clause != "entry_type IN (?, ?)" {
		t.Fatalf("clause = %q", clause)
	}
	values := AnyArgs([]string{"a", "b"})
	if len(values) != 2 || values[1] != "b" {
		t.Fatalf("args = %v", values)
	}
}

// TestFromInt64_DecodesTheStoredAmount keeps the money conversion one-way safe.
func TestFromInt64_DecodesTheStoredAmount(t *testing.T) {
	decoded := FromInt64(1_234_567)
	if decoded.Int64() != 1_234_567 {
		t.Fatalf("decoded = %d", decoded.Int64())
	}
}
