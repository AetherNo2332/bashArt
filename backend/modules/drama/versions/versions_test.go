package versions

import (
	"errors"
	"testing"

	"bashart/backend/modules/drama/api"
)

func TestImpactOfEarliestAffectedStage(t *testing.T) {
	cases := []struct {
		change string
		stage  string
		scoped bool
	}{
		{ChangeScript, api.StageScript, false},
		{ChangeParagraphScript, api.StageScript, false},
		{ChangeCharacter, api.StageScript, false},
		{ChangeStyling, api.StagePrompt, false},
		{ChangeStoryboard, api.StagePrompt, false},
		{ChangePrompt, api.StagePrompt, true},
		{ChangeReference, api.StagePrompt, true},
	}
	for _, tc := range cases {
		got, err := ImpactOf(tc.change)
		if err != nil {
			t.Fatalf("%s: %v", tc.change, err)
		}
		if got.EarliestStage != tc.stage || !got.CutsStale || got.ShotScoped != tc.scoped {
			t.Fatalf("%s: unexpected impact %+v", tc.change, got)
		}
	}
	if _, err := ImpactOf("bogus"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown change must be invalid, got %v", err)
	}
}

func TestFingerprintIsOrderIndependentAndVersionBound(t *testing.T) {
	a := Fingerprint("s1", map[string]string{"p1": "h1", "p2": "h2"}, "b1", map[string]string{"shot2": "x", "shot1": "y"})
	b := Fingerprint("s1", map[string]string{"p2": "h2", "p1": "h1"}, "b1", map[string]string{"shot1": "y", "shot2": "x"})
	if a != b {
		t.Fatal("fingerprint must not depend on map iteration order")
	}
	changed := Fingerprint("s2", map[string]string{"p1": "h1", "p2": "h2"}, "b1", map[string]string{"shot1": "y", "shot2": "x"})
	if changed == a {
		t.Fatal("a changed script hash must change the fingerprint")
	}
	changed = Fingerprint("s1", map[string]string{"p1": "h1", "p2": "h2"}, "b1", map[string]string{"shot1": "z", "shot2": "x"})
	if changed == a {
		t.Fatal("a changed prompt hash must change the fingerprint")
	}
	if len(Hash("x")) != 64 {
		t.Fatal("Hash must be sha256 hex")
	}
}

func TestAnyInFlight(t *testing.T) {
	jobs := []api.Job{{ID: "j1", ShotID: "s1", State: api.JobQueued}, {ID: "j2", ShotID: "s2", State: api.JobRunning}}
	if AnyInFlight(jobs, "s1") {
		t.Fatal("queued job is not in flight")
	}
	if !AnyInFlight(jobs, "s2") {
		t.Fatal("running job is in flight")
	}
	if AnyInFlight(jobs, "s3") {
		t.Fatal("unknown shot has no in-flight job")
	}
}
