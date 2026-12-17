package profile

import (
	"encoding/json"
	"errors"
	"testing"

	"bashart/backend/capability/agentprofiles/api"
	"bashart/backend/foundation/toolapi"
)

func testTool(name string, version int, write bool, approval toolapi.Approval) toolapi.Spec {
	return toolapi.Spec{
		Name:        toolapi.Name(name),
		Version:     version,
		Write:       write,
		Approval:    approval,
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}
}

func baseDeps() Deps {
	return Deps{
		Catalog: []toolapi.Spec{
			testTool("canvas.node.get", 1, false, toolapi.ApprovalNone),
			testTool("canvas.node.set", 1, true, toolapi.ApprovalAlways),
			testTool("canvas.node.delete", 1, true, toolapi.ApprovalAlways),
			testTool("canvas.node.list", 1, false, toolapi.ApprovalNone),
		},
		Ceiling: []string{"canvas.node.get", "canvas.node.set", "canvas.node.list"},
		Skills: []api.Skill{
			{ID: "skill.canvas_read", Version: 1, ContentHash: "h-read", Tools: []string{"canvas.node.get", "canvas.node.list"}, Instructions: "read"},
			{ID: "skill.canvas_edit", Version: 1, ContentHash: "h-edit", Tools: []string{"canvas.node.set"}, Instructions: "edit"},
		},
		Profiles: []api.Profile{{
			ID: "canvas_assistant", Version: 1, SystemPrompt: "sys", ModelID: "model_a",
			PermissionMode: "ask_before_write",
			AllowedTools:   []string{"canvas.node.list", "canvas.node.set", "canvas.node.get"},
			SkillIDs:       []string{"skill.canvas_read@v1", "skill.canvas_edit@v1"},
			MaxSteps:       12, MaxCostMicrocredits: 50000, MaxOutputTokens: 1024,
		}},
	}
}

func TestResolveFreezesExactSnapshotAndVerifies(t *testing.T) {
	engine, err := New(baseDeps())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	snap, err := engine.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 1})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if snap.DefinitionID != "canvas_assistant" || snap.DefinitionVersion != 1 || snap.SystemPrompt != "sys" ||
		snap.ModelID != "model_a" || snap.PermissionMode != "ask_before_write" ||
		snap.MaxSteps != 12 || snap.MaxCostMicrocredits != 50000 || snap.MaxOutputTokens != 1024 {
		t.Fatalf("snapshot fields not frozen: %+v", snap)
	}
	names := make([]string, 0, len(snap.Tools))
	for _, s := range snap.Tools {
		names = append(names, string(s.Name))
	}
	want := []string{"canvas.node.get", "canvas.node.list", "canvas.node.set"}
	if len(names) != len(want) {
		t.Fatalf("tools = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("tools order = %v, want %v", names, want)
		}
	}
	if len(snap.Skills) != 2 || snap.Skills[0].ID != "skill.canvas_read" || snap.Skills[1].ID != "skill.canvas_edit" {
		t.Fatalf("skills not bound in profile order: %+v", snap.Skills)
	}
	if snap.CatalogHash == "" || snap.DefinitionHash == "" {
		t.Fatal("hashes are required")
	}
	if err := engine.Verify(snap); err != nil {
		t.Fatalf("Verify fresh snapshot: %v", err)
	}

	// Same declarations in a fresh engine produce the same hashes.
	engine2, err := New(baseDeps())
	if err != nil {
		t.Fatalf("New second: %v", err)
	}
	snap2, err := engine2.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 1})
	if err != nil {
		t.Fatalf("Resolve second: %v", err)
	}
	if snap2.CatalogHash != snap.CatalogHash || snap2.DefinitionHash != snap.DefinitionHash {
		t.Fatal("hashes are not deterministic across equivalent engines")
	}

	// Returned slices are copies: mutating a snapshot never alters the engine.
	snap.Tools[0].Version = 99
	snap.Skills[0].Tools[0] = "tampered"
	snap3, err := engine.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 1})
	if err != nil {
		t.Fatalf("Resolve after mutate: %v", err)
	}
	if snap3.Tools[0].Version != 1 || snap3.Skills[0].Tools[0] != "canvas.node.get" {
		t.Fatal("snapshot shares mutable slices with the engine")
	}
}

