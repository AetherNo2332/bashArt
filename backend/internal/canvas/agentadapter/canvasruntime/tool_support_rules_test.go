package canvasruntime

import (
	"encoding/json"
	"reflect"
	"testing"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/model"
)

func TestToolStreamStalledHistoricalRules(t *testing.T) {
	for _, test := range []struct {
		name string
		task *model.Task
		want bool
	}{
		{name: "nil"},
		{name: "success", task: &model.Task{Status: model.TaskStatusSucceeded, Error: "upstream stalled"}},
		{name: "stalled", task: &model.Task{Error: "UPSTREAM STALLED at relay"}, want: true},
		{name: "idle", task: &model.Task{Error: "No Response Data Within 60s"}, want: true},
		{name: "timeout", task: &model.Task{Error: "context deadline exceeded"}},
		{name: "partial match", task: &model.Task{Error: "upstream stall"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := cloudAgentStreamStalled(test.task); got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestToolRouteLabelHistoricalRules(t *testing.T) {
	for _, test := range []struct {
		id    string
		label string
		want  string
	}{
		{id: "private-model", label: "  公开线路  ", want: "公开线路"},
		{id: "CHANNEL_001", want: "线路 001"},
		{id: "CHANNEL_0", label: " \t", want: "线路 0"},
		{id: "CHANNEL_", want: "未命名线路"},
		{id: "CHANNEL_１２", want: "未命名线路"},
		{id: "CHANNEL_1a", want: "未命名线路"},
		{id: "CHANNEL_1\n", want: "未命名线路"},
		{id: "channel_1", want: "未命名线路"},
		{id: "provider/model-secret", want: "未命名线路"},
	} {
		if got := cloudAgentRouteLabel(test.id, test.label); got != test.want {
			t.Errorf("id %q label %q: got %q, want %q", test.id, test.label, got, test.want)
		}
	}
}

func TestToolWriteCallHistoricalRules(t *testing.T) {
	writes := []string{
		"canvas_build_board", "canvas_undo", "canvas_redo", "canvas_bind_asset",
		"canvas_apply_ops", "canvas_arrange_nodes", "generate_media", "canvas_edit_batch_table",
		"canvas_create_character", "shortplay_asset",
	}
	for _, name := range writes {
		call := Call{}
		call.Function.Name, call.Function.Arguments = name, `{"action":"read"}`
		if !cloudAgentWriteCall(call) {
			t.Errorf("historical write lost: %s", name)
		}
	}
	for _, name := range []string{"director", "storyboard"} {
		for _, arguments := range []string{`{}`, `null`, `[]`, `{`, `{"action":1}`, `{"action":"READ"}`, `{"action":"preview"}`} {
			call := Call{}
			call.Function.Name, call.Function.Arguments = name, arguments
			if !cloudAgentWriteCall(call) {
				t.Errorf("call should require write permission: %s %s", name, arguments)
			}
		}
		call := Call{}
		call.Function.Name, call.Function.Arguments = name, `{"action":"read"}`
		if cloudAgentWriteCall(call) {
			t.Errorf("read action became write: %s", name)
		}
	}
	for _, name := range []string{"web_search", "model_list", "task_get", "unknown", ""} {
		call := Call{}
		call.Function.Name, call.Function.Arguments = name, `{`
		if cloudAgentWriteCall(call) {
			t.Errorf("historical non-write changed: %s", name)
		}
	}
}

func TestToolCanvasWriteCallHistoricalRules(t *testing.T) {
	for _, test := range []struct {
		arguments string
		want      bool
	}{
		{arguments: `{"command":"ls /"}`},
		{arguments: `{"command":"rm /nodes/n1"}`, want: true},
		{arguments: `{"command":"unknown /"}`, want: true},
		{arguments: `{`, want: true},
		{arguments: `[]`, want: true},
	} {
		call := Call{}
		call.Function.Name, call.Function.Arguments = "canvas", test.arguments
		if got := cloudAgentWriteCall(call); got != test.want {
			t.Errorf("%s: got %v, want %v", test.arguments, got, test.want)
		}
	}
}

func TestToolSupportReadAndWriteSets(t *testing.T) {
	readNames := []string{
		"web_search", "canvas_get_state", "canvas_read_content", "canvas_list_assets", "shortplay_list_assets",
		"canvas_search_nodes", "canvas_read_batch_table", "canvas_list_node_types", "model_list", "task_get", "drama_read_episode",
	}
	if !reflect.DeepEqual(cloudAgentReadOnlyToolNames, readNames) {
		t.Fatalf("historical read-only set changed: %#v", cloudAgentReadOnlyToolNames)
	}
	for _, name := range readNames {
		if !readOnlyTool(name) || canvasWriteTool(name) {
			t.Errorf("read tool classification changed: %s", name)
		}
	}
	for _, name := range []string{"canvas_apply_ops", "canvas_undo", "canvas_redo", "canvas_bind_asset", "canvas_arrange_nodes", "storyboard", "canvas_edit_batch_table", "canvas_create_character"} {
		if !canvasWriteTool(name) || readOnlyTool(name) {
			t.Errorf("canvas write classification changed: %s", name)
		}
	}
	for _, name := range []string{"generate_media", "director", "canvas_build_board", "shortplay_asset", "unknown", ""} {
		if canvasWriteTool(name) || readOnlyTool(name) {
			t.Errorf("tool acquired canvas-write/read classification: %s", name)
		}
	}
}

func TestNodeModelModeReadPreservesInput(t *testing.T) {
	node := map[string]any{"type": "config"}
	before, _ := json.Marshal(node)
	if got := cloudAgentNodeModelMode(node, capability.Descriptor{Type: "config"}, nil); got != "" {
		t.Fatalf("missing generation mode changed: %q", got)
	}
	after, _ := json.Marshal(node)
	if string(before) != string(after) {
		t.Fatalf("mode read mutated node: %s -> %s", before, after)
	}
}

func TestToolDirectorReadRecordsOperationState(t *testing.T) {
	state := &ToolState{}
	fields := map[string]any{"sceneId": "scene-1", "sceneHash": "hash-1"}
	recordDirectorRead(state, fields)
	if state.ServerSnapshotHashes["director:scene-1"] != "hash-1" {
		t.Fatalf("director read did not update operation state: %#v", state.ServerSnapshotHashes)
	}
	recordDirectorRead(nil, fields)
}

func TestToolCompilerHistoricalLimits(t *testing.T) {
	if cloudAgentAskUserMaxFieldOptions != 8 || agentMemoryOpsMax != 10 || cloudAgentArrangeMaxGroups != 12 {
		t.Fatalf("HEAD compiler limits changed: options=%d memory=%d groups=%d", cloudAgentAskUserMaxFieldOptions, agentMemoryOpsMax, cloudAgentArrangeMaxGroups)
	}
	if cloudAgentAskUserMaxOptions != 6 || cloudAgentAskUserMaxFields != 16 || cloudAgentDramaReadMaxRunes != 12000 {
		t.Fatal("HEAD ask-user or drama read limits changed")
	}
	if cloudAgentArrangeMaxNodes != 50 || cloudAgentArrangeMaxGap != 400 {
		t.Fatal("HEAD arrange limits changed")
	}
}

func TestNodeProjectionWithoutHostPreservesUnknownVideoRatio(t *testing.T) {
	projection := NewNodeFieldProjection(nil, nil)
	node := map[string]any{"type": "video"}
	value, err := projection.AspectRatioWrite(node, "32:18")
	if err != nil || value != "32:18" {
		t.Fatalf("unknown video ratio changed: %q %v", value, err)
	}
}
