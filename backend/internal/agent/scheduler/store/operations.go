package store

import (
	"errors"
	"time"

	"yingce/backend/internal/agent/porterror"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type Operations struct{ repo *repository.Repository }

var _ agentscheduler.OperationStore = (*Operations)(nil)

func NewOperations(repo *repository.Repository) *Operations { return &Operations{repo: repo} }

func (s *Operations) CloudAgent(userID, runID string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, runID)
}

func (s *Operations) AgentWakeEvents(after int64, limit int, scope ...string) ([]model.AgentWakeEvent, error) {
	return s.repo.AgentWakeEvents(after, limit, scope...)
}

func (s *Operations) AgentCapacity(owner string, active, capacity int) error {
	return s.repo.AgentCapacity(owner, active, capacity)
}

func (s *Operations) SetAgentPhase(userID, runID, owner string, epoch int64, phase, kind, waitID, reason string) error {
	err := s.repo.SetAgentPhase(userID, runID, owner, epoch, phase, kind, waitID, reason)
	if errors.Is(err, repository.ErrCreationConflict) {
		return porterror.Classify(agentscheduler.ErrSettingConflict, err)
	}
	return err
}

func (s *Operations) ReleasePiAgentLease(userID, runID, owner string, epoch int64) error {
	return s.repo.ReleasePiAgentLease(userID, runID, owner, epoch)
}

func (s *Operations) PrepareAgentToolOperation(op *model.AgentToolOperation) (bool, error) {
	return s.repo.PrepareAgentToolOperation(op)
}

func (s *Operations) FinishAgentToolOperation(op model.AgentToolOperation, owner, status, message string) error {
	return s.repo.FinishAgentToolOperation(op, owner, status, message)
}

func (s *Operations) RenewAgentToolOperation(id, owner string) error {
	return s.repo.RenewAgentToolOperation(id, owner)
}

func (s *Operations) AgentToolOperations(limit int) ([]model.AgentToolOperation, error) {
	return s.repo.AgentToolOperations(limit)
}

func (s *Operations) ClaimAgentToolOperation(id, owner string) (bool, error) {
	return s.repo.ClaimAgentToolOperation(id, owner)
}

func (s *Operations) SessionLease(userID, conversationID string) (*time.Time, int64, error) {
	v, _, err := s.repo.CloudAgentPiSession(userID, conversationID)
	if err != nil {
		return nil, 0, err
	}
	return v.LeaseExpiresAt, v.LeaseEpoch, nil
}
