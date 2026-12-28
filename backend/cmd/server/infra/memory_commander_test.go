package infra

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// TestMemoryCommander_ImplementsCommander is the compile-time proof that the
// in-memory adapter is a drop-in replacement for RedisClient (redis_client.go).
func TestMemoryCommander_ImplementsCommander(t *testing.T) {
	mc := NewMemoryCommander()
	var _ Commander = mc // compile-time assertion, same seam as (*RedisClient)(nil)
	if mc == nil {
		t.Fatal("NewMemoryCommander returned nil")
	}
}

// newMemoryCommanderForTest builds an isolated instance and always closes it.
func newMemoryCommanderForTest(t *testing.T) *MemoryCommander {
	t.Helper()
	mc := NewMemoryCommander()
	if mc == nil {
		t.Fatal("NewMemoryCommander returned nil")
	}
	t.Cleanup(func() { _ = mc.Close() })
	return mc
}

// TestMemoryCommander_TTLExpiry pins real wall-clock expiry, which the old
// fakeCommander (redis_test.go:83) never exercised: it stored a duration but
// never made a key disappear. The reference semantics are the Lua scripts in
// redis.go:30-52.
func TestMemoryCommander_TTLExpiry(t *testing.T) {
	ctx := context.Background()
	mc := newMemoryCommanderForTest(t)

	t.Run("IncrWithTTL_expires_and_does_not_renew", func(t *testing.T) {
		key := "memory:ttl:incr"
		// ScriptIncrWithTTL sets PEXPIRE only when v == 1 (the first increment).
		// Put a sleep between the two increments so a renewing implementation
		// would be caught: renewal would move the deadline to t=wait+ttl.
		const ttl = 200 * time.Millisecond
		const wait = 120 * time.Millisecond
		if n, err := mc.IncrWithTTL(ctx, key, ttl); err != nil || n != 1 {
			t.Fatalf("first incr = %d, %v", n, err)
		}
		time.Sleep(wait) // t=120ms < ttl: window still open
		if n, err := mc.IncrWithTTL(ctx, key, ttl); err != nil || n != 2 {
			t.Fatalf("second incr = %d, %v (key may have expired early)", n, err)
		}
		// Non-renewing deadline is still t=0+ttl=200ms; renewing would be 320ms.
		time.Sleep(wait) // t=240ms: past 200ms, before a renewed 320ms
		if _, ok, err := mc.Get(ctx, key); err != nil || ok {
			t.Fatalf("counter survived its window: ok=%v err=%v", ok, err)
		}
	})

	t.Run("SetNXWithTTL_reentrant_after_expiry", func(t *testing.T) {
		key := "memory:ttl:setnx"
		const ttl = 80 * time.Millisecond
		if ok, err := mc.SetNXWithTTL(ctx, key, "first", ttl); err != nil || !ok {
			t.Fatalf("first setnx = %v, %v", ok, err)
		}
		if ok, err := mc.SetNXWithTTL(ctx, key, "second", ttl); err != nil || ok {
			t.Fatalf("setnx while held = %v, %v; want false", ok, err)
		}
		time.Sleep(200 * time.Millisecond) // 2.5x ttl
		if ok, err := mc.SetNXWithTTL(ctx, key, "third", ttl); err != nil || !ok {
			t.Fatalf("setnx after expiry = %v, %v; want reentrant true", ok, err)
		}
		if v, ok, err := mc.Get(ctx, key); err != nil || !ok || v != "third" {
			t.Fatalf("get after reentry = %q, %v, %v", v, ok, err)
		}
	})

	t.Run("Set_ttl_expires_but_zero_ttl_is_persistent", func(t *testing.T) {
		const ttl = 80 * time.Millisecond
		expiring, permanent := "memory:ttl:set:expiring", "memory:ttl:set:permanent"
		if err := mc.Set(ctx, expiring, "v", ttl); err != nil {
			t.Fatal(err)
		}
		if err := mc.Set(ctx, permanent, "v", 0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		if _, ok, err := mc.Get(ctx, expiring); err != nil || ok {
			t.Fatalf("ttl key survived: ok=%v err=%v", ok, err)
		}
		if v, ok, err := mc.Get(ctx, permanent); err != nil || !ok || v != "v" {
			t.Fatalf("permanent key = %q, %v, %v; want v,true,nil", v, ok, err)
		}
	})

	t.Run("IncrByWithTTL_does_not_extend_existing_ttl", func(t *testing.T) {
		key := "memory:ttl:incrby"
		// ScriptIncrByWithTTL applies PEXPIRE only when PTTL < 0 (no deadline).
		// Establish a 200ms window, then add a delta carrying a shorter 60ms
		// ttl. The 60ms must NOT overwrite/extend the original 200ms window.
		if n, err := mc.IncrWithTTL(ctx, key, 200*time.Millisecond); err != nil || n != 1 {
			t.Fatalf("seed incr = %d, %v", n, err)
		}
		if n, err := mc.IncrByWithTTL(ctx, key, 5, 60*time.Millisecond); err != nil || n != 6 {
			t.Fatalf("incrby = %d, %v", n, err)
		}
		time.Sleep(120 * time.Millisecond) // t=120: past 60ms but before 200ms
		if v, ok, err := mc.Get(ctx, key); err != nil || !ok || v != "6" {
			t.Fatalf("short ttl overwrote the window: %q, %v, %v", v, ok, err)
		}
		time.Sleep(120 * time.Millisecond) // t=240 > 200ms: original deadline holds
		if _, ok, err := mc.Get(ctx, key); err != nil || ok {
			t.Fatalf("key outlived its original ttl: ok=%v err=%v", ok, err)
		}
	})

	t.Run("IncrByWithTTL_sets_ttl_when_absent", func(t *testing.T) {
		key := "memory:ttl:incrby:fresh"
		if n, err := mc.IncrByWithTTL(ctx, key, 3, 80*time.Millisecond); err != nil || n != 3 {
			t.Fatalf("incrby = %d, %v", n, err)
		}
		time.Sleep(200 * time.Millisecond)
		if _, ok, err := mc.Get(ctx, key); err != nil || ok {
			t.Fatalf("fresh counter survived: ok=%v err=%v", ok, err)
		}
	})
}

// TestMemoryCommander_Lease covers mutual exclusion, token safety and the
// shutdown path of Redis.TryAcquire (redis.go:114-147, redis_test.go:236-264).
func TestMemoryCommander_Lease(t *testing.T) {
	ctx := context.Background()
	mc := newMemoryCommanderForTest(t)

	t.Run("SetNX_and_CompareAndDelete_token_safety", func(t *testing.T) {
		key := "memory:lease:lock"
		if ok, err := mc.SetNXWithTTL(ctx, key, "tokenA", time.Minute); err != nil || !ok {
			t.Fatalf("acquire A = %v, %v", ok, err)
		}
		if ok, err := mc.SetNXWithTTL(ctx, key, "tokenB", time.Minute); err != nil || ok {
			t.Fatalf("acquire B while held = %v, %v; want false", ok, err)
		}
		// A stale token must never delete the current holder's lease.
		if ok, err := mc.CompareAndDelete(ctx, key, "tokenB"); err != nil || ok {
			t.Fatalf("stale delete = %v, %v; want false", ok, err)
		}
		if v, ok, err := mc.Get(ctx, key); err != nil || !ok || v != "tokenA" {
			t.Fatalf("lease after stale delete = %q, %v, %v", v, ok, err)
		}
		if ok, err := mc.CompareAndDelete(ctx, key, "tokenA"); err != nil || !ok {
			t.Fatalf("owner delete = %v, %v; want true", ok, err)
		}
		if ok, err := mc.CompareAndDelete(ctx, key, "tokenA"); err != nil || ok {
			t.Fatalf("repeat delete = %v, %v; want false", ok, err)
		}
		if _, ok, err := mc.Get(ctx, key); err != nil || ok {
			t.Fatalf("released lease still present: ok=%v err=%v", ok, err)
		}
	})

	t.Run("expired_lease_is_reacquirable", func(t *testing.T) {
		key := "memory:lease:short"
		const ttl = 80 * time.Millisecond
		if ok, err := mc.SetNXWithTTL(ctx, key, "t1", ttl); err != nil || !ok {
			t.Fatalf("first acquire = %v, %v", ok, err)
		}
		time.Sleep(200 * time.Millisecond)
		if ok, err := mc.SetNXWithTTL(ctx, key, "t2", ttl); err != nil || !ok {
			t.Fatalf("reacquire after expiry = %v, %v; want true", ok, err)
		}
	})

	t.Run("TryAcquire_release_survives_cancelled_caller_context", func(t *testing.T) {
		// Wrap the memory commander like redis_test.go:295-302 so a cancelled
		// context reaching CompareAndDelete would fail the release. Redis's
		// release uses context.WithoutCancel, so it must still succeed.
		w := &memoryContextCheckingCommander{MemoryCommander: mc}
		r, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, w)
		if err != nil {
			t.Fatal(err)
		}
		callerCtx, cancel := context.WithCancel(context.Background())
		release, ok, err := r.TryAcquire(callerCtx, "lock:shutdown", time.Minute)
		if err != nil || !ok {
			t.Fatalf("acquire = %v, %v; want held", ok, err)
		}
		cancel()
		if err := release(); err != nil {
			t.Fatalf("release after caller cancellation: %v", err)
		}
		if _, ok, err := r.TryAcquire(context.Background(), "lock:shutdown", time.Minute); err != nil || !ok {
			t.Fatalf("lease not reusable: ok=%v err=%v", ok, err)
		}
	})
}

