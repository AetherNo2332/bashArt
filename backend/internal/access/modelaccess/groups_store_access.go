package modelaccess

import (
	"errors"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// SnapshotStore reads membership and pricing from one caller-owned store.
// Unlike GroupService, it never caches, seeds groups or performs writes.
type SnapshotStore interface {
	User(string) (*model.User, error)
	UserGroupByCode(string) (*model.UserGroup, error)
	UserGroupChannels() ([]model.UserGroupChannel, error)
}

func UserAccessFromStore(store SnapshotStore, userID string) (*GroupAccess, error) {
	if groupMissing(store) {
		return nil, ErrGroupsUnavailable
	}
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	user, err := store.User(userID)
	if errors.Is(err, ErrGroupNotFound) || err == nil && user == nil {
		return nil, kernel.Unauthorized("账号不存在或已删除")
	}
	if err != nil {
		return nil, err
	}
	return accessFromStore(store, user.ID, user.UserGroup, user.Role == model.UserRoleAdmin)
}

func SystemAccessFromStore(store SnapshotStore) (*GroupAccess, error) {
	if groupMissing(store) {
		return nil, ErrGroupsUnavailable
	}
	return accessFromStore(store, "", model.DefaultUserGroupCode, true)
}

func accessFromStore(store SnapshotStore, userID, code string, bypass bool) (*GroupAccess, error) {
	group, err := store.UserGroupByCode(NormalizeUserGroupCode(code))
	if errors.Is(err, ErrGroupNotFound) || err == nil && group == nil {
		return nil, kernel.Forbidden("当前账号分组配置无效，请联系管理员")
	}
	if err != nil {
		return nil, err
	}
	// Pricing overrides belong to catalog/quote/billing snapshots. The separate
	// SelectionSnapshotAccess contract deliberately keeps legacy admission rules.
	overrides, err := decodeUserGroupOverrides(group.ModelOverridesJSON)
	if err != nil {
		return nil, err
	}
	var channels []string
	if !group.AllChannels && !bypass {
		bindings, err := store.UserGroupChannels()
		if err != nil {
			return nil, err
		}
		for _, binding := range bindings {
			if binding.GroupID == group.ID {
				channels = append(channels, binding.ChannelID)
			}
		}
	}
	return NewGroupAccess(userID, *group, channels, overrides, bypass), nil
}
