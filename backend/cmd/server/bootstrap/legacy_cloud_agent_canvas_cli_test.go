package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/platform"
)

// TestCLISessionIdentityCreated 证明 CLI 不再用硬编码 run id：每次会话建立真实
// 4AI 运行身份，RuntimeRunID 等于该 run 的 ID，且不进 Pi worker 领取链。
func TestCLISessionIdentityCreated(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	result, err := s.ExecuteCanvasCommand("user", "agent-canvas", "", "pwd")
	if err != nil {
		t.Fatalf("CLI 执行失败: %v", err)
	}
	if result.SessionID == "" || result.SessionID == "canvas-cli" {
		t.Fatalf("CLI 会话身份无效: %q", result.SessionID)
	}
	run, err := s.repo.CloudAgent("user", result.SessionID)
	if err != nil {
		t.Fatalf("CLI 会话未落为真实 run: %v", err)
	}
	if run.Engine != canvasCLIEngine || run.CanvasID != "agent-canvas" {
		t.Fatalf("CLI run 形态不符: engine=%s canvas=%s", run.Engine, run.CanvasID)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatalf("CLI 会话检查点不可恢复: %v", err)
	}
	if state.RuntimeRunID != run.ID {
		t.Fatalf("RuntimeRunID 不取会话 ID: %q != %q", state.RuntimeRunID, run.ID)
	}

	again, err := s.ExecuteCanvasCommand("user", "agent-canvas", result.SessionID, "pwd")
	if err != nil {
		t.Fatalf("CLI 续接失败: %v", err)
	}
	if again.SessionID != result.SessionID {
		t.Fatalf("续接换了会话身份: %q != %q", again.SessionID, result.SessionID)
	}
}

// TestCLIRegisterReceiptSameSourceAsAgent 证明终端回执就是 canonical tool message
// 的 content 原文，且两者都经 cloudAgentReceiptForAgent 统一投影出口。
func TestCLIRegisterReceiptSameSourceAsAgent(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	result, err := s.ExecuteCanvasCommand("user", "agent-canvas", "", "ls")
	if err != nil {
		t.Fatalf("CLI 执行失败: %v", err)
	}
	run, err := s.repo.CloudAgent("user", result.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, message := range state.Canonical.Messages {
		if stringValue(message["role"]) == "tool" && stringValue(message["content"]) == result.Receipt {
			found = true
		}
	}
	if !found {
		t.Fatalf("CLI 回执不是 canonical tool message 原文: %s", result.Receipt)
	}
	var receipt map[string]any
	if err := json.Unmarshal([]byte(result.Receipt), &receipt); err != nil {
		t.Fatalf("回执不是合法 JSON: %v", err)
	}
	if _, exists := receipt["output"]; !exists {
		t.Fatalf("回执缺少 output: %#v", receipt)
	}
	for key := range receipt {
		if strings.Contains(strings.ToLower(key), "snapshot") {
			t.Fatalf("回执泄漏版本令牌字段: %s", key)
		}
	}
	projected, err := json.Marshal(canvasruntime.CloudAgentReceiptForAgent("canvas", receipt, nil))
	if err != nil {
		t.Fatal(err)
	}
	if string(projected) != result.Receipt {
		t.Fatalf("投影出口与终端回执不一致:\n%s\n%s", projected, result.Receipt)
	}
}

// TestCLIWriteGoesThroughSameApprovalGate 证明 CLI 的破坏性写命令不会绕过审批：
// 命令先挂起为 waiting_approval，画布保持原样；逐 op + 整卡批准后同一会话续接才落库。
func TestCLIWriteGoesThroughSameApprovalGate(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	s.platform = platform.New(s.repo, platform.NewCoordinatorWithRedis(nil, "canvas-cli-approval-test"), platformHost{svc: s})

	read, err := s.ExecuteCanvasCommand("user", "agent-canvas", "", `tool canvas_get_state {"view":"edit","connections":"incident","nodeIds":["image-9"]}`)
	if err != nil || read.Status != "ok" {
		t.Fatalf("CLI 真实读取失败: %+v %v", read, err)
	}
	pending, err := s.ExecuteCanvasCommand("user", "agent-canvas", read.SessionID, "rm ./image-9/")
	if err != nil {
		t.Fatalf("CLI 写命令失败: %v", err)
	}
	if pending.Status != "waiting_approval" || pending.ApprovalID == "" {
		t.Fatalf("破坏性写命令必须进入审批闸门: %+v", pending)
	}
	run, err := s.repo.CloudAgent("user", pending.SessionID)
	if err != nil || run.Status != "waiting_approval" {
		t.Fatalf("CLI run 未挂起审批: status=%v err=%v", run, err)
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mustAppCanvasJSON(t, s.repo, canvas), "image-9") {
		t.Fatal("审批前画布已被改写")
	}

	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	if state.Approval == nil || state.CanvasPlanState == nil {
		t.Fatal("审批卡与逐 op 计划必须落盘")
	}
	for _, entry := range state.CanvasPlanState.Ops {
		if entry.Status != plan.StatusPending || entry.Decision != "" {
			continue
		}
		if err := s.DecideCloudAgentOpApproval("user", run.ID, state.Approval.ID, entry.ID, "approve", ""); err != nil {
			t.Fatalf("逐 op 批准失败: %v", err)
		}
	}
	if err := s.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err != nil {
		t.Fatalf("整卡批准失败: %v", err)
	}
	applied, err := s.ExecuteCanvasCommand("user", "agent-canvas", pending.SessionID, "rm ./image-9/")
	if err != nil {
		t.Fatalf("审批后续接失败: %v", err)
	}
	if applied.Status != "ok" || applied.SessionID != pending.SessionID {
		t.Fatalf("审批后未按同一会话结算: %+v", applied)
	}
	// 逐 op 决定与整卡决定都由 4AI 的 DecideCloudAgentApproval 落盘，CLI 没有
	// 自己的审批表；恢复后的计划必须带同一批稳定 op 身份与决定。
	resumed, err := s.repo.CloudAgent("user", pending.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	state, err = cloudAgentDecode(resumed)
	if err != nil {
		t.Fatal(err)
	}
	if state.CanvasPlanState == nil || len(state.CanvasPlanState.Decisions) == 0 {
		t.Fatal("CLI 续接后未保留 4AI 逐 op 审批决定")
	}
	for _, entry := range state.CanvasPlanState.Ops {
		if entry.Decision != "approve" {
			t.Fatalf("审批决定未复用 4AI 状态机: %#v", entry)
		}
	}
}

// TestCLIToolRunsThroughSameReceiptOutlet 证明工具面调用同样落到 canonical tool message。
func TestCLIToolRunsThroughSameReceiptOutlet(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	result, err := s.ExecuteCanvasCommand("user", "agent-canvas", "", `model list {"mode":"video"}`)
	if err != nil {
		t.Fatalf("工具调用失败: %v", err)
	}
	if result.Status != "ok" || result.Receipt == "" {
		t.Fatalf("工具调用无回执: %+v", result)
	}
	if strings.Contains(result.Receipt, "snapshotHash") {
		t.Fatalf("工具回执泄漏令牌: %s", result.Receipt)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result.Receipt), &parsed); err != nil {
		t.Fatalf("工具回执不是 JSON: %v", err)
	}
	if _, ok := parsed["error"]; ok {
		t.Fatalf("工具调用失败: %s", result.Receipt)
	}
}