// memoryContextCheckingCommander rejects operations on a cancelled context,
// mirroring contextCheckingCommander in redis_test.go without colliding names.
type memoryContextCheckingCommander struct{ *MemoryCommander }

func (c *memoryContextCheckingCommander) CompareAndDelete(ctx context.Context, key, value string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return c.MemoryCommander.CompareAndDelete(ctx, key, value)
}

func TestMemoryCommander_KeyValue(t *testing.T) {
	ctx := context.Background()
	mc := newMemoryCommanderForTest(t)

	if v, ok, err := mc.Get(ctx, "memory:absent"); err != nil || ok || v != "" {
		t.Fatalf("missing get = %q, %v, %v; want \"\",false,nil", v, ok, err)
	}
	if err := mc.Set(ctx, "memory:kv", "v1", 0); err != nil {
		t.Fatalf("set: %v", err)
	}
	if v, ok, err := mc.Get(ctx, "memory:kv"); err != nil || !ok || v != "v1" {
		t.Fatalf("get = %q, %v, %v", v, ok, err)
	}
	if err := mc.Set(ctx, "memory:kv", "v2", 0); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if v, ok, err := mc.Get(ctx, "memory:kv"); err != nil || !ok || v != "v2" {
		t.Fatalf("overwritten get = %q, %v, %v", v, ok, err)
	}
	if n, err := mc.Delete(ctx, "memory:kv"); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v; want 1,nil", n, err)
	}
	if n, err := mc.Delete(ctx, "memory:kv"); err != nil || n != 0 {
		t.Fatalf("repeat delete = %d, %v; want 0,nil", n, err)
	}
	if n, err := mc.Delete(ctx); err != nil || n != 0 {
		t.Fatalf("empty delete = %d, %v; want 0,nil", n, err)
	}
	if err := mc.Set(ctx, "memory:kv:a", "1", 0); err != nil {
		t.Fatal(err)
	}
	if err := mc.Set(ctx, "memory:kv:b", "2", 0); err != nil {
		t.Fatal(err)
	}
	if n, err := mc.Delete(ctx, "memory:kv:a", "memory:missing", "memory:kv:b"); err != nil || n != 2 {
		t.Fatalf("multi delete = %d, %v; want 2,nil", n, err)
	}
}

