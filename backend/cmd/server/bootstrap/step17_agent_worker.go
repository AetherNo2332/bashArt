package bootstrap

import (
	"os"
	agentworker "yingce/backend/internal/agent/worker"
	"yingce/backend/internal/identity/worker"
	"yingce/backend/internal/repository"
)

// Signing material is intentionally read on every operation, matching the
// original control plane's live token rotation and disabling old signatures.
type step17AgentRunGrants struct {
	store worker.GrantRepository
	key   func() []byte
}

func (g *step17AgentRunGrants) Issue(workerID, owner, userID, runID string, epoch int64) (string, error) {
	if g == nil || g.store == nil || g.key == nil {
		return "", agentworker.ErrUnavailable
	}
	return worker.NewGrants(g.store, g.key()).Issue(workerID, owner, userID, runID, epoch)
}
func (g *step17AgentRunGrants) Check(token, userID, runID, owner string, epoch int64) (string, bool) {
	if g == nil || g.store == nil || g.key == nil {
		return "", false
	}
	return worker.NewGrants(g.store, g.key()).Check(token, userID, runID, owner, epoch)
}
func step17AgentSigningKey() []byte {
	key, _ := agentworker.SigningKey(os.Getenv("CANVAS_AGENT_INTERNAL_TOKEN"))
	return key
}
func newStep17AgentWorker(repo *repository.Repository) (*agentworker.Service, error) {
	if repo == nil {
		return nil, agentworker.ErrUnavailable
	}
	return agentworker.NewService(worker.NewRegistry(repo), &step17AgentRunGrants{store: repo, key: step17AgentSigningKey}, step17AgentSchedulerAdmin{}, os.Getenv), nil
}
