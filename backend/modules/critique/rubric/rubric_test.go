package rubric

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/modules/critique/api"
)

func TestDefaultValidatesAndSelectsDimensions(t *testing.T) {
	rv := Default()
	r, err := ParseVersion(rv)
	if err != nil {
		t.Fatalf("default rubric invalid: %v", err)
	}
	if r.Version != api.DefaultRubricVersion {
		t.Fatalf("version = %q", r.Version)
	}
	dims, err := ForScene(r, "portrait")
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(dims))
	for _, d := range dims {
		got = append(got, d.ID)
	}
	want := "composition,lighting,color,subject,integrity"
	if strings.Join(got, ",") != want {
		t.Fatalf("portrait dimensions = %v, want %s", got, want)
	}
	if _, err := ForScene(r, "no-such-scene"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown scene = %v", err)
	}
}

func TestValidateRejectsBrokenRubric(t *testing.T) {
	if err := Validate(api.Rubric{}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty rubric = %v", err)
	}
	r, _ := ParseVersion(Default())
	r.Scenes[0].Dimensions = append(r.Scenes[0].Dimensions, "ghost")
	if err := Validate(r); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown dimension = %v", err)
	}
	r, _ = ParseVersion(Default())
	r.Dimensions = append(r.Dimensions, r.Dimensions[0])
	if err := Validate(r); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate dimension = %v", err)
	}
	r, _ = ParseVersion(Default())
	r.Format = "other/v9"
	if err := Validate(r); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad format = %v", err)
	}
}

func TestParseStrictAndEnvelopeVersion(t *testing.T) {
	r, _ := ParseVersion(Default())
	body, _ := json.Marshal(r)
	var asMap map[string]any
	if err := json.Unmarshal(body, &asMap); err != nil {
		t.Fatal(err)
	}
	asMap["extra"] = true
	bad, _ := json.Marshal(asMap)
	if _, err := Parse(bad); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown field = %v", err)
	}
	envelope := Default()
	envelope.Version = "another-version"
	if _, err := ParseVersion(envelope); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("envelope mismatch = %v", err)
	}
}
