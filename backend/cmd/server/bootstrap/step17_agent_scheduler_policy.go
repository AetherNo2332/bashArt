package bootstrap

import (
	"errors"
	"os"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17AgentSchedulerStore struct{ repo *repository.Repository }
type step17AgentSchedulerAdmin struct{}

var _ agentscheduler.PolicyStore = (*step17AgentSchedulerStore)(nil)
var _ agentscheduler.AdminPort = step17AgentSchedulerAdmin{}

func newStep17AgentScheduler(repo *repository.Repository) (*agentscheduler.PolicyService, error) {
	if repo == nil {
		return nil, agentscheduler.ErrUnavailable
	}
	return agentscheduler.NewPolicyService(&step17AgentSchedulerStore{repo: repo}, step17AgentSchedulerAdmin{}, os.Getenv), nil
}
func (step17AgentSchedulerAdmin) RequireAdmin(actor *model.User) error {
	return channeladmin.RequireAdmin(actor)
}
func (step17AgentSchedulerAdmin) NewAudit(actor *model.User, action, kind, id, summary string, input agentscheduler.AgentSchedulerUpdate) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, input)
}
func (s *step17AgentSchedulerStore) AgentSchedulerSetting(fallback model.AgentSchedulerSetting) (model.AgentSchedulerSetting, error) {
	return s.repo.AgentSchedulerSetting(fallback)
}
func (s *step17AgentSchedulerStore) SaveAgentSchedulerSetting(row *model.AgentSchedulerSetting, revision int64, audit *model.AdminAuditEvent) error {
	err := s.repo.SaveAgentSchedulerSetting(row, revision, audit)
	if errors.Is(err, repository.ErrCreationConflict) {
		return step17Classify(agentscheduler.ErrSettingConflict, err)
	}
	return err
}
func (s *step17AgentSchedulerStore) AgentRuntimeInstances() ([]model.AgentRuntimeInstance, error) {
	return s.repo.AgentRuntimeInstances()
}
func (s *step17AgentSchedulerStore) AgentCapacityReport(owner string, report model.AgentCapacityReport) error {
	return s.repo.AgentCapacityReport(owner, report)
}
