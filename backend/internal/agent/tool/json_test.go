package tool

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestDecodeJSONObjectPreservesStrictArgumentBoundary(t *testing.T) {
	for _, raw := range []string{"", "null", "[]", `"{}"`, "{} {}"} {
		var target struct{}
		if err := DecodeJSONObject(raw, &target); !errors.Is(err, ErrJSONSingleObject) {
			t.Fatalf("%q must fail as a single-object violation: %v", raw, err)
		}
	}
	for _, raw := range []string{`{"extra":1}`, `{"offset":"1"}`, `{"offset":`, `{} []`} {
		var target struct {
			Offset int `json:"offset"`
		}
		if err := DecodeJSONObject(raw, &target); err == nil {
			t.Fatalf("ambiguous or mismatched arguments accepted: %q", raw)
		}
	}
	var target struct {
		Offset int `json:"offset"`
	}
	if err := DecodeJSONObject(" \n{\"offset\":2}\t", &target); err != nil || target.Offset != 2 {
		t.Fatalf("valid typed object changed: %+v, %v", target, err)
	}
	fields := map[string]json.RawMessage{}
	if err := DecodeJSONObject(`{"value":{"nested":true}}`, &fields); err != nil || string(fields["value"]) != `{"nested":true}` {
		t.Fatalf("raw field decoding changed: %#v, %v", fields, err)
	}
}
