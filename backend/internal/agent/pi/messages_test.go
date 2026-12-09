package pi

import (
	"math"
	"testing"

	"yingce/backend/internal/model"
)

func TestMessagesPreservesPiTranscriptOrder(t *testing.T) {
	transcript := []model.CloudAgentMessageRecord{
		{Kind: "legacy", MessageJSON: `{"role":"user","content":"legacy"}`},
		{Kind: "pi", MessageJSON: `{"role":"user","content":"first"}`},
		{Kind: "canonical", MessageJSON: `{"role":"assistant","text":"other"}`},
		{Kind: "pi", MessageJSON: `{"role":"assistant","text":"second"}`},
	}
	got := Messages(transcript)
	if len(got) != 2 || string(got[0]) != transcript[1].MessageJSON || string(got[1]) != transcript[3].MessageJSON {
		t.Fatalf("Messages() = %s", got)
	}
	if empty := Messages(nil); empty == nil || len(empty) != 0 {
		t.Fatalf("an empty transcript must serialize as an empty array: %v", empty)
	}
}

func TestMessageTaskID(t *testing.T) {
	if got := MessageTaskID(MessageCheckpoint{TaskID: "task"}, "run"); got != "task" {
		t.Fatalf("bound message ID = %q", got)
	}
	if got := MessageTaskID(MessageCheckpoint{}, "run"); got != "run" {
		t.Fatalf("unbound message ID = %q", got)
	}
}

func TestGenerationAllowance(t *testing.T) {
	cases := []struct{ limit, used, want int }{
		{0, 7, math.MaxInt32},
		{-1, 7, math.MaxInt32},
		{5, 2, 3},
		{5, 5, 0},
		{5, 8, 0},
	}
	for _, tc := range cases {
		if got := GenerationAllowance(tc.limit, tc.used); got != tc.want {
			t.Fatalf("GenerationAllowance(%d, %d) = %d, want %d", tc.limit, tc.used, got, tc.want)
		}
	}
}
