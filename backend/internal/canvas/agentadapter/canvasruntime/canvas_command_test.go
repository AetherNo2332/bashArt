package canvasruntime

import (
	"errors"
	"strings"
	"testing"
)

func TestCanvasCommandsRetiredFromCommandSurface(t *testing.T) {
	for _, name := range []string{"apply-template", "split", "batch"} {
		t.Run(name, func(t *testing.T) {
			if _, ok := canvasCommandSpecFor(name); ok {
				t.Fatalf("%q 不应在命令名册", name)
			}
			for _, listed := range canvasCommandNames(false) {
				if listed == name {
					t.Fatalf("%q 不应出现在 canvasCommandNames", name)
				}
			}
			if strings.Contains(canvasCommandHelp(), name) {
				t.Fatalf("%q 不应出现在 canvas help", name)
			}
			_, err := canvasCommandCompile(name + " x")
			var fieldErr *cloudAgentFieldArgumentError
			if !errors.As(err, &fieldErr) || fieldErr.Issue != "unknown_command" {
				t.Fatalf("%q 必须被编译层按 unknown_command 拒绝，got %v", name, err)
			}
			for _, retired := range []string{"未接入", "需要媒体", "需要桥", "unsupported"} {
				if strings.Contains(err.Error(), retired) {
					t.Fatalf("%q 退役后不得出现旧文案 %q：%v", name, retired, err)
				}
			}
		})
	}
}

func TestCanvasCanonicalToolContentPreservesLegacyConversion(t *testing.T) {
	messages := []map[string]any{
		{"role": "tool", "tool_call_id": "", "content": "empty ID must not match"},
		{"role": " tool ", "tool_call_id": 7, "content": "  receipt text \n"},
	}
	if got := CanonicalToolContent(messages, ""); got != "" {
		t.Fatalf("empty call ID matched transcript content: %q", got)
	}
	if got := CanonicalToolContent(messages, "7"); got != "receipt text" {
		t.Fatalf("canonical transcript conversion changed: %q", got)
	}
	messages = append(messages, map[string]any{"role": "tool", "tool_call_id": "7", "content": " latest "})
	if got := CanonicalToolContent(messages, "7"); got != "latest" {
		t.Fatalf("canonical transcript did not select the latest receipt: %q", got)
	}
}

func TestCanvasCommandFSTopLevelExcludesScopedChildren(t *testing.T) {
	fs := &CanvasCommandFS{Nodes: []CanvasCommandNode{
		{ID: "root"},
		{ID: "child", ScopeID: "root"},
		{ID: "second"},
	}}
	nodes := fs.TopLevel()
	if len(nodes) != 2 || nodes[0].ID != "root" || nodes[1].ID != "second" {
		t.Fatalf("top-level node selection changed: %#v", nodes)
	}
	if len(fs.Nodes) != 3 {
		t.Fatalf("top-level read modified the source node slice: %#v", fs.Nodes)
	}
}
