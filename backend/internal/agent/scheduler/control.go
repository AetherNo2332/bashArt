package scheduler

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Operations) PiRuntimePhase(userID, runID, owner string, input RuntimePhaseRequest) error {
	if err := s.Ready(); err != nil {
		return err
	}
	run, err := s.lease.LeaseRow(userID, runID, owner, false)
	if err != nil {
		return err
	}
	if run.Status == "waiting_approval" && input.Phase == "waiting_tool" {
		input.Phase, input.Kind, input.Reason = "waiting_approval", "approval", "等待用户审批"
		var state struct {
			Approval *struct {
				ID string `json:"id"`
			} `json:"approval"`
		}
		if json.Unmarshal([]byte(run.StateJSON), &state) == nil && state.Approval != nil {
			input.WaitID = state.Approval.ID
		}
	}
	if err := ValidatePhase(PhaseRequest{Phase: input.Phase, Kind: input.Kind, WaitID: input.WaitID, Reason: input.Reason}); err != nil {
		return kernel.BadAuthRequest("Invalid Agent runtime phase")
	}
	workerID, epoch, err := s.lease.ParseOwner(owner)
	if err != nil {
		return err
	}
	if err := s.store.SetAgentPhase(userID, runID, workerID, epoch, input.Phase, input.Kind, input.WaitID, input.Reason); err != nil {
		if errors.Is(err, ErrSettingConflict) {
			return kernel.AgentLeaseLost("Agent runtime phase lease conflict")
		}
		return err
	}
	return nil
}
func (s *Operations) PiWakeEvents(after int64) ([]model.AgentWakeEvent, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.store.AgentWakeEvents(after, 128)
}
func (s *Operations) PiWakeEventsForWorker(after int64, scope string) ([]model.AgentWakeEvent, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.store.AgentWakeEvents(after, 128, scope)
}
func (s *Operations) PiCapacity(owner string, active, capacity int) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if ValidateClaimCapacity(owner, active, capacity) != nil {
		return kernel.BadAuthRequest("Invalid Agent capacity")
	}
	return s.store.AgentCapacity(owner, active, capacity)
}
func (s *Operations) PiControl(userID, runID, owner string) (Control, error) {
	if err := s.Ready(); err != nil {
		return Control{}, err
	}
	run, err := s.lease.LeaseRow(userID, runID, owner, false)
	if err != nil {
		if terminal, ok := s.lease.TerminalAfterFailure(userID, runID, owner); ok {
			return Control{Status: terminal.Status}, nil
		}
		return Control{}, err
	}
	var state struct {
		PendingInterjections []pi.PendingInterjection `json:"pendingInterjections"`
		ContextCompaction    *struct {
			PiOperationID     string `json:"piOperationId"`
			PiSessionRevision int64  `json:"piSessionRevision"`
			PiSourceLeafID    string `json:"piSourceLeafId"`
			PiReason          string `json:"piReason"`
			PiWillRetry       bool   `json:"piWillRetry"`
			PiTokensBefore    int    `json:"piTokensBefore"`
		} `json:"contextCompaction"`
	}
	if err := json.Unmarshal([]byte(run.StateJSON), &state); err != nil {
		return Control{}, err
	}
	result := Control{Status: run.Status, PendingInterjections: append([]pi.PendingInterjection{}, state.PendingInterjections...)}
	if c := state.ContextCompaction; c != nil && c.PiOperationID != "" {
		result.PendingContextCompaction = &pi.PendingContextCompaction{OperationID: c.PiOperationID, SessionRevision: c.PiSessionRevision, ActiveLeafID: c.PiSourceLeafID, Reason: c.PiReason, WillRetry: c.PiWillRetry, TokensBefore: c.PiTokensBefore}
	}
	return result, nil
}
func (s *Operations) PiRelease(userID, runID, owner string) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if _, err := s.lease.LeasedRun(userID, runID, owner); err != nil {
		return err
	}
	workerID, epoch, err := s.lease.ParseOwner(owner)
	if err != nil {
		return err
	}
	return s.store.ReleasePiAgentLease(userID, runID, workerID, epoch)
}
