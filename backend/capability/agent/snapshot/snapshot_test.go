package snapshot

import (
	"encoding/json"
	"strings"
	"testing"

	"bashart/backend/capability/agent/api"
	"bashart/backend/foundation/agentprotocol"
	"bashart/backend/foundation/toolapi"
)

func snapshotTestDefinition() api.RunDefinition {
	return api.RunDefinition{
		ID: "def_snapshot", Version: 2, SystemPrompt: "sys", ModelID: "model_a",
		ToolNames: []string{"critique.report.read", "drama.episode.read"},
		Tools: []toolapi.Spec{
			{Name: "drama.episode.read", Version: 4, InputSchema: json.RawMessage(`{"type":"object"}`),
				OutputSchema: json.RawMessage(`{"type":"object"}`), Write: false, Approval: toolapi.ApprovalNone},
			{Name: "critique.report.read", Version: 3, InputSchema: json.RawMessage(`{"type":"object"}`),
				Write: false, Approval: toolapi.ApprovalNone},
		},
		Skills:   []api.RunSkill{{ID: "skill.a", Version: 7, ContentHash: "h"}},
		SkillIDs: []string{"skill.a@v7"},
		MaxSteps: 9, MaxTokensPerStep: 1024, MaxCostMicrocredits: 9000, ModelContextWindow: 32768,
	}
}

func snapshotTestInput() Input {
	return Input{
		RunID: "run_snap_01", SessionID: "sess_snap_01", OwnerUserID: "alice",
		MessageID: "msg_snap_01", ScopeType: "drama", ScopeID: "work_01", Text: "hello",
		SelectionsJSON:     `[{"id":"sel_1","kind":"node","ref":"node_7"}]`,
		BudgetMicrocredits: 4000, Definition: snapshotTestDefinition(),
	}
}

