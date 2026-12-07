package agentadapter

import (
	"errors"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/capability"
)

func TestCompileKeepsStatementsConnectorsAndSensitivity(t *testing.T) {
	steps, err := Compile("edit ./submap-1/text-1/content.txt 批准后写入 && rm ./image-9/")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 {
		t.Fatalf("steps = %#v", steps)
	}
	if steps[0].Name != "edit" || steps[0].Connector != ConnectorNone || !steps[0].Sensitive() || steps[0].Destructive() {
		t.Fatalf("edit step = %#v", steps[0])
	}
	if steps[1].Name != "rm" || steps[1].Connector != ConnectorAnd || !steps[1].Sensitive() || !steps[1].Destructive() {
		t.Fatalf("rm step = %#v", steps[1])
	}
	if !strings.Contains(steps[1].Source, "rm ./image-9/") {
		t.Fatalf("source = %q", steps[1].Source)
	}
}

func TestCompileHeredocAttachesOnlyToWritableVerbs(t *testing.T) {
	steps, err := Compile("new image 雨夜 --prompt <<'EOF'\n都市夜景\nEOF")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || steps[0].Body != "都市夜景" {
		t.Fatalf("heredoc steps = %#v", steps)
	}
	if _, err := Compile("rm ./a/ <<'EOF'\nx\nEOF"); err == nil {
		t.Fatal("heredoc on rm must be rejected")
	}
	if _, err := Compile("new image 雨夜 --prompt <<'EOF'\nx\nEOF\necho 额外命令"); err == nil {
		t.Fatal("commands after heredoc must be rejected")
	}
}

func TestCompilePipelineAndUnknownCommand(t *testing.T) {
	steps, err := Compile("cat ./a/content.txt | head -n 2")
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 1 || len(steps[0].Pipeline) != 1 || steps[0].Pipeline[0].Name != "head" {
		t.Fatalf("pipeline = %#v", steps)
	}
	_, err = Compile("unknown x")
	var field *FieldError
	if !errors.As(err, &field) || field.Field != "command" || field.Issue != "unknown_command" {
		t.Fatalf("unknown command error = %#v", err)
	}
}

func TestFilterTextMatchesCanvasPipeSemantics(t *testing.T) {
	input := "一行\n二行\n三行"
	if out, err := FilterText("head", []string{"-n", "2"}, false, "head -n 2", input); err != nil || out != "一行\n二行" {
		t.Fatalf("head = %q, %v", out, err)
	}
	if out, err := FilterText("tail", []string{"1"}, false, "tail 1", input); err != nil || out != "三行" {
		t.Fatalf("tail = %q, %v", out, err)
	}
	if out, err := FilterText("grep", []string{"行"}, true, "grep -n 行", input); err != nil || !strings.Contains(out, "grep -n 行:2:二行") {
		t.Fatalf("grep = %q, %v", out, err)
	}
	if out, err := FilterText("wc", nil, false, "wc", input); err != nil || !strings.HasPrefix(out, "3 3 ") {
		t.Fatalf("wc = %q, %v", out, err)
	}
	if _, err := FilterText("sed", nil, false, "sed", input); err == nil {
		t.Fatal("non-filter verb must be rejected")
	}
}

func TestPathGlobAndValueTextRules(t *testing.T) {
	cases := map[string]string{"./a/b/": "a/b", "/a//b": "a/b", `a\b`: "a/b", "  ./a  ": "a"}
	for in, want := range cases {
		if got := NormalizePath(in); got != want {
			t.Fatalf("NormalizePath(%q) = %q, want %q", in, got, want)
		}
	}
	if !GlobMatch("a/**/c", "a/b/c") || !GlobMatch("a/*.txt", "a/x.txt") {
		t.Fatal("glob should match")
	}
	if GlobMatch("a/*.txt", "a/b/x.txt") {
		t.Fatal("single star must not cross segments")
	}
	text, truncated := Truncate("一二三", 2)
	if !truncated || text != "一二\n# 输出已截断" {
		t.Fatalf("Truncate = %q, %v", text, truncated)
	}
	if ValueText(true) != "true" || ValueText(3.5) != "3.5" {
		t.Fatal("scalar formatting changed")
	}
}

func TestFieldCodecUsesKindSuffixAndCoercion(t *testing.T) {
	if suffix, ok := FieldSuffix(capability.KindStrings); !ok || suffix != ".list" {
		t.Fatalf("strings suffix = %q, %v", suffix, ok)
	}
	field := capability.Field{Path: "content", Kind: capability.KindString, Label: "正文"}
	value, err := DecodeFieldValue(field, ".txt", `"带引号"`)
	if err != nil || value != "带引号" {
		t.Fatalf("string decode = %#v, %v", value, err)
	}
	raw, err := DecodeFieldValueRaw(field, ".txt", `"保留引号"`)
	if err != nil || raw != `"保留引号"` {
		t.Fatalf("raw decode = %#v, %v", raw, err)
	}
	if _, err := DecodeFieldValue(field, ".json", "x"); err == nil {
		t.Fatal("suffix mismatch must be rejected")
	}
	list := DecodeStringList("甲\r\n乙\n")
	if len(list) != 2 || list[0] != "甲" || list[1] != "乙" {
		t.Fatalf("string list = %#v", list)
	}
}