func TestNewRejectsUnregisteredAndOverCeilingDeclarations(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Deps)
		want   error
	}{
		{"unknown tool in skill", func(d *Deps) {
			d.Skills = append(d.Skills, api.Skill{ID: "skill.bad", Version: 1, ContentHash: "h", Tools: []string{"canvas.node.put"}})
		}, ErrUnregisteredTool},
		{"skill tool outside ceiling", func(d *Deps) {
			d.Skills = append(d.Skills, api.Skill{ID: "skill.bad", Version: 1, ContentHash: "h", Tools: []string{"canvas.node.delete"}})
		}, ErrOverCeiling},
		{"profile tool unregistered", func(d *Deps) {
			d.Profiles[0].AllowedTools = append(d.Profiles[0].AllowedTools, "canvas.node.put")
		}, ErrUnregisteredTool},
		{"profile tool outside ceiling", func(d *Deps) {
			d.Profiles[0].AllowedTools = append(d.Profiles[0].AllowedTools, "canvas.node.delete")
		}, ErrOverCeiling},
		{"skill tool not allowed by profile", func(d *Deps) {
			d.Profiles[0].AllowedTools = []string{"canvas.node.get", "canvas.node.list"}
		}, ErrOverCeiling},
		{"unknown skill version", func(d *Deps) {
			d.Profiles[0].SkillIDs = append(d.Profiles[0].SkillIDs, "skill.canvas_edit@v2")
		}, ErrInvalid},
		{"duplicate profile version", func(d *Deps) {
			d.Profiles = append(d.Profiles, d.Profiles[0])
		}, ErrInvalid},
		{"duplicate catalog tool", func(d *Deps) {
			d.Catalog = append(d.Catalog, d.Catalog[0])
		}, ErrInvalid},
		{"zero max steps", func(d *Deps) { d.Profiles[0].MaxSteps = 0 }, ErrInvalid},
		{"empty permission mode", func(d *Deps) { d.Profiles[0].PermissionMode = "" }, ErrInvalid},
		{"ceiling names unregistered tool", func(d *Deps) {
			d.Ceiling = append(d.Ceiling, "canvas.node.put")
		}, ErrUnregisteredTool},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := baseDeps()
			tc.mutate(&d)
			if _, err := New(d); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
}

func TestVerifyStopsOnAnyDrift(t *testing.T) {
	engine, err := New(baseDeps())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	snap, err := engine.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 1})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	// Profile version removed (recovery must not switch to a newer version).
	v2 := baseDeps()
	v2.Profiles[0].Version = 2
	engineV2, err := New(v2)
	if err != nil {
		t.Fatalf("New v2: %v", err)
	}
	if err := engineV2.Verify(snap); !errors.Is(err, ErrDefinitionMismatch) {
		t.Fatalf("removed profile version: want ErrDefinitionMismatch, got %v", err)
	}
	if _, err := engineV2.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 2}); err != nil {
		t.Fatalf("v2 should resolve: %v", err)
	}

	// Tool catalog drift (same tool name, new version) must not silently rebind.
	changed := baseDeps()
	changed.Catalog[1].Version = 2
	engineChanged, err := New(changed)
	if err != nil {
		t.Fatalf("New changed catalog: %v", err)
	}
	if err := engineChanged.Verify(snap); !errors.Is(err, ErrDefinitionMismatch) {
		t.Fatalf("catalog drift: want ErrDefinitionMismatch, got %v", err)
	}

	// Tampered snapshot content does not pass its own hash.
	tampered := snap
	tampered.Tools = append([]toolapi.Spec(nil), snap.Tools...)
	tampered.Tools[0].Version = 9
	if err := engine.Verify(tampered); !errors.Is(err, ErrDefinitionMismatch) {
		t.Fatalf("tampered tools: want ErrDefinitionMismatch, got %v", err)
	}
	prompt := snap
	prompt.SystemPrompt = "changed"
	if err := engine.Verify(prompt); !errors.Is(err, ErrDefinitionMismatch) {
		t.Fatalf("tampered prompt: want ErrDefinitionMismatch, got %v", err)
	}

	// Same profile version with a different definition body must stop too.
	sameVersion := baseDeps()
	sameVersion.Profiles[0].SystemPrompt = "different prompt"
	engineSame, err := New(sameVersion)
	if err != nil {
		t.Fatalf("New same version: %v", err)
	}
	if err := engineSame.Verify(snap); !errors.Is(err, ErrDefinitionMismatch) {
		t.Fatalf("definition drift: want ErrDefinitionMismatch, got %v", err)
	}
}

func TestResolveRequiresExactVersion(t *testing.T) {
	engine, err := New(baseDeps())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := engine.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 2}); !errors.Is(err, ErrUnknownProfile) {
		t.Fatalf("unknown version: want ErrUnknownProfile, got %v", err)
	}
	if _, err := engine.Resolve(api.Request{ProfileID: "", Version: 1}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty profile: want ErrInvalid, got %v", err)
	}
	if err := engine.Verify(api.Snapshot{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty snapshot: want ErrInvalid, got %v", err)
	}
}

func TestNewDoesNotAliasCallerInput(t *testing.T) {
	deps := baseDeps()
	engine, err := New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	snap, err := engine.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 1})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	deps.Profiles[0].AllowedTools[0] = "tampered"
	deps.Skills[0].Tools[0] = "tampered"
	deps.Catalog[0].Version = 77
	again, err := engine.Resolve(api.Request{ProfileID: "canvas_assistant", Version: 1})
	if err != nil {
		t.Fatalf("Resolve after caller mutation: %v", err)
	}
	if again.DefinitionHash != snap.DefinitionHash || again.CatalogHash != snap.CatalogHash {
		t.Fatal("engine aliases caller-owned input slices")
	}
}
