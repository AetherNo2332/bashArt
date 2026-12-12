package canvasruntime

import (
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Selection admission must see the current transaction, not a cached group
// snapshot or a second connection while an Agent checkpoint holds a write lock.
func SelectionAccess(repo *repository.Repository, userID string) (*SelectionAdmission, error) {
	user, err := repo.User(userID)
	if err != nil {
		if repo.IsMissing(err) {
			return nil, kernel.Unauthorized("账号不存在或已删除")
		}
		return nil, err
	}
	group, err := repo.UserGroupByCode(canvasSelectionGroupCode(user.UserGroup))
	if err != nil {
		if repo.IsMissing(err) {
			return nil, Forbidden("当前账号分组配置无效，请联系管理员")
		}
		return nil, err
	}
	resolved := &SelectionAdmission{UserID: userID, Group: *group, Admin: user.Role == model.UserRoleAdmin}
	if !group.AllChannels && user.Role != model.UserRoleAdmin {
		bindings, err := repo.UserGroupChannels()
		if err != nil {
			return nil, err
		}
		for _, binding := range bindings {
			if binding.GroupID == group.ID {
				resolved.ChannelIDs = append(resolved.ChannelIDs, binding.ChannelID)
			}
		}
	}
	return resolved, nil
}

type SelectionAdmission struct {
	UserID     string
	Group      model.UserGroup
	Admin      bool
	ChannelIDs []string
}

func canvasSelectionGroupCode(code string) string {
	value := strings.ToLower(strings.TrimSpace(code))
	if value == "" {
		return model.DefaultUserGroupCode
	}
	return value
}
