package retrypolicy

import (
	"net/http"
	"testing"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		value string
		want  time.Duration
	}{
		{value: "47", want: 47 * time.Second},
		{value: "0", want: 0},
		{value: "-3", want: 0},
		{value: "abc", want: 0},
		{value: "", want: 0},
		{value: now.Add(30 * time.Second).Format(http.TimeFormat), want: 30 * time.Second},
		{value: now.Add(-time.Second).Format(http.TimeFormat), want: 0},
	}
	for _, tt := range tests {
		if got := ParseRetryAfter(tt.value, now); got != tt.want {
			t.Fatalf("ParseRetryAfter(%q) = %v, want %v", tt.value, got, tt.want)
		}
	}
}
