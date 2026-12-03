package gate

import (
	"context"
	"encoding/json"
	"testing"

	"yingce/backend/internal/canvascommand"
)

const expectedVersion = 6

type fakeCatalog struct{}

func (fakeCatalog) Known(name string) bool {
	return name == "cat" || name == "edit" || name == "rm" || name == "head"
}
func (fakeCatalog) Sensitive(name string) bool   { return name == "edit" || name == "rm" }
func (fakeCatalog) Destructive(name string) bool { return name == "rm" }
func (fakeCatalog) ReadNames() []string          { return []string{"cat"} }
func (fakeCatalog) Action(name string) string    { return "执行 " + name }

type fakeCompiler struct{}

func (fakeCompiler) Compile(command string) ([]canvascommand.CompiledStep, error) {
	switch command {
	case "cat x":
		return []canvascommand.CompiledStep{{Name: "cat", Source: "cat x"}}, nil
	case "edit f v":
		return []canvascommand.CompiledStep{{Name: "edit", Source: "edit f v"}}, nil
	case "rm x":
		return []canvascommand.CompiledStep{{Name: "rm", Source: "rm x"}}, nil
	case "cat x | head -1":
		return []canvascommand.CompiledStep{{
			Name: "cat", Source: "cat x",
			Pipeline: []canvascommand.CompiledStep{{Name: "head", Source: "head -1"}},
		}}, nil
	default:
		return nil, context.Canceled
	}
}

func TestGateStaleLedgerFailClosed(t *testing.T) {
	valid := &canvascommand.Context{Freshness: &canvascommand.Freshness{Version: expectedVersion, Revision: 7}}
	if err := CheckFreshness(valid, 7, expectedVersion); err != nil {
		t.Fatalf("有效账本应放行: %v", err)
	}
	cases := []struct {
		name    string
		runtime *canvascommand.Context
		current int64
	}{
		{"账本缺失", &canvascommand.Context{}, 7},
		{"nil 上下文", nil, 7},
		{"版本过期", &canvascommand.Context{Freshness: &canvascommand.Freshness{Version: 5, Revision: 7}}, 7},
		{"部分账本", &canvascommand.Context{Freshness: &canvascommand.Freshness{Version: expectedVersion, Revision: 7, Partial: true}}, 7},
		{"revision 已变", valid, 8},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckFreshness(tc.runtime, tc.current, expectedVersion); err == nil {
				t.Fatal("stale 账本必须 fail-closed")
			}
		})
	}
}

func TestGateRejectsModelTokensAndClassifies(t *testing.T) {
	for _, token := range []string{"revision", "snapshotHash", "expectedRevision", "canvasSnapshotHash"} {
		raw, err := json.Marshal(map[string]any{"command": "cat x", token: 7})
		if err != nil {
			t.Fatal(err)
		}
		if err := RejectModelTokens(raw); err == nil {
			t.Fatalf("版本令牌 %s 必须被拒绝", token)
		}
	}
	if err := RejectModelTokens(json.RawMessage(`{"command":"cat x"}`)); err != nil {
		t.Fatalf("仅 command 应放行: %v", err)
	}
	cases := []struct {
		command string
		want    canvascommand.Class
	}{
		{"cat x", canvascommand.ClassRead},
		{"edit f v", canvascommand.ClassWrite},
		{"rm x", canvascommand.ClassDestructive},
		{"cat x | head -1", canvascommand.ClassRead},
		{"bogus", canvascommand.ClassUnsupported},
	}
	for _, tc := range cases {
		got, err := Classify(tc.command, fakeCompiler{}, fakeCatalog{})
		if tc.want == canvascommand.ClassUnsupported {
			if err == nil {
				t.Fatalf("%s 应 fail-closed", tc.command)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%s classify want=%s got=%s err=%v", tc.command, tc.want, got, err)
		}
	}
}
