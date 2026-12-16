package reference

import (
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/capability/generation/api"
)

func TestParseTaskReferences_TaskGroupShape(t *testing.T) {
	g, _ := New(Deps{})
	raw := json.RawMessage(`{
		"referenceImages":[
			{"resourceId":"r-first","kind":"image","role":"first-frame"},
			{"id":"r-ref","role":"reference","storageKey":"resource:r-ref"}
		],
		"referenceVideos":[{"resourceId":"v1"}],
		"referenceAudios":[{"resourceId":"a1","kind":"audio","role":"reference"}],
		"mask":{"resourceId":"mask1","kind":"image"}
	}`)
	got, err := g.ParseTaskReferences(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("refs = %+v", got)
	}
	if got[0] != (api.ReferenceInput{Kind: "image", Role: "first_frame", ID: "r-first"}) {
		t.Fatalf("first ref = %+v", got[0])
	}
	if got[1].Role != "reference" || got[1].ID != "r-ref" {
		t.Fatalf("second ref = %+v", got[1])
	}
	if got[2].Kind != "video" || got[2].ID != "v1" {
		t.Fatalf("video ref = %+v", got[2])
	}
	if got[4].Role != "mask" || got[4].Kind != "image" {
		t.Fatalf("mask ref = %+v", got[4])
	}
	if g.ReferenceGroupKey(got[0]) != "referenceImages" || g.ReferenceGroupKey(got[2]) != "referenceVideos" ||
		g.ReferenceGroupKey(got[3]) != "referenceAudios" || g.ReferenceGroupKey(api.ReferenceInput{Kind: "file"}) != "" {
		t.Fatal("reference group keys are wrong")
	}
}

func TestParseTaskReferences_ArrayAndMalformedNegativeCases(t *testing.T) {
	g, _ := New(Deps{})
	got, err := g.ParseTaskReferences(json.RawMessage(`[{"kind":"image","role":"last-frame","id":"last"}]`))
	if err != nil || len(got) != 1 || got[0].Role != "last_frame" || got[0].Kind != "image" {
		t.Fatalf("array parse = %+v err=%v", got, err)
	}
	if empty, err := g.ParseTaskReferences(json.RawMessage(`null`)); err != nil || len(empty) != 0 {
		t.Fatalf("null parse = %+v err=%v", empty, err)
	}
	for _, raw := range []string{`{`, `[1]`, `[{"kind":"shell","id":"x"}]`, `[{"kind":"image","id":""}]`, `{"referenceImages":"bad"}`} {
		if _, err := g.ParseTaskReferences(json.RawMessage(raw)); !errors.Is(err, api.ErrInvalidReferences) {
			t.Fatalf("malformed %s = %v", raw, err)
		}
	}
}

func TestNormalizeReferenceRole_KeepsUnknownRolesTrimmed(t *testing.T) {
	g, _ := New(Deps{})
	cases := map[string]string{
		"first-frame": "first_frame", " FIRST_FRAME ": "first_frame",
		"last-frame": "last_frame", "last_frame": "last_frame",
		"reference": "reference", " custom-role ": "custom-role", "": "",
	}
	for input, want := range cases {
		if got := g.NormalizeReferenceRole(input); got != want {
			t.Fatalf("NormalizeReferenceRole(%q) = %q, want %q", input, got, want)
		}
	}
}
