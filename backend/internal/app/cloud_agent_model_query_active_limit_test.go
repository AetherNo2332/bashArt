package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"yingce/backend/internal/model"
)

// 活跃任务达到上限时，model_list 与共享报价仍返回真实价格；真实生成仍被并发限制拒绝，
// 查询/报价不产生任务、账单或预留变动。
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
	canvas, _ := s.repo.CanvasProjectForUser("user", "agent-canvas")
	doc, _ := creationDocument(canvas.PayloadJSON)
	generate := args
	generate.SelectionID, generate.ChannelID, generate.ChannelModelKey = "", "", ""
	generate.SnapshotHash = cloudAgentCanvasHash(doc)
	run, state := agentMediaRun(t, s, generate, "auto")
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
	query := `{"mode":"video","referenceNodeIds":["hero","cat"],"size":"9:16","durationSeconds":5,"videoGenerateAudio":false}`
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatalf("model_list failed at active limit: %v", err)
	}
	catalog := out.(*cloudAgentModelQueryResult)
	if len(catalog.Models) == 0 || catalog.Models[0].Quote == nil || catalog.Models[0].Quote.AmountMicrocredits <= 0 {
		t.Fatalf("model_list returned no real quote at active limit: %+v", catalog)
	}
	quote, err := s.QuoteChannelModel("user", ChannelModelQuoteRequest{ChannelID: "channel", ModelKey: "seedance-test", Intent: ModelRequestIntent{Capability: "video", Options: map[string]any{"videoSeconds": "5", "size": "9:16"}}})
	if err != nil || quote == nil || quote.AmountMicrocredits <= 0 {
		t.Fatalf("shared quote failed at active limit: %+v %v", quote, err)
	}
	if quote.AmountMicrocredits != catalog.Models[0].Quote.AmountMicrocredits {
		t.Fatalf("query quote %d differs from shared quote %d", catalog.Models[0].Quote.AmountMicrocredits, quote.AmountMicrocredits)
	}
	if _, _, err := s.prepareCloudAgentInternalMedia(run, &state, agentMediaCall(generate), generate); err == nil {
		t.Fatal("prepare must reject generation at active task limit")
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
		t.Fatalf("query/quote had side effects: tasks %d→%d orders %d→%d credits %d/%d→%d/%d", tasksBefore, tasksAfter, ordersBefore, ordersAfter, accountBefore.AvailableMicrocredits, accountBefore.ReservedMicrocredits, accountAfter.AvailableMicrocredits, accountAfter.ReservedMicrocredits)
	}
	_ = json.Marshal
}
