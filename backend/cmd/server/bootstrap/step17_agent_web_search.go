package bootstrap

import (
	"net/http"
	agentsearch "yingce/backend/internal/agent/websearch"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
)

type step17AgentSearchSettings struct {
	settings *websearch.Service
	secrets  *secret.Service
}

func (s *step17AgentSearchSettings) ReadSearchSetting() (agentsearch.Setting, error) {
	_, v, err := s.settings.ReadSetting()
	return agentsearch.Setting{Enabled: v.Enabled, EncryptedAPIKey: v.EncryptedAPIKey}, err
}
func (s *step17AgentSearchSettings) DecryptSettingSecret(value string) (string, error) {
	return s.secrets.DecryptSettingSecret(value)
}
func newStep17AgentWebSearch(settings *websearch.Service, secrets *secret.Service, client *http.Client) (*agentsearch.Service, error) {
	if settings == nil || secrets == nil {
		return nil, agentsearch.ErrUnavailable
	}
	return agentsearch.New(&step17AgentSearchSettings{settings: settings, secrets: secrets}, client), nil
}
