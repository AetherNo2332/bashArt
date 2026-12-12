package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

	"bytes"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

// canvasPlanStateFixture 构造一条走真实检查点事务的 canvas 多步写调用：
// edit 是写、pwd 是读，编译后有两步；账本版本由参数决定成败。
func canvasPlanStateFixture(t *testing.T, ledger *canvasruntime.CanvasReadLedger) (*Host, *model.CloudAgentExecution, *cloudAgentRuntime, []byte) {
	t.Helper()
	s, db := canvasCommandFixture(t)
	// 检查点事务会解析运行时策略；测试 Service 是字面量，需补上无 Redis 的协调器。
	s.platform = platform.New(s.repo, platform.NewCoordinatorWithRedis(nil, "canvas-plan-state-test"), platformHost{svc: s})
	req := agentTestRequest()
	req.PermissionMode = "auto"
	created, err := s.CreateCloudAgentRun(context.Background(), "user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	call := canvasCommandCall(t, "edit ./submap-1/text-1/content.txt 计划写入 && pwd", "")
	// 经 Pi 桥准入这条调用，拿到与生产同形的运行态（含冻结 policy 快照与第一步合同），
	// 否则 cloudAgentSave 会因空 policy / 首步等待态拒绝保存。
	run, stateValue := agentStagePiOutputForTest(t, s, db, created.ID, "", []cloudAgentCall{call})
	state := &stateValue
	state.CanvasRead = ledger
	callsBefore, err := json.Marshal(state.Calls)
	if err != nil {
		t.Fatal(err)
	}
	return s, run, state, callsBefore
}

func requireCallsUnchanged(t *testing.T, before []byte, state *cloudAgentRuntime) {
	t.Helper()
	after, err := json.Marshal(state.Calls)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("state.Calls 逐字变化：\n before=%s\n after =%s", before, after)
	}
}

func TestCanvasPlanStateAdvancesAfterSuccessfulCheckpoint(t *testing.T) {
	fresh := &canvasruntime.CanvasReadLedger{Version: canvasruntime.CloudAgentReadFreshnessVersion, Revision: 1}
	s, run, state, callsBefore := canvasPlanStateFixture(t, fresh)
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	state.CanvasRead.Revision = canvas.Revision
	if err := s.checkpointCloudAgentToolCall(run, state, state.Calls[0], true); err != nil {
		t.Fatalf("多步计划应成功结算：%v", err)
	}
	if state.CanvasPlanState == nil {
		t.Fatal("成功结算后 CanvasPlanState 必须已写入")
	}
	if state.CanvasPlanState.Cursor != 2 || state.CanvasPlanState.Status != "ok" {
		t.Fatalf("游标应推进到 2 步末尾：%#v", state.CanvasPlanState)
	}
	if len(state.CanvasPlanState.Ops) != 2 {
		t.Fatalf("应记录两条 op 状态：%#v", state.CanvasPlanState)
	}
	encoded, err := json.Marshal(state.CanvasPlanState)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"revision", "snapshothash", "currentrevision", "canvasrevision"} {
		if bytes.Contains(bytes.ToLower(encoded), []byte(token)) {
			t.Fatalf("PlanState JSON 出现令牌 %s：%s", token, encoded)
		}
	}
	requireCallsUnchanged(t, callsBefore, state)
}

func TestCanvasPlanStateUnchangedWhenCheckpointFails(t *testing.T) {
	stale := &canvasruntime.CanvasReadLedger{Version: canvasruntime.CloudAgentReadFreshnessVersion + 1, Revision: 1}
	s, run, state, callsBefore := canvasPlanStateFixture(t, stale)
	before := canvasPayloadJSON(t, s)
	if err := s.checkpointCloudAgentToolCall(run, state, state.Calls[0], true); err != nil {
		t.Fatalf("业务拒绝应保存失败回执供修正: %v", err)
	}
	if canvasPayloadJSON(t, s) != before {
		t.Fatal("过期账本导致画布写入")
	}
	if state.CallIndex != 1 {
		t.Fatal("没有结算业务失败回执")
	}
	if state.CanvasPlanState != nil {
		t.Fatalf("结算失败时游标不得推进：%#v", state.CanvasPlanState)
	}
	requireCallsUnchanged(t, callsBefore, state)
}
