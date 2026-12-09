package app

import (
	"errors"
	"os"
	"time"

	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type AgentSchedulerUpdate struct {
	ExpectedRevision     int64 `json:"expectedRevision"`
	DispatchConcurrency  int   `json:"dispatchConcurrency"`
	MaxResidentSessions  int   `json:"maxResidentSessions"`
	MaxResidentPerUser   int   `json:"maxResidentPerUser"`
	MaxResidentPerCanvas int   `json:"maxResidentPerCanvas"`
}

func (s *Service) AgentSchedulerConfig() (model.AgentSchedulerSetting, error) {
	defaults := agentscheduler.DefaultSettings(os.Getenv)
	fallback := model.AgentSchedulerSetting{
		ID: 1, DispatchConcurrency: defaults.DispatchConcurrency, MaxResidentSessions: defaults.MaxResidentSessions,
		MaxResidentPerUser: defaults.MaxResidentPerUser, MaxResidentPerCanvas: defaults.MaxResidentPerCanvas,
	}
	p, err := s.repo.AgentSchedulerSetting(fallback)
	if err != nil {
		return p, err
	}
	return p, model.ValidateAgentSchedulerSetting(p)
}

func (s *Service) AdminAgentSchedulerSetting(actor *model.User) (*model.AgentSchedulerSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	p, err := s.AgentSchedulerConfig()
	return &p, err
}

func (s *Service) UpdateAgentSchedulerSetting(actor *model.User, input AgentSchedulerUpdate) (*model.AgentSchedulerSetting, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	p := model.AgentSchedulerSetting{ID: 1, DispatchConcurrency: input.DispatchConcurrency, MaxResidentSessions: input.MaxResidentSessions, MaxResidentPerUser: input.MaxResidentPerUser, MaxResidentPerCanvas: input.MaxResidentPerCanvas, UpdatedBy: actor.ID}
	if input.ExpectedRevision < 0 {
		return nil, kernel.BadAuthRequest("Invalid config revision")
	}
	if err := model.ValidateAgentSchedulerSetting(p); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	audit, err := newAdminAuditEvent(actor, "agent_scheduler.update", "agent_scheduler_setting", "1", "更新 Agent 调度配置", input)
	if err != nil {
		return nil, err
	}
	if err = s.repo.SaveAgentSchedulerSetting(&p, input.ExpectedRevision, audit); err != nil {
		if errors.Is(err, repository.ErrCreationConflict) {
			return nil, kernel.NewAppError(409, "Agent 配置已被更新，请刷新后重试")
		}
		return nil, err
	}
	return &p, nil
}

func (s *Service) AdminAgentSchedulerStatus(actor *model.User) ([]model.AgentRuntimeStatus, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	rows, err := s.repo.AgentRuntimeInstances()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	result := make([]model.AgentRuntimeStatus, 0, len(rows))
	for _, row := range rows {
		result = append(result, model.AgentRuntimeStatus{AgentRuntimeInstance: row, Online: agentscheduler.Online(row.UpdatedAt, now)})
	}
	return result, nil
}

func (s *Service) PiCapacityReport(owner string, p model.AgentCapacityReport) error {
	if p.Readiness == "" {
		p.Readiness = "starting"
	}
	report := agentscheduler.CapacityReport{
		Active: p.Active, Capacity: p.Capacity, ClaimReservations: p.ClaimReservations,
		DispatchActive: p.DispatchActive, ReadyQueued: p.ReadyQueued, Draining: p.Draining,
		Readiness: p.Readiness, ReadinessReason: p.ReadinessReason, AppliedConfigRevision: p.AppliedConfigRevision,
	}
	if !agentscheduler.ValidCapacityReport(owner, report) {
		return kernel.BadAuthRequest("Invalid Agent capacity")
	}
	return s.repo.AgentCapacityReport(owner, p)
}

type AgentAvailability struct {
	Configured   bool   `json:"configured"`
	ReadyWorkers int    `json:"readyWorkers"`
	QueueReason  string `json:"queueReason"`
	Reason       string `json:"reason"`
}

func (s *Service) AgentAvailability() (AgentAvailability, error) {
	status := AgentAvailability{Configured: os.Getenv("CANVAS_AGENT_INTERNAL_TOKEN") != ""}
	if !status.Configured {
		computed := agentscheduler.ComputeAvailability(false, time.Now(), nil)
		status.QueueReason, status.Reason = computed.QueueReason, computed.Reason
		return status, nil
	}
	rows, err := s.repo.AgentRuntimeInstances()
	if err != nil {
		return status, err
	}
	instances := make([]agentscheduler.Instance, 0, len(rows))
	for _, row := range rows {
		instances = append(instances, agentscheduler.Instance{
			Readiness: row.Readiness, Draining: row.Draining, Active: row.Active,
			ClaimReservations: row.ClaimReservations, Capacity: row.Capacity, UpdatedAt: row.UpdatedAt,
		})
	}
	computed := agentscheduler.ComputeAvailability(status.Configured, time.Now(), instances)
	status.Configured, status.ReadyWorkers, status.QueueReason, status.Reason = computed.Configured, computed.ReadyWorkers, computed.QueueReason, computed.Reason
	return status, nil
}
