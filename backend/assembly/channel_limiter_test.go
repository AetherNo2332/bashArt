package assembly

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestChannelLimiter_UnlimitedCases(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name      string
		limiter   *ChannelLimiter
		channelID string
		limit     int
	}{
		{"nil limiter", nil, "ch-1", 1},
		{"empty channelID", NewChannelLimiter(), "", 1},
		{"zero limit", NewChannelLimiter(), "ch-1", 0},
		{"negative limit", NewChannelLimiter(), "ch-1", -3},
		{"zero value limiter", &ChannelLimiter{}, "ch-1", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			release, err := tc.limiter.Acquire(ctx, tc.channelID, tc.limit)
			if err != nil {
				t.Fatalf("Acquire = %v, want nil", err)
			}
			if release == nil {
				t.Fatal("Acquire returned nil release function")
			}
			release()
			release()
		})
	}
}

func TestChannelLimiter_PreCanceledContext(t *testing.T) {
	limiter := NewChannelLimiter()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	release, err := limiter.Acquire(ctx, "ch-1", 2)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Acquire err = %v, want context.Canceled", err)
	}
	if release != nil {
		t.Fatal("expected nil release on canceled Acquire")
	}
	assertLimiterEmpty(t, limiter)
}

func TestChannelLimiter_EnforcesCapAndIsolatesChannels(t *testing.T) {
	limiter := NewChannelLimiter()
	ctx := context.Background()
	const capPerChannel = 2
	const workers = 12

	var activeA, peakA atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := limiter.Acquire(ctx, "ch-a", capPerChannel)
			if err != nil {
				t.Errorf("Acquire ch-a: %v", err)
				return
			}
			cur := activeA.Add(1)
			updatePeak(&peakA, cur)
			time.Sleep(5 * time.Millisecond)
			activeA.Add(-1)
			release()
		}()
	}

	// Channel B must acquire immediately even while channel A is saturated.
	releaseB, err := limiter.Acquire(ctx, "ch-b", 1)
	if err != nil {
		t.Fatalf("Acquire ch-b: %v", err)
	}
	releaseB()

	wg.Wait()
	if got := peakA.Load(); got > capPerChannel || got < 1 {
		t.Fatalf("peak concurrency on ch-a = %d, want in [1, %d]", got, capPerChannel)
	}
	if got := activeA.Load(); got != 0 {
		t.Fatalf("active concurrency on ch-a = %d, want 0", got)
	}
	assertLimiterEmpty(t, limiter)
}

func TestChannelLimiter_DynamicCapDecrease(t *testing.T) {
	limiter := NewChannelLimiter()
	ctx := context.Background()

	rel1, err := limiter.Acquire(ctx, "ch-dyn", 2)
	if err != nil {
		t.Fatalf("first Acquire: %v", err)
	}
	rel2, err := limiter.Acquire(ctx, "ch-dyn", 2)
	if err != nil {
		t.Fatalf("second Acquire: %v", err)
	}

	acquired := make(chan func(), 1)
	go func() {
		rel, err := limiter.Acquire(ctx, "ch-dyn", 1)
		if err != nil {
			t.Errorf("waiter Acquire: %v", err)
			return
		}
		acquired <- rel
	}()

	waitForWaiters(t, limiter, "ch-dyn", 1)

	// Releasing one leaves active=1, which is still >= the waiter's limit of 1.
	rel1()
	select {
	case <-acquired:
		t.Fatal("waiter with limit=1 acquired while active was still 1")
	case <-time.After(30 * time.Millisecond):
	}

	// Releasing the second drops active to 0, waking the waiter immediately.
	rel2()
	select {
	case rel3 := <-acquired:
		rel3()
	case <-time.After(2 * time.Second):
		t.Fatal("waiter with limit=1 did not acquire after active dropped to 0")
	}
	assertLimiterEmpty(t, limiter)
}

