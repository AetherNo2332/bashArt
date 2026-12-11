// Package store binds Agent scheduler policy, capacity reporting and tool
// operations to the repository. Dispatch and lease rules stay in the parent
// package.
package store

import (
	"errors"

	"yingce/backend/internal/agent/porterror"
	agentscheduler "yingce/backend/internal/agent/scheduler"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type Policy struct{ repo *repository.Repository }

var _ agentscheduler.PolicyStore = (*Policy)(nil)

func NewPolicy(repo *repository.Repository) *Policy { return &Policy{repo: repo} }

func (s *Policy) AgentSchedulerSetting(fallback model.AgentSchedulerSetting) (model.AgentSchedulerSetting, error) {
	return s.repo.AgentSchedulerSetting(fallback)
}

func (s *Policy) SaveAgentSchedulerSetting(row *model.AgentSchedulerSetting, revision int64, audit *model.AdminAuditEvent) error {
	err := s.repo.SaveAgentSchedulerSetting(row, revision, audit)
	if errors.Is(err, repository.ErrCreationConflict) {
		return porterror.Classify(agentscheduler.ErrSettingConflict, err)
	}
	return err
}

func (s *Policy) AgentRuntimeInstances() ([]model.AgentRuntimeInstance, error) {
	return s.repo.AgentRuntimeInstances()
}

func (s *Policy) AgentCapacityReport(owner string, report model.AgentCapacityReport) error {
	return s.repo.AgentCapacityReport(owner, report)
}
