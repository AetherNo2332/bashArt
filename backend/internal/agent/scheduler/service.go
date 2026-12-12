package scheduler

import (
	"errors"
	"time"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent scheduler runtime unavailable")
var ErrSettingConflict = errors.New("Agent scheduler setting conflict")

type PolicyStore interface {
	AgentSchedulerSetting(model.AgentSchedulerSetting) (model.AgentSchedulerSetting, error)
	SaveAgentSchedulerSetting(*model.AgentSchedulerSetting, int64, *model.AdminAuditEvent) error
	AgentRuntimeInstances() ([]model.AgentRuntimeInstance, error)
	AgentCapacityReport(string, model.AgentCapacityReport) error
}
type AdminPort interface {
	RequireAdmin(*model.User) error
	NewAudit(*model.User, string, string, string, string, AgentSchedulerUpdate) (*model.AdminAuditEvent, error)
}
type PolicyService struct {
	store  PolicyStore
	admin  AdminPort
	lookup func(string) string
}

func NewPolicyService(store PolicyStore, admin AdminPort, lookup func(string) string) *PolicyService {
	return &PolicyService{store: store, admin: admin, lookup: lookup}
}
func (s *PolicyService) Ready() error {
	if s == nil || nilPolicyPort(s.store) || nilPolicyPort(s.admin) || s.lookup == nil {
		return ErrUnavailable
	}
	return nil
}

type AgentSchedulerUpdate struct {
	ExpectedRevision     int64 `json:"expectedRevision"`
	DispatchConcurrency  int   `json:"dispatchConcurrency"`
	MaxResidentSessions  int   `json:"maxResidentSessions"`
	MaxResidentPerUser   int   `json:"maxResidentPerUser"`
	MaxResidentPerCanvas int   `json:"maxResidentPerCanvas"`
}

func (s *PolicyService) AgentSchedulerConfig() (model.AgentSchedulerSetting, error) {
	if err := s.Ready(); err != nil {
		return model.AgentSchedulerSetting{}, err
	}
	defaults := DefaultSettings(s.lookup)
	fallback := model.AgentSchedulerSetting{
		ID: 1, DispatchConcurrency: defaults.DispatchConcurrency, MaxResidentSessions: defaults.MaxResidentSessions,
		MaxResidentPerUser: defaults.MaxResidentPerUser, MaxResidentPerCanvas: defaults.MaxResidentPerCanvas,
	}
	p, err := s.store.AgentSchedulerSetting(fallback)
	if err != nil {
		return p, err
	}
	return p, model.ValidateAgentSchedulerSetting(p)
}

func (s *PolicyService) AdminAgentSchedulerSetting(actor *model.User) (*model.AgentSchedulerSetting, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	p, err := s.AgentSchedulerConfig()
	return &p, err
}

func (s *PolicyService) UpdateAgentSchedulerSetting(actor *model.User, input AgentSchedulerUpdate) (*model.AgentSchedulerSetting, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	p := model.AgentSchedulerSetting{ID: 1, DispatchConcurrency: input.DispatchConcurrency, MaxResidentSessions: input.MaxResidentSessions, MaxResidentPerUser: input.MaxResidentPerUser, MaxResidentPerCanvas: input.MaxResidentPerCanvas, UpdatedBy: actor.ID}
	if input.ExpectedRevision < 0 {
		return nil, kernel.BadAuthRequest("Invalid config revision")
	}
	if err := model.ValidateAgentSchedulerSetting(p); err != nil {
		return nil, kernel.BadAuthRequest(err.Error())
	}
	audit, err := s.admin.NewAudit(actor, "agent_scheduler.update", "agent_scheduler_setting", "1", "更新 Agent 调度配置", input)
	if err != nil {
		return nil, err
	}
	if err = s.store.SaveAgentSchedulerSetting(&p, input.ExpectedRevision, audit); err != nil {
		if errors.Is(err, ErrSettingConflict) {
			return nil, kernel.NewAppError(409, "Agent 配置已被更新，请刷新后重试")
		}
		return nil, err
	}
	return &p, nil
}

func (s *PolicyService) AdminAgentSchedulerStatus(actor *model.User) ([]model.AgentRuntimeStatus, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	if err := s.admin.RequireAdmin(actor); err != nil {
		return nil, err
	}
	rows, err := s.store.AgentRuntimeInstances()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	result := make([]model.AgentRuntimeStatus, 0, len(rows))
	for _, row := range rows {
		result = append(result, model.AgentRuntimeStatus{AgentRuntimeInstance: row, Online: Online(row.UpdatedAt, now)})
	}
	return result, nil
}

func (s *PolicyService) PiCapacityReport(owner string, p model.AgentCapacityReport) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if p.Readiness == "" {
		p.Readiness = "starting"
	}
	report := CapacityReport{
		Active: p.Active, Capacity: p.Capacity, ClaimReservations: p.ClaimReservations,
		DispatchActive: p.DispatchActive, ReadyQueued: p.ReadyQueued, Draining: p.Draining,
		Readiness: p.Readiness, ReadinessReason: p.ReadinessReason, AppliedConfigRevision: p.AppliedConfigRevision,
	}
	if !ValidCapacityReport(owner, report) {
		return kernel.BadAuthRequest("Invalid Agent capacity")
	}
	return s.store.AgentCapacityReport(owner, p)
}

type AgentAvailability struct {
	Configured   bool   `json:"configured"`
	ReadyWorkers int    `json:"readyWorkers"`
	QueueReason  string `json:"queueReason"`
	Reason       string `json:"reason"`
}

func (s *PolicyService) AgentAvailability() (AgentAvailability, error) {
	if err := s.Ready(); err != nil {
		return AgentAvailability{}, err
	}
	status := AgentAvailability{Configured: s.lookup("CANVAS_AGENT_INTERNAL_TOKEN") != ""}
	if !status.Configured {
		computed := ComputeAvailability(false, time.Now(), nil)
		status.QueueReason, status.Reason = computed.QueueReason, computed.Reason
		return status, nil
	}
	rows, err := s.store.AgentRuntimeInstances()
	if err != nil {
		return status, err
	}
	instances := make([]Instance, 0, len(rows))
	for _, row := range rows {
		instances = append(instances, Instance{
			Readiness: row.Readiness, Draining: row.Draining, Active: row.Active,
			ClaimReservations: row.ClaimReservations, Capacity: row.Capacity, UpdatedAt: row.UpdatedAt,
		})
	}
	computed := ComputeAvailability(status.Configured, time.Now(), instances)
	status.Configured, status.ReadyWorkers, status.QueueReason, status.Reason = computed.Configured, computed.ReadyWorkers, computed.QueueReason, computed.Reason
	return status, nil
}
