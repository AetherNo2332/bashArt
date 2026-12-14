package internal

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/assets/api"
)

type kv struct {
	values map[string]int64
	err    error
}

func (f *kv) Incr(_ context.Context, key string, delta int64, _ time.Duration) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	if f.values == nil {
		f.values = map[string]int64{}
	}
	f.values[key] += delta
	return f.values[key], nil
}

func (f *kv) Get(_ context.Context, key string) (int64, bool, error) {
	if f.err != nil {
		return 0, false, f.err
	}
	v, ok := f.values[key]
	return v, ok, nil
}

func (f *kv) Del(_ context.Context, keys ...string) error {
	for _, k := range keys {
		delete(f.values, k)
	}
	return nil
}

func TestBreaker_OpensOnThirdFailureInsideTheWindow(t *testing.T) {
	cache := &kv{values: map[string]int64{}}
	ctx := context.Background()
	if BreakerOpen(ctx, cache) {
		t.Fatal("fresh breaker reported open")
	}
	if RecordFailure(ctx, cache) {
		t.Fatal("breaker opened on the first failure")
	}
	if RecordFailure(ctx, cache) {
		t.Fatal("breaker opened on the second failure")
	}
	if !RecordFailure(ctx, cache) {
		t.Fatal("breaker did not open on the third failure")
	}
	if !BreakerOpen(ctx, cache) {
		t.Fatal("opened breaker reported closed")
	}
	RecordSuccess(ctx, cache)
	if !BreakerOpen(ctx, cache) {
		t.Fatal("open window was cleared by a success")
	}
	delete(cache.values, OpenKey)
	if BreakerOpen(ctx, cache) {
		t.Fatal("breaker stayed open after its window expired")
	}
}

func TestBreaker_FailsClosedOnCacheError(t *testing.T) {
	cache := &kv{err: errors.New("redis down")}
	if !BreakerOpen(context.Background(), cache) {
		t.Fatal("unreadable breaker treated as closed: the fallback would be skipped")
	}
}

func TestBudgetAndDiskRules(t *testing.T) {
	if BudgetExceeded(9<<30, 2<<30, 10<<30) != true {
		t.Fatal("budget overflow accepted")
	}
	if BudgetExceeded(8<<30, 2<<30, 10<<30) {
		t.Fatal("exact budget fit rejected")
	}
	if BudgetExceeded(0, 1, 0) {
		t.Fatal("zero budget treated as a limit")
	}
	if !DiskTooSmall(5<<30, 1, 5<<30) {
		t.Fatal("disk reserve breach accepted")
	}
	if DiskTooSmall(6<<30, 1, 5<<30) {
		t.Fatal("disk reserve respected yet rejected")
	}
}

func TestBackoffAndClaimLimit(t *testing.T) {
	if got := Backoff(1, 15*time.Second, 8); got != 15*time.Second {
		t.Fatalf("Backoff(1) = %v", got)
	}
	if got := Backoff(9, 15*time.Second, 8); got != 64*time.Minute {
		t.Fatalf("Backoff(9) = %v", got)
	}
	if got := ClaimLimit(0, 32); got != 32 {
		t.Fatalf("ClaimLimit = %d", got)
	}
	if got := ClaimLimit(5, 32); got != 5 {
		t.Fatalf("ClaimLimit = %d", got)
	}
	if got := ClaimLimit(99, 32); got != 32 {
		t.Fatalf("ClaimLimit = %d", got)
	}
}

func TestStoreError_WrapsOnce(t *testing.T) {
	if StoreError(nil) != nil {
		t.Fatal("nil wrapped")
	}
	wrapped := StoreError(errors.New("boom"))
	if !errors.Is(wrapped, api.ErrStoreUnavailable) {
		t.Fatalf("wrapped = %v", wrapped)
	}
	if again := StoreError(wrapped); !errors.Is(again, api.ErrStoreUnavailable) {
		t.Fatalf("second wrap = %v", again)
	}
}
