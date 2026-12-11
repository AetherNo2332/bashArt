package sessionskill

import (
	"encoding/json"
	"strings"

	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

// FrozenFromSnapshot projects a selection snapshot into the persisted run-skill
// shape. Files keeps the path-to-hash map used by checkpoints.
func FrozenFromSnapshot(snapshot Snapshot) (FrozenSkill, error) {
	frozen := FrozenSkill{
		Source: snapshot.Source, ID: snapshot.ID, Name: snapshot.Name, Description: snapshot.Description,
		Version: snapshot.Version, Hash: snapshot.Hash, Instruction: snapshot.Instruction,
		NativeName: snapshot.NativeName, VersionID: snapshot.VersionID, VersionLabel: snapshot.VersionLabel,
		NativeFiles: snapshot.NativeFiles,
	}
	if len(snapshot.Files) > 0 {
		if err := json.Unmarshal(snapshot.Files, &frozen.Files); err != nil {
			return FrozenSkill{}, err
		}
	}
	return frozen, nil
}

func FrozenFromSnapshots(snapshots []Snapshot) ([]FrozenSkill, error) {
	result := make([]FrozenSkill, 0, len(snapshots))
	for _, snapshot := range snapshots {
		frozen, err := FrozenFromSnapshot(snapshot)
		if err != nil {
			return nil, err
		}
		result = append(result, frozen)
	}
	return result, nil
}

// SnapshotsFromFrozen keeps the existing checkpoint wire shape: the legacy
// files object is re-encoded as raw JSON for the selection snapshot.
func SnapshotsFromFrozen(skills []FrozenSkill) ([]Snapshot, error) {
	raw, err := json.Marshal(skills)
	if err != nil {
		return nil, err
	}
	var result []Snapshot
	err = json.Unmarshal(raw, &result)
	return result, err
}

// PublicSkills drops instructions and package files from the run view.
func PublicSkills(skills []FrozenSkill) []FrozenSkill {
	out := make([]FrozenSkill, 0, len(skills))
	for _, skill := range skills {
		skill.Instruction = ""
		skill.Files = nil
		skill.NativeFiles = nil
		out = append(out, skill)
	}
	return out
}

func (f FrozenSkill) ResolvedNativeName() string {
	return kernel.FirstNonEmpty(strings.TrimSpace(f.NativeName), agentskill.NativeName(f.ID))
}

func (f FrozenSkill) NativeSelection() agentskill.NativeSelection {
	value := agentskill.NativeSelection{ID: f.ID, NativeName: f.NativeName, Name: f.Name, Description: f.Description,
		VersionID: f.VersionID, Version: f.Version, VersionLabel: f.VersionLabel, Hash: f.Hash, Instruction: f.Instruction, NativeFiles: f.NativeFiles}
	for path, hash := range f.Files {
		value.Files = append(value.Files, agentskill.NativeFile{Path: path, SHA256: hash})
	}
	return value
}

func (f FrozenSkill) EntryDigest() (string, int64, error) {
	return agentskill.EntryDigest(f.ResolvedNativeName(), f.Name, f.Description, f.Instruction)
}

func (f FrozenSkill) NormalizeEntry() (string, error) {
	return agentskill.NormalizeEntry(f.ResolvedNativeName(), f.Name, f.Description, f.Instruction)
}

func (f FrozenSkill) IndexContextBytes() int64 {
	return agentskill.IndexContextBytes(kernel.FirstNonEmpty(f.NativeName, agentskill.NativeName(f.ID)), f.Name, f.Description)
}

func (f FrozenSkill) NativeSnapshot() (agentskill.NativeSnapshot, error) {
	return agentskill.MakeNativeSnapshot(f.NativeSelection())
}

func (f FrozenSkill) Snapshot() Snapshot {
	return Snapshot{Source: f.Source, ID: f.ID, VersionID: f.VersionID, Version: f.Version, Hash: f.Hash}
}

// FrozenConversationRows keeps skill rows ordered by their run snapshot.
func FrozenConversationRows(conversationID string, skills []FrozenSkill) []model.AgentConversationSkill {
	rows := make([]model.AgentConversationSkill, 0, len(skills))
	for position, skill := range skills {
		rows = append(rows, model.AgentConversationSkill{ConversationID: conversationID, SkillID: skill.ID, SkillVersionID: skill.VersionID, ContentHash: skill.Hash, Source: skill.Source, Position: position})
	}
	return rows
}

// FreezeFrozen resolves selections and projects them into the persisted shape.
func (s *Service) FreezeFrozen(userID string, resolved []skills.SkillSelectionItem) ([]FrozenSkill, error) {
	snapshots, err := s.Freeze(userID, resolved)
	if err != nil {
		return nil, err
	}
	return FrozenFromSnapshots(snapshots)
}

// FrozenSkills resolves installed user skills into the persisted run shape.
func (s *Service) FrozenSkills(userID string, ids []string) ([]FrozenSkill, error) {
	result := make([]FrozenSkill, 0, len(ids))
	for _, id := range ids {
		frozen, err := s.UserSnapshot(userID, id)
		if err != nil {
			return nil, err
		}
		skill, err := FrozenFromSnapshot(frozen.Skill)
		if err != nil {
			return nil, err
		}
		result = append(result, skill)
	}
	return result, nil
}
