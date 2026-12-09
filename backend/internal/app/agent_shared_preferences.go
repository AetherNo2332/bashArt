package app

import (
	"errors"

	"gorm.io/gorm"

	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type AgentSharedPreferences = model.AgentSharedPreferences

func (s *Service) AgentSharedPreferences(userID string) (AgentSharedPreferences, error) {
	if err := agentworkspace.ValidateOwner(userID); err != nil {
		return AgentSharedPreferences{}, kernel.Unauthorized("请先登录")
	}
	prefs, err := s.repo.AgentSharedPreferences(userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return AgentSharedPreferences{}, nil
	}
	return prefs, err
}

func (s *Service) UpdateAgentSharedPreferences(userID string, prefs AgentSharedPreferences) (AgentSharedPreferences, error) {
	if err := agentworkspace.ValidateOwner(userID); err != nil {
		return AgentSharedPreferences{}, kernel.Unauthorized("请先登录")
	}
	normalized, err := agentworkspace.NormalizePreferences(agentworkspace.Preferences{
		Language: prefs.Language, Tone: prefs.Tone, Verbosity: prefs.Verbosity, Format: prefs.Format, Revision: prefs.Revision,
	})
	if err != nil {
		return AgentSharedPreferences{}, kernel.BadAuthRequest("共享偏好的语言、语气、详略、格式或 revision 无效")
	}
	prefs.Language, prefs.Tone, prefs.Verbosity, prefs.Format = normalized.Language, normalized.Tone, normalized.Verbosity, normalized.Format
	saved, err := s.repo.SaveAgentSharedPreferences(userID, prefs)
	if errors.Is(err, repository.ErrTaskStateConflict) {
		conflict := kernel.NewAppError(409, "共享偏好已在其他页面修改，请重新加载后保存")
		conflict.Reason = "agent_preferences_conflict"
		return AgentSharedPreferences{}, conflict
	}
	return saved, err
}
