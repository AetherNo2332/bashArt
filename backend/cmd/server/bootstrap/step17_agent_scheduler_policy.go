package bootstrap

import (
	"os"

	agentscheduler "yingce/backend/internal/agent/scheduler"
	agentschedulerstore "yingce/backend/internal/agent/scheduler/store"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17AgentSchedulerAdmin struct{}

var _ agentscheduler.AdminPort = step17AgentSchedulerAdmin{}

func newStep17AgentScheduler(repo *repository.Repository) (*agentscheduler.PolicyService, error) {
	if repo == nil {
		return nil, agentscheduler.ErrUnavailable
	}
	return agentscheduler.NewPolicyService(agentschedulerstore.NewPolicy(repo), step17AgentSchedulerAdmin{}, os.Getenv), nil
}
func (step17AgentSchedulerAdmin) RequireAdmin(actor *model.User) error {
	return channeladmin.RequireAdmin(actor)
}
func (step17AgentSchedulerAdmin) NewAudit(actor *model.User, action, kind, id, summary string, input agentscheduler.AgentSchedulerUpdate) (*model.AdminAuditEvent, error) {
	return channeladmin.NewAdminAuditEvent(actor, action, kind, id, summary, input)
}
