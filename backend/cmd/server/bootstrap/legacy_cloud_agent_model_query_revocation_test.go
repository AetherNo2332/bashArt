package bootstrap

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

// 模型停用后：同轮重查排除；停用前的公开句柄在真实生成入口失败关闭，无媒体任务/账单。
func TestCloudAgentModelDisableRevokesQueryAndGeneration(t *testing.T) {
	s, db, args := agentMediaFixture(t)
	query := `{"mode":"video","referenceNodeIds":["hero","cat"],"size":"9:16","durationSeconds":5,"videoGenerateAudio":false}`
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	catalog, ok := out.(*cloudAgentModelQueryResult)
	if !ok || len(catalog.Models) != 1 {
		t.Fatalf("initial query: %#v %v", out, err)
	}
	candidate := catalog.Models[0]
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	againOut, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	again := againOut.(*cloudAgentModelQueryResult)
	if len(again.Models) != 0 {
		t.Fatalf("disabled model still queryable: %+v", again.Models)
	}
	wire, err := json.Marshal(candidate.EffectiveSpecs)
	if err != nil {
		t.Fatal(err)
	}
	generate := args
	if err := json.Unmarshal(wire, &generate); err != nil {
		t.Fatal(err)
	}
	generate.SelectionID, generate.ChannelID, generate.ChannelModelKey = candidate.SelectionID, "", ""
	run, state := agentMediaRun(t, s, generate, "auto")
	var tasksBefore, ordersBefore int64
	if err := db.Model(&model.Task{}).Count(&tasksBefore).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Count(&ordersBefore).Error; err != nil {
		t.Fatal(err)
	}
	callID := ""
	if len(state.Calls) > 0 {
		callID = state.Calls[0].ID
	}
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatal(err)
	}
	_, state = agentMediaBatchState(t, s, run.ID)
	if state.MediaTaskID != "" {
		t.Fatalf("disabled model created a task: %s", state.MediaTaskID)
	}
	var tasksAfter, ordersAfter int64
	if err := db.Model(&model.Task{}).Count(&tasksAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Count(&ordersAfter).Error; err != nil {
		t.Fatal(err)
	}
	if tasksBefore != tasksAfter || ordersBefore != ordersAfter {
		t.Fatalf("disabled model had side effects: tasks %d→%d orders %d→%d", tasksBefore, tasksAfter, ordersBefore, ordersAfter)
	}
	if callID == "" {
		t.Fatal("media call ID missing")
	}
	foundQueryRequired := false
	for _, event := range state.Events {
		if event.Type != "tool_failed" || event.Payload["callId"] != callID {
			continue
		}
		result, _ := event.Payload["result"].(map[string]any)
		if result["reason"] == "invalid_tool_arguments" && result["field"] == "selectionId" && result["issue"] == "model_query_required" {
			foundQueryRequired = true
		}
	}
	if !foundQueryRequired {
		t.Fatalf("expected selectionId/model_query_required for the media call, events=%+v", state.Events)
	}
	canonical, _ := state.Canonical.Messages[len(state.Canonical.Messages)-1]["content"].(string)
	var receipt map[string]any
	if err := json.Unmarshal([]byte(canonical), &receipt); err != nil {
		t.Fatalf("canonical tool receipt: %v", err)
	}
	if receipt["reason"] != "invalid_tool_arguments" || receipt["field"] != "selectionId" || receipt["issue"] != "model_query_required" {
		t.Fatalf("canonical receipt mismatch: %s", canonical)
	}
}
