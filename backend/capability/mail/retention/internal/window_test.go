package internal

import (
	"testing"
	"time"
)

func TestWindow_Table(t *testing.T) {
	if Window != 90*24*time.Hour {
		t.Fatalf("window = %s", Window)
	}
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{"utc_cutoff", now, newDate(2026, 9, 15, 12, 0, 0)},
		{"offset_normalised", now.In(time.FixedZone("UTC+8", 8*3600)), newDate(2026, 9, 15, 12, 0, 0)},
	}
	for _, tc := range cases {
		if got := Cutoff(tc.now); !got.Equal(tc.want) {
			t.Fatalf("%s: Cutoff = %s, want %s", tc.name, got, tc.want)
		}
	}
	if LeaseKey != "bashart:mail:retention:sweep" || LeaseTTL != 5*time.Minute {
		t.Fatalf("lease = %q / %s", LeaseKey, LeaseTTL)
	}
}

func newDate(year int, month time.Month, day, hour, minute, second int) time.Time {
	return time.Date(year, month, day, hour, minute, second, 0, time.UTC)
}