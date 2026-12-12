package modelaccess

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var userGroupCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

func (s *GroupService) AdminUserGroups(actor *model.User) ([]UserGroupView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	groups, err := s.store.UserGroups()
	if err != nil {
		return nil, err
	}
	bindings, err := s.store.UserGroupChannels()
	if err != nil {
		return nil, err
	}
	counts, err := s.store.UserGroupCounts()
	if err != nil {
		return nil, err
	}
	channelsByGroup := make(map[string][]string, len(groups))
	for _, binding := range bindings {
		channelsByGroup[binding.GroupID] = append(channelsByGroup[binding.GroupID], binding.ChannelID)
	}
	result := make([]UserGroupView, 0, len(groups))
	for _, group := range groups {
		overrides, decodeErr := decodeUserGroupOverrides(group.ModelOverridesJSON)
		if decodeErr != nil {
			return nil, decodeErr
		}
		count := int64(0)
		for _, entry := range counts {
			if entry.Code == group.Code || (group.Code == model.DefaultUserGroupCode && entry.Code == "") {
				count += entry.Count
			}
		}
		channelIDs := channelsByGroup[group.ID]
		if channelIDs == nil {
			channelIDs = []string{}
		}
		result = append(result, UserGroupView{UserGroup: group, IsDefault: group.Code == model.DefaultUserGroupCode, ChannelIDs: channelIDs, ModelOverrides: overrides, UserCount: count})
	}
	return result, nil
}

func (s *GroupService) CreateUserGroup(actor *model.User, req UserGroupRequest) (*UserGroupView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(req.Code))
	if !userGroupCodePattern.MatchString(code) {
		return nil, kernel.BadAuthRequest("分组编码只能使用小写字母、数字、下划线或连字符，最多 40 位")
	}
	if _, err := s.store.UserGroupByCode(code); err == nil {
		return nil, kernel.BadAuthRequest("分组编码已存在")
	} else if !errors.Is(err, ErrGroupNotFound) {
		return nil, err
	}
	group := &model.UserGroup{ID: kernel.NewID(), Code: code}
	channelIDs, err := s.applyUserGroupRequest(group, req)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveUserGroupWithChannels(group, channelIDs, true); err != nil {
		return nil, err
	}
	s.Invalidate()
	if err := s.appendAudit(actor, "user_group.create", "user_group", group.ID, "创建用户分组", userGroupAuditMetadata(group, channelIDs)); err != nil {
		return nil, err
	}
	return s.adminUserGroupView(actor, group.ID)
}

func (s *GroupService) UpdateUserGroup(actor *model.User, id string, req UserGroupRequest) (*UserGroupView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	group, err := s.store.UserGroup(strings.TrimSpace(id))
	if errors.Is(err, ErrGroupNotFound) {
		return nil, kernel.NotFound("用户分组不存在")
	}
	if err != nil {
		return nil, err
	}
	if code := strings.ToLower(strings.TrimSpace(req.Code)); code != "" && code != group.Code {
		return nil, kernel.BadAuthRequest("分组编码创建后不能修改")
	}
	channelIDs, err := s.applyUserGroupRequest(group, req)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveUserGroupWithChannels(group, channelIDs, false); err != nil {
		return nil, err
	}
	s.Invalidate()
	if err := s.appendAudit(actor, "user_group.update", "user_group", group.ID, "更新用户分组", userGroupAuditMetadata(group, channelIDs)); err != nil {
		return nil, err
	}
	return s.adminUserGroupView(actor, group.ID)
}

func (s *GroupService) DeleteUserGroup(actor *model.User, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	group, err := s.store.UserGroup(strings.TrimSpace(id))
	if errors.Is(err, ErrGroupNotFound) {
		return kernel.NotFound("用户分组不存在")
	}
	if err != nil {
		return err
	}
	if group.Code == model.DefaultUserGroupCode {
		return kernel.BadAuthRequest("默认分组不能删除")
	}
	if err := s.store.DeleteUserGroup(group.ID, group.Code); err != nil {
		if errors.Is(err, ErrGroupInUse) {
			return kernel.BadAuthRequest("分组下仍有用户，请先把用户调整到其他分组")
		}
		return err
	}
	s.Invalidate()
	return s.appendAudit(actor, "user_group.delete", "user_group", group.ID, "删除用户分组", json.RawMessage(`{"code":`+strconv.Quote(group.Code)+`}`))
}

func (s *GroupService) adminUserGroupView(actor *model.User, id string) (*UserGroupView, error) {
	groups, err := s.AdminUserGroups(actor)
	if err != nil {
		return nil, err
	}
	for index := range groups {
		if groups[index].ID == id {
			return &groups[index], nil
		}
	}
	return nil, kernel.NotFound("用户分组不存在")
}

// applyUserGroupRequest 校验并写入可编辑字段，返回去重后的渠道绑定。
