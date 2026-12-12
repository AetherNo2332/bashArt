package bootstrap

import (
	"net/http"

	agentsearch "yingce/backend/internal/agent/websearch"
	agentsearchstore "yingce/backend/internal/agent/websearch/store"
	"yingce/backend/internal/policysettings/secret"
	"yingce/backend/internal/policysettings/websearch"
)

func newStep17AgentWebSearch(settings *websearch.Service, secrets *secret.Service, client *http.Client) (*agentsearch.Service, error) {
	return agentsearchstore.NewService(settings, secrets, client)
}
