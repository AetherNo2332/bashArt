package preset

import (
	"errors"
	"strings"
	"testing"
)

func TestPresetParseFileRejectsUnsupportedVersion(t *testing.T) {
	file, err := ParseFile(`{"version":1,"presets":[{"name":"child","tools":["read"]}]}`)
	if err != nil || len(file.Presets) != 1 || file.Presets[0].Name != "child" {
		t.Fatalf("ParseFile() = %+v, %v", file, err)
	}
	if _, err := ParseFile(`{"version":2,"presets":[]}`); err == nil || !strings.Contains(err.Error(), "版本不支持") {
		t.Fatalf("version 2 = %v", err)
	}
	if _, err := ParseFile(`{`); err == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func TestPresetResolveUsesFirstMatchingSkill(t *testing.T) {
	candidates := []Candidate{
		{SkillID: "first", Content: `{"version":1,"presets":[{"name":"child","tools":["read"]}]}`},
		{SkillID: "second", Content: `{"version":1,"presets":[{"name":"child","tools":["canvas"]}]}`},
	}
	resolved, source, reason := Resolve(candidates, " child ")
	if resolved == nil || source != "first" || reason != "" || len(resolved.Tools) != 1 || resolved.Tools[0] != "read" {
		t.Fatalf("Resolve() = %+v/%q/%q", resolved, source, reason)
	}
	if resolved, source, reason := Resolve(nil, "child"); resolved != nil || source != "" || !strings.Contains(reason, "没有挂载") {
		t.Fatalf("empty candidates = %+v/%q/%q", resolved, source, reason)
	}
	broken := []Candidate{{SkillID: "broken", Content: "{"}}
	if resolved, _, reason := Resolve(broken, "child"); resolved != nil || !strings.Contains(reason, "无法解析") {
		t.Fatalf("broken candidate = %+v/%q", resolved, reason)
	}
}

func TestPresetValidateScopeRejectsOutOfBoundsDeclaration(t *testing.T) {
	allowed := map[string]bool{"read": true, "canvas": true}
	if err := ValidateScope([]string{"read", "canvas"}, allowed); err != nil {
		t.Fatalf("in-scope declaration rejected: %v", err)
	}
	err := ValidateScope([]string{"read", "not_a_tool"}, allowed)
	var out *OutOfScopeError
	if !errors.As(err, &out) || len(out.Tools) != 1 || out.Tools[0] != "not_a_tool" {
		t.Fatalf("out of scope = %v", err)
	}
}

func TestPresetToolDeclarationRules(t *testing.T) {
	if got := NormalizeToolNames([]string{" read ", "read", "", "canvas"}); len(got) != 2 || got[0] != "read" || got[1] != "canvas" {
		t.Fatalf("normalized = %v", got)
	}
	ordered := OrderToolNames([]string{"canvas", "read", "unknown"}, []string{"unknown", "read", "canvas"})
	if ordered[0] != "unknown" || ordered[1] != "read" || ordered[2] != "canvas" {
		t.Fatalf("ordered = %v", ordered)
	}
	if missing := MissingTools([]string{"read"}, []string{"read", "canvas", "canvas"}); len(missing) != 1 || missing[0] != "canvas" {
		t.Fatalf("missing = %v", missing)
	}
	active, dropped := DropRetired([]string{"read", "old_tool"}, func(name string) bool { return name == "old_tool" })
	if len(active) != 1 || active[0] != "read" || len(dropped) != 1 {
		t.Fatalf("retired = %v/%v", active, dropped)
	}
	if got := NameList([]string{"a", "b", "c"}, 2); !strings.Contains(got, "等 3 个") {
		t.Fatalf("name list = %q", got)
	}
}
