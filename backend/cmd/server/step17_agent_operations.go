package main

import (
	"encoding/json"
	"errors"
	"time"
	"yingce/backend/internal/agent/pi"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

type step17AgentOperationsStore struct{ repo *repository.Repository }
type step17AgentOperationsHost struct{ svc *service.Service }

var _ agentscheduler.OperationStore = (*step17AgentOperationsStore)(nil)
var _ agentscheduler.LeasePort = (*step17AgentOperationsHost)(nil)
var _ agentscheduler.OperationState = (*step17AgentOperationsHost)(nil)

func (s *step17AgentOperationsStore) CloudAgent(userID, runID string) (*model.CloudAgentExecution, error) {
	return s.repo.CloudAgent(userID, runID)
}
func (s *step17AgentOperationsStore) AgentWakeEvents(after int64, limit int, scope ...string) ([]model.AgentWakeEvent, error) {
	return s.repo.AgentWakeEvents(after, limit, scope...)
}
func (s *step17AgentOperationsStore) AgentCapacity(owner string, active, capacity int) error {
	return s.repo.AgentCapacity(owner, active, capacity)
}
func (s *step17AgentOperationsStore) SetAgentPhase(userID, runID, owner string, epoch int64, phase, kind, waitID, reason string) error {
	err := s.repo.SetAgentPhase(userID, runID, owner, epoch, phase, kind, waitID, reason)
	if errors.Is(err, repository.ErrCreationConflict) {
		return step17Classify(agentscheduler.ErrSettingConflict, err)
	}
	return err
}
func (s *step17AgentOperationsStore) ReleasePiAgentLease(userID, runID, owner string, epoch int64) error {
	return s.repo.ReleasePiAgentLease(userID, runID, owner, epoch)
}
func (s *step17AgentOperationsStore) PrepareAgentToolOperation(op *model.AgentToolOperation) (bool, error) {
	return s.repo.PrepareAgentToolOperation(op)
}
func (s *step17AgentOperationsStore) FinishAgentToolOperation(op model.AgentToolOperation, owner, status, message string) error {
	return s.repo.FinishAgentToolOperation(op, owner, status, message)
}
func (s *step17AgentOperationsStore) RenewAgentToolOperation(id, owner string) error {
	return s.repo.RenewAgentToolOperation(id, owner)
}
func (s *step17AgentOperationsStore) AgentToolOperations(limit int) ([]model.AgentToolOperation, error) {
	return s.repo.AgentToolOperations(limit)
}
func (s *step17AgentOperationsStore) ClaimAgentToolOperation(id, owner string) (bool, error) {
	return s.repo.ClaimAgentToolOperation(id, owner)
}
func (s *step17AgentOperationsStore) SessionLease(userID, conversationID string) (*time.Time, int64, error) {
	v, _, err := s.repo.CloudAgentPiSession(userID, conversationID)
	if err != nil {
		return nil, 0, err
	}
	return v.LeaseExpiresAt, v.LeaseEpoch, nil
}
func (h *step17AgentOperationsHost) LeaseRow(userID, runID, owner string, strict bool) (*model.CloudAgentExecution, error) {
	return h.svc.AgentOperationLeaseRow(userID, runID, owner, strict)
}
func (h *step17AgentOperationsHost) LeasedRun(userID, runID, owner string) (*model.CloudAgentExecution, error) {
	return h.svc.AgentOperationLeasedRun(userID, runID, owner)
}
func (h *step17AgentOperationsHost) TerminalAfterFailure(userID, runID, owner string) (*model.CloudAgentExecution, bool) {
	return h.svc.AgentOperationTerminal(userID, runID, owner)
}
func (h *step17AgentOperationsHost) ParseOwner(owner string) (string, int64, error) {
	workerID, epoch, _, err := pi.ParseLeaseOwner(owner)
	return workerID, epoch, err
}
func (h *step17AgentOperationsHost) View(run *model.CloudAgentExecution, taskID, callID string) (agentscheduler.OperationView, error) {
	return h.svc.AgentOperationView(run, taskID, callID)
}
func (h *step17AgentOperationsHost) Advance(userID, runID, owner, taskID, callID string) (*agentscheduler.ToolReceipt, error) {
	return h.svc.AgentOperationAdvance(userID, runID, owner, taskID, callID)
}
func (h *step17AgentOperationsHost) AppendEvent(userID, runID, kind string, raw json.RawMessage) error {
	return h.svc.AgentOperationAppendEvent(userID, runID, kind, raw)
}
func (h *step17AgentOperationsHost) TimeoutReceipt(op *model.AgentToolOperation) bool {
	return h.svc.AgentOperationTimeoutReceipt(op)
}
func newStep17AgentOperations(repo *repository.Repository, svc *service.Service) (*agentscheduler.Operations, error) {
	if repo == nil || svc == nil || svc.WorkerRuntime() == nil {
		return nil, agentscheduler.ErrUnavailable
	}
	host := &step17AgentOperationsHost{svc: svc}
	return agentscheduler.NewOperations(&step17AgentOperationsStore{repo: repo}, host, host, svc.WorkerRuntime(), svc.ResourceWorkerID()), nil
}
