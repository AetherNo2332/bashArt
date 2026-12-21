package capabilityguard

import (
	"encoding/json"
	"testing"

	"bashart/backend/capability/protocol/api"
)

func specJSON(t *testing.T, spec api.CapabilitySpec) string {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal spec: %v", err)
	}
	return string(raw)
}

func num(v float64) *float64 { return &v }

// INV-6: an empty promise imposes no constraint, regardless of actual.
func TestCoversEmptyPromise(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9"}},
	})
	cases := []struct {
		name     string
		actual   string
		promised string
	}{
		{"both empty", "", ""},
		{"empty object promise", actual, "{}"},
		{"empty promise with empty actual", "", "{}"},
		{"null promise", actual, "null"},
		{"empty field promise", actual, `{"ratios":{}}`},
		{"empty map promise", actual, `{"references":{}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !Covers(tc.actual, tc.promised) {
				t.Fatalf("Covers(%q, %q) = false, want true", tc.actual, tc.promised)
			}
		})
	}
}

// Fail-closed: malformed or empty facts never cover a non-empty promise, and
// a malformed promise is rejected without panic.
func TestCoversFailClosed(t *testing.T) {
	promised := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9"}},
	})
	actual := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9", "4:3"}},
	})
	cases := []struct {
		name     string
		actual   string
		promised string
	}{
		{"empty actual", "", promised},
		{"malformed actual", "{not json", promised},
		{"empty object actual", "{}", promised},
		{"null actual", "null", promised},
		{"malformed promise", actual, "{not json"},
		{"truncated promise", actual, `{"ratios":`},
		{"promise as array", actual, `[]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if Covers(tc.actual, tc.promised) {
				t.Fatalf("Covers(%q, %q) = true, want false", tc.actual, tc.promised)
			}
		})
	}
}

// select / multiselect: promised.values must be a subset of actual.values.
func TestCoversValuesSubset(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9", "4:3", "1:1"}},
	})
	subset := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9", "4:3"}},
	})
	outside := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9", "9:16"}},
	})
	missingDimension := specJSON(t, api.CapabilitySpec{
		Resolutions: &api.FieldSpec{Control: "select", Kind: "resolution", Values: []string{"1080p"}},
	})
	emptyActualValues := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{}},
	})

	if !Covers(actual, subset) {
		t.Fatal("promised values subset of actual must be covered")
	}
	if Covers(actual, outside) {
		t.Fatal("promised value outside actual must not be covered")
	}
	if Covers(actual, missingDimension) {
		t.Fatal("actual missing the promised dimension must not cover")
	}
	if Covers(emptyActualValues, subset) {
		t.Fatal("actual with empty values must not cover a valued promise")
	}
}

// number: promised.min >= actual.min and promised.max <= actual.max.
func TestCoversNumericBounds(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Min: num(1), Max: num(10)},
	})
	inside := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Min: num(2), Max: num(8)},
	})
	equal := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Min: num(1), Max: num(10)},
	})
	tooLowMin := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Min: num(0)},
	})
	tooHighMax := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Max: num(11)},
	})
	promisedMin := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Min: num(2), Max: num(5)},
	})
	maxOnly := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Max: num(5)},
	})
	actualNoMin := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Max: num(20)},
	})
	actualNoMax := specJSON(t, api.CapabilitySpec{
		Durations: &api.FieldSpec{Control: "number", Kind: "duration", Min: num(0)},
	})

	for _, tc := range []struct {
		name     string
		actual   string
		promised string
		want     bool
	}{
		{"inside", actual, inside, true},
		{"equal bounds", actual, equal, true},
		{"min below actual", actual, tooLowMin, false},
		{"max above actual", actual, tooHighMax, false},
		{"promised max only", actual, maxOnly, true},
		{"actual missing min", actualNoMin, promisedMin, false},
		{"actual missing max", actualNoMax, tooHighMax, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Covers(tc.actual, tc.promised); got != tc.want {
				t.Fatalf("Covers = %v, want %v", got, tc.want)
			}
		})
	}
}

// control / kind must agree when both sides declare them.
func TestCoversControlKindMismatch(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		Quality: &api.FieldSpec{Control: "select", Kind: "quality", Values: []string{"hd", "4k"}},
	})
	same := specJSON(t, api.CapabilitySpec{
		Quality: &api.FieldSpec{Control: "select", Kind: "quality", Values: []string{"hd"}},
	})
	controlMismatch := specJSON(t, api.CapabilitySpec{
		Quality: &api.FieldSpec{Control: "slider", Kind: "quality"},
	})
	kindMismatch := specJSON(t, api.CapabilitySpec{
		Quality: &api.FieldSpec{Control: "select", Kind: "ratio"},
	})
	promisedOnlyControl := specJSON(t, api.CapabilitySpec{
		Quality: &api.FieldSpec{Control: "select"},
	})

	if !Covers(actual, same) {
		t.Fatal("matching control and kind must cover")
	}
	if Covers(actual, controlMismatch) {
		t.Fatal("control mismatch must not cover")
	}
	if Covers(actual, kindMismatch) {
		t.Fatal("kind mismatch must not cover")
	}
	if !Covers(actual, promisedOnlyControl) {
		t.Fatal("empty promised kind is not compared")
	}
}

