package bootstrap

import (
	"os"

	agentwake "yingce/backend/internal/agent/wake"
	agentwakestore "yingce/backend/internal/agent/wake/store"
	"yingce/backend/internal/repository"
)

func newStep17AgentWake(repo *repository.Repository) (*agentwake.Runtime, error) {
	if repo == nil {
		return nil, agentwake.ErrUnavailable
	}
	mode := os.Getenv("CANVAS_AGENT_WAKE_MODE")
	return agentwake.New(agentwakestore.New(repo), repo.Dialect() == "postgres" && (mode == "" || mode == "notify")), nil
}
