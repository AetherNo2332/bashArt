package bootstrap

import (
	"context"
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// Exercise the actual conversation tool entry and ordinary persistent queue,
// rather than only testing request assembly or calling preset expansion alone.
func replayConversationPresetAdmission(t *testing.T) {
	s, db := agentRunFixture(t)
	selectionDataDir = s.dataDir
	t.Cleanup(func() { selectionDataDir = "" })
	seedSelectionSkillFor(t, s, db, "user", "recipe", 1024, false, 1)
	seedReplayPresetVersion(t, db, "recipe", "frozen", "canvas_get_state", false)
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	updateAppCanvasDoc(t, db, canvas, `{"nodes":[{"id":"source","type":"text","title":"正文","metadata":{"content":"子会话输入"}}],"connections":[]}`)
	req := agentTestRequest()
	req.SkillIDs = []string{"recipe"}
	parent, err := s.CreateCloudAgentRun(context.Background(), "user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := s.repo.CloudAgent("user", parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	call := piAgentTestCall("create-recipe", "conversation_create",
		`{"name":"配方子会话","prompt":"分析子会话内容","taskProfile":"edit","prewarm":"cat ./source/content.txt"}`)
	child, err := s.cloudAgentConversationCreate(run, &state, call)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.cloudAgentConversationCreate(run, &state, call)
	if err != nil || child.RunID != replay.RunID {
		t.Fatalf("conversation creation was not idempotent: %+v %v", replay, err)
	}
	childRun, err := s.repo.CloudAgent("user", child.RunID)
	if err != nil {
		t.Fatal(err)
	}
	childState, err := cloudAgentDecode(childRun)
	if err != nil {
		t.Fatal(err)
	}
	if childState.Request.TaskProfile != "edit" || strings.TrimSpace(string(childState.Request.Prewarm)) == "" ||
		len(childState.Skills) != 1 || childState.Skills[0].VersionID != "recipe-frozen" ||
		childState.ResolvedFingerprint == "" || childState.CanvasRead == nil ||
		childState.CanvasRead.TargetFields["source"]["content"] == "" ||
		childRun.Title != "配方子会话" ||
		s.cloudAgentConversationParentID(childRun, &childState) != parent.ConversationID {
		t.Fatalf("child lost frozen recipe, native Skill source or prewarm read authority: %+v", childState.Request)
	}
	prewarmResults := 0
	for _, message := range childState.Canonical.Messages {
		if stringField(message, "role") == "tool" {
			prewarmResults++
		}
	}
	if prewarmResults != 1 {
		t.Fatalf("expected one ordinary prewarm result, got %d", prewarmResults)
	}
	status, err := s.cloudAgentConversationStatus(run, &state)
	if err != nil || !strings.Contains(mustJSON(status), "配方子会话") {
		t.Fatalf("conversation_status lost the created child: %v %v", status, err)
	}
	denied := piAgentTestCall("elevate", "conversation_create",
		`{"name":"越权子会话","prompt":"不能提升权限","permissionMode":"auto"}`)
	if _, err := s.cloudAgentConversationCreate(run, &state, denied); err == nil {
		t.Fatal("child permission exceeded parent permission")
	}
	completePiRunWithAssistantForTest(t, s, child.RunID, "首轮完成")
	send := piAgentTestCall("send-recipe", "conversation_send", `{"to":"配方子会话","text":"继续处理下一段"}`)
	first, err := s.cloudAgentConversationSend(run, &state, send)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.cloudAgentConversationSend(run, &state, send)
	if err != nil || stringField(first.(map[string]any), "messageId") != stringField(second.(map[string]any), "messageId") {
		t.Fatalf("message retry duplicated delivery: %v %v", second, err)
	}
	if _, err := s.DispatchAgentMessages(10); err != nil {
		t.Fatal(err)
	}
	latest, err := s.repo.LatestAgentConversationRun("user", child.ConversationID)
	if err != nil || latest.ID == child.RunID {
		t.Fatalf("message did not start a new turn: %+v %v", latest, err)
	}
	latest, err = s.repo.CloudAgent("user", latest.ID)
	if err != nil {
		t.Fatal(err)
	}
	next, err := cloudAgentDecode(latest)
	if err != nil {
		t.Fatal(err)
	}
	if next.Request.Prewarm != "" || len(next.Request.PrewarmItems) != 0 ||
		next.Request.TaskProfile != "edit" || len(next.Skills) != 1 ||
		next.Skills[0].VersionID != "recipe-frozen" || next.RunContext == nil ||
		next.RunContext.Conversation == nil || next.RunContext.Conversation.Name != "配方子会话" {
		t.Fatalf("continuation reran prewarm or lost its frozen recipe: %+v", next.Request)
	}
	var queued int64
	if err := db.Model(&model.AgentQueuedMessage{}).Where("id = ?", stringField(first.(map[string]any), "messageId")).Count(&queued).Error; err != nil || queued != 1 {
		t.Fatalf("expected one durable queued message, got %d %v", queued, err)
	}
	assertReservationInvariant(t, db, "user")
}
