package store

import (
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/repository"
)

// NewService assembles the session-skill capability over one repository and
// the installed/global package library.
func NewService(repo *repository.Repository, library sessionskill.Library) (*sessionskill.Service, error) {
	if repo == nil || library == nil {
		return nil, sessionskill.ErrUnavailable
	}
	return &sessionskill.Service{Store: New(repo), Library: library, Usage: NewUsage(repo)}, nil
}
