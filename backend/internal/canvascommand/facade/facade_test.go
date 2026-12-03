package facade

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/plan"
)

type testCatalog struct{}

func (testCatalog) Known(name string) bool {
	return name == "cat" || name == "edit" || name == "head" || name == "sed"
}
func (testCatalog) Sensitive(name string) bool   { return name == "edit" }
func (testCatalog) Destructive(name string) bool { return false }
func (testCatalog) ReadNames() []string          { return []string{"cat", "head"} }
func (testCatalog) Action(name string) string    { return name }

type testCompiler struct{}

func (testCompiler) Compile(command string) ([]canvascommand.CompiledStep, error) {
	if command == "cat x" {
		return []canvascommand.CompiledStep{{Name: "cat", Source: "cat x"}}, nil
	}
	if command == "cat x | head -1" {
		return []canvascommand.CompiledStep{{
			Name: "cat", Source: "cat x",
			Pipeline: []canvascommand.CompiledStep{{Name: "head", Source: "head -1"}},
		}}, nil
	}
	if command == "cat x | sed s/a/b/" {
		return []canvascommand.CompiledStep{{
			Name: "cat", Source: "cat x",
			Pipeline: []canvascommand.CompiledStep{{Name: "sed", Source: "sed s/a/b/"}},
		}}, nil
	}
	if command == "edit f v" {
		return []canvascommand.CompiledStep{{Name: "edit", Source: "edit f v"}}, nil
	}
	return nil, fmt.Errorf("unknown command %q", command)
}

type testFreshness struct {
	revision int64
	ledger   *canvascommand.Freshness
}

func (f testFreshness) Ledger(ctx context.Context, userID, canvasID string) (*canvascommand.Freshness, error) {
	return f.ledger, nil
}
func (f testFreshness) CurrentRevision(ctx context.Context, userID, canvasID string) (int64, error) {
	return f.revision, nil
}

type testWrite struct{ calls int }

func (w *testWrite) Write(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) (any, error) {
	w.calls++
	return "wrote", nil
}

func testContainer(write *testWrite, revision int64, ledger *canvascommand.Freshness) Container {
	return Container{
		Compiler: testCompiler{}, Catalog: testCatalog{},
		Freshness:                testFreshness{revision: revision, ledger: ledger},
		Write:                    write,
		ExpectedFreshnessVersion: 6,
	}
}

func TestFacadeCompileOpShape(t *testing.T) {
	f := New(testContainer(&testWrite{}, 7, nil))
	call := canvascommand.Call{ID: "call-1", Arguments: json.RawMessage(`{"command":"cat x | head -1"}`)}
	p, err := f.Compile(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ops) != 1 || len(p.Ops[0].Pipeline) != 1 {
		t.Fatalf("管道编译形态错误: %#v", p.Ops)
	}
	root, filter := p.Ops[0], p.Ops[0].Pipeline[0]
	if root.ID == filter.ID || root.Effect != canvascommand.EffectNone || filter.Effect != canvascommand.EffectFilter {
		t.Fatalf("op 身份或效果错误: root=%#v filter=%#v", root, filter)
	}
	if filter.ParentID != root.ID || filter.StepIndex != root.StepIndex {
		t.Fatalf("父子/步号错误: %#v", filter)
	}
}

func TestFacadeExecuteStaleFailClosed(t *testing.T) {
	write := &testWrite{}
	f := New(testContainer(write, 8, &canvascommand.Freshness{Version: 6, Revision: 7}))
	call := canvascommand.Call{ID: "call-1", Arguments: json.RawMessage(`{"command":"edit f v"}`)}
	runtime := canvascommand.Context{UserID: "u", CanvasID: "c", Freshness: &canvascommand.Freshness{Version: 6, Revision: 7}}
	if _, _, err := f.Execute(context.Background(), runtime, call, nil); err == nil {
		t.Fatal("stale 账本必须 fail-closed")
	}
	if write.calls != 0 {
		t.Fatalf("账本过期时不得调原子写，实际 %d 次", write.calls)
	}
}

