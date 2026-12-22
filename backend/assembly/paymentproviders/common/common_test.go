package common

import (
	"errors"
	"testing"

	"bashart/backend/capability/payment/api"
)

func TestFormatAndParseYuanToFen(t *testing.T) {
	cases := []struct {
		fen  int64
		yuan string
	}{
		{0, "0.00"}, {1, "0.01"}, {10, "0.10"}, {99, "0.99"},
		{100, "1.00"}, {12345, "123.45"}, {999999999999, "9999999999.99"},
	}
	for _, tc := range cases {
		if got := FormatFen(tc.fen); got != tc.yuan {
			t.Fatalf("FormatFen(%d) = %q, want %q", tc.fen, got, tc.yuan)
		}
		parsed, err := ParseYuanToFen(tc.yuan)
		if err != nil || parsed != tc.fen {
			t.Fatalf("ParseYuanToFen(%q) = %d, %v; want %d", tc.yuan, parsed, err, tc.fen)
		}
	}
	for _, bad := range []string{"", "-1.00", "1.234", "1.2.3", "abc", "+1.00", "92233720368547758.08"} {
		if _, err := ParseYuanToFen(bad); err == nil {
			t.Fatalf("expected ParseYuanToFen(%q) to fail", bad)
		}
	}
}

func TestCanonicalSortedAndConstantTimeEquals(t *testing.T) {
	got := CanonicalSorted(map[string]string{
		"b": "2", "a": "1&x=3", "sign": "ignore", "sign_type": "MD5", "empty": "",
	}, "sign", "sign_type")
	if got != "a=1&x=3&b=2" {
		t.Fatalf("canonical = %q", got)
	}
	if !ConstantTimeEquals("abc", "abc") {
		t.Fatal("equal signatures must match")
	}
	for _, pair := range [][2]string{{"", ""}, {"abc", ""}, {"abc", "abd"}, {"abc", "ABCD"}} {
		if ConstantTimeEquals(pair[0], pair[1]) {
			t.Fatalf("ConstantTimeEquals(%q, %q) must be false", pair[0], pair[1])
		}
	}
}

func TestParseUniqueBodyValues(t *testing.T) {
	if _, err := ParseUniqueBodyValues([]byte("a=1&a=2")); err == nil {
		t.Fatal("duplicate form key must be rejected")
	}
	values, err := ParseUniqueBodyValues([]byte(`{"pid":"1","money":12.30,"n":0}`))
	if err != nil || values["pid"] != "1" || values["money"] != "12.30" || values["n"] != "0" {
		t.Fatalf("ParseUniqueBodyValues = %v, %v", values, err)
	}
}

func TestErrorClassification(t *testing.T) {
	if !errors.Is(SignatureInvalid("bad"), api.ErrSignatureInvalid) {
		t.Fatal("bad signature must wrap api.ErrSignatureInvalid")
	}
	err := Unsupported("no bill")
	if !errors.Is(err, api.ErrGatewayUnavailable) || !errors.Is(err, ErrUnsupported) {
		t.Fatal("unsupported operation must wrap both sentinels")
	}
	if !errors.Is(GatewayUnavailable("down", errors.New("boom")), api.ErrGatewayUnavailable) {
		t.Fatal("gateway failure must wrap api.ErrGatewayUnavailable")
	}
}
