package profile

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/affiliate/api"
)

type fakeLookup struct {
	code string
	bps  int64
	err  error
}

func (f *fakeLookup) ProfileByUserID(_ context.Context, _ string) (string, int64, error) {
	return f.code, f.bps, f.err
}

type fakeWrite struct {
	inserted   []string
	conflictOn map[int]bool
	calls      int
	err        error
}

func (f *fakeWrite) EnsureProfile(_ context.Context, _, code string, _ time.Time) (bool, error) {
	f.calls++
	if f.conflictOn[f.calls] {
		return false, errors.New("affiliate_store: code already taken")
	}
	if f.err != nil {
		return false, f.err
	}
	f.inserted = append(f.inserted, code)
	return true, nil
}

func newTestT(lookup *fakeLookup, write *fakeWrite, seeds ...string) *T {
	seq := 0
	inner, err := New(Deps{
		Lookup:  lookup,
		Store:   write,
		Now:     func() time.Time { return time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC) },
		NewCode: func() (string, error) { seed := seeds[seq]; seq++; return seed, nil },
	})
	if err != nil {
		panic(err)
	}
	return inner
}

func TestEnsureProfileReturnsExisting(t *testing.T) {
	lookup := &fakeLookup{code: "existing", bps: 1500}
	write := &fakeWrite{}
	inner := newTestT(lookup, write)

	code, err := inner.EnsureProfile(context.Background(), "u1", true)
	if err != nil {
		t.Fatalf("EnsureProfile: %v", err)
	}
	if code != "existing" {
		t.Fatalf("code = %q, want existing", code)
	}
	if len(write.inserted) != 0 {
		t.Fatalf("inserted = %d rows, want 0", len(write.inserted))
	}
}

func TestEnsureProfileSkipsNonEligible(t *testing.T) {
	lookup := &fakeLookup{}
	write := &fakeWrite{}
	inner := newTestT(lookup, write)

	code, err := inner.EnsureProfile(context.Background(), "u1", false)
	if err != nil {
		t.Fatalf("EnsureProfile: %v", err)
	}
	if code != "" {
		t.Fatalf("code = %q, want empty", code)
	}
	if len(write.inserted) != 0 {
		t.Fatalf("inserted = %d rows, want 0", len(write.inserted))
	}
}

func TestEnsureProfileRetriesOnCodeConflict(t *testing.T) {
	lookup := &fakeLookup{}
	write := &fakeWrite{conflictOn: map[int]bool{1: true}}
	inner := newTestT(lookup, write, "00000000", "11111111")

	code, err := inner.EnsureProfile(context.Background(), "u1", true)
	if err != nil {
		t.Fatalf("EnsureProfile: %v", err)
	}
	if code == "" {
		t.Fatal("code empty after retry")
	}
	if len(write.inserted) != 1 {
		t.Fatalf("inserted = %d rows, want 1", len(write.inserted))
	}
	if len(code) != api.CodeLength {
		t.Fatalf("code length = %d, want %d", len(code), api.CodeLength)
	}
	for _, r := range code {
		if !strings.ContainsRune(api.CodeCharset, r) {
			t.Fatalf("code %q contains non-charset rune %q", code, r)
		}
	}
}

func TestEnsureProfileRetriesExhausted(t *testing.T) {
	lookup := &fakeLookup{}
	write := &fakeWrite{err: errors.New("code already taken")}
	seeds := make([]string, api.MaxCodeRetries)
	for i := range seeds {
		seeds[i] = "seed"
	}
	inner := newTestT(lookup, write, seeds...)

	if _, err := inner.EnsureProfile(context.Background(), "u1", true); err == nil {
		t.Fatal("expected retry-exhausted error, got nil")
	}
}
