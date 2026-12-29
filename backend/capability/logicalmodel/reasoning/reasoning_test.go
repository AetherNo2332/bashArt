package reasoning

import (
	"errors"
	"reflect"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

func TestParse_AbsentBlockIsNotDeclared(t *testing.T) {
	for _, raw := range []string{`{}`, `{"capability":"text","operations":["text"]}`, `{"reasoning":null}`} {
		got, present, err := Parse(raw)
		if err != nil {
			t.Fatalf("Parse(%s): %v", raw, err)
		}
		if present || got.Supported || len(got.Levels) != 0 {
			t.Fatalf("Parse(%s) = %+v present=%v, want absent", raw, got, present)
		}
	}
}

func TestParse_ValidBlock(t *testing.T) {
	got, present, err := Parse(`{"capability":"text","reasoning":{"supported":true,"levels":["low","medium","high"],"default":"medium"}}`)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !present || !got.Supported || got.Default != "medium" {
		t.Fatalf("Parse = %+v present=%v", got, present)
	}
	if !reflect.DeepEqual(got.Levels, []string{"low", "medium", "high"}) {
		t.Fatalf("levels = %v", got.Levels)
	}
	if got := AllowedLevels(got); !reflect.DeepEqual(got, []string{"off", "low", "medium", "high"}) {
		t.Fatalf("AllowedLevels = %v", got)
	}
}

func TestParse_RejectsInvalidBlocks(t *testing.T) {
	cases := map[string]string{
		"unknown field":          `{"reasoning":{"supported":true,"levels":["low"],"map":{"low":"low"}}}`,
		"unsupported with level": `{"reasoning":{"supported":false,"levels":["low"]}}`,
		"unsupported default":    `{"reasoning":{"supported":false,"default":"low"}}`,
		"supported no levels":    `{"reasoning":{"supported":true}}`,
		"off in levels":          `{"reasoning":{"supported":true,"levels":["off","low"]}}`,
		"not pi vocabulary":      `{"reasoning":{"supported":true,"levels":["balanced"]}}`,
		"duplicate level":        `{"reasoning":{"supported":true,"levels":["low","low"]}}`,
		"default not allowed":    `{"reasoning":{"supported":true,"levels":["low"],"default":"high"}}`,
		"wrong type":             `{"reasoning":{"supported":"yes","levels":["low"]}}`,
	}
	for name, raw := range cases {
		if _, _, err := Parse(raw); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestResolve_ExplicitLevelsAndDefaults(t *testing.T) {
	capability := api.ReasoningCapability{Supported: true, Levels: []string{"low", "high"}, Default: "low"}
	cases := []struct {
		requested string
		want      string
		wantErr   bool
	}{
		{"", "low", false},
		{"off", "off", false},
		{"low", "low", false},
		{"high", "high", false},
		{"medium", "", true},
		{"balanced", "", true},
	}
	for _, tc := range cases {
		got, err := Resolve(capability, tc.requested)
		if (err != nil) != tc.wantErr {
			t.Fatalf("Resolve(%q) err=%v wantErr=%v", tc.requested, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("Resolve(%q) = %q, want %q", tc.requested, got, tc.want)
		}
		if tc.wantErr && !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("Resolve(%q) err = %v, want ErrInvalid", tc.requested, err)
		}
	}
}
