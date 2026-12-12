package worker

import (
	identityworker "yingce/backend/internal/identity/worker"
	"yingce/backend/internal/model"
)

// GrantStore is the persistence view needed to issue and check run grants.
type GrantStore interface {
	AgentWorker(string) (*model.AgentWorker, error)
	AgentRunAuthorization(string, string, string, int64) bool
}

// RunGrantSigner re-reads signing material on every operation so live token
// rotation disables old signatures instead of pinning the key at construction.
type RunGrantSigner struct {
	Store GrantStore
	Key   func() []byte
}

func (g *RunGrantSigner) Issue(workerID, owner, userID, runID string, epoch int64) (string, error) {
	if g == nil || g.Store == nil || g.Key == nil {
		return "", ErrUnavailable
	}
	return identityworker.NewGrants(g.Store, g.Key()).Issue(workerID, owner, userID, runID, epoch)
}

func (g *RunGrantSigner) Check(token, userID, runID, owner string, epoch int64) (string, bool) {
	if g == nil || g.Store == nil || g.Key == nil {
		return "", false
	}
	return identityworker.NewGrants(g.Store, g.Key()).Check(token, userID, runID, owner, epoch)
}
