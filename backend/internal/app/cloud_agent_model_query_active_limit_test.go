package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"yingce/backend/internal/model"
)

func cloudAgentPublicMediaCall(t *testing.T, s *Service, generate cloudAgentMediaArgs) (*model.CloudAgentExecution, cloudAgentRuntime) {
	t.Helper()
	run, state := agentMediaRun(t, s, generate, "auto")
	var fields map[string]any
	if err := json.Unmarshal([]byte(state.Calls[0].Function.Arguments), &fields); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"logicalModelId", "channelId", "channelModelKey"} {
		delete(fields, key)
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	state.Calls[0].Function.Arguments = string(raw)
	return run, state
}

// 活跃任务达到上限时，公开 model_list/共享报价仍返回真实价格；创建层用 typed prepare +
// 真实 CreateTask 取证 active-limit 拒绝（不覆盖 tool_failed 分类），释放容量后同规格创建成功且预留等于报价。
func TestCloudAgentModelQueryWhenActiveTaskLimitReached(t *testing.T) {
	s, db, args := agentMediaFixture(t)
	policy, err := s.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	limit := policy.Task.ActiveTaskLimit
	if limit < 1 {
		t.Fatalf("unexpected active task limit: %d", limit)
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := creationDocument(canvas.PayloadJSON)
	if err != nil {
		t.Fatal(err)
	}
	query := `{"mode":"video","referenceNodeIds":["hero","cat"],"size":"9:16","durationSeconds":5,"videoGenerateAudio":false}`
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	first := out.(*cloudAgentModelQueryResult)
	if len(first.Models) == 0 || first.Models[0].Quote == nil {
		t.Fatalf("initial query has no priced candidate: %+v", first)
	}
	candidate := first.Models[0]
	resolved, err := s.resolveCloudAgentSelectionID("user", candidate.SelectionID)
	if err != nil {
		t.Fatal(err)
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
	generate.SnapshotHash = cloudAgentCanvasHash(doc)
	run, state := cloudAgentPublicMediaCall(t, s, generate)
	for index := 0; index < limit; index++ {
		task := &model.Task{ID: fmt.Sprintf("active-%d", index), UserID: "user", Type: "canvas_image", Status: model.TaskStatusQueued, Prompt: "占位", InputJSON: "{}"}
		if err := db.Create(task).Error; err != nil {
			t.Fatal(err)
		}
	}
	if active, err := s.repo.ActiveTaskCountForUser("user"); err != nil || active != int64(limit) {
		t.Fatalf("active task fixture: %d %v", active, err)
	}
	var tasksBefore, ordersBefore int64
	if err := db.Model(&model.Task{}).Count(&tasksBefore).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Count(&ordersBefore).Error; err != nil {
		t.Fatal(err)
	}
	var accountBefore model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountBefore).Error; err != nil {
		t.Fatal(err)
	}
	typed := generate
	typed.SelectionID, typed.ChannelID, typed.ChannelModelKey = "", resolved.ChannelID, resolved.ChannelModelKey
	againOut, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	again := againOut.(*cloudAgentModelQueryResult)
	if len(again.Models) == 0 || again.Models[0].Quote == nil || again.Models[0].Quote.AmountMicrocredits <= 0 {
		t.Fatalf("model_list returned no real quote at active limit: %+v", again)
	}
	if again.Models[0].Quote.AmountMicrocredits != candidate.Quote.AmountMicrocredits {
		t.Fatalf("quote changed under active limit: %d vs %d", again.Models[0].Quote.AmountMicrocredits, candidate.Quote.AmountMicrocredits)
	}
	intent, _, err := s.cloudAgentModelIntentWithSpecs("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	quote, err := s.QuoteChannelModel("user", ChannelModelQuoteRequest{ChannelID: resolved.ChannelID, ModelKey: resolved.ChannelModelKey, Intent: *intent})
	if err != nil || quote == nil || quote.AmountMicrocredits != candidate.Quote.AmountMicrocredits {
		t.Fatalf("shared quote differs: %+v %v want %d", quote, err, candidate.Quote.AmountMicrocredits)
	}
	request, _, prepErr := s.prepareCloudAgentInternalMedia(run, &state, agentMediaCall(typed), typed)
	if prepErr != nil {
		t.Fatalf("prepare at active limit failed: %v", prepErr)
	}
	if _, createErr := s.CreateTask("user", request); createErr == nil {
		t.Fatal("CreateTask accepted generation at active task limit")
	} else if !cloudAgentActiveTaskLimitError(createErr) {
		t.Fatalf("unexpected generation rejection: %v", createErr)
	}
	var tasksAfter, ordersAfter int64
	if err := db.Model(&model.Task{}).Count(&tasksAfter).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Count(&ordersAfter).Error; err != nil {
		t.Fatal(err)
	}
	var accountAfter model.CreditAccount
	if err := db.Where("user_id = ?", "user").First(&accountAfter).Error; err != nil {
		t.Fatal(err)
	}
	if tasksBefore != tasksAfter || ordersBefore != ordersAfter || accountBefore.AvailableMicrocredits != accountAfter.AvailableMicrocredits || accountBefore.ReservedMicrocredits != accountAfter.ReservedMicrocredits {
		t.Fatalf("rejection had side effects: tasks %d→%d orders %d→%d credits %d/%d→%d/%d", tasksBefore, tasksAfter, ordersBefore, ordersAfter, accountBefore.AvailableMicrocredits, accountBefore.ReservedMicrocredits, accountAfter.AvailableMicrocredits, accountAfter.ReservedMicrocredits)
	}
	if err := db.Where("id LIKE ?", "active-%").Delete(&model.Task{}).Error; err != nil {
		t.Fatal(err)
	}
	released := generate
	released.SelectionID, released.ChannelID, released.ChannelModelKey = "", resolved.ChannelID, resolved.ChannelModelKey
	releasedRequest, _, releasedErr := s.prepareCloudAgentInternalMedia(run, &state, agentMediaCall(released), released)
	if releasedErr != nil {
		t.Fatalf("prepare after release failed: %v", releasedErr)
	}
	task, err := s.CreateTask("user", releasedRequest)
	if err != nil {
		t.Fatalf("generation after release failed: %v", err)
	}
	orders, err := s.repo.BillingOrdersByTaskIDs("user", []string{task.ID})
	if err != nil || len(orders) != 1 {
		t.Fatalf("reservation orders: %+v %v", orders, err)
	}
	if orders[task.ID].AmountMicrocredits != quote.AmountMicrocredits {
		t.Fatalf("reservation %d differs from quote %d", orders[task.ID].AmountMicrocredits, quote.AmountMicrocredits)
	}
}
