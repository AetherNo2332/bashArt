package websearch

import (
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const agentWebSearchSettingKey = "agent_web_search"

type AgentWebSearchSettingRequest struct {
	Enabled          bool   `json:"enabled"`
	APIKey           string `json:"apiKey"`
	ClearAPIKey      bool   `json:"clearApiKey"`
	ExpectedRevision int64  `json:"expectedRevision"`
}
type PublicAgentWebSearchSetting struct {
	Enabled   bool       `json:"enabled"`
	HasAPIKey bool       `json:"hasApiKey"`
	Revision  int64      `json:"revision"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}
type SettingValue struct {
	Enabled         bool   `json:"enabled"`
	EncryptedAPIKey string `json:"encryptedApiKey,omitempty"`
	Revision        int64  `json:"revision"`
}

func (s *Service) ReadSetting() (*model.SystemSetting, SettingValue, error) {
	if err := s.ready(); err != nil {
		return nil, SettingValue{}, err
	}
	row, err := s.store.SystemSettingOptional(agentWebSearchSettingKey)
	value := SettingValue{}
	if err != nil {
		return nil, value, err
	}
	if row != nil && json.Unmarshal([]byte(row.ValueJSON), &value) != nil {
		return nil, value, kernel.BadAuthRequest("联网搜索配置格式无效")
	}
	return row, value, nil
}
func publicAgentWebSearchSetting(row *model.SystemSetting, value SettingValue) *PublicAgentWebSearchSetting {
	result := &PublicAgentWebSearchSetting{Enabled: value.Enabled, HasAPIKey: value.EncryptedAPIKey != "", Revision: value.Revision}
	if row != nil {
		result.UpdatedAt = &row.UpdatedAt
	}
	return result
}
func (s *Service) AdminAgentWebSearchSetting(actor *model.User) (*PublicAgentWebSearchSetting, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	row, value, err := s.ReadSetting()
	if err != nil {
		return nil, err
	}
	return publicAgentWebSearchSetting(row, value), nil
}
func (s *Service) UpdateAgentWebSearchSetting(actor *model.User, input AgentWebSearchSettingRequest) (*PublicAgentWebSearchSetting, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	row, value, err := s.ReadSetting()
	if err != nil {
		return nil, err
	}
	if input.ExpectedRevision < 0 || input.ExpectedRevision != value.Revision {
		return nil, kernel.NewAppError(409, "联网搜索配置已修改，请重新读取后保存")
	}
	key := strings.TrimSpace(input.APIKey)
	if len(key) > 2048 || strings.ContainsAny(key, " \t\r\n") || (input.ClearAPIKey && key != "") {
		return nil, kernel.BadAuthRequest("Tavily API Key 格式无效")
	}
	if input.ClearAPIKey {
		value.EncryptedAPIKey = ""
	}
	if key != "" {
		value.EncryptedAPIKey, err = s.secrets.EncryptSettingSecret(key)
		if err != nil {
			return nil, err
		}
	}
	if input.Enabled && value.EncryptedAPIKey == "" {
		return nil, kernel.BadAuthRequest("请配置 Tavily API Key 后启用联网搜索")
	}
	value.Enabled = input.Enabled
	value.Revision++
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	next := &model.SystemSetting{Key: agentWebSearchSettingKey, ValueJSON: string(data), UpdatedBy: actor.ID, UpdatedAt: time.Now()}
	previous := ""
	if row != nil {
		previous = row.ValueJSON
		next.CreatedAt = row.CreatedAt
	}
	if err := s.store.SaveAgentWebSearchSetting(next, previous); err != nil {
		return nil, err
	}
	return publicAgentWebSearchSetting(next, value), nil
}
func (s *Service) Enabled() (bool, error) {
	if err := s.ready(); err != nil {
		return false, err
	}
	_, value, err := s.ReadSetting()
	return value.Enabled && value.EncryptedAPIKey != "", err
}
