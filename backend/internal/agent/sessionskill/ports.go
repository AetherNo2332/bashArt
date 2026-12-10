// Package sessionskill owns selection, pinning and freezing for a run. Storage
// and installed package access are capabilities injected at the composition root.
package sessionskill

import (
	"encoding/json"
	"errors"
	agentskill "yingce/backend/internal/agent/skill"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

var ErrUnavailable = errors.New("Agent skill port is not configured")

type Store interface {
	EnabledAgentSkillDefaults() ([]model.AgentSkillDefault, error)
	SkillVersion(id string) (*model.SkillVersion, error)
	Skill(id string) (*model.Skill, error)
	SkillFiles(versionID string) ([]model.SkillFile, error)
	AgentConversationSkills(conversationID string) ([]model.AgentConversationSkill, error)
	Missing(error) bool
}

type Library interface {
	SkillDetail(userID, id string) (*skills.SkillItem, error)
	SkillPackageFilesAtVersion(userID, skillID, versionID, hash string) ([]skills.SkillPackageFileItem, error)
	SkillPackageFileAtVersion(userID, skillID, versionID, hash, path string) (*skills.SkillPackageFileContent, error)
	GlobalSkillPackageFilesAtVersion(skillID, versionID, hash string) ([]skills.SkillPackageFileItem, error)
	GlobalSkillPackageFileAtVersion(skillID, versionID, hash, path string) (*skills.SkillPackageFileContent, error)
}

type Definition struct {
	BusinessType       string
	DefaultSkillScopes []string
	SkillIDs           []string
	AllowUserSkills    bool
}

// Snapshot uses raw JSON for the legacy files object. No caller can use an
// untyped map as an execution port; NativeFiles is the immutable read contract.
type Snapshot struct {
	Source       string                  `json:"source,omitempty"`
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Description  string                  `json:"description,omitempty"`
	Version      string                  `json:"version"`
	Hash         string                  `json:"hash"`
	Instruction  string                  `json:"instruction,omitempty"`
	Files        json.RawMessage         `json:"files,omitempty"`
	NativeName   string                  `json:"nativeName,omitempty"`
	VersionID    string                  `json:"versionId,omitempty"`
	VersionLabel string                  `json:"versionLabel,omitempty"`
	NativeFiles  []agentskill.NativeFile `json:"nativeFiles,omitempty"`
}

type Frozen struct {
	Skill      Snapshot
	FileCount  int
	TotalBytes int64
}

type Service struct {
	Store   Store
	Library Library
	Usage   UsageStore
}

func (s *Service) available() error {
	if s == nil || nilPort(s.Store) || nilPort(s.Library) {
		return ErrUnavailable
	}
	return nil
}
