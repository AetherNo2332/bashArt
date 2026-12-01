package app

import (
	"encoding/json"
	"fmt"
	"testing"
)

// 分镜单行公开查询→行时长→真实 generate_media→任务与账单预留等于查询报价。
func TestCloudAgentStoryboardRowQueryCreatesReservedTask(t *testing.T) {
	s, _, _, _ := storyboardMediaFixture(t)
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video","storyboardNodeId":"board","storyboardRowIds":["row"]}`)
	if err != nil {
		t.Fatal(err)
	}
	groups, _ := out.(map[string]any)["groups"].([]map[string]any)
	if len(groups) != 1 {
		t.Fatalf("storyboard groups: %+v", out)
	}
	group := groups[0]
	catalog, _ := group["catalog"].(*cloudAgentModelQueryResult)
	if catalog == nil || len(catalog.Models) == 0 || catalog.Models[0].Quote == nil {
		t.Fatalf("storyboard row has no priced candidate: %+v", group)
	}
	candidate := catalog.Models[0]
	resolved, _ := group["resolvedSpecs"].(map[string]any)
	duration, _ := resolved["durationSeconds"].(int)
	if duration <= 0 {
		t.Fatalf("storyboard row duration missing: %+v", group)
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	args := cloudAgentMediaArgs{Mode: "video", SelectionID: candidate.SelectionID, SnapshotHash: cloudAgentCanvasHash(doc), Title: "分镜行", StoryboardNodeID: "board", StoryboardRowID: "row"}
	run, state := agentMediaRun(t, s, args, "auto")
	var fields map[string]any
	if err := json.Unmarshal([]byte(state.Calls[0].Function.Arguments), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "nodeId", "prompt", "size", "quality", "sourceNodeId", "durationSeconds", "referenceNodeIds"} {
		delete(fields, key)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	state.Calls[0].Function.Arguments = string(raw)
	callID := state.Calls[0].ID
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatalf("execute: %v", err)
	}
	_, state = agentMediaBatchState(t, s, run.ID)
	if state.MediaTaskID == "" {
		t.Fatalf("storyboard row generation created no task: %+v", state.Events)
	}
	task, err := s.repo.TaskForUser("user", state.MediaTaskID)
	if err != nil {
		t.Fatal(err)
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		t.Fatal(err)
	}
	config, _ := input["config"].(map[string]any)
	if fmt.Sprint(config["videoSeconds"]) != fmt.Sprint(duration) {
		t.Fatalf("task duration %v differs from row %d (call %s)", config["videoSeconds"], duration, callID)
	}
	orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{task.ID})
	if err != nil || len(orders) != 1 {
		t.Fatalf("reservation orders: %+v %v", orders, err)
	}
	if orders[task.ID].AmountMicrocredits != candidate.Quote.AmountMicrocredits {
		t.Fatalf("reservation %d differs from query quote %d", orders[task.ID].AmountMicrocredits, candidate.Quote.AmountMicrocredits)
	}
}
