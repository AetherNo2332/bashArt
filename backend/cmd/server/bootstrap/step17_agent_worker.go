package bootstrap

import (
	"os"

	agentworker "yingce/backend/internal/agent/worker"
	"yingce/backend/internal/identity/worker"
	"yingce/backend/internal/repository"
)

// Signing material is intentionally read on every operation, matching the
// original control plane's live token rotation and disabling old signatures.
func step17AgentSigningKey() []byte {
	key, _ := agentworker.SigningKey(os.Getenv("CANVAS_AGENT_INTERNAL_TOKEN"))
	return key
}
func newStep17AgentWorker(repo *repository.Repository) (*agentworker.Service, error) {
	if repo == nil {
		return nil, agentworker.ErrUnavailable
	}
	return agentworker.NewService(worker.NewRegistry(repo), &agentworker.RunGrantSigner{Store: repo, Key: step17AgentSigningKey}, step17AgentSchedulerAdmin{}, os.Getenv), nil
}
