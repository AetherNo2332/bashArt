package bus

import (
	"context"
	"errors"
	"testing"

	"yingce/backend/internal/eventbus/contract"
)

func replayTestEnvelope(scope contract.Scope, seq int64, id string) contract.Envelope {
	return contract.Envelope{ID: id, Type: "changed", Scope: scope, Seq: seq}
}

func envelopeSeqs(envelopes []contract.Envelope) []int64 {
	seqs := make([]int64, len(envelopes))
	for index, envelope := range envelopes {
		seqs[index] = envelope.Seq
	}
	return seqs
}

func equalSeqs(got []contract.Envelope, want ...int64) bool {
	if len(got) != len(want) {
		return false
	}
	for index := range want {
		if got[index].Seq != want[index] {
			return false
		}
	}
	return true
}

func TestReplayWindowSequential(t *testing.T) {
	window := NewReplayWindow(4)
	scope := testScope("window")
	for _, seq := range []int64{1, 2, 3} {
		if evicted := window.Append(replayTestEnvelope(scope, seq, "id")); evicted != 0 {
			t.Fatalf("unexpected eviction: %d", evicted)
		}
	}

	all, err := window.Replay(context.Background(), scope, "", 0)
	if err != nil {
		t.Fatalf("replay all: %v", err)
	}
	if !equalSeqs(all, 1, 2, 3) {
		t.Fatalf("replay all = %v", envelopeSeqs(all))
	}

	after, err := window.Replay(context.Background(), scope, "1", 0)
	if err != nil {
		t.Fatalf("replay after: %v", err)
	}
	if !equalSeqs(after, 2, 3) {
		t.Fatalf("replay after 1 = %v", envelopeSeqs(after))
	}

	empty, err := window.Replay(context.Background(), scope, "3", 0)
	if err != nil {
		t.Fatalf("replay past end: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("replay past end = %v", envelopeSeqs(empty))
	}
}

func TestReplayWindowOutOfOrderAndDuplicateSequence(t *testing.T) {
	window := NewReplayWindow(8)
	scope := testScope("window")
	for _, seq := range []int64{3, 1, 2} {
		window.Append(replayTestEnvelope(scope, seq, "id"))
	}
	// Same sequence keeps the first copy; this is the pinned duplicate behavior.
	window.Append(replayTestEnvelope(scope, 2, "second-copy"))

	replayed, err := window.Replay(context.Background(), scope, "", 0)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !equalSeqs(replayed, 1, 2, 3) {
		t.Fatalf("replay = %v", envelopeSeqs(replayed))
	}
	if replayed[1].ID != "id" {
		t.Fatalf("duplicate sequence replaced the first copy: %+v", replayed[1])
	}
}

// TestReplayWindowOutOfOrderKeepsNewest pins the combination the reviewer
// flagged: late old events must not evict a higher sequence already retained.
func TestReplayWindowOutOfOrderKeepsNewest(t *testing.T) {
	window := NewReplayWindow(2)
	scope := testScope("window")
	for index, seq := range []int64{3, 1, 2} {
		evicted := window.Append(replayTestEnvelope(scope, seq, "id"))
		wantEvicted := 0
		if index == 2 {
			// seq 2 is newer than the retained minimum (1), so it replaces it.
			wantEvicted = 1
		}
		if evicted != wantEvicted {
			t.Fatalf("append %d evicted %d, want %d", seq, evicted, wantEvicted)
		}
	}
	replayed, err := window.Replay(context.Background(), scope, "2", 2)
	if err != nil {
		t.Fatalf("replay after 2: %v", err)
	}
	if !equalSeqs(replayed, 3) {
		t.Fatalf("after=2 returned %v, want [3]", envelopeSeqs(replayed))
	}

	retained, err := window.Replay(context.Background(), scope, "", 0)
	if err != nil {
		t.Fatalf("replay retained: %v", err)
	}
	if !equalSeqs(retained, 2, 3) {
		t.Fatalf("retained = %v, want [2 3]", envelopeSeqs(retained))
	}
	// seq=1 is now missing from the retained window, so after=0 must be a gap.
	if _, err := window.Replay(context.Background(), scope, "0", 0); !errors.Is(err, ErrReplayGap) {
		t.Fatalf("error = %v, want ErrReplayGap", err)
	}
	// A late older event than the retained minimum is discarded, not kept.
	if evicted := window.Append(replayTestEnvelope(scope, 1, "late")); evicted != 0 {
		t.Fatalf("late old event evicted %d retained events", evicted)
	}
	retained, err = window.Replay(context.Background(), scope, "", 0)
	if err != nil {
		t.Fatalf("replay after late discard: %v", err)
	}
	if !equalSeqs(retained, 2, 3) {
		t.Fatalf("late old event changed retained window: %v", envelopeSeqs(retained))
	}
}

func TestReplayWindowLimitAndEviction(t *testing.T) {
	window := NewReplayWindow(2)
	scope := testScope("window")
	if evicted := window.Append(replayTestEnvelope(scope, 1, "id")); evicted != 0 {
		t.Fatalf("unexpected eviction: %d", evicted)
	}
	if evicted := window.Append(replayTestEnvelope(scope, 2, "id")); evicted != 0 {
		t.Fatalf("unexpected eviction: %d", evicted)
	}
	if evicted := window.Append(replayTestEnvelope(scope, 3, "id")); evicted != 1 {
		t.Fatalf("eviction count = %d, want 1", evicted)
	}
	replayed, err := window.Replay(context.Background(), scope, "", 0)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !equalSeqs(replayed, 2, 3) {
		t.Fatalf("window contents = %v", envelopeSeqs(replayed))
	}

	limited, err := window.Replay(context.Background(), scope, "", 1)
	if err != nil {
		t.Fatalf("limited replay: %v", err)
	}
	if !equalSeqs(limited, 2) {
		t.Fatalf("limited replay = %v", envelopeSeqs(limited))
	}

	defaultLimit, err := window.Replay(context.Background(), scope, "", -1)
	if err != nil {
		t.Fatalf("default limit replay: %v", err)
	}
	if !equalSeqs(defaultLimit, 2, 3) {
		t.Fatalf("default limit replay = %v", envelopeSeqs(defaultLimit))
	}
}

func TestReplayWindowGap(t *testing.T) {
	window := NewReplayWindow(3)
	scope := testScope("window")
	for _, seq := range []int64{1, 2, 3, 4, 5} {
		window.Append(replayTestEnvelope(scope, seq, "id"))
	}

	// Retained window is [3,4,5]; after=1 leaves a hole at 2.
	if _, err := window.Replay(context.Background(), scope, "1", 0); !errors.Is(err, ErrReplayGap) {
		t.Fatalf("error = %v, want ErrReplayGap", err)
	}
	if _, err := window.Replay(context.Background(), scope, "0", 0); !errors.Is(err, ErrReplayGap) {
		t.Fatalf("error = %v, want ErrReplayGap", err)
	}
	// after=2 is the boundary: earliest-1, so replay is contiguous.
	replayed, err := window.Replay(context.Background(), scope, "2", 0)
	if err != nil {
		t.Fatalf("boundary replay: %v", err)
	}
	if !equalSeqs(replayed, 3, 4, 5) {
		t.Fatalf("boundary replay = %v", envelopeSeqs(replayed))
	}
	// Empty after never reports a gap.
	all, err := window.Replay(context.Background(), scope, "", 0)
	if err != nil {
		t.Fatalf("empty after replay: %v", err)
	}
	if !equalSeqs(all, 3, 4, 5) {
		t.Fatalf("empty after replay = %v", envelopeSeqs(all))
	}
}

func TestReplayWindowInvalidAfter(t *testing.T) {
	window := NewReplayWindow(4)
	scope := testScope("window")
	window.Append(replayTestEnvelope(scope, 1, "id"))
	for _, raw := range []string{"abc", "-1", "+1", "1.0", " 1", "9223372036854775808"} {
		if _, err := window.Replay(context.Background(), scope, contract.Cursor(raw), 0); !errors.Is(err, contract.ErrInvalidCursor) {
			t.Fatalf("after %q: error = %v, want contract.ErrInvalidCursor", raw, err)
		}
	}
}

func TestReplayWindowScopeIsolationAndIgnoredSequences(t *testing.T) {
	window := NewReplayWindow(4)
	scopeA := testScope("a")
	scopeB := testScope("b")
	window.Append(replayTestEnvelope(scopeA, 1, "a1"))
	window.Append(replayTestEnvelope(scopeA, 0, "ignored"))
	window.Append(replayTestEnvelope(scopeA, -2, "ignored"))
	window.Append(replayTestEnvelope(scopeB, 100, "b100"))

	replayed, err := window.Replay(context.Background(), scopeA, "", 0)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if !equalSeqs(replayed, 1) {
		t.Fatalf("scope replay = %v", envelopeSeqs(replayed))
	}

	other, err := window.Replay(context.Background(), scopeB, "", 0)
	if err != nil {
		t.Fatalf("replay other: %v", err)
	}
	if !equalSeqs(other, 100) {
		t.Fatalf("other scope replay = %v", envelopeSeqs(other))
	}
}

func TestReplayWindowCanceledContext(t *testing.T) {
	window := NewReplayWindow(2)
	scope := testScope("window")
	window.Append(replayTestEnvelope(scope, 1, "id"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := window.Replay(ctx, scope, "", 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestDedupWindow(t *testing.T) {
	window := NewDedupWindow(2)
	if !window.Accept("a") {
		t.Fatal("first a should be accepted")
	}
	if window.Accept("a") {
		t.Fatal("duplicate a should be rejected")
	}
	if !window.Accept("") || !window.Accept("") {
		t.Fatal("empty key must always be accepted")
	}
	if !window.Accept("b") {
		t.Fatal("b should be accepted")
	}
	if !window.Accept("c") {
		t.Fatal("c should evict a and be accepted")
	}
	if window.Accept("b") {
		t.Fatal("b is still inside the window")
	}
	if !window.Accept("a") {
		t.Fatal("a should be accepted after eviction")
	}
	if window.Accept("c") {
		t.Fatal("c should still be inside the window")
	}
}
