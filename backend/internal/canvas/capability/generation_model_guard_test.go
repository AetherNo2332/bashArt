package capability

import (
	"encoding/json"
	"testing"
)

func TestGenerationModelRejectsMalformedSelectionWithoutMutation(t *testing.T) {
	for _, withSpec := range []bool{false, true} {
		d, _ := BuiltinRegistry().Resolve("image")
		node := map[string]any{"metadata": d.Metadata("draft")}
		if withSpec {
			spec := map[string]any{
				"version": 1.0, "mode": "image", "prompt": "draft",
				"modelSelection": map[string]any{"kind": "channel", "channelId": "channel", "modelKey": "old"},
				"options":        map[string]any{}, "referenceBindings": []any{}, "textInputMode": "prompt-only",
			}
			if err := d.ApplyPatch(node, map[string]any{"generationSettings": spec}); err != nil {
				t.Fatal(err)
			}
		}
		before, _ := json.Marshal(node)
		for _, value := range []string{"payload.signature", "channel::", "::model", "channel:: "} {
			if err := d.ApplyPatch(node, map[string]any{"model": value}); err == nil {
				t.Fatalf("accepted malformed model %q withSpec=%t", value, withSpec)
			}
			after, _ := json.Marshal(node)
			if string(before) != string(after) {
				t.Fatalf("rejected model changed node: %s -> %s", before, after)
			}
		}
	}
}
