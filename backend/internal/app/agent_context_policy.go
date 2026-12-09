package app

import (
	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/agentprofiles"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const agentContextVersion = agentprofiles.ContextContractVersion

type AgentContextScope struct {
	UserID   string             `json:"userId"`
	Business AgentBusinessScope `json:"business"`
}

type AgentContextPolicy struct {
	MemoryPolicy string
}

type AgentContextSnapshot struct {
	Version     int                      `json:"version"`
	Scope       AgentContextScope        `json:"scope"`
	Preferences AgentSharedPreferences   `json:"preferences"`
	Memory      cloudAgentMemorySnapshot `json:"memory"`
}

func (scope AgentContextScope) memoryKey() model.AgentScopeMemoryKey {
	return model.AgentScopeMemoryKey{UserID: scope.UserID, ScopeType: scope.Business.Type, ScopeID: scope.Business.ID}
}

func (s *Service) LoadAgentContextSnapshot(scope AgentContextScope, policy AgentContextPolicy) (AgentContextSnapshot, error) {
	durable := agentworkspace.Scope{OwnerID: scope.UserID, BusinessType: scope.Business.Type, BusinessID: scope.Business.ID}
	if err := durable.Validate(); err != nil {
		return AgentContextSnapshot{}, BadAuthRequest("Agent 上下文缺少明确业务范围")
	}
	prefs, err := s.AgentSharedPreferences(scope.UserID)
	if err != nil {
		return AgentContextSnapshot{}, err
	}
	snapshot := AgentContextSnapshot{Version: agentContextVersion, Scope: scope, Preferences: prefs}
	switch policy.MemoryPolicy {
	case "", "off":
		snapshot.Memory.Mode = model.AgentMemoryDocumentModeOff
	case "scope":
		snapshot.Memory, err = s.agentScopeMemorySnapshot(scope)
	default:
		return AgentContextSnapshot{}, BadAuthRequest("Agent 记忆策略无效")
	}
	return snapshot, err
}

func agentSharedPreferencesPrompt(prefs AgentSharedPreferences) string {
	return agentprofiles.SharedPreferencesPrompt(agentprofiles.SharedPreferences{
		Language: prefs.Language, Tone: prefs.Tone, Verbosity: prefs.Verbosity, Format: prefs.Format,
	})
}

func agentRequireIsolatedContext(snapshot *AgentContextSnapshot, userID string, scope AgentBusinessScope) error {
	if snapshot != nil {
		isolated := agentprofiles.ContextSnapshotScope{
			Version: snapshot.Version, UserID: snapshot.Scope.UserID,
			BusinessType: snapshot.Scope.Business.Type, BusinessID: snapshot.Scope.Business.ID,
		}
		if isolated.MatchesIsolatedContext(userID, scope.Type, scope.ID) {
			return nil
		}
	}
	err := kernel.NewAppError(409, "该会话使用旧版或无效的上下文合同，请新建会话")
	err.Reason = "agent_context_new_conversation_required"
	return err
}
