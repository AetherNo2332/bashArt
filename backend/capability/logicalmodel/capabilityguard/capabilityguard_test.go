package capabilityguard

import (
	"encoding/json"
	"testing"

	generationapi "bashart/backend/capability/generation/api"
)

func specJSON(t *testing.T, spec generationapi.CapabilitySpec) string {
	t.Helper()
	raw, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("marshal spec: %v", err)
	}
	return string(raw)
}

func num(v float64) *float64 { return &v }

func videoSpec() generationapi.CapabilitySpec {
	return generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video", "image_to_video"},
		Inputs:     map[string]generationapi.InputConstraint{"image": {Min: 0, Max: 3}},
		Options: map[string]generationapi.OptionConstraint{
			"videoSeconds": {Min: num(1), Max: num(8), Step: num(1)},
		},
		Resolutions: []generationapi.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}},
	}
}

// INV-6: an empty promise imposes no constraint, regardless of actual.
func TestCoversEmptyPromise(t *testing.T) {
	actual := specJSON(t, videoSpec())
	cases := []struct {
		name     string
		actual   string
		promised string
	}{
		{"both empty", "", ""},
		{"empty object promise", actual, "{}"},
		{"empty promise with empty actual", "", "{}"},
		{"null promise", actual, "null"},
		{"malformed promise", actual, "{not json"},
		{"array promise", actual, `[]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !Covers(tc.actual, tc.promised) {
				t.Fatalf("Covers(%q, %q) = false, want true", tc.actual, tc.promised)
			}
		})
	}
}

// Key fix: empty/malformed channel facts are a wildcard, not "no ability".
func TestCoversEmptyActualWildcard(t *testing.T) {
	promised := specJSON(t, videoSpec())
	cases := []struct {
		name   string
		actual string
	}{
		{"empty actual", ""},
		{"empty object actual", "{}"},
		{"null actual", "null"},
		{"malformed actual", "{not json"},
		{"array actual", `[]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !Covers(tc.actual, promised) {
				t.Fatalf("Covers(%q, promised) = false, want true (empty actual = wildcard)", tc.actual)
			}
		})
	}
}

// capability type mismatch is rejected only when both sides declare one.
func TestCoversCapabilityMismatch(t *testing.T) {
	actual := specJSON(t, generationapi.CapabilitySpec{Version: 1, Capability: "image"})
	promised := specJSON(t, generationapi.CapabilitySpec{Version: 1, Capability: "video"})
	oneSide := specJSON(t, generationapi.CapabilitySpec{Version: 1})

	if Covers(actual, promised) {
		t.Fatal("mismatched capability types must not cover")
	}
	if !Covers(actual, oneSide) {
		t.Fatal("promise without capability is not constrained on capability")
	}
	if !Covers(oneSide, promised) {
		t.Fatal("actual without capability is a wildcard on capability")
	}
}

// operations: every promised operation must be supported; empty actual ops
// are a wildcard.
func TestCoversOperations(t *testing.T) {
	actual := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video", "image_to_video"},
	})
	covered := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video"},
	})
	exceeded := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video", "reference_to_video"},
	})
	wildcardActual := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
	})

	if !Covers(actual, covered) {
		t.Fatal("promised operations supported by actual must cover")
	}
	if Covers(actual, exceeded) {
		t.Fatal("promised operation absent from actual must not cover")
	}
	if !Covers(wildcardActual, exceeded) {
		t.Fatal("empty actual operations are a wildcard and must cover")
	}
}

// inputs: promised [min,max] must fit the channel's same-name constraint.
func TestCoversInputs(t *testing.T) {
	actual := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "image",
		Inputs: map[string]generationapi.InputConstraint{"image": {Min: 0, Max: 4}},
	})
	covered := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "image",
		Inputs: map[string]generationapi.InputConstraint{"image": {Min: 1, Max: 3}},
	})
	tooWide := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "image",
		Inputs: map[string]generationapi.InputConstraint{"image": {Min: 0, Max: 5}},
	})
	missingName := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "image",
		Inputs: map[string]generationapi.InputConstraint{"video": {Min: 0, Max: 1}},
	})
	zeroRange := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "image",
		Inputs: map[string]generationapi.InputConstraint{"video": {Min: 0, Max: 0}},
	})

	if !Covers(actual, covered) {
		t.Fatal("promised input range inside actual must cover")
	}
	if Covers(actual, tooWide) {
		t.Fatal("promised input range exceeding actual must not cover")
	}
	if Covers(actual, missingName) {
		t.Fatal("missing channel input (treated {0,0}) must not cover a non-zero promise")
	}
	if !Covers(actual, zeroRange) {
		t.Fatal("promised input {0,0} is covered by missing channel constraint {0,0}")
	}
}

// options: promised values/range must be covered by the channel option.
func TestCoversOptions(t *testing.T) {
	actual := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Options: map[string]generationapi.OptionConstraint{
			"quality":      {Values: []any{"hd", "4k"}},
			"videoSeconds": {Min: num(1), Max: num(10)},
		},
	})
	coveredValues := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Options: map[string]generationapi.OptionConstraint{
			"quality": {Values: []any{"hd"}},
		},
	})
	exceededValues := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Options: map[string]generationapi.OptionConstraint{
			"quality": {Values: []any{"hd", "8k"}},
		},
	})
	coveredRange := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Options: map[string]generationapi.OptionConstraint{
			"videoSeconds": {Min: num(2), Max: num(8)},
		},
	})
	exceededRange := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Options: map[string]generationapi.OptionConstraint{
			"videoSeconds": {Min: num(0), Max: num(8)},
		},
	})
	missingOption := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Options: map[string]generationapi.OptionConstraint{
			"unknown": {Values: []any{"x"}},
		},
	})

	if !Covers(actual, coveredValues) {
		t.Fatal("promised option values inside actual must cover")
	}
	if Covers(actual, exceededValues) {
		t.Fatal("promised option value absent from actual must not cover")
	}
	if !Covers(actual, coveredRange) {
		t.Fatal("promised option range inside actual must cover")
	}
	if Covers(actual, exceededRange) {
		t.Fatal("promised option range exceeding actual must not cover")
	}
	if Covers(actual, missingOption) {
		t.Fatal("missing channel option must not cover a non-empty promise")
	}
}

// resolutions: preset existence/equality by name/width/height only.
func TestCoversResolutions(t *testing.T) {
	actual := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Resolutions: []generationapi.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}},
	})
	covered := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Resolutions: []generationapi.ResolutionPreset{{Name: "1080p", Width: 1920, Height: 1080}},
	})
	mismatch := specJSON(t, generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Resolutions: []generationapi.ResolutionPreset{{Name: "720p", Width: 1280, Height: 720}},
	})

	if !Covers(actual, covered) {
		t.Fatal("matching resolution preset must cover")
	}
	if Covers(actual, mismatch) {
		t.Fatal("absent resolution preset must not cover")
	}
}

// The typed helper agrees with the JSON facade, and New returns a handle.
func TestCoversSpecAndNew(t *testing.T) {
	actual := generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video", "image_to_video"},
	}
	promised := generationapi.CapabilitySpec{
		Version: 1, Capability: "video",
		Operations: []string{"text_to_video"},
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
