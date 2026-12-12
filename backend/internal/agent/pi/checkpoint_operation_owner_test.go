package pi

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

func TestPlanMessageCheckpointProjectsOwnedFacts(t *testing.T) {
	content := []any{
		map[string]any{"type": "thinking", "thinking": "先检查"},
		map[string]any{"type": "text", "text": "完成"},
	}
	message, err := json.Marshal(map[string]any{"role": "assistant", "content": content})
	if err != nil {
		t.Fatal(err)
	}
	input := MessageCheckpoint{
		Sequence: 1, Message: message, SessionRevision: 2, ActiveLeafID: "leaf",
		SessionEntries: []json.RawMessage{json.RawMessage(`{"id":"e1","parentId":"root","type":"message"}`)},
	}
	plan, err := PlanMessageCheckpoint(input)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Message.Role != "assistant" || plan.AssistantText != "完成" || plan.ReasoningText != "先检查" {
		t.Fatalf("plan text = %+v", plan)
	}
	if !plan.PublishAssistant || !plan.AppendSession {
		t.Fatalf("plan decisions = %+v", plan)
	}
	if len(plan.SessionEntries) != 1 || plan.SessionEntries[0].ID != "e1" || plan.SessionEntries[0].ParentID != "root" {
		t.Fatalf("plan entries = %+v", plan.SessionEntries)
	}
}

func TestPlanMessageCheckpointTextOverrideAndTaskBinding(t *testing.T) {
	message := json.RawMessage(`{"role":"assistant","text":"final","content":[{"type":"text","text":"draft"}]}`)
	plan, err := PlanMessageCheckpoint(MessageCheckpoint{Sequence: 1, Message: message, TaskID: "task"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.AssistantText != "final" || plan.PublishAssistant || plan.AppendSession {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestPlanMessageCheckpointRejectsInvalidEnvelope(t *testing.T) {
	if _, err := PlanMessageCheckpoint(MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"developer"}`)}); err == nil {
		t.Fatal("accepted an unknown role")
	}
	if _, err := PlanMessageCheckpoint(MessageCheckpoint{Sequence: 1, Message: json.RawMessage(`{"role":"user"}`), SessionEntries: []json.RawMessage{json.RawMessage(`{"type":"message"}`)}}); err == nil {
		t.Fatal("accepted a session entry without an ID")
	}
}

func TestAppendCheckpointSessionAdvancesOnlyOwnedChanges(t *testing.T) {
	called := false
	revision, err := AppendCheckpointSession(CheckpointCommitPlan{}, CheckpointSessionPorts{
		Append: func(CheckpointSessionAppend) (int64, error) { called = true; return 9, nil },
	})
	if err != nil || called || revision != 0 {
		t.Fatalf("unchanged session = %d, called=%v, err=%v", revision, called, err)
	}
	plan := CheckpointCommitPlan{
		Input:          MessageCheckpoint{SessionRevision: 3, ActiveLeafID: "leaf"},
		SessionEntries: []CheckpointSessionEntry{{ID: "e1", Raw: json.RawMessage(`{"id":"e1"}`)}},
		AppendSession:  true,
	}
	var got CheckpointSessionAppend
	revision, err = AppendCheckpointSession(plan, CheckpointSessionPorts{
		Append: func(append CheckpointSessionAppend) (int64, error) { got = append; return 8, nil },
	})
	if err != nil || revision != 8 || got.Revision != 3 || got.ActiveLeafID != "leaf" || len(got.Entries) != 1 {
		t.Fatalf("append = %+v, revision=%d, err=%v", got, revision, err)
	}
	if _, err := AppendCheckpointSession(plan, CheckpointSessionPorts{}); !errors.Is(err, ErrOwnerUnavailable) {
		t.Fatalf("missing port error = %v", err)
	}
}

func TestCheckpointRecordsSelectPiTranscriptOnly(t *testing.T) {
	records := CheckpointRecords([]model.CloudAgentMessageRecord{
		{Kind: "legacy", Sequence: 1, MessageJSON: `{"role":"user"}`},
		{Kind: "pi", Sequence: 2, MessageJSON: `{"role":"assistant"}`},
	})
	if len(records) != 1 || records[0].Sequence != 2 || string(records[0].Message) != `{"role":"assistant"}` {
		t.Fatalf("records = %+v", records)
	}
}

func TestCheckpointCommitEventsUsePlanText(t *testing.T) {
	message := json.RawMessage(`{"role":"assistant","content":[{"type":"thinking","thinking":"plan"},{"type":"text","text":"answer"}]}`)
	plan, err := PlanMessageCheckpoint(MessageCheckpoint{Sequence: 1, Message: message})
	if err != nil {
		t.Fatal(err)
	}
	events := CheckpointCommitEvents(plan, "run", plan.PublishAssistant)
	if len(events) != 2 || events[0].Kind != "reasoning_message" || events[1].Kind != "assistant_message" {
		t.Fatalf("events = %+v", events)
	}
	var payload struct {
		Text  string `json:"text"`
		Final bool   `json:"final"`
	}
	if err := json.Unmarshal(events[1].Payload, &payload); err != nil || payload.Text != "answer" || payload.Final {
		t.Fatalf("assistant payload = %s, %v", events[1].Payload, err)
	}
	if events = CheckpointCommitEvents(plan, "run", false); len(events) != 1 || events[0].Kind != "reasoning_message" {
		t.Fatalf("unpublished events = %+v", events)
	}
}

func TestProjectNativeReadEventSelectionAndVersionFallback(t *testing.T) {
	skills := []NativeReadSkillFacts{
		{ID: "a", Name: "Alpha", NativeName: "alpha", VersionLabel: "v2", Version: "hash"},
		{ID: "b", Name: "Beta", NativeName: "beta", Version: "plain"},
	}
	event := NativeReadEvent{Kind: "native_skill_read", Selection: NativeReadSelection{Index: 0, Path: "SKILL.md"}}
	payload := ProjectNativeReadEvent(event, skills)
	if !payload.Selected || payload.ToolName != "read" || payload.SkillID != "a" || payload.NativeName != "alpha" || payload.Path != "SKILL.md" || payload.Version != "v2" {
		t.Fatalf("payload = %+v", payload)
	}
	event.Selection = NativeReadSelection{Index: 1, Path: "references/a.md"}
	if payload = ProjectNativeReadEvent(event, skills); payload.Version != "plain" || payload.SkillName != "Beta" {
		t.Fatalf("fallback payload = %+v", payload)
	}
	event.Selection = NativeReadSelection{Index: -1}
	if payload = ProjectNativeReadEvent(event, skills); payload.Selected || payload.ToolName != "read" || payload.Path != "" {
		t.Fatalf("unattributed payload = %+v", payload)
	}
	if payload = ProjectNativeReadEvent(NativeReadEvent{Selection: NativeReadSelection{Index: 9}}, skills); payload.Selected {
		t.Fatalf("out-of-range payload = %+v", payload)
	}
}

func TestNativeReadEventPayloadJSONShape(t *testing.T) {
	selected, err := json.Marshal(NativeReadEventPayload{ToolName: "read", SkillID: "a", SkillName: "Alpha", Selected: true})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(selected, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 6 || string(fields["path"]) != `""` || string(fields["version"]) != `""` || string(fields["skillId"]) != `"a"` {
		t.Fatalf("selected payload = %s", selected)
	}
	unselected, err := json.Marshal(NativeReadEventPayload{ToolName: "read"})
	if err != nil {
		t.Fatal(err)
	}
	if string(unselected) != `{"toolName":"read"}` {
		t.Fatalf("unselected payload = %s", unselected)
	}
}
