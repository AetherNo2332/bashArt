package plan

import (
	"bytes"
	"encoding/json"
	"testing"
)

// TestOpNStableIdentity 覆盖稳定 op-N 身份、逐项决策与结算幂等，以及状态 JSON 零令牌。
func TestOpNStableIdentity(t *testing.T) {
	state := &PlanState{PlanID: "call-1"}
	state.Record("op-1", StatusOK, "")
	state.Decide("op-2", "reject")

	if state.entry("op-1").Status != StatusOK {
		t.Fatal("op-1 必须标记为已落库结算")
	}
	if state.entry("op-2").Status == StatusOK {
		t.Fatal("仅拒绝的 op-2 不应被标记为落库")
	}
	if state.DecisionFor("op-2") != "reject" {
		t.Fatalf("逐项拒绝未记录: %#v", state)
	}
	if state.DecisionFor("op-1") != "" {
		t.Fatal("未决策的 op 应返回空串")
	}

	// 重复结算/决策幂等，不产生重复条目。
	state.Record("op-1", StatusOK, "")
	state.Decide("op-2", "reject")
	if len(state.Ops) != 2 {
		t.Fatalf("重复操作不应追加条目，实际 %d: %#v", len(state.Ops), state.Ops)
	}

	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"revision", "snapshothash", "currentrevision", "result"} {
		if bytes.Contains(bytes.ToLower(encoded), []byte(token)) {
			t.Fatalf("PlanState 出现禁止字段 %s: %s", token, encoded)
		}
	}

	var restored PlanState
	if err := json.Unmarshal(encoded, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.entry("op-1").Status != StatusOK || restored.DecisionFor("op-2") != "reject" {
		t.Fatalf("恢复后结算/决策丢失: %s", encoded)
	}
}

func TestIsOpApprovalID(t *testing.T) {
	for _, id := range []string{"op-1", "op-12", "op-100"} {
		if !IsOpApprovalID(id) {
			t.Fatalf("%s 应识别为稳定 op-N", id)
		}
	}
	for _, id := range []string{"", "op-", "op-x", "run-1-op-2", "call-1-op-1"} {
		if IsOpApprovalID(id) {
			t.Fatalf("%s 不应识别为稳定 op-N", id)
		}
	}
}
