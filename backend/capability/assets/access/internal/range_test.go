package internal

import "testing"

func TestParseRange(t *testing.T) {
	const total = 100
	cases := []struct {
		header     string
		wantStart  int64
		wantLength int64
		ok         bool
	}{
		{"bytes=10-19", 10, 10, true},
		{"bytes=10-", 10, 0, true}, // length 0 means to EOF
		{"bytes=-20", 80, 20, true},
		{"bytes=0-99", 0, 100, true},
		{"bytes=50-200", 50, 50, true}, // clamped to EOF
		{"bytes=-200", 0, 100, true},
		{"bytes=100-", 0, 0, false},  // start past EOF
		{"bytes=30-10", 0, 0, false}, // end before start
		{"bytes=abc-", 0, 0, false},
		{"", 0, 0, false},
	}
	for _, tc := range cases {
		start, length, ok := ParseRange(tc.header, total)
		if ok != tc.ok {
			t.Errorf("ParseRange(%q) ok = %v, want %v", tc.header, ok, tc.ok)
			continue
		}
		if ok && (start != tc.wantStart || length != tc.wantLength) {
			t.Errorf("ParseRange(%q) = %d/%d, want %d/%d", tc.header, start, length, tc.wantStart, tc.wantLength)
		}
	}
}