func TestMemoryCommander_Publish(t *testing.T) {
	ctx := context.Background()
	mc := newMemoryCommanderForTest(t)
	// No subscribers exist in memory: publish is best-effort (0 receivers).
	n, err := mc.Publish(ctx, "bashart:policysettings:ver", "8")
	if !errors.Is(err, nil) || n != 0 {
		t.Fatalf("publish = %d, %v; want 0,nil", n, err)
	}
}

func TestMemoryCommander_Concurrent(t *testing.T) {
	ctx := context.Background()
	mc := newMemoryCommanderForTest(t)

	t.Run("IncrWithTTL_exact_count", func(t *testing.T) {
		const workers, each = 8, 10
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				for j := 0; j < each; j++ {
					if _, err := mc.IncrWithTTL(ctx, "memory:ctr", time.Minute); err != nil {
						t.Error(err)
					}
				}
			}()
		}
		wg.Wait()
		if v, ok, err := mc.Get(ctx, "memory:ctr"); err != nil || !ok || v != "80" {
			t.Fatalf("counter = %q, %v, %v; want 80", v, ok, err)
		}
	})

	t.Run("SetNX_single_winner", func(t *testing.T) {
		const n = 32
		results := make(chan bool, n)
		var wg sync.WaitGroup
		wg.Add(n)
		for i := 0; i < n; i++ {
			go func() {
				defer wg.Done()
				ok, err := mc.SetNXWithTTL(ctx, "memory:once", "x", time.Minute)
				if err != nil {
					t.Error(err)
					return
				}
				results <- ok
			}()
		}
		wg.Wait()
		close(results)
		winners := 0
		for ok := range results {
			if ok {
				winners++
			}
		}
		if winners != 1 {
			t.Fatalf("setnx winners = %d; want exactly 1", winners)
		}
	})

	t.Run("SetDeleteGet_no_panic", func(t *testing.T) {
		keys := []string{"a", "b", "c", "d"} // shared, read-only slice
		var wg sync.WaitGroup
		const workers, rounds = 16, 50
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				for j := 0; j < rounds; j++ {
					key := "memory:mixed:" + keys[j%len(keys)]
					switch j % 3 {
					case 0:
						_ = mc.Set(ctx, key, "v", 0)
					case 1:
						_, _, _ = mc.Get(ctx, key)
					case 2:
						_, _ = mc.Delete(ctx, key)
					}
				}
			}()
		}
		wg.Wait()
	})
}

