package internal

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidPassword_BoundaryIsUTF8Bytes(t *testing.T) {
	// 24 CJK characters = 72 UTF-8 bytes (3 bytes each): exactly at the limit.
	atLimit := strings.Repeat("\u5bc6", 24)
	if len(atLimit) != 72 || utf8.RuneCountInString(atLimit) != 24 {
		t.Fatalf("sample is %d bytes / %d runes", len(atLimit), utf8.RuneCountInString(atLimit))
	}
	// 23 CJK characters (69 bytes) + 4 ASCII = 73 bytes: one byte over.
	overLimit := strings.Repeat("\u5bc6", 23) + "abcd"
	if len(overLimit) != 73 || utf8.RuneCountInString(overLimit) != 27 {
		t.Fatalf("over-limit sample is %d bytes / %d runes", len(overLimit), utf8.RuneCountInString(overLimit))
	}

	cases := []struct {
		name string
		pw   string
		ok   bool
	}{
		{"seven_ascii_runes_rejected", "abcdefg", false},
		{"eight_ascii_runes_accepted", "abcdefgh", true},
		{"seventy_two_bytes_accepted", atLimit, true},
		{"seventy_two_ascii_accepted", strings.Repeat("a", 72), true},
		{"seventy_three_bytes_rejected", overLimit, false},
		{"seventy_three_ascii_rejected", strings.Repeat("a", 73), false},
		{"empty_rejected", "", false},
		{"eight_spaces_accepted", "        ", true},
	}
	for _, tc := range cases {
		if got := ValidPassword(tc.pw); got != tc.ok {
			t.Fatalf("%s: ValidPassword(%d bytes, %d runes) = %v, want %v",
				tc.name, len(tc.pw), utf8.RuneCountInString(tc.pw), got, tc.ok)
		}
	}
}

func TestValidUsername_Shape(t *testing.T) {
	cases := []struct {
		name string
		user string
		ok   bool
	}{
		{"min_length", "abc", true},
		{"max_length", strings.Repeat("a", 32), true},
		{"too_short", "ab", false},
		{"too_long", strings.Repeat("a", 33), false},
		{"allowed_symbols", "a_b-c", true},
		{"space_rejected", "ab c", false},
		{"dot_rejected", "ab.c", false},
		{"at_rejected", "ab@c", false},
		{"cjk_rejected", "\u5bc6\u5bc6\u5bc6", false},
		{"empty_rejected", "", false},
	}
	for _, tc := range cases {
		if got := ValidUsername(tc.user); got != tc.ok {
			t.Fatalf("%s: ValidUsername(%q) = %v, want %v", tc.name, tc.user, got, tc.ok)
		}
	}
}
