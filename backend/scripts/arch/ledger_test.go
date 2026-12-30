package main

import (
	"reflect"
	"testing"
)

func TestReadLedgerSection_IsolatesSectionsAndFailsClosed(t *testing.T) {
	p := fixture(t, map[string]string{
		"scripts/arch/guard-ledger.txt": "# === LEDGER: first ===\n" +
			"# purpose comment\n" +
			"alpha one # owner: foo\n" +
			"\n" +
			"beta two\n" +
			"# === LEDGER: second ===\n" +
			"gamma three\n",
	})
	if got, want := readLedgerSection(p, "first"), []string{"alpha one # owner: foo", "beta two"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("first section = %v, want %v", got, want)
	}
	if got, want := readLedgerSection(p, "second"), []string{"gamma three"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("second section = %v, want %v", got, want)
	}
	if got := readLedgerSection(p, "missing"); len(got) != 0 {
		t.Fatalf("missing section must be empty (fail-closed), got %v", got)
	}

	empty := fixture(t, map[string]string{
		"scripts/arch/guard-ledger.txt": "# === LEDGER: runtime-policy-allowlist ===\n# deliberately empty\n",
	})
	if got := readLedgerSection(empty, "runtime-policy-allowlist"); len(got) != 0 {
		t.Fatalf("empty section must be empty, got %v", got)
	}
	if got := readLedgerSection(fixture(t, nil), "first"); len(got) != 0 {
		t.Fatalf("missing ledger must be empty (fail-closed), got %v", got)
	}
}
