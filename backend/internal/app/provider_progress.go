package app

import (
	"strings"

	"yingce/backend/internal/provider"
)

func (s *Service) syncProviderTaskProgress(taskID string, responseBody []byte) {
	if s == nil || strings.TrimSpace(taskID) == "" {
		return
	}
	s.GenerationEngine().SyncProgress(taskID, responseBody)
}

func providerProgressFromResponse(responseBody []byte) (int, bool) {
	return provider.ProgressFromResponse(responseBody)
}