func snapshotTestProjector(t *testing.T) *T {
	t.Helper()
	p, err := New(Deps{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

func TestBuildInitialSnapshotValidatesAndIsDeterministic(t *testing.T) {
	p := snapshotTestProjector(t)
	in := snapshotTestInput()
	first, err := p.Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	second, err := p.Build(in)
	if err != nil || string(first) != string(second) {
		t.Fatalf("Build is not deterministic: %v", err)
	}
	// The stored bytes must satisfy the shared Go/TS snapshot.result contract.
	frame, err := json.Marshal(map[string]any{
		"type": agentprotocol.TypeSnapshotResult, "protocol": agentprotocol.Protocol,
		"snapshot": json.RawMessage(first),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := agentprotocol.Validate(frame); err != nil {
		t.Fatalf("shared protocol validation: %v\n%s", err, first)
	}
	var doc struct {
		RunID             string `json:"run_id"`
		SessionID         string `json:"session_id"`
		DefinitionID      string `json:"definition_id"`
		DefinitionVersion int    `json:"definition_version"`
		OwnerUserID       string `json:"owner_user_id"`
		Status            string `json:"status"`
		Scope             struct {
			Type string `json:"type"`
			ID   string `json:"id"`
		} `json:"scope"`
		Model struct {
			ID              string `json:"id"`
			ContextWindow   int    `json:"context_window"`
			MaxOutputTokens int    `json:"max_output_tokens"`
		} `json:"model"`
		Input struct {
			Text       string `json:"text"`
			Selections []struct {
				ID string `json:"id"`
			} `json:"selections"`
		} `json:"input"`
		History []any `json:"history"`
		Tools   []struct {
			Name    string `json:"name"`
			Version int    `json:"version"`
		} `json:"tools"`
		Budget struct {
			MaxSteps int   `json:"max_steps"`
			MaxCost  int64 `json:"max_cost_microcredits"`
		} `json:"budget"`
		CancelRequested bool `json:"cancel_requested"`
		Recovery        struct {
			Format  string `json:"format"`
			Entries []struct {
				ID        string  `json:"id"`
				ParentID  *string `json:"parent_id"`
				RunID     string  `json:"run_id"`
				Role      string  `json:"role"`
				MessageID string  `json:"message_id"`
				Content   []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"entries"`
			LeafID             *string  `json:"leaf_id"`
			InjectedMessageIDs []string `json:"injected_message_ids"`
			ConfirmedSeq       int64    `json:"confirmed_seq"`
		} `json:"recovery"`
	}
	if err := json.Unmarshal(first, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.RunID != in.RunID || doc.SessionID != in.SessionID || doc.DefinitionID != "def_snapshot" ||
		doc.DefinitionVersion != 2 || doc.OwnerUserID != "alice" || doc.Status != "running" ||
		doc.Scope.Type != "drama" || doc.Scope.ID != "work_01" {
		t.Fatalf("snapshot identity/definition = %+v", doc)
	}
	if doc.Model.ID != "model_a" || doc.Model.ContextWindow != 32768 || doc.Model.MaxOutputTokens != 1024 {
		t.Fatalf("model limits = %+v", doc.Model)
	}
	if doc.Input.Text != "hello" || len(doc.Input.Selections) != 1 || doc.Input.Selections[0].ID != "sel_1" {
		t.Fatalf("input = %+v", doc.Input)
	}
	if doc.History == nil || len(doc.History) != 0 || doc.CancelRequested {
		t.Fatalf("history/cancel = %+v %v", doc.History, doc.CancelRequested)
	}
	if len(doc.Tools) != 2 || doc.Tools[0].Name != "critique.report.read" || doc.Tools[0].Version != 3 ||
		doc.Tools[1].Name != "drama.episode.read" || doc.Tools[1].Version != 4 {
		t.Fatalf("tool versions (sorted, frozen) = %+v", doc.Tools)
	}
	if doc.Budget.MaxSteps != 9 || doc.Budget.MaxCost != 4000 {
		t.Fatalf("budget (message lowered the definition ceiling only) = %+v", doc.Budget)
	}
	rec := doc.Recovery
	if rec.Format != agentprotocol.RecoveryFormat || len(rec.Entries) != 1 || rec.LeafID == nil ||
		rec.Entries[0].ID != *rec.LeafID || rec.Entries[0].ParentID != nil || rec.Entries[0].Role != "user" ||
		rec.Entries[0].RunID != in.RunID || rec.Entries[0].MessageID != in.MessageID ||
		len(rec.Entries[0].Content) != 1 || rec.Entries[0].Content[0].Text != "hello" ||
		rec.ConfirmedSeq != 0 || len(rec.InjectedMessageIDs) != 0 {
		t.Fatalf("recovery ledger = %+v", rec)
	}
}

func TestBuildRejectsInvalidFrozenInputs(t *testing.T) {
	p := snapshotTestProjector(t)
	cases := []struct {
		name string
		edit func(*Input)
	}{
		{"missing run", func(in *Input) { in.RunID = "" }},
		{"missing owner", func(in *Input) { in.OwnerUserID = "" }},
		{"missing scope", func(in *Input) { in.ScopeID = "" }},
		{"empty text", func(in *Input) { in.Text = " " }},
		{"missing definition", func(in *Input) { in.Definition.ID = "" }},
		{"bad definition version", func(in *Input) { in.Definition.Version = 0 }},
		{"missing model", func(in *Input) { in.Definition.ModelID = "" }},
		{"zero max steps", func(in *Input) { in.Definition.MaxSteps = 0 }},
		{"zero output limit", func(in *Input) { in.Definition.MaxTokensPerStep = 0 }},
		{"window below output", func(in *Input) { in.Definition.ModelContextWindow = 100 }},
		{"budget above ceiling", func(in *Input) { in.BudgetMicrocredits = 9001 }},
		{"negative budget", func(in *Input) { in.BudgetMicrocredits = -1 }},
		{"invalid selections", func(in *Input) { in.SelectionsJSON = `{"id":1}` }},
		{"empty selection field", func(in *Input) { in.SelectionsJSON = `[{"id":"s","kind":"","ref":"r"}]` }},
		{"tool name not admitted", func(in *Input) { in.Definition.ToolNames = []string{"drama.episode.read"} }},
		{"tool name without spec", func(in *Input) { in.Definition.ToolNames = append(in.Definition.ToolNames, "critique.review.start") }},
		{"duplicate tool", func(in *Input) { in.Definition.Tools = append(in.Definition.Tools, in.Definition.Tools[0]) }},
		{"write without approval", func(in *Input) {
			in.Definition.Tools[0].Write = true
			in.Definition.Tools[0].Approval = toolapi.ApprovalNone
		}},
		{"invalid input schema", func(in *Input) { in.Definition.Tools[0].InputSchema = json.RawMessage(`{`) }},
		{"invalid protocol tool name", func(in *Input) { in.Definition.Tools[0].Name = "Bad Name" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := snapshotTestInput()
			tc.edit(&in)
			if body, err := p.Build(in); err == nil {
				t.Fatalf("Build accepted invalid input: %s", body)
			}
		})
	}
}

func TestEffectiveSkillsPinsExactVersions(t *testing.T) {
	p := snapshotTestProjector(t)
	def := snapshotTestDefinition()
	all, err := p.EffectiveSkills(def, "[]")
	if err != nil || all != `["skill.a@v7"]` {
		t.Fatalf("default skills = %s %v", all, err)
	}
	chosen, err := p.EffectiveSkills(def, `["skill.a@v7"]`)
	if err != nil || chosen != `["skill.a@v7"]` {
		t.Fatalf("chosen skills = %s %v", chosen, err)
	}
	if _, err := p.EffectiveSkills(def, `["skill.a@v8"]`); err == nil {
		t.Fatal("unregistered skill version must fail")
	}
	if _, err := p.EffectiveSkills(def, `["skill.a"]`); err == nil {
		t.Fatal("unversioned skill must fail")
	}
	if _, err := p.EffectiveSkills(def, `{"bad":true}`); err == nil || !strings.Contains(err.Error(), "json string array") {
		t.Fatalf("malformed skill list: %v", err)
	}
	broken := def
	broken.Skills = []api.RunSkill{{ID: "", Version: 1}}
	if _, err := p.EffectiveSkills(broken, "[]"); err == nil {
		t.Fatal("definition with invalid skill version must fail")
	}
}
