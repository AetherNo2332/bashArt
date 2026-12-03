package repository

import "yingce/backend/internal/model"

// RetiredAgentRun is a bounded control-plane view. Legacy tables remain for
// historical migrations and reads; they no longer create or coordinate runs.
type RetiredAgentRun struct {
	model.CloudAgentExecution
	LegacyFamily bool `gorm:"column:legacy_family"`
}

func (r *Repository) RetiredSubagentCandidates(after string, limit int) ([]RetiredAgentRun, error) {
	family := "FALSE"
	if r.db.Migrator().HasTable(&model.AgentSubagentLink{}) {
		family = `EXISTS (SELECT 1 FROM agent_subagent_links AS l WHERE l.user_id = cloud_agent_executions.user_id AND (l.parent_run_id = cloud_agent_executions.id OR l.child_run_id = cloud_agent_executions.id))`
	}
	var runs []RetiredAgentRun
	err := r.db.Model(&model.CloudAgentExecution{}).
		Select("cloud_agent_executions.*, "+family+" AS legacy_family").
		Where("status IN ? AND id > ?", []string{"queued", "running", "waiting_approval"}, after).
		Where("(wait_kind = ? OR state_json LIKE ? OR "+family+")", "subagents", "%subagent%").
		Order("id").Limit(limit).Find(&runs).Error
	return runs, err
}
