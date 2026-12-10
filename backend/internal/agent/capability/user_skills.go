package capability

import "yingce/backend/internal/kernel"

func AuthorizeUserSkills(allowed bool, selected []string) error {
	if !allowed && len(selected) > 0 {
		return kernel.Forbidden("该 Agent 配置不允许选择账户技能")
	}
	return nil
}
