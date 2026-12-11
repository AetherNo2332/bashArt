// Package store binds Agent web search settings to the policy settings and
// secret services. Query and provider policy stay in the parent package.
package store

import (
	"net/http"

	agentsearch "yingce/backend/internal/agent/websearch"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
)

type Settings struct {
	settings *websearch.Service
	secrets  *secret.Service
}

func (s *Settings) ReadSearchSetting() (agentsearch.Setting, error) {
	_, v, err := s.settings.ReadSetting()
	return agentsearch.Setting{Enabled: v.Enabled, EncryptedAPIKey: v.EncryptedAPIKey}, err
}

func (s *Settings) DecryptSettingSecret(value string) (string, error) {
	return s.secrets.DecryptSettingSecret(value)
}

// NewService assembles web search over the current settings and secrets.
func NewService(settings *websearch.Service, secrets *secret.Service, client *http.Client) (*agentsearch.Service, error) {
	if settings == nil || secrets == nil {
		return nil, agentsearch.ErrUnavailable
	}
	return agentsearch.New(&Settings{settings: settings, secrets: secrets}, client), nil
}