func TestFacadeRejectsModelTokens(t *testing.T) {
	f := New(testContainer(&testWrite{}, 7, nil))
	call := canvascommand.Call{ID: "call-1", Arguments: json.RawMessage(`{"command":"cat x","revision":7}`)}
	if _, _, err := f.Execute(context.Background(), canvascommand.Context{}, call, (*plan.PlanState)(nil)); err == nil {
		t.Fatal("模型传 revision 必须被拒绝")
	}
}

type testRead struct{ calls int }

func (r *testRead) Read(ctx context.Context, call canvascommand.Call) (any, error) {
	r.calls++
	return "line1\nline2\nline3", nil
}

type testFilter struct{}

func (testFilter) Filter(ctx context.Context, name string, args []string, numbered bool, source, input string) (string, error) {
	if name != "head" {
		return "", fmt.Errorf("不支持的管道过滤器 %q", name)
	}
	lines := strings.Split(input, "\n")
	if len(lines) > 1 {
		lines = lines[:1]
	}
	return strings.Join(lines, "\n"), nil
}

type testFootprint struct{}

func (testFootprint) Footprint(ctx context.Context, call canvascommand.Call, output string) map[string][]string {
	return map[string][]string{"node-1": []string{"content"}}
}

type testLedger struct {
	calls      int
	userID     string
	canvasID   string
	footprints map[string][]string
}

func (l *testLedger) RecordFields(ctx context.Context, userID, canvasID string, revision int64, footprints map[string][]string) error {
	l.calls++
	l.userID, l.canvasID, l.footprints = userID, canvasID, footprints
	return nil
}

func readContainer(read *testRead, ledger *testLedger) Container {
	return Container{
		Compiler: testCompiler{}, Catalog: testCatalog{}, Read: read,
		Filter: testFilter{}, Footprint: testFootprint{}, ReadLedger: ledger,
		ExpectedFreshnessVersion: 6,
	}
}

func TestFacadeReadConsumesPipelineWithoutRecordingFullField(t *testing.T) {
	read, ledger := &testRead{}, &testLedger{}
	f := New(readContainer(read, ledger))
	call := canvascommand.Call{ID: "call-1", Arguments: json.RawMessage(`{"command":"cat x | head -1"}`)}
	runtime := canvascommand.Context{UserID: "u", CanvasID: "c", Freshness: &canvascommand.Freshness{Version: 6, Revision: 3}}
	receipt, err := f.Read(context.Background(), runtime, call)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Output != "line1" {
		t.Fatalf("管道必须真实消费上一段输出，得到 %q", receipt.Output)
	}
	if len(receipt.Steps) != 2 || receipt.Steps[1].Name != "head" || receipt.Steps[1].Status != "ok" {
		t.Fatalf("过滤段必须有独立回执：%+v", receipt.Steps)
	}
	if ledger.calls != 0 {
		t.Fatalf("管道过滤后的片段不得记录为完整字段：%+v", ledger)
	}
	call.Arguments = json.RawMessage(`{"command":"cat x"}`)
	if _, err := f.Read(context.Background(), runtime, call); err != nil {
		t.Fatal(err)
	}
	if ledger.calls != 1 || len(ledger.footprints["node-1"]) != 1 {
		t.Fatalf("完整字段读取必须接进读账本：%+v", ledger)
	}
}

func TestFacadeReadRejectsUnsupportedFilter(t *testing.T) {
	f := New(readContainer(&testRead{}, &testLedger{}))
	call := canvascommand.Call{ID: "call-1", Arguments: json.RawMessage(`{"command":"cat x | sed s/a/b/"}`)}
	receipt, err := f.Read(context.Background(), canvascommand.Context{}, call)
	if err == nil || receipt.Output == "line1\nline2\nline3" {
		t.Fatalf("不支持的管道过滤器必须 fail-closed，得到 output=%q err=%v", receipt.Output, err)
	}
	if !strings.Contains(err.Error(), "不支持的管道过滤器") {
		t.Fatalf("错误必须指出不支持的过滤器：%v", err)
	}
}