// references: recurse per key; a promised key absent in actual fails.
func TestCoversReferencesRecursive(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		References: map[string]*api.FieldSpec{
			"image": {Control: "select", Kind: "reference", Values: []string{"url", "base64"}},
			"audio": {Control: "select", Kind: "reference", Values: []string{"url"}},
		},
	})
	subset := specJSON(t, api.CapabilitySpec{
		References: map[string]*api.FieldSpec{
			"image": {Control: "select", Kind: "reference", Values: []string{"url"}},
		},
	})
	outside := specJSON(t, api.CapabilitySpec{
		References: map[string]*api.FieldSpec{
			"image": {Values: []string{"file"}},
		},
	})
	missingKey := specJSON(t, api.CapabilitySpec{
		References: map[string]*api.FieldSpec{
			"video": {Values: []string{"url"}},
		},
	})
	kindMismatch := specJSON(t, api.CapabilitySpec{
		References: map[string]*api.FieldSpec{
			"image": {Control: "select", Kind: "file"},
		},
	})

	if !Covers(actual, subset) {
		t.Fatal("nested value subset must cover")
	}
	if Covers(actual, outside) {
		t.Fatal("nested value outside actual must not cover")
	}
	if Covers(actual, missingKey) {
		t.Fatal("promised reference key absent in actual must not cover")
	}
	if Covers(actual, kindMismatch) {
		t.Fatal("nested kind mismatch must not cover")
	}
}

// parameters: same recursive rules, including numeric bounds per key.
func TestCoversParametersRecursive(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		Parameters: map[string]*api.FieldSpec{
			"steps": {Control: "number", Kind: "int", Min: num(1), Max: num(100)},
			"seed":  {Control: "number", Kind: "int", Min: num(0), Max: num(999)},
		},
	})
	inside := specJSON(t, api.CapabilitySpec{
		Parameters: map[string]*api.FieldSpec{
			"steps": {Control: "number", Kind: "int", Min: num(5), Max: num(50)},
		},
	})
	belowMin := specJSON(t, api.CapabilitySpec{
		Parameters: map[string]*api.FieldSpec{
			"steps": {Min: num(0)},
		},
	})
	missingKey := specJSON(t, api.CapabilitySpec{
		Parameters: map[string]*api.FieldSpec{
			"cfg": {Min: num(1)},
		},
	})

	if !Covers(actual, inside) {
		t.Fatal("nested bounds inside actual must cover")
	}
	if Covers(actual, belowMin) {
		t.Fatal("nested min below actual must not cover")
	}
	if Covers(actual, missingKey) {
		t.Fatal("promised parameter key absent in actual must not cover")
	}
}

// Extra actual dimensions never hurt: the channel may simply be stronger.
func TestCoversActualStronger(t *testing.T) {
	actual := specJSON(t, api.CapabilitySpec{
		Ratios:      &api.FieldSpec{Values: []string{"16:9", "4:3"}},
		Resolutions: &api.FieldSpec{Values: []string{"720p", "1080p", "4k"}},
		Durations:   &api.FieldSpec{Min: num(1), Max: num(30)},
		Voices:      &api.FieldSpec{Values: []string{"alice"}},
	})
	promised := specJSON(t, api.CapabilitySpec{
		Ratios: &api.FieldSpec{Values: []string{"16:9"}},
	})
	if !Covers(actual, promised) {
		t.Fatal("extra actual dimensions must not block coverage")
	}
}

// The typed helper and the injectable constructor agree with the JSON facade.
func TestCoversSpecAndNew(t *testing.T) {
	actual := api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"16:9", "4:3"}},
	}
	promised := api.CapabilitySpec{
		Ratios: &api.FieldSpec{Control: "select", Kind: "ratio", Values: []string{"4:3"}},
	}
	if !CoversSpec(actual, promised) {
		t.Fatal("CoversSpec must accept a covered promise")
	}
	guard, err := New(Deps{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if guard != (T{}) {
		t.Fatal("New must return a stateless handle")
	}
	if !Covers(specJSON(t, actual), specJSON(t, promised)) {
		t.Fatal("Covers must behave consistently with CoversSpec")
	}
}
