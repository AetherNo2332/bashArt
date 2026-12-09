package app

import (
	"errors"
	"strings"
	"yingce/backend/internal/kernel"

	"gorm.io/gorm"

	agentworkspace "yingce/backend/internal/agent/workspace"
	"yingce/backend/internal/model"
)

type AgentWorkspaceView struct {
	WorkspaceID  string `json:"workspaceId"`
	CanvasID     string `json:"canvasId"`
	Revision     int64  `json:"revision"`
	AgentsMD     string `json:"agentsMd"`
	AgentsMDHash string `json:"agentsMdHash"`
}

// WorkspaceSnapshot freezes only the current canvas document for a run.
type WorkspaceSnapshot struct {
	WorkspaceID  string `json:"workspaceId"`
	CanvasID     string `json:"canvasId"`
	Revision     int64  `json:"revision"`
	AgentsMD     string `json:"agentsMd"`
	AgentsMDHash string `json:"agentsMdHash"`
}

func (s *Service) workspaceSnapshotForUser(userID, canvasID string) (*model.AgentWorkspaceSnapshot, error) {
	if strings.TrimSpace(userID) == "" || strings.TrimSpace(canvasID) == "" {
		return nil, kernel.BadAuthRequest("用户和画布 ID 不能为空")
	}
	if _, err := s.repo.CanvasProjectForUser(userID, canvasID); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, kernel.NewAppError(404, "画布不存在")
		}
		return nil, err
	}
	return s.repo.AgentWorkspaceSnapshot(userID, canvasID)
}

func workspaceView(snapshot *model.AgentWorkspaceSnapshot) *AgentWorkspaceView {
	return &AgentWorkspaceView{WorkspaceID: snapshot.ID, CanvasID: snapshot.CanvasID, Revision: snapshot.Revision, AgentsMD: snapshot.AgentsMD, AgentsMDHash: snapshot.AgentsMDHash}
}

func (s *Service) GetAgentWorkspace(userID, canvasID string) (*AgentWorkspaceView, error) {
	snapshot, err := s.workspaceSnapshotForUser(userID, canvasID)
	if err != nil {
		return nil, err
	}
	return workspaceView(snapshot), nil
}

func (s *Service) UpdateAgentWorkspace(userID, canvasID string, revision int64, agentsMD string) (*AgentWorkspaceView, error) {
	if err := agentworkspace.ValidateDocument(revision, agentsMD); err != nil {
		return nil, kernel.BadAuthRequest("Workspace 文档须为 UTF-8，最大 64KB，revision 不得为负")
	}
	if _, err := s.workspaceSnapshotForUser(userID, canvasID); err != nil {
		return nil, err
	}
	if _, err := s.repo.UpdateAgentWorkspace(userID, canvasID, revision, agentsMD, agentworkspace.DocumentHash(agentsMD)); err != nil {
		return nil, err
	}
	return s.GetAgentWorkspace(userID, canvasID)
}

func (s *Service) FreezeWorkspaceSnapshot(userID, canvasID string) (WorkspaceSnapshot, error) {
	row, err := s.workspaceSnapshotForUser(userID, canvasID)
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	return WorkspaceSnapshot{WorkspaceID: row.ID, CanvasID: row.CanvasID, Revision: row.Revision, AgentsMD: row.AgentsMD, AgentsMDHash: row.AgentsMDHash}, nil
}

func workspacePrompt(snapshot *WorkspaceSnapshot) string {
	if snapshot == nil {
		return ""
	}
	return agentworkspace.Prompt(snapshot.AgentsMD)
}
