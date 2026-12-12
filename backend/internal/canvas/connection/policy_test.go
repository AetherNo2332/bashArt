package connection

import (
	"encoding/json"
	"os"
	"testing"
)

// Golden matrix captured from the manual UI policy before this feature.
func TestManualBaseline(t *testing.T) {
	raw, err := os.ReadFile("manual-baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		From, To string
		Allowed  bool
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != len(Builtins)*len(Builtins) {
		t.Fatal("baseline does not cover every built-in pair")
	}
	for _, tc := range cases {
		t.Run(tc.From+"/"+tc.To, func(t *testing.T) {
			err := Validate([]Node{{ID: "from", Type: tc.From}, {ID: "to", Type: tc.To}}, nil, Edge{From: "from", To: "to"})
			if (err == nil) != tc.Allowed {
				t.Fatalf("manual allowed=%v, agent error=%v", tc.Allowed, err)
			}
		})
	}
}

func TestModeAndDistinctInputLimits(t *testing.T) {
	nodes := []Node{{ID: "a", Type: "text"}, {ID: "b", Type: "text"}, {ID: "c1", Type: "text", WorkflowKind: "character"}, {ID: "c2", Type: "text", WorkflowKind: "character"}, {ID: "audio", Type: "audio"}, {ID: "config", Type: "config", Mode: "audio"}, {ID: "i1", Type: "image"}, {ID: "i2", Type: "image"}, {ID: "convert", Type: "media-conversion"}}
	edges := []Edge{{From: "a", To: "config"}}
	if err := Validate(nodes, edges, Edge{From: "b", To: "config"}); err != nil {
		t.Fatalf("multiple text inputs should be legal: %v", err)
	}
	edges = append(edges, Edge{From: "c1", To: "config"})
	if err := Validate(nodes, edges, Edge{From: "c2", To: "config"}); err == nil {
		t.Fatal("multiple character cards accepted for audio")
	}
	if err := Validate(nodes, []Edge{{From: "i1", To: "convert"}}, Edge{From: "i2", To: "convert"}); err == nil {
		t.Fatal("conversion accepted two distinct inputs")
	}
	nodes[5].Mode = "video"
	if err := Validate(nodes, nil, Edge{From: "audio", To: "config"}); err != nil {
		t.Fatalf("config video mode rejected audio: %v", err)
	}
}

// The distinct-input cap must come from the capability declaration so the
// editor matrix, the canvas planner and the cloud Agent tool path agree. The
// old hardcoded copy only knew media-conversion and returned 0 (unlimited)
// for every other declared node.
func TestDeclaredInputLimitAppliesToEditorPath(t *testing.T) {
	nodes := []Node{
		{ID: "text-1", Type: "text"},
		{ID: "text-2", Type: "text"},
		{ID: "voice", Type: "audio"},
		{ID: "image-1", Type: "image"},
		{ID: "image-2", Type: "image"},
		{ID: "image-3", Type: "image"},
		{ID: "compare", Type: "compare"},
	}
	// audio declares MaxInputCount 1, so a second distinct source is rejected.
	if err := Validate(nodes, []Edge{{From: "text-1", To: "voice"}}, Edge{From: "text-2", To: "voice"}); err == nil {
		t.Fatal("audio accepted two distinct inputs despite declaring maxInputCount 1")
	}
	// compare declares MaxInputCount 2: two is legal, three is not.
	if err := Validate(nodes, []Edge{{From: "image-1", To: "compare"}}, Edge{From: "image-2", To: "compare"}); err != nil {
		t.Fatalf("compare rejected its declared second input: %v", err)
	}
	edges := []Edge{{From: "image-1", To: "compare"}, {From: "image-2", To: "compare"}}
	if err := Validate(nodes, edges, Edge{From: "image-3", To: "compare"}); err == nil {
		t.Fatal("compare accepted three distinct inputs despite declaring maxInputCount 2")
	}
}
