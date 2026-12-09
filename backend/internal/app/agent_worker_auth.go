package app

import (
	"os"
	"yingce/backend/internal/kernel"

	agentworker "yingce/backend/internal/agent/worker"
	"yingce/backend/internal/identity/worker"
	"yingce/backend/internal/model"
)

type AgentRunGrant = worker.Grant

func agentGrantKey() []byte {
	key, _ := agentworker.SigningKey(os.Getenv("CANVAS_AGENT_INTERNAL_TOKEN"))
	return key
}
func (s *Service) workerGrants() *worker.Grants     { return worker.NewGrants(s.repo, agentGrantKey()) }
func (s *Service) workerRegistry() *worker.Registry { return worker.NewRegistry(s.repo) }
func (s *Service) AgentWorkerOwnsOwner(workerID, owner string) bool {
	return agentworker.OwnsOwner(workerID, owner)
}
func (s *Service) SeedAgentWorker() error {
	return s.workerRegistry().Seed(os.Getenv("CANVAS_AGENT_WORKER_ID"), os.Getenv("CANVAS_AGENT_WORKER_TOKEN"), os.Getenv("CANVAS_AGENT_WORKER_USER_ID"))
}
func (s *Service) AuthenticateAgentWorker(id, secret string) (*model.AgentWorker, error) {
	return s.workerRegistry().Authenticate(id, secret)
}
func (s *Service) IssueAgentRunGrant(workerID, owner, userID, runID string, epoch int64) (string, error) {
	return s.workerGrants().Issue(workerID, owner, userID, runID, epoch)
}
func (s *Service) ValidateAgentRunGrant(token, userID, runID, owner string, epoch int64) bool {
	return s.workerGrants().Validate(token, userID, runID, owner, epoch)
}
func (s *Service) CheckAgentRunGrant(token, userID, runID, owner string, epoch int64) (string, bool) {
	return s.workerGrants().Check(token, userID, runID, owner, epoch)
}
func (s *Service) AdminProvisionAgentWorker(actor *model.User, id, userID string) (string, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return "", err
	}
	if !agentworker.ValidID(id) {
		return "", kernel.BadAuthRequest("invalid worker ID")
	}
	return s.workerRegistry().Provision(id, userID)
}
func (s *Service) AdminRevokeAgentWorker(actor *model.User, id string) error {
	if err := s.RequireAdmin(actor); err != nil {
		return err
	}
	return s.workerRegistry().Revoke(id)
}
func (s *Service) AdminAgentWorkers(actor *model.User) ([]model.AgentWorker, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	return s.workerRegistry().List()
}
