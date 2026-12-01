package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"yingce/backend/internal/model"
)

// 音频公开查询→selectionId→审批持久恢复→真实任务与账单预留。
func TestCloudAgentAudioModelQueryApprovalRoundTrip(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	capability := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIAudio), "tts-test")
	if err := db.Create(&model.ChannelModel{ID: "audio-cm", ChannelID: "channel", ModelKey: "tts-test", DisplayName: "音频测试", Capability: "audio", Protocol: model.ChannelInterfaceOpenAIAudio, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, capability), BillingMode: "fixed_request", PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModelPriceTier{ID: "audio-tier", ChannelModelID: "audio-cm", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 2, PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"audio"}`)
	if err != nil {
		t.Fatalf("audio query failed: %v", err)
	}
	catalog, ok := out.(*cloudAgentModelQueryResult)
	if !ok || len(catalog.Models) != 1 || catalog.Models[0].Quote == nil || catalog.Models[0].Quote.AmountMicrocredits <= 0 {
		t.Fatalf("audio query result: %#v %v", out, err)
	}
	candidate := catalog.Models[0]
	if candidate.Capability != "audio" {
		t.Fatalf("audio candidate capability: %+v", candidate)
	}
	detailsOut, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"audio","view":"details","detailSelectionIds":["`+candidate.SelectionID+`"]}`)
	if err != nil {
		t.Fatalf("audio details failed: %v", err)
	}
	if details, ok := detailsOut.(*cloudAgentModelQueryResult); !ok || len(details.Models) != 1 || details.Models[0].Details == nil {
		t.Fatalf("audio details shape: %#v", detailsOut)
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	character := seedCloudAgentCharacter(t, db, "agent-canvas")
	doc["nodes"] = append(creationMaps(doc["nodes"]), character)
	rawDoc, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(canvas).Update("payload_json", string(rawDoc)).Error; err != nil {
		t.Fatal(err)
	}
	args := cloudAgentMediaArgs{Mode: "audio", Prompt: "你好，测试音频", SelectionID: candidate.SelectionID, SnapshotHash: cloudAgentCanvasHash(doc), NodeID: "audio-1", Title: "音频", ReferenceNodeIDs: []string{"character-card"}}
	run, state := agentMediaRun(t, s, args, "request_approval")
	var fields map[string]any
	if err := json.Unmarshal([]byte(state.Calls[0].Function.Arguments), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "durationSeconds", "size", "quality", "sourceNodeId"} {
		delete(fields, key)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	state.Calls[0].Function.Arguments = string(raw)
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatal(err)
	}
	run, state = agentMediaBatchState(t, s, run.ID)
	if state.Approval == nil || state.Approval.Prepared == nil {
		t.Fatalf("audio approval missing: %+v", state.Events)
	}
	if err := s.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err != nil {
		t.Fatal(err)
	}
	run, state = agentMediaBatchState(t, s, run.ID)
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatal(err)
	}
	_, state = agentMediaBatchState(t, s, run.ID)
	if state.MediaTaskID == "" {
		t.Fatalf("audio generation created no task: %+v", state.Events)
	}
	task, err := s.repo.TaskForUser("user", state.MediaTaskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Type != "canvas_audio" || task.Model != "tts-test" {
		t.Fatalf("audio task changed: type=%s model=%s", task.Type, task.Model)
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		t.Fatal(err)
	}
	config, _ := input["config"].(map[string]any)
	if fmt.Sprint(config["channelId"]) != "channel" || fmt.Sprint(config["channelModelKey"]) != "tts-test" || fmt.Sprint(config["priceTierId"]) != "audio-tier" {
		t.Fatalf("audio config: %+v", config)
	}
	if stringValue(config["audioVoice"]) != "test-voice" || stringValue(config["audioInstructions"]) != "轻声说话" {
		t.Fatalf("audio voice binding missing: %+v", config)
	}
	if format := stringValue(config["audioFormat"]); format != "" && format != "mp3" {
		t.Fatalf("audio format contract: %+v", config)
	}
	orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{task.ID})
	if err != nil || len(orders) != 1 || orders[task.ID].AmountMicrocredits != candidate.Quote.AmountMicrocredits {
		t.Fatalf("audio reservation: %+v quote=%d err=%v", orders, candidate.Quote.AmountMicrocredits, err)
	}
}
