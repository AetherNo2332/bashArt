package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"yingce/backend/internal/model"
)

type storyboardQueryReceipt struct {
	Groups []struct {
		RowIDs    []string       `json:"rowIds"`
		RowCount  int            `json:"rowCount"`
		RowStatus string         `json:"quoteStatus"`
		Resolved  map[string]any `json:"resolvedSpecs"`
		Catalog   struct {
			Models []struct {
				SelectionID    string         `json:"selectionId"`
				EffectiveSpecs map[string]any `json:"effectiveSpecs"`
				Quote          struct {
					AmountMicrocredits int64 `json:"amountMicrocredits"`
				} `json:"quote"`
			} `json:"models"`
		} `json:"catalog"`
	} `json:"groups"`
}

// 分镜单行公开查询→公开规格原样回填→generate_media→任务/账单/绑定一致。
func TestCloudAgentStoryboardRowQueryCreatesReservedTask(t *testing.T) {
	s, db, _, _ := storyboardMediaFixture(t)
	mediaTypes := []string{"canvas_video", "canvas_image", "canvas_audio"}
	var tasksBefore, ordersBefore int64
	if err := db.Model(&model.Task{}).Where("type IN ?", mediaTypes).Count(&tasksBefore).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type IN ?", mediaTypes)).Count(&ordersBefore).Error; err != nil {
		t.Fatal(err)
	}
	var account model.CreditAccount
	if err := db.Where("user_id = ?", "user").Find(&account).Error; err != nil {
		t.Fatal(err)
	}
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video","storyboardNodeId":"board","storyboardRowIds":["row"]}`)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var receipt storyboardQueryReceipt
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatalf("public response decode: %v", err)
	}
	if len(receipt.Groups) != 1 {
		t.Fatalf("storyboard groups: %s", raw)
	}
	group := receipt.Groups[0]
	if len(group.RowIDs) != 1 || group.RowIDs[0] != "row" || group.RowCount != 1 || group.RowStatus != "priced" {
		t.Fatalf("storyboard group identity: %+v", group)
	}
	if len(group.Catalog.Models) == 0 || group.Catalog.Models[0].Quote.AmountMicrocredits <= 0 {
		t.Fatalf("storyboard row candidate quote missing: %s", raw)
	}
	candidate := group.Catalog.Models[0]
	duration := 0
	switch value := group.Resolved["durationSeconds"].(type) {
	case float64:
		duration = int(value)
	case int:
		duration = value
	}
	if duration <= 0 {
		t.Fatalf("storyboard row duration missing: %s", raw)
	}
	resolved, err := s.resolveCloudAgentSelectionID("user", candidate.SelectionID)
	if err != nil {
		t.Fatal(err)
	}
	var afterQuery, afterQueryOrders int64
	if err := db.Model(&model.Task{}).Where("type IN ?", mediaTypes).Count(&afterQuery).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type IN ?", mediaTypes)).Count(&afterQueryOrders).Error; err != nil {
		t.Fatal(err)
	}
	if afterQuery != tasksBefore || afterQueryOrders != ordersBefore {
		t.Fatalf("query had side effects: tasks %d→%d orders %d→%d", tasksBefore, afterQuery, ordersBefore, afterQueryOrders)
	}
	var accountAfterQuery model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountAfterQuery).Error; err != nil {
		t.Fatal(err)
	}
	if accountAfterQuery.AvailableMicrocredits != account.AvailableMicrocredits || accountAfterQuery.ReservedMicrocredits != account.ReservedMicrocredits {
		t.Fatalf("query changed credits: before=%+v after=%+v", account, accountAfterQuery)
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	generate := map[string]any{}
	for key, value := range candidate.EffectiveSpecs {
		generate[key] = value
	}
	for _, key := range []string{"durationSeconds", "prompt", "referenceNodeIds", "sourceNodeId"} {
		delete(generate, key)
	}
	generate["mode"] = "video"
	generate["selectionId"] = candidate.SelectionID
	generate["snapshotHash"] = cloudAgentCanvasHash(doc)
	generate["title"] = "分镜行"
	generate["storyboardNodeId"] = "board"
	generate["storyboardRowId"] = "row"
	generateJSON, err := json.Marshal(generate)
	if err != nil {
		t.Fatal(err)
	}
	args := cloudAgentMediaArgs{Mode: "video", StoryboardNodeID: "board", StoryboardRowID: "row", SnapshotHash: cloudAgentCanvasHash(doc), Title: "分镜行"}
	run, state := agentMediaRun(t, s, args, "auto")
	parameters, disclosed := cloudAgentAdvertisedTool(&state, "generate_media")
	if !disclosed {
		t.Fatal("generate_media not disclosed for the run")
	}
	if err := validateCloudAgentToolArguments(parameters, string(generateJSON)); err != nil {
		t.Fatalf("generated public call invalid: %v (%s)", err, generateJSON)
	}
	state.Calls[0].Function.Arguments = string(generateJSON)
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
	if task.Type != "canvas_video" || task.Model != resolved.ChannelModelKey {
		t.Fatalf("task identity: type=%s model=%s want=%s", task.Type, task.Model, resolved.ChannelModelKey)
	}
	var input map[string]any
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		t.Fatal(err)
	}
	config, _ := input["config"].(map[string]any)
	if fmt.Sprint(config["channelId"]) != resolved.ChannelID || fmt.Sprint(config["channelModelKey"]) != resolved.ChannelModelKey || stringValue(config["priceTierId"]) == "" {
		t.Fatalf("task selection mismatch: config=%+v resolved=%+v", config, resolved)
	}
	var tier model.ChannelModelPriceTier
	if err := db.First(&tier, "id = ?", stringValue(config["priceTierId"])).Error; err != nil {
		t.Fatal(err)
	}
	if tier.ChannelModelID != resolved.ChannelModelID || !tier.Enabled || !tier.PriceConfigured {
		t.Fatalf("task tier not an enabled tier of the resolved record: tier=%+v resolved=%+v", tier, resolved)
	}
	if fmt.Sprint(config["videoSeconds"]) != fmt.Sprint(duration) {
		t.Fatalf("task duration %v differs from row fact %d", config["videoSeconds"], duration)
	}
	for _, key := range []string{"size", "quality", "videoGenerateAudio", "imageResolution"} {
		value, ok := candidate.EffectiveSpecs[key]
		if !ok {
			continue
		}
		actual := config[key]
		if key == "quality" {
			actual = config["vquality"]
			if actual == nil {
				actual = config["quality"]
			}
		}
		if fmt.Sprint(actual) != fmt.Sprint(value) {
			t.Fatalf("task %s=%v differs from public specs %v; config=%+v", key, actual, value, config)
		}
	}
	orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{task.ID})
	if err != nil || len(orders) != 1 || orders[task.ID].AmountMicrocredits != candidate.Quote.AmountMicrocredits {
		t.Fatalf("reservation orders: %+v quote=%d err=%v", orders, candidate.Quote.AmountMicrocredits, err)
	}
	binding, err := s.repo.CanvasTaskBinding(task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if binding.CanvasID != "agent-canvas" || binding.TargetNodeID != "board" {
		t.Fatalf("canvas task binding: %+v", binding)
	}
	project, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	afterDoc, err := creationDocument(project.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	nodes, _ := creationObjects(afterDoc["nodes"])
	board := nodes["board"]
	metadata, _ := board["metadata"].(map[string]any)
	storyboard, _ := metadata["storyboard"].(map[string]any)
	rows, _ := storyboard["rows"].([]any)
	if len(rows) == 0 {
		t.Fatalf("storyboard rows missing after generation: %+v", storyboard)
	}
	row, _ := rows[0].(map[string]any)
	if stringValue(row["taskId"]) != task.ID || stringValue(row["videoNodeId"]) == "" {
		t.Fatalf("storyboard row not bound to task: %+v", row)
	}
	var consumer map[string]any
	if err := json.Unmarshal([]byte(binding.ConsumerJSON), &consumer); err != nil {
		t.Fatal(err)
	}
	if stringValue(consumer["kind"]) != "storyboard" || stringValue(consumer["rowId"]) != "row" || stringValue(consumer["outputNodeId"]) != stringValue(row["videoNodeId"]) {
		t.Fatalf("binding consumer mismatch: %+v row=%+v", consumer, row)
	}
	var tasksAfter, ordersAfter int64
	if err := db.Model(&model.Task{}).Where("type IN ?", mediaTypes).Count(&tasksAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Where("task_id IN (?)", db.Model(&model.Task{}).Select("id").Where("type IN ?", mediaTypes)).Count(&ordersAfter).Error; err != nil {
		t.Fatal(err)
	}
	if tasksAfter != tasksBefore+1 || ordersAfter != ordersBefore+1 {
		t.Fatalf("expected exactly one media task/order, tasks %d→%d orders %d→%d", tasksBefore, tasksAfter, ordersBefore, ordersAfter)
	}
	var accountAfter model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountAfter).Error; err != nil {
		t.Fatal(err)
	}
	reservedDelta := accountAfter.ReservedMicrocredits - account.ReservedMicrocredits
	availableDelta := account.AvailableMicrocredits - accountAfter.AvailableMicrocredits
	if reservedDelta != availableDelta || reservedDelta < candidate.Quote.AmountMicrocredits {
		t.Fatalf("credit reservation mismatch: before=%+v after=%+v quote=%d", account, accountAfter, candidate.Quote.AmountMicrocredits)
	}
}
