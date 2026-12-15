package query

import (
	"strings"
	"testing"
	"time"
)

func TestRebind_TableDriven(t *testing.T) {
	cases := []struct {
		dialect string
		in      string
		want    string
	}{
		{dialect: "postgres", in: "SELECT 1 WHERE a = ? AND b = ?", want: "SELECT 1 WHERE a = $1 AND b = $2"},
		{dialect: "sqlite", in: "SELECT 1 WHERE a = ?", want: "SELECT 1 WHERE a = ?"},
		{dialect: "", in: "SELECT 1 WHERE a = ?", want: "SELECT 1 WHERE a = ?"},
		{dialect: "postgres", in: "SELECT 1", want: "SELECT 1"},
	}
	for _, tc := range cases {
		if got := Rebind(tc.in, tc.dialect); got != tc.want {
			t.Fatalf("Rebind(%q,%q) = %q, want %q", tc.in, tc.dialect, got, tc.want)
		}
	}
}

func TestTimestamp_RoundTripsAndSorts(t *testing.T) {
	at := time.Date(2026, 12, 14, 9, 0, 0, 123456789, time.FixedZone("CST", 8*3600))
	raw := Timestamp(at)
	got, err := ParseTimestamp(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !got.Equal(at) {
		t.Fatalf("round trip = %v, want %v", got, at)
	}
	if strings.Contains(raw, "+08:00") {
		t.Fatalf("timestamp not UTC: %q", raw)
	}
	earlier := Timestamp(at.Add(-time.Second))
	if !(earlier < raw) {
		t.Fatalf("timestamps are not lexicographically ordered: %q %q", earlier, raw)
	}
	if zero, err := ParseTimestamp(""); err != nil || !zero.IsZero() {
		t.Fatalf("empty timestamp = %v, %v", zero, err)
	}
	if _, err := ParseTimestamp("not-a-time"); err == nil {
		t.Fatal("garbage timestamp accepted")
	}
}

func TestPartsJSON_RoundTripsBothShapes(t *testing.T) {
	sizes := map[int32]int64{0: 4 << 20, 1: 8 << 20, 2: 4 << 20}
	doc, err := PartsJSON([]int32{2, 0, 1}, sizes, 16<<20)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if !strings.Contains(doc, `"sizes"`) {
		t.Fatalf("encoded document has no per-part sizes: %s", doc)
	}
	parts, decodedSizes, received, err := DecodeParts(doc)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(parts) != 3 || received != 16<<20 || len(decodedSizes) != 3 || decodedSizes[1] != 8<<20 || decodedSizes[0] != 4<<20 {
		t.Fatalf("decoded = %v %v %d", parts, decodedSizes, received)
	}
	// The column default is a bare array.
	parts, decodedSizes, received, err = DecodeParts("[]")
	if err != nil || len(parts) != 0 || len(decodedSizes) != 0 || received != 0 {
		t.Fatalf("empty array = %v %v %d %v", parts, decodedSizes, received, err)
	}
	parts, _, _, err = DecodeParts("[0,1]")
	if err != nil || len(parts) != 2 {
		t.Fatalf("index array = %v %v", parts, err)
	}
	if _, _, _, err := DecodeParts("{bad"); err == nil {
		t.Fatal("garbage parts accepted")
	}
	// An object written before per-part sizes existed still decodes; its sizes
	// are simply unknown.
	parts, decodedSizes, received, err = DecodeParts(`{"parts":[0],"received":10}`)
	if err != nil || len(parts) != 1 || len(decodedSizes) != 0 || received != 10 {
		t.Fatalf("legacy document = %v %v %d %v", parts, decodedSizes, received, err)
	}
	if nilDoc, err := PartsJSON(nil, nil, 0); err != nil || !strings.Contains(nilDoc, `"parts":[]`) || strings.Contains(nilDoc, `"sizes"`) {
		t.Fatalf("nil parts = %q %v", nilDoc, err)
	}
}
