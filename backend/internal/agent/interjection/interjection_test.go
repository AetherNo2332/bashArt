package interjection

import (
	"errors"
	"strings"
	"testing"
)

func TestInterjectionValidateTextFailClosed(t *testing.T) {
	if text, err := ValidateText("  方向不对  "); err != nil || text != "方向不对" {
		t.Fatalf("valid text = %q, %v", text, err)
	}
	for _, input := range []string{"   ", "\x00", string([]byte{0xff, 0xfe})} {
		if _, err := ValidateText(input); err == nil {
			t.Fatalf("invalid text %q accepted", input)
		}
	}
	if _, err := ValidateText(strings.Repeat("长", MaxRunes+1)); !errors.Is(err, ErrTextTooLong) {
		t.Fatalf("long text = %v", err)
	}
	if err := ValidateID(""); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("empty id = %v", err)
	}
	if err := ValidateID(strings.Repeat("x", 161)); !errors.Is(err, ErrInvalidID) {
		t.Fatalf("long id = %v", err)
	}
}

func TestInterjectionAcceptingTerminalStates(t *testing.T) {
	for _, status := range []string{"running", "queued", "waiting_approval"} {
		if !Accepting(status) {
			t.Fatalf("status %q should accept", status)
		}
	}
	for _, status := range []string{"completed", "failed", "rejected", "cancelled", ""} {
		if Accepting(status) {
			t.Fatalf("status %q should reject", status)
		}
	}
}

func TestInterjectionSeenAndBoundedMemory(t *testing.T) {
	pending := []Item{{ID: "a"}}
	recent := []string{"b"}
	if !Seen(pending, recent, "a") || !Seen(pending, recent, "b") || Seen(pending, recent, "c") {
		t.Fatal("seen check mismatch")
	}
	for index := 0; index < IDMemory+5; index++ {
		recent = Remember(recent, string(rune('a'+index)))
	}
	if len(recent) != IDMemory {
		t.Fatalf("recent length = %d", len(recent))
	}
	if Seen(nil, recent, "b") {
		t.Fatal("oldest id was not evicted")
	}
}

func TestInterjectionContentAndSource(t *testing.T) {
	if got := Content(Item{Text: "改一下"}, false); got != "【用户插话】改一下" {
		t.Fatalf("user content = %q", got)
	}
	if got := Content(Item{Text: "权限已变更"}, true); got != "权限已变更" {
		t.Fatalf("notice content = %q", got)
	}
	if Source(Item{Source: "permission"}, "permission", "generation") != SourcePermission {
		t.Fatal("permission source mismatch")
	}
	if Source(Item{}, "permission", "generation") != SourceUser {
		t.Fatal("user source mismatch")
	}
}
