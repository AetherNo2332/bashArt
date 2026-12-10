package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCloudAgentMediaMentionsPersistAcrossApproval(t *testing.T) {
	s, db, args := agentMediaFixture(t)
	args.Prompt = "人物参考 @图片1，使用另一张图的假发。"
	run, _ := queuePiMediaToolForTest(t, s, db, args, "request_approval")
	if err := advancePiAgentForTest(t, s, run.ID); err != nil {
		t.Fatal(err)
	}
	waiting, err := s.CloudAgentRun("user", run.ID)
	if err != nil || step18RunApproval(t, waiting.Approval) == nil {
		t.Fatalf("missing approval: %v", err)
	}
	want := args.Prompt + "\n\n【资产参考】\n叮当猫在飞：@图片2"
	checkNode := func() {
		t.Helper()
		_, _, doc, _ := s.repo.CanvasDocumentMap("user", "agent-canvas")
		nodes, _ := creationObjects(doc["nodes"])
		meta := nodes[args.NodeID]["metadata"].(map[string]any)
		if meta["composerContent"] != want || meta["prompt"] != want {
			t.Fatalf("canvas lost reference mentions: %#v", meta)
		}
		refs := []string{}
		for _, edge := range creationMaps(doc["connections"]) {
			if edge["toNodeId"] == args.NodeID {
				refs = append(refs, stringValue(edge["fromNodeId"]))
			}
		}
		if strings.Join(refs, ",") != "hero,cat,shot-1" {
			t.Fatalf("canvas chip order does not match media arrays: %v", refs)
		}
	}
	var approved cloudAgentMediaArgs
	stored, _ := s.repo.CloudAgent("user", run.ID)
	state, _ := cloudAgentDecode(stored)
	if err := json.Unmarshal([]byte(state.Approval.Call.Function.Arguments), &approved); err != nil || approved.Prompt != want {
		t.Fatalf("approval prompt differs from draft: %q, %v", approved.Prompt, err)
	}
	checkNode()
	approveAgentMediaDraft(t, s, run.ID)
	checkNode()
	stored, _ = s.repo.CloudAgent("user", run.ID)
	state, _ = cloudAgentDecode(stored)
	task, err := s.repo.TaskForUser("user", state.MediaTaskID)
	if err != nil {
		t.Fatal(err)
	}
	var input legacyFixtureCanvasGenerationInput
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil || input.Prompt != want || task.Prompt != want {
		t.Fatalf("submitted prompt differs from approved mentions: %#v, %v", input, err)
	}
}

func TestCloudAgentMediaReferenceEdgesFollowApprovedOrder(t *testing.T) {
	edges := []map[string]any{
		{"id": "cat-edge", "fromNodeId": "cat", "toNodeId": "target"},
		{"id": "text-edge", "fromNodeId": "text", "toNodeId": "target"},
		{"id": "other-edge", "fromNodeId": "cat", "toNodeId": "other"},
		{"id": "hero-edge", "fromNodeId": "hero", "toNodeId": "target"},
		{"id": "removed-edge", "fromNodeId": "removed", "toNodeId": "target"},
	}
	got := cloudAgentMediaConnections(edges, cloudAgentMediaArgs{NodeID: "target", ReferenceNodeIDs: []string{"hero", "cat"}, SourceNodeID: "text"})
	ids := []string{}
	for _, edge := range got {
		ids = append(ids, stringValue(edge["id"]))
	}
	if strings.Join(ids, ",") != "other-edge,hero-edge,cat-edge,text-edge" {
		t.Fatalf("wrong reference order or unrelated edge changed: %v", ids)
	}
}
