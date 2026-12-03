package facade

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/plan"
)

// 本文件只测 A2 审批语义；所有原子动作由 fake 端口计数，不接触 4AI 实现。
type approvalCatalog struct{}

func (approvalCatalog) Known(name string) bool {
	return name == "cat" || name == "edit" || name == "rm" || name == "run"
}
func (approvalCatalog) Sensitive(name string) bool   { return name == "edit" }
func (approvalCatalog) Destructive(name string) bool { return name == "rm" }
func (approvalCatalog) ReadNames() []string          { return []string{"cat"} }
func (approvalCatalog) Action(name string) string    { return name }

type approvalCompiler struct{}

func (approvalCompiler) Compile(command string) ([]canvascommand.CompiledStep, error) {
	switch command {
	case "cat x":
		return []canvascommand.CompiledStep{{Name: "cat", Source: "cat x"}}, nil
	case "edit f v":
		return []canvascommand.CompiledStep{{Name: "edit", Source: "edit f v"}}, nil
	case "rm x":
		return []canvascommand.CompiledStep{{Name: "rm", Source: "rm x"}}, nil
	case "edit f v && rm x":
		return []canvascommand.CompiledStep{
			{Name: "edit", Source: "edit f v"},
			{Name: "rm", Source: "rm x", Connector: canvascommand.ConnectorAnd},
		}, nil
	}
	return nil, fmt.Errorf("unknown command %q", command)
}

type countingWrite struct {
	calls int
	ids   []string
}

func (w *countingWrite) Write(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) (any, error) {
	w.calls++
	w.ids = append(w.ids, call.ID)
	return "wrote", nil
}

type previewStub struct{}

func (previewStub) Prepare(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) (canvascommand.Preview, error) {
	return canvascommand.Preview{
		Kind: "canvas_mutation", Title: "确认", Description: "确认写入",
		Items: []canvascommand.PreviewItem{
			{Operation: "edit", Summary: "写字段"},
			{Operation: "rm", Summary: "删除节点"},
		},
	}, nil
}

func approvalContainer(write *countingWrite, freshness *canvascommand.Freshness) Container {
	return Container{
		Compiler:                 approvalCompiler{},
		Catalog:                  approvalCatalog{},
		Freshness:                testFreshness{revision: 7, ledger: freshness},
		Preview:                  previewStub{},
		Write:                    write,
		ExpectedFreshnessVersion: 6,
	}
}

func approvalRuntime() canvascommand.Context {
	return canvascommand.Context{UserID: "u", CanvasID: "c", Freshness: &canvascommand.Freshness{Version: 6, Revision: 7}}
}

func approvalCall() canvascommand.Call {
	return canvascommand.Call{ID: "call-1", Tool: "canvas", Arguments: json.RawMessage(`{"command":"edit f v && rm x"}`)}
}

func TestFacadePrepareApprovalHasNoWritesAndIssuesOpIDs(t *testing.T) {
	write := &countingWrite{}
	f := New(approvalContainer(write, &canvascommand.Freshness{Version: 6, Revision: 7}))
	preview, state, err := f.PrepareApproval(context.Background(), approvalRuntime(), approvalCall(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if write.calls != 0 {
		t.Fatalf("审批准备期不得执行批准后才跑的写操作: %d", write.calls)
	}
	if state.Cursor != 0 || state.Status != "" {
		t.Fatalf("预览不得认领副作用或推进执行游标: %#v", state)
	}
	if len(preview.Items) != 2 || preview.Items[0].OpID != "op-1" || preview.Items[1].OpID != "op-2" {
		t.Fatalf("每张写入卡必须带稳定 op 身份: %#v", preview.Items)
	}
	if state.DecisionFor("op-1") != "" || state.DecisionFor("op-2") != "" {
		t.Fatal("待逐项决策的操作不应预填决定")
	}
}

// TestFacadeBatchZeroExecuteWhenOpPending 覆盖 V2 整批：批内只要有一个 op 未决策，整批零执行。
func TestFacadeBatchZeroExecuteWhenOpPending(t *testing.T) {
	write := &countingWrite{}
	f := New(approvalContainer(write, &canvascommand.Freshness{Version: 6, Revision: 7}))
	state := &plan.PlanState{PlanID: "call-1"}
	state.Decide("op-1", "approve") // op-2（destructive）尚未决策，批内仍有 pending
	call := approvalCall()
	if _, _, err := f.Execute(context.Background(), approvalRuntime(), call, state); err == nil {
		t.Fatal("未逐项决策的 op 必须让整批零执行")
	}
	if write.calls != 0 {
		t.Fatalf("整批零执行被破坏，原子写被调用 %d 次", write.calls)
	}
	if state.Cursor != 0 {
		t.Fatalf("整批零执行时游标不得推进: %d", state.Cursor)
	}
}

// TestFacadeRejectSettlementOnlySkipsRejectedOp 覆盖：逐项拒绝只结算该 op，
// 已批准的 op 仍执行一次；被拒 op 的回执状态为 rejected。
func TestFacadeRejectSettlementOnlySkipsRejectedOp(t *testing.T) {
	write := &countingWrite{}
	f := New(approvalContainer(write, &canvascommand.Freshness{Version: 6, Revision: 7}))
	state := &plan.PlanState{PlanID: "call-1"}
	state.Decide("op-1", "approve")
	state.Decide("op-2", "reject")
	receipt, next, err := f.Execute(context.Background(), approvalRuntime(), approvalCall(), state)
	if err != nil {
		t.Fatal(err)
	}
	if write.calls != 1 || write.ids[0] != "op-1" {
		t.Fatalf("只应执行已批准的 dataWrite op-1: calls=%d ids=%#v", write.calls, write.ids)
	}
	if next.DecisionFor("op-2") != "reject" {
		t.Fatalf("op-2 的逐项拒绝未保留: %#v", next)
	}
	found := false
	for _, step := range receipt.Steps {
		if step.OpID == "op-2" {
			found = true
			if step.Status != plan.StatusRejected {
				t.Fatalf("被拒 op 回执应为 rejected: %#v", step)
			}
		}
	}
	if !found {
		t.Fatalf("回执缺少被拒 op-2: %#v", receipt.Steps)
	}
}

// 已批准且执行过的操作从持久化游标恢复时不得再次执行。
func TestFacadeResumeCursorIdempotent(t *testing.T) {
	write := &countingWrite{}
	f := New(approvalContainer(write, &canvascommand.Freshness{Version: 6, Revision: 7}))
	_, state, err := f.PrepareApproval(context.Background(), approvalRuntime(), approvalCall(), nil)
	if err != nil {
		t.Fatal(err)
	}
	state.Decide("op-1", "approve")
	state.Decide("op-2", "approve")
	_, state, err = f.Execute(context.Background(), approvalRuntime(), approvalCall(), state)
	if err != nil {
		t.Fatal(err)
	}
	if write.calls != 2 {
		t.Fatalf("批准后应执行两个写操作，实际 %d", write.calls)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored plan.PlanState
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	_, next, err := f.Execute(context.Background(), approvalRuntime(), approvalCall(), &restored)
	if err != nil {
		t.Fatal(err)
	}
	if write.calls != 2 {
		t.Fatalf("恢复后不得重复写入，累计调用 %d 次", write.calls)
	}
	if next.Cursor != 2 {
		t.Fatalf("恢复后游标应推进到末尾: %d", next.Cursor)
	}
}
