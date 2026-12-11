package sessionevent

import (
	"encoding/json"
	"testing"
)

func TestNormalizePayloadKeepsNumberPrecision(t *testing.T) {
	normalized, err := NormalizePayload(json.RawMessage(`{"exact":9007199254740993,"fraction":2.5,"text":"7"}`))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(normalized, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"exact": "9007199254740993", "fraction": "2.5", "text": `"7"`}
	for key, value := range want {
		if string(fields[key]) != value {
			t.Fatalf("%s = %s, want %s", key, fields[key], value)
		}
	}
}

func TestNormalizePayloadNormalizesNestedNumbers(t *testing.T) {
	normalized, err := NormalizePayload(json.RawMessage(`{"items":[1,{"fraction":1.5}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(normalized, &fields); err != nil {
		t.Fatal(err)
	}
	if got := string(fields["items"]); got != `[1,{"fraction":1.5}]` {
		t.Fatalf("items = %s", got)
	}
}

func TestNormalizePayloadNumberKinds(t *testing.T) {
	if got := normalizePayloadValue(json.Number("42")); got != int(42) {
		t.Fatalf("exact integer = %T(%v)", got, got)
	}
	if got, ok := normalizePayloadValue(json.Number("1.5")).(float64); !ok || got != 1.5 {
		t.Fatalf("fraction = %T(%v)", got, got)
	}
	if got := normalizePayloadValue(json.Number("not-a-number")); got != "not-a-number" {
		t.Fatalf("unparseable number = %T(%v)", got, got)
	}
	switch value := normalizePayloadValue(json.Number("9007199254740993")).(type) {
	case int:
		if int64(value) != 9007199254740993 {
			t.Fatalf("large integer = %d", value)
		}
	case int64:
		if value != 9007199254740993 {
			t.Fatalf("large integer = %d", value)
		}
	default:
		t.Fatalf("large integer = %T(%v)", value, value)
	}
}

func TestNormalizePayloadRejectsInvalidJSON(t *testing.T) {
	if _, err := NormalizePayload(json.RawMessage(`{"value":`)); err == nil {
		t.Fatal("expected invalid JSON to fail")
	}
}

func TestDecodePayloadKeepsIntegerKinds(t *testing.T) {
	var payload map[string]any
	if err := DecodePayload(json.RawMessage(`{"exact":42,"large":9007199254740993,"fraction":1.5}`), &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload["exact"]; got != int(42) {
		t.Fatalf("exact = %T(%v)", got, got)
	}
	switch large := payload["large"].(type) {
	case int:
		if int64(large) != 9007199254740993 {
			t.Fatalf("large = %d", large)
		}
	case int64:
		if large != 9007199254740993 {
			t.Fatalf("large = %d", large)
		}
	default:
		t.Fatalf("large = %T(%v)", large, large)
	}
	if got := payload["fraction"]; got != 1.5 {
		t.Fatalf("fraction = %T(%v)", got, got)
	}
}

func TestDecodePayloadRejectsNonObject(t *testing.T) {
	var payload map[string]any
	if err := DecodePayload(json.RawMessage(`[1,2]`), &payload); err == nil {
		t.Fatal("expected array payload to fail")
	}
}
