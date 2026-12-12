package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

// canvasOpApprovalFixture 走真实 Pi 准入 + 4AI 审批闸门，命令含 dataWrite 与 destructive 各一条。
func canvasOpApprovalFixture(t *testing.T) (*Host, *model.CloudAgentExecution, *cloudAgentRuntime, []byte) {
	t.Helper()
	s, db := canvasCommandFixture(t)
	s.platform = platform.New(s.repo, platform.NewCoordinatorWithRedis(nil, "canvas-op-approval-test"), platformHost{svc: s})
	req := agentTestRequest()
	req.PermissionMode = "auto"
	created, err := s.CreateCloudAgentRun(context.Background(), "user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	call := canvasCommandCall(t, "edit ./submap-1/text-1/content.txt 批准后写入 && rm ./image-9/", "")
	run, stateValue := agentStagePiOutputForTest(t, s, db, created.ID, "", []cloudAgentCall{call})
	state := &stateValue
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	state.CanvasRead = &canvasruntime.CanvasReadLedger{Version: canvasruntime.CloudAgentReadFreshnessVersion, Revision: canvas.Revision}
	callsBefore, err := json.Marshal(state.Calls)
	if err != nil {
		t.Fatal(err)
	}
	return s, run, state, callsBefore
}

func TestCanvasOpApprovalPreparesStableIDsAndKeepsCalls(t *testing.T) {
	s, run, state, callsBefore := canvasOpApprovalFixture(t)
	if err := s.requestCloudAgentWriteApproval(run, state, state.Calls[0]); err != nil {
		t.Fatalf("审批准备失败: %v", err)
	}
	if state.Approval == nil || state.CanvasPlanState == nil {
		t.Fatalf("审批与 PlanState 必须已落盘: approval=%v plan=%v", state.Approval, state.CanvasPlanState)
	}
	if state.CanvasPlanState.Status != "" || state.CanvasPlanState.Cursor != 0 {
		t.Fatalf("准备期不得认领或执行 dataWrite: %#v", state.CanvasPlanState)
	}
	if state.CanvasPlanState.DecisionFor("op-2") != "" {
		t.Fatal("destructive op-2 应等待逐项决策")
	}
	found := false
	for _, item := range state.Approval.Preview.Items {
		if item.OpID == "op-2" {
			found = true
		}
	}
	if !found {
		t.Fatalf("审批卡必须带稳定 op-2: %#v", state.Approval.Preview.Items)
	}
	requireCallsUnchanged(t, callsBefore, state)
}

func TestCanvasOpApprovalRejectDoesNotTerminateRun(t *testing.T) {
	s, run, state, callsBefore := canvasOpApprovalFixture(t)
	if err := s.requestCloudAgentWriteApproval(run, state, state.Calls[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.DecideCloudAgentOpApproval("user", run.ID, state.Approval.ID, "op-2", "reject", ""); err != nil {
		t.Fatalf("逐 op 拒绝失败: %v", err)
	}
	latest, err := s.repo.CloudAgent("user", run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Status != "waiting_approval" {
		t.Fatalf("逐 op 拒绝不得置 run 终态: %s", latest.Status)
	}
	decoded, err := cloudAgentDecode(latest)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.CanvasPlanState.DecisionFor("op-2") != "reject" {
		t.Fatalf("逐 op 拒绝未持久化: %#v", decoded.CanvasPlanState)
	}
	requireCallsUnchanged(t, callsBefore, state)
}

func TestCanvasOpApprovalWholeBatchRequiresAllDecisions(t *testing.T) {
	s, run, state, callsBefore := canvasOpApprovalFixture(t)
	if err := s.requestCloudAgentWriteApproval(run, state, state.Calls[0]); err != nil {
		t.Fatal(err)
	}
	if err := s.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err == nil {
		t.Fatal("尚有 op 未逐项决策时，整卡不得放行（整批零执行）")
	}
	requireCallsUnchanged(t, callsBefore, state)
}
