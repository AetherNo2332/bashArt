package eventsync

import (
	"errors"
	"testing"

	"yingce/backend/internal/eventbus"
)

func TestErrReplayGapSharesEventbusSignal(t *testing.T) {
	if ErrReplayGap != eventbus.ErrReplayGap {
		t.Fatal("ErrReplayGap must alias eventbus.ErrReplayGap")
	}
	if !errors.Is(eventbus.ErrReplayGap, ErrReplayGap) {
		t.Fatal("errors.Is must recognize the shared replay gap signal")
	}
}

func TestCatchUpStateValuesMatchExistingEnum(t *testing.T) {
	// 与 commands/events_public.go 的 CanvasEventCatchUp* 字符串逐字对齐。
	values := map[CatchUpState]string{
		CatchUpContiguous:     "contiguous",
		CatchUpEpochMismatch:  "epochMismatch",
		CatchUpMissingOrStale: "missingOrStale",
		CatchUpResetRequired:  "resetRequired",
	}
	for state, want := range values {
		if string(state) != want {
			t.Fatalf("catch-up state = %q, want %q", state, want)
		}
	}
}

func TestScopeKeyFor(t *testing.T) {
	first := ScopeKeyFor("user", "canvas", "doc-1", "epoch-a")
	again := ScopeKeyFor("user", "canvas", "doc-1", "epoch-a")
	if first != again {
		t.Fatalf("scope key is not stable: %q vs %q", first, again)
	}
	if first == ScopeKeyFor("user", "canvas", "doc-2", "epoch-a") {
		t.Fatal("different subjects must not collide")
	}
	if first == ScopeKeyFor("user", "canvas", "doc-1", "epoch-b") {
		t.Fatal("different epochs must not collide")
	}
}

func TestHasGap(t *testing.T) {
	tests := []struct {
		name      string
		cursor    Cursor
		watermark Watermark
		want      bool
	}{
		{name: "contiguous at earliest minus one", cursor: "9", watermark: Watermark{EarliestSeq: 10}, want: false},
		{name: "gap below earliest", cursor: "8", watermark: Watermark{EarliestSeq: 10}, want: true},
		{name: "head ahead of missing rows", cursor: "8", watermark: Watermark{EarliestSeq: 10, HeadSeq: 20}, want: true},
		{name: "unknown lower bound is not a gap", cursor: "1", watermark: Watermark{HeadSeq: 20}, want: false},
		{name: "explicit adapter gap", cursor: "20", watermark: Watermark{HeadSeq: 20, Gap: true}, want: true},
		{name: "invalid cursor collapses to start", cursor: "bad", watermark: Watermark{EarliestSeq: 2}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := HasGap(test.cursor, test.watermark); got != test.want {
				t.Fatalf("HasGap(%q, %+v) = %v, want %v", test.cursor, test.watermark, got, test.want)
			}
		})
	}
}

func TestClassifyCatchUp(t *testing.T) {
	tests := []struct {
		name      string
		epoch     string
		cursor    Cursor
		watermark Watermark
		want      CatchUpState
	}{
		{
			name:      "contiguous",
			epoch:     "epoch-a",
			cursor:    "9",
			watermark: Watermark{Epoch: "epoch-a", HeadSeq: 12, EarliestSeq: 9},
			want:      CatchUpContiguous,
		},
		{
			name:      "epoch mismatch is equality only",
			epoch:     "epoch-b",
			cursor:    "9",
			watermark: Watermark{Epoch: "epoch-a", HeadSeq: 12, EarliestSeq: 9},
			want:      CatchUpEpochMismatch,
		},
		{
			name:      "empty epoch skips comparison",
			cursor:    "9",
			watermark: Watermark{Epoch: "epoch-a", HeadSeq: 12, EarliestSeq: 9},
			want:      CatchUpContiguous,
		},
		{
			name:      "gap means reset",
			epoch:     "epoch-a",
			cursor:    "7",
			watermark: Watermark{Epoch: "epoch-a", HeadSeq: 12, EarliestSeq: 9},
			want:      CatchUpMissingOrStale,
		},
		{
			name:      "adapter gap means reset even at head",
			epoch:     "epoch-a",
			cursor:    "12",
			watermark: Watermark{Epoch: "epoch-a", HeadSeq: 12, EarliestSeq: 9, Gap: true},
			want:      CatchUpMissingOrStale,
		},
		{
			name:      "epoch mismatch wins over gap",
			epoch:     "epoch-b",
			cursor:    "7",
			watermark: Watermark{Epoch: "epoch-a", HeadSeq: 12, EarliestSeq: 9, Gap: true},
			want:      CatchUpEpochMismatch,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ClassifyCatchUp(test.epoch, test.cursor, test.watermark); got != test.want {
				t.Fatalf("ClassifyCatchUp = %q, want %q", got, test.want)
			}
		})
	}
}

// ClaimedSeq 是消费端自称位点（ReadAfter 回填请求 cursor），不是服务端 ack：
// 改变它不得影响 gap / 追平 / 分类，否则调用方会把"自称"读成"已确认"。
func TestClaimedSeqDoesNotAffectCatchUp(t *testing.T) {
	base := Watermark{Epoch: "e1", HeadSeq: 12, EarliestSeq: 9}
	for _, claimed := range []int64{0, 5, 12, 99} {
		watermark := base
		watermark.ClaimedSeq = claimed
		if HasGap("9", watermark) {
			t.Fatalf("claimed=%d must not create a gap", claimed)
		}
		if !CaughtUp("e1", "12", watermark) {
			t.Fatalf("claimed=%d must not decide caught-up", claimed)
		}
		if got := ClassifyCatchUp("e1", "9", watermark); got != CatchUpContiguous {
			t.Fatalf("claimed=%d classify = %q, want contiguous", claimed, got)
		}
		if got := ClassifyCatchUp("e1", "7", watermark); got != CatchUpMissingOrStale {
			t.Fatalf("claimed=%d classify = %q, want missingOrStale", claimed, got)
		}
		if CaughtUp("e1", "11", watermark) {
			t.Fatalf("claimed=%d must not cover a real head gap", claimed)
		}
	}
}

func TestCaughtUpCoversWatermark(t *testing.T) {
	tests := []struct {
		name      string
		epoch     string
		cursor    Cursor
		watermark Watermark
		want      bool
	}{
		{name: "at head", epoch: "e1", cursor: "12", watermark: Watermark{Epoch: "e1", HeadSeq: 12}, want: true},
		{name: "past head", epoch: "e1", cursor: "13", watermark: Watermark{Epoch: "e1", HeadSeq: 12}, want: true},
		{name: "behind head", epoch: "e1", cursor: "11", watermark: Watermark{Epoch: "e1", HeadSeq: 12}, want: false},
		{name: "empty chain", cursor: "0", watermark: Watermark{}, want: true},
		{name: "epoch mismatch never caught up", epoch: "e2", cursor: "20", watermark: Watermark{Epoch: "e1", HeadSeq: 12}, want: false},
		{name: "gap never caught up", epoch: "e1", cursor: "7", watermark: Watermark{Epoch: "e1", HeadSeq: 12, EarliestSeq: 9}, want: false},
		{name: "explicit gap never caught up", epoch: "e1", cursor: "12", watermark: Watermark{Epoch: "e1", HeadSeq: 12, Gap: true}, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CaughtUp(test.epoch, test.cursor, test.watermark); got != test.want {
				t.Fatalf("CaughtUp(%q, %q, %+v) = %v, want %v", test.epoch, test.cursor, test.watermark, got, test.want)
			}
		})
	}
}
