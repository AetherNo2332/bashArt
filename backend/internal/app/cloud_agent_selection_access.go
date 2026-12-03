package app

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Selection admission must see the current transaction, not a cached group
// snapshot or a second connection while an Agent checkpoint holds a write lock.
func cloudAgentSelectionAccess(repo *repository.Repository, userID string) (*userGroupAccess, error) {
	user, err := repo.User(userID)
	if err != nil {
		if repo.IsMissing(err) {
			return nil, Unauthorized("账号不存在或已删除")
		}
		return nil, err
	}
	group, err := repo.UserGroupByCode(normalizeUserGroupCode(user.UserGroup))
	if err != nil {
		if repo.IsMissing(err) {
			return nil, Forbidden("当前账号分组配置无效，请联系管理员")
		}
		return nil, err
	}
	resolved := &resolvedUserGroup{UserGroup: *group, channels: map[string]bool{}}
	if !group.AllChannels && user.Role != model.UserRoleAdmin {
		bindings, err := repo.UserGroupChannels()
		if err != nil {
			return nil, err
		}
		for _, binding := range bindings {
			if binding.GroupID == group.ID {
				resolved.channels[binding.ChannelID] = true
			}
		}
	}
	return &userGroupAccess{userID: userID, group: resolved, bypassVisibility: user.Role == model.UserRoleAdmin}, nil
}
