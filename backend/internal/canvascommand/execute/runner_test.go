package execute

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/plan"
)

func marshal(v any) ([]byte, error) { return json.Marshal(v) }

func contains(s, token string) bool { return strings.Contains(s, token) }

func testPlan(ops ...plan.Op) *plan.Plan {
	return &plan.Plan{ID: "p1", Ops: ops}
}

func collectingExecutor(calls *[]string, fail map[string]bool) StepExecutor {
	return func(ctx context.Context, op plan.Op, input string) (string, error) {
		*calls = append(*calls, op.Name)
		if fail[op.Name] {
			return "", errors.New(op.Name + " failed")
		}
		return op.Name + ":" + input, nil
	}
}

func TestRunnerConnectorShortCircuit(t *testing.T) {
	ops := []plan.Op{
		{ID: "op-0", StepIndex: 0, Name: "cat", Source: "cat x"},
		{ID: "op-1", StepIndex: 1, Name: "edit", Connector: canvascommand.ConnectorAnd, Source: "edit f v"},
		{ID: "op-2", StepIndex: 2, Name: "ls", Connector: canvascommand.ConnectorOr, Source: "ls"},
		{ID: "op-3", StepIndex: 3, Name: "pwd", Connector: canvascommand.ConnectorSemicolon, Source: "pwd"},
	}
	var calls []string
	runner := Runner{Execute: collectingExecutor(&calls, map[string]bool{"cat": true})}
	receipt, state, err := runner.Run(context.Background(), testPlan(ops...), nil)
	if err == nil {
		t.Fatal("首错应上抛")
	}
	if want := []string{"cat", "ls", "pwd"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("短路执行顺序 want=%v got=%v", want, calls)
	}
	wantStatus := []string{plan.StatusError, plan.StatusSkipped, plan.StatusOK, plan.StatusOK}
	if len(receipt.Steps) != len(wantStatus) {
		t.Fatalf("回执步数 want=%d got=%d", len(wantStatus), len(receipt.Steps))
	}
	for i, step := range receipt.Steps {
		if step.Status != wantStatus[i] {
			t.Fatalf("step[%d] status want=%s got=%s", i, wantStatus[i], step.Status)
		}
	}
	if state.Cursor != 4 || state.Status != plan.StatusError {
		t.Fatalf("恢复游标/状态异常: %#v", state)
	}
}

func TestRunnerPipelineNestedAndPerOpReceipt(t *testing.T) {
	nested := plan.Op{ID: "op-2", Name: "grep", Source: "grep foo"}
	filter := plan.Op{ID: "op-1", Name: "head", Source: "head -1", Pipeline: []plan.Op{nested}}
	source := plan.Op{ID: "op-0", Name: "cat", Source: "cat x", Pipeline: []plan.Op{filter}}
	var calls []string
	var inputs []string
	runner := Runner{Execute: func(ctx context.Context, op plan.Op, input string) (string, error) {
		calls = append(calls, op.Name)
		inputs = append(inputs, input)
		switch op.Name {
		case "cat":
			return "foo:1\nbar:2", nil
		case "head":
			return "foo:1", nil
		default:
			return "matched:foo:1", nil
		}
	}}
	receipt, _, err := runner.Run(context.Background(), testPlan(source), nil)
	if err != nil {
		t.Fatalf("不应失败: %v", err)
	}
	if want := []string{"cat", "head", "grep"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("管道执行顺序 want=%v got=%v", want, calls)
	}
	if want := []string{"", "foo:1\nbar:2", "foo:1"}; !reflect.DeepEqual(inputs, want) {
		t.Fatalf("管道输入传递 want=%v got=%v", want, inputs)
	}
	if len(receipt.Steps) != 3 {
		t.Fatalf("逐 op 回执应为 3 条，got=%d", len(receipt.Steps))
	}
	if receipt.Steps[1].ParentID != "op-0" || receipt.Steps[2].ParentID != "op-1" {
		t.Fatalf("嵌套管道父子关系错误: %#v", receipt.Steps)
	}
	for _, step := range receipt.Steps {
		if step.Status != plan.StatusOK || step.Output == "" {
			t.Fatalf("逐 op 回执缺状态或输出: %#v", step)
		}
	}
	if receipt.Output == "" {
		t.Fatal("回执缺少拼接输出")
	}
}

func TestRunnerResumeFromPlanState(t *testing.T) {
	ops := []plan.Op{
		{ID: "op-0", Name: "cat", Source: "cat x"},
		{ID: "op-1", Name: "ls", Source: "ls"},
	}
	state := &plan.PlanState{
		PlanID: "p1",
		Cursor: 1,
		Ops:    []plan.OpState{{ID: "op-0", Status: plan.StatusOK}},
	}
	var calls []string
	runner := Runner{Execute: collectingExecutor(&calls, nil)}
	receipt, next, err := runner.Run(context.Background(), testPlan(ops...), state)
	if err != nil {
		t.Fatalf("不应失败: %v", err)
	}
	if want := []string{"ls"}; !reflect.DeepEqual(calls, want) {
		t.Fatalf("恢复后只应执行未完成 op，want=%v got=%v", want, calls)
	}
	if receipt.Steps[0].Status != plan.StatusOK || receipt.Steps[0].OpID != "op-0" {
		t.Fatalf("已完成 op 应以 ok 回执补齐: %#v", receipt.Steps[0])
	}
	if next.Cursor != 2 || next.Status != plan.StatusOK {
		t.Fatalf("恢复状态异常: %#v", next)
	}
	// 端到端 JSON 往返：PlanState 不得携带 revision / snapshotHash。
	encoded, err := marshal(next)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"revision", "snapshotHash", "currentRevision"} {
		if contains(string(encoded), token) {
			t.Fatalf("PlanState 出现令牌 %s: %s", token, encoded)
		}
	}
}
