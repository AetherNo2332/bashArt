package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func selectionQueryReceipt(t *testing.T, state *cloudAgentRuntime, callID string) cloudAgentModelQueryResult {
	t.Helper()
	for _, message := range state.Canonical.Messages {
		if message["role"] != "tool" || message["tool_call_id"] != callID {
			continue
		}
		var result cloudAgentModelQueryResult
		if err := json.Unmarshal([]byte(stringField(message, "content")), &result); err != nil {
			t.Fatal(err)
		}
		if result.Status != "ok" || len(result.Models) != 1 || result.Models[0].Quote == nil {
			t.Fatalf("incomplete model query receipt: %s", stringField(message, "content"))
		}
		return result
	}
	t.Fatalf("missing tool receipt for %s", callID)
	return cloudAgentModelQueryResult{}
}

func TestCloudAgentModelSelectionCompactionRequery(t *testing.T) {
	s, db, args := agentMediaFixture(t)
	args.Duration = 5
	run, state := agentMediaRun(t, s, args, "auto")
	// No pending call crosses this compaction; seed the actual durable SDK branch.
	state.Calls, state.CallAdmissions, state.CallIndex = nil, nil, 0
	state.PiToolBatchTaskID, state.ActiveTaskID = "", ""
	state.Canonical.Messages = []map[string]any{
		{"role": "user", "content": strings.Repeat("保持人物与镜头连续性", 300)},
		{"role": "assistant", "content": "已完成上个镜头"},
		{"role": "user", "content": "下一镜保留参考图"},
		{"role": "assistant", "content": "先重新查询当前模型与价格"},
		{"role": "user", "content": state.Request.Prompt},
	}
	revision, leaf := seedPiCompactionMessages(t, db, run, state.Canonical.Messages)
	run = saveCloudAgentCompactionState(t, s, run, &state)
	preparation := piNativePreparationMetadataJSON(t, "pi-compact-message-3", 24000, false, 2, 0, "")
	operation, err := s.PiBeginContextCompaction(run.UserID, run.ID, run.LeaseOwner, PiContextCompactionStart{
		SessionRevision: revision, ActiveLeafID: leaf, Reason: "manual", TokensBefore: 24000, Preparation: preparation,
	})
	if err != nil {
		t.Fatal(err)
	}
	summary := "继续镜头，重新查询模型与当前价格"
	callView, err := s.PiNativeContextCompactionModel(run.UserID, run.ID, run.LeaseOwner, operation.OperationID,
		PiNativeCompactionModelRequest{CallID: "history", SystemPrompt: "Summarize the conversation.", Prompt: "Keep shot continuity.", MaxTokens: 2000})
	if err != nil {
		t.Fatal(err)
	}
	result, err := json.Marshal(map[string]any{"text": summary, "stopReasonKind": "stop"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Task{}).Where("id = ?", callView.TaskID).Updates(map[string]any{
		"status": model.TaskStatusSucceeded, "result_json": string(result),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := s.PiFinishNativeContextCompaction(run.UserID, run.ID, run.LeaseOwner, operation.OperationID,
		PiNativeCompactionComplete{Summary: summary}); err != nil {
		t.Fatal(err)
	}
	ready := queryPiCompactionForTest(t, s, run, operation.OperationID)
	commitPiCompactionForTest(t, s, run, ready, "selection-contract-compaction")
	run, state = decodeCloudAgentCompactionState(t, s, run.ID)
	if state.ContextCompactionCount != 1 || state.ContextCheckpoint == nil || state.ContextCompaction != nil {
		t.Fatal("compaction was not durably committed")
	}
	query := `{"mode":"video","referenceNodeIds":["hero","cat"],"size":"9:16","durationSeconds":5,"videoGenerateAudio":false}`
	beforeTasks, beforeOrders := selectionRecoveryMediaCounts(t, db)
	_, state = agentSettleToolStep(t, s, db, run.ID, "fresh-models", "model_list", query)
	first := selectionQueryReceipt(t, &state, "fresh-models")
	if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-tier").Update("unit_price_microcredits", 3).Error; err != nil {
		t.Fatal(err)
	}
	_, state = agentSettleToolStep(t, s, db, run.ID, "repriced-models", "model_list", query)
	current := selectionQueryReceipt(t, &state, "repriced-models")
	if current.Models[0].Quote.AmountMicrocredits != first.Models[0].Quote.AmountMicrocredits*3 {
		t.Fatalf("post-compaction query reused a stale quote: %+v -> %+v", first.Models[0].Quote, current.Models[0].Quote)
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	_, state = agentSettleToolStep(t, s, db, run.ID, "revoked-models", "model_list", query)
	var revoked cloudAgentModelQueryResult
	found := false
	for _, message := range state.Canonical.Messages {
		if message["role"] == "tool" && message["tool_call_id"] == "revoked-models" {
			if err := json.Unmarshal([]byte(stringField(message, "content")), &revoked); err != nil {
				t.Fatal(err)
			}
			found = true
		}
	}
	if !found || revoked.Status != "no_match" || len(revoked.Models) != 0 {
		t.Fatalf("post-compaction query retained a revoked model: %+v", revoked)
	}
	if tasks, orders := selectionRecoveryMediaCounts(t, db); tasks != beforeTasks || orders != beforeOrders {
		t.Fatal("post-compaction reads created media or orders")
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(current.Models[0].EffectiveSpecs)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wire, &args); err != nil {
		t.Fatal(err)
	}
	args.SelectionID, args.ChannelID, args.ChannelModelKey = current.Models[0].SelectionID, "", ""
	call := agentMediaPublicCall(t, s, args)
	call.ID = "after-compaction-media"
	_, state = agentSettleBatch(t, s, db, run.ID, []cloudAgentCall{call})
	if state.MediaTaskID == "" {
		t.Fatalf("fresh selection did not create a task: %+v", state.Events)
	}
	orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{state.MediaTaskID})
	if err != nil || len(orders) != 1 || orders[state.MediaTaskID].AmountMicrocredits != current.Models[0].Quote.AmountMicrocredits {
		t.Fatalf("fresh query differs from reservation: %+v %v", orders, err)
	}
}

func TestCloudAgentModelSelectionQueryDispatchBudget(t *testing.T) {
	s, db, args := agentMediaFixture(t)
	policy := platform.DefaultRuntimePolicy()
	policy.Task.AgentMaxReadToolCallsPerRun = 2
	if _, err := s.Platform().UpdateRuntimePolicySetting(&model.User{ID: "admin", Role: model.UserRoleAdmin}, policy); err != nil {
		t.Fatal(err)
	}
	run, state := agentMediaRun(t, s, args, "auto")
	state.CallLimits.ReadCallsPerRun = 2
	state.Calls, state.CallAdmissions, state.CallIndex = nil, nil, 0
	state.PiToolBatchTaskID, state.ActiveTaskID = "", ""
	run = saveCloudAgentCompactionState(t, s, run, &state)
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("budget-query-%d", i)
		_, state = agentSettleToolStep(t, s, db, run.ID, id, "model_list", `{"mode":"video"}`)
		if i < 2 {
			selectionQueryReceipt(t, &state, id)
		}
	}
	current, state := agentMediaBatchState(t, s, run.ID)
	if current.Status != "failed" || state.ReadToolCalls != 2 {
		t.Fatalf("read budget was bypassed: status=%s reads=%d", current.Status, state.ReadToolCalls)
	}
	found := false
	for _, event := range state.Events {
		if event.Type == "run_failed" && event.Payload["toolName"] == "model_list" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing model_list budget failure: %+v", state.Events)
	}
	if tasks, orders := selectionRecoveryMediaCounts(t, db); tasks != 0 || orders != 0 {
		t.Fatalf("query budget created media/charges: %d/%d", tasks, orders)
	}
}
