package sessionskill

import agentskill "yingce/backend/internal/agent/skill"

// FrozenSkill is the persisted run-skill snapshot carried by an agent run.
// Field names and JSON keys stay compatible with existing checkpoints.
type FrozenSkill struct {
	Source       string                  `json:"source,omitempty"`
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Description  string                  `json:"description,omitempty"`
	Version      string                  `json:"version"`
	Hash         string                  `json:"hash"`
	Instruction  string                  `json:"instruction,omitempty"`
	Files        map[string]string       `json:"files,omitempty"`
	NativeName   string                  `json:"nativeName,omitempty"`
	VersionID    string                  `json:"versionId,omitempty"`
	VersionLabel string                  `json:"versionLabel,omitempty"`
	NativeFiles  []agentskill.NativeFile `json:"nativeFiles,omitempty"`
}
