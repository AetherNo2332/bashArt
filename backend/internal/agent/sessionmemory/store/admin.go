// Package store binds the session memory contracts to repository and document
// persistence. Admission rules and tool receipts stay in the parent package.
package store

import (
	"yingce/backend/internal/agent/sessionmemory"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Admin 提供管理端只读查询；缺 repository 时按未配置返回，不降级为空结果。
type Admin struct{ repo *repository.Repository }

var _ sessionmemory.AdminStore = (*Admin)(nil)

func NewAdmin(repo *repository.Repository) *Admin {
	return &Admin{repo: repo}
}

func (s *Admin) AdminAgentMemoryDocuments(userID string, limit int) ([]model.AgentMemoryDocument, error) {
	if s == nil || s.repo == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	return s.repo.AdminAgentMemoryDocuments(userID, limit)
}

func (s *Admin) MemoryUsers(ids []string) ([]sessionmemory.UserLabel, error) {
	if s == nil || s.repo == nil {
		return nil, sessionmemory.ErrUnavailable
	}
	users, err := s.repo.UsersByIDs(ids)
	if err != nil {
		return nil, err
	}
	result := make([]sessionmemory.UserLabel, 0, len(users))
	for id, user := range users {
		result = append(result, sessionmemory.UserLabel{ID: id, Username: user.Username, DisplayName: user.DisplayName})
	}
	return result, nil
}
