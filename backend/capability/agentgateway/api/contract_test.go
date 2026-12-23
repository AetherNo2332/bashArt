package api

import (
	"strconv"
	"testing"
	"time"
)

var expiryTestNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func TestApprovalExpiry_AcceptsRFC3339AndUnixSeconds(t *testing.T) {
	var fromString ApprovalExpiry
	if err := fromString.UnmarshalJSON([]byte(`"2026-12-17T12:10:00.5Z"`)); err != nil || !fromString.Valid {
		t.Fatalf("RFC3339 string: valid=%v err=%v", fromString.Valid, err)
	}
	if !fromString.Time.Equal(expiryTestNow.Add(10*time.Minute + 500*time.Millisecond)) {
		t.Fatalf("parsed time = %s", fromString.Time)
	}
	var fromNumber ApprovalExpiry
	if err := fromNumber.UnmarshalJSON([]byte(strconv.FormatInt(expiryTestNow.Unix(), 10))); err != nil || !fromNumber.Valid {
		t.Fatalf("unix seconds: valid=%v err=%v", fromNumber.Valid, err)
	}
	if fromNumber.Time.Unix() != expiryTestNow.Unix() {
		t.Fatalf("unix parse = %d, want %d", fromNumber.Time.Unix(), expiryTestNow.Unix())
	}
	var fromMillis ApprovalExpiry
	if err := fromMillis.UnmarshalJSON([]byte(strconv.FormatInt(expiryTestNow.UnixMilli(), 10))); err != nil || !fromMillis.Valid {
		t.Fatalf("unix milliseconds: valid=%v err=%v", fromMillis.Valid, err)
	}
	if !fromMillis.Time.Equal(expiryTestNow) {
		t.Fatalf("unix millis parse = %s, want %s", fromMillis.Time, expiryTestNow)
	}
	for _, raw := range []string{`null`, `""`, `0`, `-1`, `"not-a-time"`, `{}`} {
		var parsed ApprovalExpiry
		if err := parsed.UnmarshalJSON([]byte(raw)); err == nil && parsed.Valid {
			t.Errorf("%s parsed as a valid approval time", raw)
		}
	}
}
