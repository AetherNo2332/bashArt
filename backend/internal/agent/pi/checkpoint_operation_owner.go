package pi

import (
	"encoding/json"

	"yingce/backend/internal/model"
)

// CheckpointCommitPlan is the validated, immutable input of one message
// checkpoint transaction. It carries only facts the checkpoint rules decide;
// run identity, transcript rows and session rows stay with the composition
// root, which feeds them to the ports below.
type CheckpointCommitPlan struct {
	Input            MessageCheckpoint
	Message          CheckpointMessage
	SessionEntries   []CheckpointSessionEntry
	AssistantText    string
	ReasoningText    string
	PublishAssistant bool
	AppendSession    bool
}

// PlanMessageCheckpoint validates the worker envelope and projects the facts
// one checkpoint transaction owns. Callers must fail closed on any error; a
// plan is never partially usable.
func PlanMessageCheckpoint(input MessageCheckpoint) (CheckpointCommitPlan, error) {
	plan := CheckpointCommitPlan{Input: input}
	message, err := ValidateMessageCheckpoint(input)
	if err != nil {
		return plan, err
	}
	entries, err := DecodeCheckpointSessionEntries(input.SessionEntries)
	if err != nil {
		return plan, err
	}
	plan.Message, plan.SessionEntries = message, entries
	plan.AssistantText = message.Text
	if plan.AssistantText == "" {
		plan.AssistantText = AssistantText(message.Content)
	}
	plan.ReasoningText = ReasoningText(message.Content)
	// A checkpoint that acknowledges a model task publishes only after that
	// task's completion gate has classified the provider stop reason.
	plan.PublishAssistant = input.TaskID == ""
	// The session is advanced only when the worker sent a revision, entries or
	// a new leaf. Replayed message checkpoints must not create an empty append.
	plan.AppendSession = input.SessionRevision > 0 || len(input.SessionEntries) > 0 || input.ActiveLeafID != ""
	return plan, nil
}

// CheckpointSessionAppend is the typed payload of one Pi session append.
type CheckpointSessionAppend struct {
	Revision     int64
	ActiveLeafID string
	Entries      []CheckpointSessionEntry
}

type CheckpointSessionPorts struct {
	Append func(CheckpointSessionAppend) (int64, error)
}

// AppendCheckpointSession advances the Pi session tree inside the caller's
// checkpoint transaction. It is a no-op unless the plan owns session changes.
func AppendCheckpointSession(plan CheckpointCommitPlan, p CheckpointSessionPorts) (int64, error) {
	if p.Append == nil {
		return 0, ErrOwnerUnavailable
	}
	if !plan.AppendSession {
		return 0, nil
	}
	return p.Append(CheckpointSessionAppend{
		Revision:     plan.Input.SessionRevision,
		ActiveLeafID: plan.Input.ActiveLeafID,
		Entries:      plan.SessionEntries,
	})
}

// CheckpointRecords selects the Pi transcript rows a message checkpoint replays
// against. Legacy engine rows never take part in Pi sequence continuity.
func CheckpointRecords(transcript []model.CloudAgentMessageRecord) []CheckpointRecord {
	records := make([]CheckpointRecord, 0, len(transcript))
	for _, record := range transcript {
		if record.Kind == "pi" {
			records = append(records, CheckpointRecord{Sequence: record.Sequence, Message: json.RawMessage(record.MessageJSON)})
		}
	}
	return records
}

// CheckpointCommitEvents projects the plan's own text into the events that are
// published with the same transaction as the checkpoint row.
func CheckpointCommitEvents(plan CheckpointCommitPlan, runID string, publish bool) []CheckpointEvent {
	return CheckpointEvents(plan.Input, runID, plan.Message, plan.AssistantText, plan.ReasoningText, publish)
}

// NativeReadSkillFacts is the frozen skill snapshot fact needed to project a
// native Skill read event. Index always refers to the caller's snapshot order.
type NativeReadSkillFacts struct {
	ID, Name, NativeName  string
	VersionLabel, Version string
}

// NativeReadEventPayload is the display projection of one native Skill read.
// Selected is false when the read is not attributable to an enabled snapshot
// entry, in which case only ToolName is emitted.
type NativeReadEventPayload struct {
	ToolName   string
	SkillID    string
	NativeName string
	SkillName  string
	Path       string
	Version    string
	Selected   bool
}

// MarshalJSON keeps the legacy event shape: an unattributed read emits only
// toolName, while a selected read keeps empty path and version keys.
func (p NativeReadEventPayload) MarshalJSON() ([]byte, error) {
	if !p.Selected {
		return json.Marshal(struct {
			ToolName string `json:"toolName"`
		}{p.ToolName})
	}
	return json.Marshal(struct {
		ToolName   string `json:"toolName"`
		SkillID    string `json:"skillId"`
		NativeName string `json:"nativeName"`
		SkillName  string `json:"skillName"`
		Path       string `json:"path"`
		Version    string `json:"version"`
	}{p.ToolName, p.SkillID, p.NativeName, p.SkillName, p.Path, p.Version})
}

// ProjectNativeReadEvent resolves the snapshot entry and version label for one
// read event. The selection index is never used as a persistent identity.
func ProjectNativeReadEvent(event NativeReadEvent, skills []NativeReadSkillFacts) NativeReadEventPayload {
	payload := NativeReadEventPayload{ToolName: "read"}
	if event.Selection.Index < 0 || event.Selection.Index >= len(skills) {
		return payload
	}
	skill := skills[event.Selection.Index]
	payload.Selected = true
	payload.SkillID, payload.NativeName, payload.SkillName = skill.ID, skill.NativeName, skill.Name
	payload.Path = event.Selection.Path
	payload.Version = skill.VersionLabel
	if payload.Version == "" {
		payload.Version = skill.Version
	}
	return payload
}