func TestChannelLimiter_DynamicCapIncrease(t *testing.T) {
	limiter := NewChannelLimiter()
	ctx := context.Background()

	rel1, err := limiter.Acquire(ctx, "ch-up", 1)
	if err != nil {
		t.Fatalf("initial Acquire: %v", err)
	}

	// W1 blocks under the old limit of 1.
	w1Done := make(chan func(), 1)
	go func() {
		rel, err := limiter.Acquire(ctx, "ch-up", 1)
		if err != nil {
			t.Errorf("w1 Acquire: %v", err)
			return
		}
		w1Done <- rel
	}()
	waitForWaiters(t, limiter, "ch-up", 1)

	// Raising the limit to 2 lets a new Acquire proceed immediately while active=1.
	rel2, err := limiter.Acquire(ctx, "ch-up", 2)
	if err != nil {
		t.Fatalf("raised-limit Acquire: %v", err)
	}

	// A third Acquire at limit=2 must block while active=2.
	w3Done := make(chan func(), 1)
	go func() {
		rel, err := limiter.Acquire(ctx, "ch-up", 2)
		if err != nil {
			t.Errorf("w3 Acquire: %v", err)
			return
		}
		w3Done <- rel
	}()
	waitForWaiters(t, limiter, "ch-up", 2)

	// Releasing one wakes w3 (active=1 < 2), not w1 (active=1 >= 1).
	rel1()
	var rel3 func()
	select {
	case rel3 = <-w3Done:
	case <-time.After(2 * time.Second):
		t.Fatal("w3 with limit=2 did not wake when active dropped to 1")
	}
	select {
	case <-w1Done:
		t.Fatal("w1 with limit=1 woke while active was still >= 1")
	case <-time.After(30 * time.Millisecond):
	}

	rel2()
	rel3()
	select {
	case relW1 := <-w1Done:
		relW1()
	case <-time.After(2 * time.Second):
		t.Fatal("w1 with limit=1 did not wake when active dropped to 0")
	}
	assertLimiterEmpty(t, limiter)
}

func TestChannelLimiter_ContextCancelCleansUp(t *testing.T) {
	limiter := NewChannelLimiter()
	rel1, err := limiter.Acquire(context.Background(), "ch-cancel", 1)
	if err != nil {
		t.Fatalf("Acquire holder: %v", err)
	}

	waitCtx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := limiter.Acquire(waitCtx, "ch-cancel", 1)
		errCh <- err
	}()
	waitForWaiters(t, limiter, "ch-cancel", 1)

	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Acquire err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled waiter did not return")
	}

	// Holder release must immediately admit a subsequent caller and leave no leaked state.
	rel1()
	rel2, err := limiter.Acquire(context.Background(), "ch-cancel", 1)
	if err != nil {
		t.Fatalf("post-cancel Acquire: %v", err)
	}
	rel2()
	assertLimiterEmpty(t, limiter)
}

func TestChannelLimiter_ContextCancelRaceWithRelease(t *testing.T) {
	limiter := NewChannelLimiter()
	for i := 0; i < 200; i++ {
		holder, err := limiter.Acquire(context.Background(), "ch-race", 1)
		if err != nil {
			t.Fatalf("iter %d holder Acquire: %v", i, err)
		}
		waitCtx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			rel, err := limiter.Acquire(waitCtx, "ch-race", 1)
			if err == nil {
				rel()
			}
		}()
		waitForWaiters(t, limiter, "ch-race", 1)
		go cancel()
		holder()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("iter %d waiter hung on cancel/release race", i)
		}
		assertLimiterEmpty(t, limiter)
	}
}

func TestChannelLimiter_IdempotentRelease(t *testing.T) {
	limiter := NewChannelLimiter()
	ctx := context.Background()

	rel1, err := limiter.Acquire(ctx, "ch-idem", 1)
	if err != nil {
		t.Fatalf("Acquire 1: %v", err)
	}
	rel2Ch := make(chan func(), 1)
	go func() {
		rel, err := limiter.Acquire(ctx, "ch-idem", 1)
		if err != nil {
			t.Errorf("Acquire 2: %v", err)
			return
		}
		rel2Ch <- rel
	}()
	waitForWaiters(t, limiter, "ch-idem", 1)

	// Calling rel1 concurrently many times must only release the first slot once.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel1()
		}()
	}
	wg.Wait()

	var rel2 func()
	select {
	case rel2 = <-rel2Ch:
	case <-time.After(2 * time.Second):
		t.Fatal("second waiter did not acquire after first release")
	}

	// While rel2 holds the single slot, a third Acquire must still block.
	thirdCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := limiter.Acquire(thirdCtx, "ch-idem", 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("third Acquire err = %v, want context.DeadlineExceeded (extra release leaked capacity)", err)
	}

	rel2()
	rel2()
	assertLimiterEmpty(t, limiter)
}

func updatePeak(peak *atomic.Int32, current int32) {
	for {
		prev := peak.Load()
		if current <= prev || peak.CompareAndSwap(prev, current) {
			return
		}
	}
}

func waitForWaiters(t *testing.T, limiter *ChannelLimiter, channelID string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		limiter.mu.Lock()
		state := limiter.channels[channelID]
		got := 0
		if state != nil {
			got = len(state.waiters)
		}
		limiter.mu.Unlock()
		if got == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d waiters on %q", want, channelID)
}

func assertLimiterEmpty(t *testing.T, limiter *ChannelLimiter) {
	t.Helper()
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if len(limiter.channels) != 0 {
		t.Fatalf("limiter retained %d channel entries after drain: %v", len(limiter.channels), limiter.channels)
	}
}
