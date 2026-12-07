package app

import (
	"context"
	"errors"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/tools"
)

// Web search keeps its Agent-facing DTO names; the Tavily protocol, query
// validation and source scrubbing live in the tools capability.
type agentWebSearchSource = tools.WebSearchSource
type agentWebSearchResult = tools.WebSearchResult

func (s *Service) agentWebSearch(query string) (*agentWebSearchResult, error) {
	if _, err := tools.NormalizeWebSearchQuery(query); err != nil {
		return nil, err
	}
	_, setting, err := s.readAgentWebSearchSetting()
	if err != nil {
		return nil, err
	}
	if !setting.Enabled || setting.EncryptedAPIKey == "" {
		return nil, kernel.Forbidden("联网搜索已关闭或未配置 Tavily API Key")
	}
	key, err := s.decryptSettingSecret(setting.EncryptedAPIKey)
	if err != nil {
		return nil, errors.New("Tavily 密钥读取失败，请管理员重新配置")
	}
	return tools.SearchWeb(context.Background(), key, query, s.agentWebSearchHTTPClient)
}
