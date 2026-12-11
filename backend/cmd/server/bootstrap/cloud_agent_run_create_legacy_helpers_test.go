package bootstrap

import (
	"encoding/json"

	runliestore "yingce/backend/internal/agent/runlife/store"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/skills"
)

// These shims keep the legacy bootstrap tests independent while creation
// policy lives in runlife. They are test-only and do not carry production
// entrypoints.

func (s *Host) cloudAgentConversationIDFor(userID, runID, parentID string) string {
	if parentID == "" {
		return runID
	}
	if s == nil {
		return parentID
	}
	value, _ := (runliestore.CreationReader[cloudAgentRuntime]{Repo: s.repo}).ConversationID(userID, runID, parentID)
	return value
}

func (s *Host) resolveRunSkills(userID, conversationID string, ids []string, newConversation bool) ([]cloudAgentSkill, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	frozen, err := s.AgentSessionSkills.Resolve(userID, conversationID, ids, newConversation)
	if err != nil {
		return nil, err
	}
	return cloudAgentSkillsFromSession(frozen)
}

func (s *Host) isolatedAgentSkillSelection(draft *cloudAgentRunDraft) ([]skills.SkillSelectionItem, error) {
	if s == nil || s.AgentSessionSkills == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return s.AgentSessionSkills.Isolated(draft.userID, draft.conversationID, draft.parentID, sessionSkillDefinition(draft.definition), draft.req)
}

func cloudAgentSkillsFromSession(frozen []sessionskill.Snapshot) ([]cloudAgentSkill, error) {
	raw, err := json.Marshal(frozen)
	if err != nil {
		return nil, err
	}
	var result []cloudAgentSkill
	err = json.Unmarshal(raw, &result)
	return result, err
}
