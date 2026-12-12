package bootstrap

import (
	"slices"
	"testing"
)

func TestStoryboardAndSubmapCoexist(t *testing.T) {
	req := CloudAgentRequest{PermissionMode: "auto", ContextScope: []string{"canvas"}}
	for _, name := range []string{"storyboard", "canvas_apply_ops", "canvas_get_state"} {
		if !cloudAgentToolAllowed(req, name) {
			t.Fatalf("canvas run must expose %s", name)
		}
	}
	for _, tool := range compileCloudAgentTools(req) {
		function := tool["function"].(map[string]any)
		if function["name"] != "canvas_apply_ops" {
			continue
		}
		parameters := function["parameters"].(map[string]any)
		properties := parameters["properties"].(map[string]any)
		ops := properties["ops"].(map[string]any)
		item := ops["items"].(map[string]any)
		fields := item["properties"].(map[string]any)
		nodeType := fields["nodeType"].(map[string]any)
		names := nodeType["enum"].([]string)
		if !slices.Contains(names, "script") || !slices.Contains(names, "submap") {
			t.Fatalf("script and submap must both be creatable: %v", names)
		}
		return
	}
	t.Fatal("canvas_apply_ops schema missing")
}