func TestMemoryCommander_SharedAcrossRedisInstances(t *testing.T) {
	ctx := context.Background()
	mc := newMemoryCommanderForTest(t)
	// Two Redis wrappers over one commander model two processes sharing one
	// store (resp_test.go:261-303).
	r1, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, mc)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := NewRedis(RedisConfig{KeyPrefix: "bashart:"}, mc)
	if err != nil {
		t.Fatal(err)
	}

	for i := 1; i <= 3; i++ {
		got, err := r1.Counter(ctx, "auth-hour:u1", time.Hour)
		if err != nil || got != int64(i) {
			t.Fatalf("r1 counter = %d, %v; want %d", got, err, i)
		}
	}
	if got, err := r2.Counter(ctx, "auth-hour:u1", time.Hour); err != nil || got != 4 {
		t.Fatalf("r2 counter = %d, %v; want 4", got, err)
	}

	release, ok, err := r1.TryAcquire(ctx, "lock:backfill", time.Minute)
	if err != nil || !ok {
		t.Fatalf("r1 acquire = %v, %v", ok, err)
	}
	if _, ok, err := r2.TryAcquire(ctx, "lock:backfill", time.Minute); err != nil || ok {
		t.Fatalf("r2 stole shared lease: ok=%v err=%v", ok, err)
	}
	if err := release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	release2, ok, err := r2.TryAcquire(ctx, "lock:backfill", time.Minute)
	if err != nil || !ok {
		t.Fatalf("r2 reacquire = %v, %v", ok, err)
	}
	if err := release2(); err != nil {
		t.Fatalf("release2: %v", err)
	}
}

func TestMemoryCommander_Close(t *testing.T) {
	mc := NewMemoryCommander()
	if !errors.Is(mc.Close(), nil) {
		t.Fatal("first Close returned an error")
	}
	if !errors.Is(mc.Close(), nil) {
		t.Fatal("Close must be repeatable/idempotent")
	}
}
