package query

import "testing"

// TestMoney_PassThrough keeps the BIGINT encode boundary a pass-through: the
// amount is already int64 at this seam, so there is no big.Int conversion to
// truncate. The int64 range guard lives in the pricing/order arithmetic
// (checked mul/add/sub), not at the SQL encode seam.
func TestMoney_PassThrough(t *testing.T) {
	if got, err := Money(0); err != nil || got != 0 {
		t.Fatalf("zero = %d err %v", got, err)
	}
	if got, err := Money(-42); err != nil || got != -42 {
		t.Fatalf("negative = %d err %v", got, err)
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

// TestFromInt64_DecodesTheStoredAmount keeps the money decode one-way safe.
func TestFromInt64_DecodesTheStoredAmount(t *testing.T) {
	decoded := FromInt64(1_234_567)
	if decoded != 1_234_567 {
		t.Fatalf("decoded = %d", decoded)
	}
}
