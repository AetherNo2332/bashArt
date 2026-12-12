package connection

import (
	"testing"

	"yingce/backend/internal/canvas/capability"
)

func TestManualInputsRejectInvalidGraphAssociations(t *testing.T) {
	nodes := []Node{
		{ID: "plain", Type: "text"},
		{ID: "hero", Type: "text", WorkflowKind: "character"},
		{ID: "hero-2", Type: "text", WorkflowKind: "character"},
		{ID: "image", Type: "image"},
		{ID: "video", Type: "video"},
		{ID: "audio", Type: "audio"},
		{ID: "commentary", Type: "text"},
		{ID: "convert", Type: "media-conversion"},
		{ID: "table", Type: "batch-table"},
		{ID: "drawing", Type: "drawing"},
		{ID: "config", Type: "config"},
	}
	tests := []struct {
		name string
		edge Edge
		ok   bool
	}{
		{name: "character to plain text", edge: Edge{From: "hero", To: "plain"}},
		{name: "character to generation", edge: Edge{From: "hero", To: "config"}, ok: true},
		{name: "video to image", edge: Edge{From: "video", To: "image"}},
		{name: "audio to text", edge: Edge{From: "audio", To: "commentary"}},
		{name: "image to conversion", edge: Edge{From: "image", To: "convert"}, ok: true},
		{name: "drawing to conversion", edge: Edge{From: "drawing", To: "convert"}},
		{name: "image to batch table", edge: Edge{From: "image", To: "table"}, ok: true},
		{name: "text to batch table", edge: Edge{From: "plain", To: "table"}},
		{name: "image to audio", edge: Edge{From: "image", To: "audio"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateManualInputs(nodes, nil, tc.edge)
			if (err == nil) != tc.ok {
				t.Fatalf("allowed=%v, err=%v", tc.ok, err)
			}
		})
	}
}

func TestManualInputsLimitAudioCharactersAndConversionInputs(t *testing.T) {
	nodes := []Node{
		{ID: "hero", Type: "text", WorkflowKind: "character"},
		{ID: "hero-2", Type: "text", WorkflowKind: "character"},
		{ID: "voice", Type: "audio"},
		{ID: "convert", Type: "media-conversion"},
		{ID: "image-1", Type: "image"},
		{ID: "image-2", Type: "image"},
	}
	edges := []Edge{{From: "hero", To: "voice"}}
	if err := ValidateManualInputs(nodes, edges, Edge{From: "hero-2", To: "voice"}); err == nil {
		t.Fatal("audio target accepted two character inputs")
	}
	// The cap must come from the capability declaration, not a per-caller copy.
	for _, tc := range []struct {
		nodeType string
		want     int
	}{
		{nodeType: "media-conversion", want: 1},
		{nodeType: "image", want: 0},
		{nodeType: "audio", want: 1},
		{nodeType: "compare", want: 2},
		{nodeType: "panorama", want: 1},
		{nodeType: "colorgrade", want: 1},
	} {
		declared, ok := capability.BuiltinRegistry().Resolve(tc.nodeType)
		if !ok {
			t.Fatalf("capability %q is not registered", tc.nodeType)
		}
		if declared.Connection.MaxInputCount != tc.want {
			t.Fatalf("capability %q declares maxInputCount=%d, want %d", tc.nodeType, declared.Connection.MaxInputCount, tc.want)
		}
		if got := MaxInputCountForNode(tc.nodeType, ""); got != declared.Connection.MaxInputCount {
			t.Fatalf("MaxInputCountForNode(%q) = %d, want the declared %d", tc.nodeType, got, declared.Connection.MaxInputCount)
		}
	}
	if err := ValidateManualInputs(nodes, []Edge{{From: "image-1", To: "convert"}}, Edge{From: "image-2", To: "convert"}); err != nil {
		t.Fatalf("manual input rules should leave distinct-count enforcement to the caller: %v", err)
	}
}
