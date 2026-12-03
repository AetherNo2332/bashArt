package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// 音频公开查询→effectiveSpecs 回填→审批持久恢复→真实任务与账单预留。
func TestCloudAgentAudioModelQueryApprovalRoundTrip(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	capability := DefaultModelCapabilityConfigForModel(string(model.ChannelInterfaceOpenAIAudio), "tts-test")
	if err := db.Create(&model.ChannelModel{ID: "audio-cm", ChannelID: "channel", ModelKey: "tts-test", DisplayName: "音频测试", Capability: "audio", Protocol: model.ChannelInterfaceOpenAIAudio, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, capability), BillingMode: "fixed_request", PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModelPriceTier{ID: "audio-tier", ChannelModelID: "audio-cm", SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "fixed_request", UnitPriceMicrocredits: 2, PriceConfigured: true, Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	character := seedCloudAgentCharacter(t, db, "agent-canvas")
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	doc["nodes"] = append(creationMaps(doc["nodes"]), character)
	rawDoc, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Model(canvas).Update("payload_json", string(rawDoc)).Error; err != nil {
		t.Fatal(err)
	}
	var tasksBefore, ordersBefore int64
	if err := db.Model(&model.Task{}).Where("type = ?", "canvas_audio").Count(&tasksBefore).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type = ?", "canvas_audio")).Count(&ordersBefore).Error; err != nil {
		t.Fatal(err)
	}
	var accountBeforeQuery model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountBeforeQuery).Error; err != nil {
		t.Fatal(err)
	}
	query := `{"mode":"audio","referenceNodeIds":["character-card"]}`
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatalf("audio query failed: %v", err)
	}
	rawQuery, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var receipt struct {
		Models []struct {
			SelectionID    string         `json:"selectionId"`
			EffectiveSpecs map[string]any `json:"effectiveSpecs"`
			Quote          struct {
				AmountMicrocredits int64 `json:"amountMicrocredits"`
			} `json:"quote"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rawQuery, &receipt); err != nil {
		t.Fatalf("audio query decode: %v", err)
	}
	if len(receipt.Models) != 1 || receipt.Models[0].Quote.AmountMicrocredits <= 0 {
		t.Fatalf("audio query result: %s", rawQuery)
	}
	candidate := receipt.Models[0]
	var afterQueryTasks, afterQueryOrders int64
	if err := db.Model(&model.Task{}).Where("type = ?", "canvas_audio").Count(&afterQueryTasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type = ?", "canvas_audio")).Count(&afterQueryOrders).Error; err != nil {
		t.Fatal(err)
	}
	var accountAfterQuery model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountAfterQuery).Error; err != nil {
		t.Fatal(err)
	}
	if afterQueryTasks != tasksBefore || afterQueryOrders != ordersBefore || accountAfterQuery.AvailableMicrocredits != accountBeforeQuery.AvailableMicrocredits || accountAfterQuery.ReservedMicrocredits != accountBeforeQuery.ReservedMicrocredits {
		t.Fatalf("audio query had side effects: tasks %d→%d orders %d→%d credits %+v→%+v", tasksBefore, afterQueryTasks, ordersBefore, afterQueryOrders, accountBeforeQuery, accountAfterQuery)
	}
	detailsOut, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"audio","view":"details","detailSelectionIds":["`+candidate.SelectionID+`"],"referenceNodeIds":["character-card"]}`)
	if err != nil {
		t.Fatalf("audio details failed: %v", err)
	}
	details, ok := detailsOut.(*cloudAgentModelQueryResult)
	if !ok || len(details.Models) != 1 || details.Models[0].Details == nil {
		t.Fatalf("audio details shape: %#v", detailsOut)
	}
	detail := details.Models[0].Details
	if detail.ParameterContract != "not_structured" || !strings.Contains(detail.ParameterContractNote, "音色") || detail.OptionConstraints != nil {
		t.Fatalf("audio parameter contract: %+v", detail)
	}
	args := cloudAgentMediaArgs{Mode: "audio", Prompt: "你好，测试音频", SelectionID: candidate.SelectionID, SnapshotHash: cloudAgentCanvasHash(doc), NodeID: "audio-1", Title: "音频", ReferenceNodeIDs: []string{"character-card"}}
	specs, err := json.Marshal(candidate.EffectiveSpecs)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(specs, &args); err != nil {
		t.Fatal(err)
	}
	args.SelectionID, args.Mode, args.Prompt, args.NodeID, args.Title = candidate.SelectionID, "audio", "你好，测试音频", "audio-1", "音频"
	args.ReferenceNodeIDs, args.SnapshotHash = []string{"character-card"}, cloudAgentCanvasHash(doc)
	run, state := agentMediaRun(t, s, args, "request_approval")
	var fields map[string]any
	if err := json.Unmarshal([]byte(state.Calls[0].Function.Arguments), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey", "durationSeconds", "size", "quality", "sourceNodeId"} {
		delete(fields, key)
	}
	rawCall, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	state.Calls[0].Function.Arguments = string(rawCall)
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatal(err)
	}
	run, state = agentMediaBatchState(t, s, run.ID)
	if state.Approval == nil || state.Approval.Prepared == nil || state.Approval.Prepared.Selection == nil {
		t.Fatalf("audio approval missing: %+v", state.Events)
	}
	if state.Approval.Prepared.Selection.ChannelModelID != "audio-cm" {
		t.Fatalf("prepared selection: %+v", state.Approval.Prepared.Selection)
	}
	var afterPrepareTasks, afterPrepareOrders int64
	if err := db.Model(&model.Task{}).Where("type = ?", "canvas_audio").Count(&afterPrepareTasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type = ?", "canvas_audio")).Count(&afterPrepareOrders).Error; err != nil {
		t.Fatal(err)
	}
	if afterPrepareTasks != tasksBefore || afterPrepareOrders != ordersBefore {
		t.Fatalf("audio preparation had side effects: tasks %d→%d orders %d→%d", tasksBefore, afterPrepareTasks, ordersBefore, afterPrepareOrders)
	}
	var accountBeforeExecute model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountBeforeExecute).Error; err != nil {
		t.Fatal(err)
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
	var tasksAfter, ordersAfter int64
	if err := db.Model(&model.Task{}).Where("type = ?", "canvas_audio").Count(&tasksAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type = ?", "canvas_audio")).Count(&ordersAfter).Error; err != nil {
		t.Fatal(err)
	}
	if tasksAfter != tasksBefore+1 || ordersAfter != ordersBefore+1 {
		t.Fatalf("expected exactly one audio task/order, tasks %d→%d orders %d→%d", tasksBefore, tasksAfter, ordersBefore, ordersAfter)
	}
	orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{task.ID})
	if err != nil || len(orders) != 1 || orders[task.ID].AmountMicrocredits != candidate.Quote.AmountMicrocredits {
		t.Fatalf("audio reservation: %+v quote=%d err=%v", orders, candidate.Quote.AmountMicrocredits, err)
	}
	var accountAfter model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountAfter).Error; err != nil {
		t.Fatal(err)
	}
	if delta := accountAfter.ReservedMicrocredits - accountBeforeExecute.ReservedMicrocredits; delta != candidate.Quote.AmountMicrocredits {
		t.Fatalf("audio reservation %d differs from quote %d: before=%+v after=%+v", delta, candidate.Quote.AmountMicrocredits, accountBeforeExecute, accountAfter)
	}
}
