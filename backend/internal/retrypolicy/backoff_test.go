package retrypolicy

import (
	"testing"
	"time"
)

func TestCappedExponentialDelay(t *testing.T) {
	tests := []struct {
		attempt int
		base    time.Duration
		cap     time.Duration
		want    time.Duration
	}{
		{attempt: 0, base: time.Second, cap: 10 * time.Second, want: time.Second},
		{attempt: 1, base: time.Second, cap: 10 * time.Second, want: 2 * time.Second},
		{attempt: 2, base: time.Second, cap: 10 * time.Second, want: 4 * time.Second},
		{attempt: 4, base: time.Second, cap: 10 * time.Second, want: 10 * time.Second},
		{attempt: -1, base: time.Second, cap: 10 * time.Second, want: time.Second},
		{attempt: 0, base: 0, cap: 10 * time.Second, want: 0},
		{attempt: 63, base: time.Second, cap: 10 * time.Second, want: 10 * time.Second},
	}
	for _, tt := range tests {
		if got := CappedExponentialDelay(tt.attempt, tt.base, tt.cap, 0, nil); got != tt.want {
			t.Fatalf("attempt=%d got=%v want=%v", tt.attempt, got, tt.want)
		}
	}
}

func TestCappedExponentialDelayJitterBounds(t *testing.T) {
	base := time.Second
	cap := 10 * time.Second
	if got := CappedExponentialDelay(3, base, cap, 0.5, func() float64 { return 0 }); got != 4*time.Second {
		t.Fatalf("low jitter = %v, want 4s", got)
	}
	if got := CappedExponentialDelay(3, base, cap, 0.5, func() float64 { return 1 }); got != 10*time.Second {
		t.Fatalf("high jitter = %v, want capped 10s", got)
	}
	if got := CappedExponentialDelay(3, base, cap, 2, func() float64 { return 0 }); got != 0 {
		t.Fatalf("oversized jitter low = %v, want 0", got)
	}
}

func TestEffectiveDelayNeverShortensRetryAfter(t *testing.T) {
	if got := EffectiveDelay(time.Second, 5*time.Second); got != 5*time.Second {
		t.Fatalf("EffectiveDelay = %v, want 5s", got)
	}
	if got := EffectiveDelay(10*time.Second, 5*time.Second); got != 10*time.Second {
		t.Fatalf("EffectiveDelay = %v, want 10s", got)
	}
	if got := EffectiveDelay(-time.Second, -time.Second); got != 0 {
		t.Fatalf("negative EffectiveDelay = %v, want 0", got)
	}
}
