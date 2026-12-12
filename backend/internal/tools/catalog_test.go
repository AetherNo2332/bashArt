package tools

import (
	"testing"
)

func TestUnionAgentToolSchemasDeduplicatesInOrder(t *testing.T) {
	schema := func(name string) map[string]any {
		return map[string]any{"function": map[string]any{"name": name}}
	}
	union := UnionAgentToolSchemas([][]map[string]any{
		{schema("b"), schema("a")},
		{schema("a"), schema("c"), {}},
	})
	names := make([]string, 0, len(union))
	for _, item := range union {
		names = append(names, AgentToolSchemaName(item))
	}
	if len(names) != 3 || names[0] != "b" || names[1] != "a" || names[2] != "c" {
		t.Fatalf("names = %v", names)
	}
}

func TestCompileAgentToolSchemaArtifactAppendsSharedTools(t *testing.T) {
	artifact := CompileAgentToolSchemaArtifact("v1", [][]map[string]any{{
		{"function": map[string]any{"name": "business_tool"}},
	}}, map[string]any{"function": map[string]any{"name": "read"}})
	if artifact.SchemaVersion != "v1" || len(artifact.Tools) != 2 {
		t.Fatalf("artifact = %+v", artifact)
	}
	if AgentToolSchemaName(artifact.Tools[1]) != "read" {
		t.Fatalf("shared tool missing: %+v", artifact.Tools)
	}
}

func TestCompileAgentCapabilitiesRequiresRegisteredExecutor(t *testing.T) {
	policy := AgentCapabilityPolicy{
		DefinitionID: "canvas-default", DefinitionVersion: 3, BusinessType: "canvas",
		BusinessTools: []string{"canvas"},
	}
	lookup := func(name string) (int, bool) {
		if name == "canvas" {
			return 2, true
		}
		return 0, false
	}
	if _, err := CompileAgentCapabilities(policy, AgentCapabilityAdmission{}, lookup); err == nil {
		t.Fatal("missing executor must fail closed")
	}
}

func TestCompileAgentCapabilitiesFreezesVersions(t *testing.T) {
	policy := AgentCapabilityPolicy{
		DefinitionID: "canvas-default", DefinitionVersion: 3, BusinessType: "canvas",
		BusinessTools: []string{"canvas"}, InteractionPolicy: "ask_user", MemoryPolicy: "scope",
	}
	versions := map[string]int{"canvas": 2, "plan_update": 1, "finish_run": 1, "ask_user": 1, "memory_update": 1, "read": 1}
	lookup := func(name string) (int, bool) {
		version, ok := versions[name]
		return version, ok
	}
	snapshot, err := CompileAgentCapabilities(policy, AgentCapabilityAdmission{HasSkills: true}, lookup)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, name := range []string{"canvas", "plan_update", "finish_run", "ask_user", "memory_update", "read"} {
		if snapshot.Tools[name] != versions[name] {
			t.Fatalf("tool %s version = %d, want %d", name, snapshot.Tools[name], versions[name])
		}
	}
	if !snapshot.SkillRead {
		t.Fatal("SkillRead must follow admission")
	}
	if snapshot.DefinitionID != "canvas-default" || snapshot.DefinitionVersion != 3 || snapshot.BusinessType != "canvas" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestCompileAgentCapabilitiesSkipsWriteToolsForReadOnly(t *testing.T) {
	policy := AgentCapabilityPolicy{
		DefinitionID: "drama-advisor", DefinitionVersion: 1, BusinessType: "drama",
		ReadOnly: true, MemoryPolicy: "scope",
	}
	lookup := func(name string) (int, bool) {
		if name == "memory_update" {
			return 1, true
		}
		return 1, true
	}
	snapshot, err := CompileAgentCapabilities(policy, AgentCapabilityAdmission{}, lookup)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, ok := snapshot.Tools["memory_update"]; ok {
		t.Fatalf("read-only policy must not freeze memory_update: %v", snapshot.Tools)
	}
	if _, ok := snapshot.Tools["read"]; ok {
		t.Fatalf("read tool requires Skill admission: %v", snapshot.Tools)
	}
}
