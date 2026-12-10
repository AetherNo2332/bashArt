package bootstrap

import (
	"context"
	"testing"

	"yingce/backend/internal/model"
)

func TestAgentMessageDeferredWaitsForTargetActivation(t *testing.T) {
	s, db, root := reliableAgentRoot(t)
	finishConversationTestRun(t, db, root.ID)
	input := queueTestInput(root.ID, "deferred-message", "interject")
	input.InheritRunConfiguration, input.DeferUntilNextTurn = true, true
	receipt, err := s.sendAgentConversationMessage("user", root.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if n, err := s.DispatchAgentMessages(10); err != nil || n != 0 {
			t.Fatalf("延迟消息主动起轮: n=%d err=%v", n, err)
		}
	}
	row, err := s.repo.AgentQueuedMessage("user", root.ID, receipt.MessageID)
	if err != nil || row.Mode != "deferred" || row.Status != "queued" {
		t.Fatalf("延迟语义未持久化: %#v %v", row, err)
	}
	changed := input
	changed.Request.Prompt = "同一身份的另一条正文"
	if _, err := s.sendAgentConversationMessage("user", root.ID, changed); err == nil {
		t.Fatal("不同正文复用了消息身份")
	}
	req := agentTestRequest()
	req.IdempotencyKey, req.Prompt = "activate-target", "用户开启下一轮"
	child, err := s.CreateCloudAgentRun(context.Background(), "user", req, root.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Loading the target queue and the ordinary scheduler are restart-safe;
	// neither requires the sender's in-memory state.
	if _, err := s.AgentMessageQueue("user", root.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.DispatchAgentMessages(10); err != nil || n != 1 {
		t.Fatalf("目标激活后未投递: %d %v", n, err)
	}
	row, err = s.repo.AgentQueuedMessage("user", root.ID, receipt.MessageID)
	if err != nil || row.Status != "interjected" || row.RunID != child.ID {
		t.Fatalf("没有复用持久插话链: %#v %v", row, err)
	}
	var count int64
	if err := db.Model(&model.CloudAgentExecution{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("消息另起重复运行: %d %v", count, err)
	}
}
