package internal

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/policysettings/api"
)

func raw(t *testing.T, body string) json.RawMessage {
	t.Helper()
	return json.RawMessage(body)
}

func TestBool(t *testing.T) {
	rows := map[string]json.RawMessage{
		"on":     raw(t, `true`),
		"off":    raw(t, `false`),
		"string": raw(t, `"true"`),
		"number": raw(t, `1`),
		"null":   raw(t, `null`),
		"broken": raw(t, `{`),
	}
	cases := []struct {
		name  string
		key   string
		want  bool
		class error
	}{
		{name: "true", key: "on", want: true},
		{name: "false", key: "off", want: false},
		{name: "missing", key: "absent", class: api.ErrMissingKey},
		{name: "empty key", key: "  ", class: api.ErrMissingKey},
		{name: "json string", key: "string", class: api.ErrInvalidValue},
		{name: "json number", key: "number", class: api.ErrInvalidValue},
		{name: "json null", key: "null", class: api.ErrInvalidValue},
		{name: "broken json", key: "broken", class: api.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Bool(rows, tc.key)
			if tc.class != nil {
				if !errors.Is(err, tc.class) {
					t.Fatalf("err = %v, want %v", err, tc.class)
				}
				if got {
					t.Fatalf("fail-closed violated: got %v with error %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Fatalf("got = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestInt64(t *testing.T) {
	rows := map[string]json.RawMessage{
		"limit":    raw(t, `42`),
		"negative": raw(t, `-7`),
		"zero":     raw(t, `0`),
		"float":    raw(t, `1.5`),
		"string":   raw(t, `"42"`),
		"bool":     raw(t, `true`),
		"null":     raw(t, `null`),
		"overflow": raw(t, `99999999999999999999`),
	}
	cases := []struct {
		name  string
		key   string
		want  int64
		class error
	}{
		{name: "integer", key: "limit", want: 42},
		{name: "negative", key: "negative", want: -7},
		{name: "explicit zero is a value", key: "zero", want: 0},
		{name: "missing", key: "absent", class: api.ErrMissingKey},
		{name: "float", key: "float", class: api.ErrInvalidValue},
		{name: "json string", key: "string", class: api.ErrInvalidValue},
		{name: "json bool", key: "bool", class: api.ErrInvalidValue},
		{name: "json null", key: "null", class: api.ErrInvalidValue},
		{name: "overflow", key: "overflow", class: api.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Int64(rows, tc.key)
			if tc.class != nil {
				if !errors.Is(err, tc.class) {
					t.Fatalf("err = %v, want %v", err, tc.class)
				}
				if got != 0 {
					t.Fatalf("fail-closed violated: got %d with error %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if got != tc.want {
				t.Fatalf("got = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestStrings(t *testing.T) {
	rows := map[string]json.RawMessage{
		"list":    raw(t, `["a.example","b.example"]`),
		"empty":   raw(t, `[]`),
		"string":  raw(t, `"a.example"`),
		"numbers": raw(t, `[1,2]`),
		"null":    raw(t, `null`),
		"object":  raw(t, `{"domains":["a.example"]}`),
	}
	cases := []struct {
		name  string
		key   string
		want  []string
		class error
	}{
		{name: "list", key: "list", want: []string{"a.example", "b.example"}},
		{name: "empty list", key: "empty", want: []string{}},
		{name: "missing", key: "absent", class: api.ErrMissingKey},
		{name: "json string", key: "string", class: api.ErrInvalidValue},
		{name: "numbers", key: "numbers", class: api.ErrInvalidValue},
		{name: "json null", key: "null", class: api.ErrInvalidValue},
		{name: "object", key: "object", class: api.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Strings(rows, tc.key)
			if tc.class != nil {
				if !errors.Is(err, tc.class) {
					t.Fatalf("err = %v, want %v", err, tc.class)
				}
				if got != nil {
					t.Fatalf("fail-closed violated: got %v with error %v", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestStrings_ReturnsACopy(t *testing.T) {
	rows := map[string]json.RawMessage{"list": raw(t, `["a.example"]`)}
	first, err := Strings(rows, "list")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	first[0] = "mutated"
	second, err := Strings(rows, "list")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if second[0] != "a.example" {
		t.Fatalf("typed reader leaked its backing array: %v", second)
	}
}

func TestFreeze(t *testing.T) {
	cases := []struct {
		name  string
		in    map[string]json.RawMessage
		size  int
		class error
	}{
		{name: "nil is an empty snapshot", in: nil, size: 0},
		{name: "trims keys", in: map[string]json.RawMessage{" flag ": raw(t, `true`)}, size: 1},
		{name: "empty key", in: map[string]json.RawMessage{"": raw(t, `true`)}, class: api.ErrInvalidKey},
		{name: "empty value", in: map[string]json.RawMessage{"flag": nil}, class: api.ErrInvalidValue},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Freeze(tc.in)
			if tc.class != nil {
				if !errors.Is(err, tc.class) {
					t.Fatalf("err = %v, want %v", err, tc.class)
				}
				return
			}
			if err != nil {
				t.Fatalf("err = %v", err)
			}
			if len(got) != tc.size {
				t.Fatalf("size = %d, want %d", len(got), tc.size)
			}
		})
	}
}

func TestFreeze_IsolatesTheCallerMap(t *testing.T) {
	input := map[string]json.RawMessage{"flag": raw(t, `true`)}
	frozen, err := Freeze(input)
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	input["flag"] = raw(t, `false`)
	got, err := Bool(frozen, "flag")
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if !got {
		t.Fatal("a mutation of the caller's map changed a frozen snapshot")
	}
}
