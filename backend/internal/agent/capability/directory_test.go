package capability

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func rawTools(t *testing.T, tools ...map[string]any) []json.RawMessage {
	t.Helper()
	out := make([]json.RawMessage, 0, len(tools))
	for _, tool := range tools {
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, raw)
	}
	return out
}

func TestCapabilityCompileFreezesRegisteredVersions(t *testing.T) {
	policy := Policy{DefinitionID: "canvas.default", DefinitionVersion: 1, BusinessType: "canvas", BusinessTools: []string{"canvas_get_state"}}
	lookup := func(name string) (int, bool) {
		return map[string]int{"canvas_get_state": 3, "plan_update": 1, "finish_run": 1, "read": 2}[name], name != "missing"
	}
	snapshot, err := Compile(policy, Admission{HasSkills: true}, lookup)
	if err != nil {
		t.Fatalf("Compile() failed: %v", err)
	}
	if snapshot.Tools["canvas_get_state"] != 3 || snapshot.Tools["read"] != 2 || !snapshot.SkillRead {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if _, err := Compile(policy, Admission{}, func(string) (int, bool) { return 0, false }); err == nil {
		t.Fatal("missing executor was accepted")
	}
}

func TestCapabilityCompileSkipsWriteToolsForReadOnly(t *testing.T) {
	policy := Policy{DefinitionID: "drama", DefinitionVersion: 1, BusinessType: "drama", MemoryPolicy: "scope", ReadOnly: true}
	snapshot, err := Compile(policy, Admission{}, func(string) (int, bool) { return 1, true })
	if err != nil {
		t.Fatalf("Compile() failed: %v", err)
	}
	if _, ok := snapshot.Tools["memory_update"]; ok {
		t.Fatal("read-only run froze a write tool")
	}
}

func TestCapabilityDirectoryCostRejectsOutOfBounds(t *testing.T) {
	small := rawTools(t, map[string]any{"type": "function", "function": map[string]any{"name": "demo", "parameters": map[string]any{"type": "object"}}})
	if _, err := DirectoryCost(small); err != nil {
		t.Fatalf("small directory rejected: %v", err)
	}
	large := rawTools(t, map[string]any{"type": "function", "function": map[string]any{
		"name": "large", "description": strings.Repeat("x", ToolSchemaPerToolBudget), "parameters": map[string]any{"type": "object"},
	}})
	_, err := DirectoryCost(large)
	var budget *BudgetError
	if !errors.As(err, &budget) || budget.Budget != "tool_bytes" || budget.Tool != "large" {
		t.Fatalf("per-tool budget = %v", err)
	}
	many := make([]map[string]any, 0, 20)
	body := strings.Repeat("x", 7000)
	for index := 0; index < 20; index++ {
		many = append(many, map[string]any{"type": "function", "function": map[string]any{
			"name": "tool" + strings.Repeat("x", index+1), "description": body, "parameters": map[string]any{"type": "object"},
		}})
	}
	_, err = DirectoryCost(rawTools(t, many...))
	if !errors.As(err, &budget) || budget.Budget != "directory_bytes" {
		t.Fatalf("directory budget = %v", err)
	}
}

func TestCapabilityDirectoryHashIsStableAndSensitive(t *testing.T) {
	snapshot := Snapshot{DefinitionID: "canvas.default", DefinitionVersion: 1, BusinessType: "canvas", Tools: map[string]int{"read": 1}}
	tools := rawTools(t, map[string]any{"type": "function", "function": map[string]any{"name": "read"}})
	first, err := DirectoryHash(snapshot, tools)
	if err != nil {
		t.Fatalf("DirectoryHash() failed: %v", err)
	}
	second, _ := DirectoryHash(snapshot, tools)
	if first == "" || first != second {
		t.Fatalf("hash not stable: %q vs %q", first, second)
	}
	changed := rawTools(t, map[string]any{"type": "function", "function": map[string]any{"name": "read", "description": "changed"}})
	third, _ := DirectoryHash(snapshot, changed)
	if third == first {
		t.Fatal("hash did not change with tool schema")
	}
}
