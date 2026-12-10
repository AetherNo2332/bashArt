// 管理端用户管理：列表、创建、更新、删除与批量停用。

package accounts

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *Service) AdminUsers(actor *model.User, query AdminListQuery) (*AdminUserPage, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	page, limit := normalizePage(query.Page, query.Limit)
	users, total, err := s.repo.AdminUsers(query.Keyword, model.UserRole(query.Type), model.UserStatus(query.Status), strings.ToLower(strings.TrimSpace(query.Group)), limit, (page-1)*limit)
	if err != nil {
		return nil, err
	}
	userIDs := make([]string, 0, len(users))
	for _, user := range users {
		userIDs = append(userIDs, user.ID)
	}
	accounts, err := s.repo.CreditAccounts(userIDs)
	if err != nil {
		return nil, err
	}
	accountByUserID := make(map[string]model.CreditAccount, len(accounts))
	for _, account := range accounts {
		accountByUserID[account.UserID] = account
	}
	totals, err := s.repo.UserCreditTotals(userIDs)
	if err != nil {
		return nil, err
	}
	totalsByUserID := make(map[string]CreditTotal, len(totals))
	for _, total := range totals {
		totalsByUserID[total.UserID] = total
	}
	result := make([]AdminUser, 0, len(users))
	for _, user := range users {
		account := accountByUserID[user.ID]
		total := totalsByUserID[user.ID]
		result = append(result, AdminUser{User: user, AvailableMicrocredits: account.AvailableMicrocredits, ReservedMicrocredits: account.ReservedMicrocredits, RechargedMicrocredits: total.RechargedMicrocredits, ConsumedMicrocredits: total.ConsumedMicrocredits})
	}
	return &AdminUserPage{Users: result, Total: total, Page: page, Limit: limit}, nil
}

func (s *Service) AdminReferences(actor *model.User) (*AdminReferenceData, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	users, err := s.repo.AdminUserReferences()
	if err != nil {
		return nil, err
	}
	channels, err := s.repo.AdminSystemChannelReferences()
	if err != nil {
		return nil, err
	}
	channelIDs := make([]string, 0, len(channels))
	for _, channel := range channels {
		channelIDs = append(channelIDs, channel.ID)
	}
	channelModels, err := s.repo.ChannelModelReferences(channelIDs)
	if err != nil {
		return nil, err
	}
	modelsByChannel := make(map[string][]ChannelReference, len(channels))
	for _, item := range channelModels {
		modelsByChannel[item.ChannelID] = append(modelsByChannel[item.ChannelID], item)
	}
	result := &AdminReferenceData{
		Users:    make([]AdminUserReference, 0, len(users)),
		Channels: make([]AdminChannelReference, 0, len(channels)),
	}
	for _, user := range users {
		result.Users = append(result.Users, AdminUserReference{ID: user.ID, Username: user.Username, DisplayName: user.DisplayName})
	}
	for _, channel := range channels {
		items := modelsByChannel[channel.ID]
		models := make([]string, 0, len(items))
		displayNames := make([]string, 0, len(items))
		for _, item := range items {
			if item.Enabled {
				models = append(models, item.ModelKey)
			}
			displayNames = append(displayNames, strings.TrimSpace(item.DisplayName))
		}
		result.Channels = append(result.Channels, AdminChannelReference{ID: channel.ID, Name: channel.Name, Enabled: channel.Enabled, Models: kernel.UniqueNonEmpty(models), ModelDisplayNames: kernel.UniqueNonEmpty(displayNames)})
	}
	return result, nil
}

func (s *Service) CreateAdminUser(actor *model.User, req CreateAdminUserRequest) (*AdminUser, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	user, err := s.prepareNewUser(req)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	user.ID = kernel.NewID()
	user.CreatedAt = now
	user.UpdatedAt = now
	if err := s.repo.CreateUser(user); err != nil {
		return nil, err
	}
	if err := s.deps.Credits.EnsureSignupBonus(user.ID); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "user.create", "user", user.ID, "\u521b\u5efa\u7528\u6237\u8d26\u53f7", map[string]any{"role": user.Role, "status": user.Status}); err != nil {
		return nil, err
	}
	account, err := s.repo.CreditAccount(user.ID)
	if err != nil {
		return nil, err
	}
	return &AdminUser{
		User:                  *user,
		AvailableMicrocredits: account.AvailableMicrocredits,
		ReservedMicrocredits:  account.ReservedMicrocredits,
	}, nil
}

func (s *Service) UpdateUser(actor *model.User, userID string, req UpdateUserRequest) (*model.User, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	user, err := s.repo.User(userID)
	if err != nil {
		return nil, err
	}
	nextRole, nextStatus, err := s.validateTransition(actor, user, req)
	if err != nil {
		return nil, err
	}
	if err := s.updateIdentity(user, req); err != nil {
		return nil, err
	}
	if nextStatus == model.UserStatusDisabled {
		if err := s.repo.DeleteUserAuthSessions(user.ID); err != nil {
			return nil, err
		}
	}
	user.Role = nextRole
	user.Status = nextStatus
	if req.IsPromoter != nil {
		user.IsPromoter = *req.IsPromoter
	}
	if req.UserGroup != nil {
		groupCode, groupErr := s.deps.Groups.RequireExistingUserGroup(*req.UserGroup)
		if groupErr != nil {
			return nil, groupErr
		}
		user.UserGroup = groupCode
	}
	user.UpdatedAt = time.Now()
	if err := s.repo.SaveUser(user); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "user.update", "user", user.ID, "更新用户账号状态或资料", map[string]any{"role": user.Role, "status": user.Status, "isPromoter": user.IsPromoter, "userGroup": s.deps.Groups.NormalizeUserGroupCode(user.UserGroup)}); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *Service) DeleteUser(actor *model.User, userID string) error {
	if err := s.authorize(actor); err != nil {
		return err
	}
	if actor.ID == userID {
		return kernel.BadAuthRequest("不能删除当前登录的管理员账号")
	}
	user, err := s.repo.User(userID)
	if err != nil {
		return err
	}
	if user.Role == model.UserRoleAdmin {
		count, err := s.repo.ActiveAdminCountExcluding(user.ID)
		if err != nil {
			return err
		}
		if count == 0 {
			return kernel.BadAuthRequest("至少需要保留一个管理员")
		}
	}
	if err := s.repo.DeleteUserAuthSessions(user.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteUserTaskTextDeltas(user.ID); err != nil {
		return err
	}
	// 有资金流水后必须保留用户主体，删除入口改为停用并清除全部登录态。
	user.Status = model.UserStatusDisabled
	user.UpdatedAt = time.Now()
	if err := s.repo.SaveUser(user); err != nil {
		return err
	}
	return s.appendAdminAudit(actor, "user.disable", "user", user.ID, "停用用户并清除登录态", nil)
}

func (s *Service) BulkDisableUsers(actor *model.User, req BulkDisableUsersRequest) (*BulkDisableUsersResult, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(req.UserIDs))
	userIDs := make([]string, 0, len(req.UserIDs))
	for _, rawID := range req.UserIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return nil, kernel.BadAuthRequest("用户 ID 无效")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		userIDs = append(userIDs, id)
	}
	if len(userIDs) == 0 {
		return nil, kernel.BadAuthRequest("请选择要停用的用户")
	}
	if len(userIDs) > 100 {
		return nil, kernel.BadAuthRequest("单次最多停用 100 个用户")
	}
	metadata, err := json.Marshal(map[string]any{"userIds": userIDs, "count": len(userIDs)})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	events := make([]model.AdminAuditEvent, 0, len(userIDs))
	for _, userID := range userIDs {
		events = append(events, model.AdminAuditEvent{ID: kernel.NewID(), ActorUserID: actor.ID, Action: "user.bulk_disable", TargetType: "user", TargetID: userID, Summary: "批量停用用户并清除登录态", MetadataJSON: string(metadata), CreatedAt: now})
	}
	users, err := s.repo.BulkDisableUsers(actor.ID, userIDs, events, now)
	if errors.Is(err, ErrBulkUserNotFound) {
		return nil, kernel.BadAuthRequest("部分用户不存在，请刷新列表后重试")
	}
	if errors.Is(err, ErrBulkCurrentAdmin) {
		return nil, kernel.BadAuthRequest("不能停用当前登录的管理员账号")
	}
	if errors.Is(err, ErrBulkLastActiveAdmin) {
		return nil, kernel.BadAuthRequest("批量操作后至少需要保留一个可用管理员")
	}
	if err != nil {
		return nil, err
	}
	return &BulkDisableUsersResult{Users: users, DisabledCount: len(users)}, nil
}

func (s *Service) appendAdminAudit(actor *model.User, action, target, id, summary string, metadata any) error {
	var raw json.RawMessage
	if metadata != nil {
		encoded, err := json.Marshal(metadata)
		if err != nil {
			return err
		}
		raw = encoded
	}
	return s.deps.Audit.AppendAdminAudit(actor, action, target, id, summary, raw)
}

func (s *Service) prepareNewUser(req CreateAdminUserRequest) (*model.User, error) {
	username := auth.NormalizeUsername(req.Username)
	email := auth.NormalizeEmail(req.Email)
	displayName := auth.NormalizeDisplayName(req.DisplayName, username)
	if err := auth.ValidateUsername(username); err != nil {
		return nil, err
	}
	if err := auth.ValidatePassword(req.Password); err != nil {
		return nil, err
	}
	if email != "" {
		if err := auth.ValidateEmail(email); err != nil {
			return nil, err
		}
	}
	if req.Role != model.UserRoleAdmin && req.Role != model.UserRoleUser {
		return nil, kernel.BadAuthRequest("\u7528\u6237\u89d2\u8272\u65e0\u6548")
	}
	if req.Status != model.UserStatusActive && req.Status != model.UserStatusDisabled {
		return nil, kernel.BadAuthRequest("\u7528\u6237\u72b6\u6001\u65e0\u6548")
	}
	if _, err := s.repo.UserByUsername(username); err == nil {
		return nil, kernel.BadAuthRequest("\u7528\u6237\u540d\u5df2\u5b58\u5728")
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if email != "" {
		if _, err := s.repo.UserByEmail(email); err == nil {
			return nil, kernel.BadAuthRequest("\u90ae\u7bb1\u5df2\u88ab\u6ce8\u518c")
		} else if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	groupCode, err := s.deps.Groups.RequireExistingUserGroup(req.UserGroup)
	if err != nil {
		return nil, err
	}
	passwordHash, err := auth.HashPassword(req.Password)
	if err != nil {
		return nil, err
	}

	return &model.User{Username: username, Email: email, DisplayName: displayName, Role: req.Role, Status: req.Status, UserGroup: groupCode, PasswordHash: passwordHash}, nil
}

func (s *Service) validateTransition(actor, user *model.User, req UpdateUserRequest) (model.UserRole, model.UserStatus, error) {
	if actor.ID == user.ID && req.Status == model.UserStatusDisabled {
		return "", "", kernel.BadAuthRequest("不能禁用当前管理员账号")
	}
	nextRole := user.Role
	if req.Role == model.UserRoleAdmin || req.Role == model.UserRoleUser {
		nextRole = req.Role
	}
	nextStatus := user.Status
	if req.Status == model.UserStatusActive || req.Status == model.UserStatusDisabled {
		nextStatus = req.Status
	}
	if user.Role == model.UserRoleAdmin && nextRole != model.UserRoleAdmin {
		count, err := s.repo.ActiveAdminCountExcluding(user.ID)
		if err != nil {
			return "", "", err
		}
		if count == 0 {
			return "", "", kernel.BadAuthRequest("至少需要保留一个管理员")
		}
	}
	if user.Role == model.UserRoleAdmin && nextStatus != model.UserStatusActive {
		count, err := s.repo.ActiveAdminCountExcluding(user.ID)
		if err != nil {
			return "", "", err
		}
		if count == 0 {
			return "", "", kernel.BadAuthRequest("至少需要保留一个可用管理员")
		}
	}

	return nextRole, nextStatus, nil
}

func (s *Service) updateIdentity(user *model.User, req UpdateUserRequest) error {
	if strings.TrimSpace(req.DisplayName) != "" {
		user.DisplayName = auth.NormalizeDisplayName(req.DisplayName, user.Username)
	}
	if req.Email != "" {
		email := auth.NormalizeEmail(req.Email)
		if err := auth.ValidateEmail(email); err != nil {
			return err
		}
		existing, err := s.repo.UserByEmail(email)
		if err == nil && existing.ID != user.ID {
			return kernel.BadAuthRequest("邮箱已被注册")
		}
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		user.Email = email
	}
	if req.Password != "" {
		if err := auth.ValidatePassword(req.Password); err != nil {
			return err
		}
		hash, err := auth.HashPassword(req.Password)
		if err != nil {
			return err
		}
		user.PasswordHash = hash
		if err := s.repo.DeleteUserAuthSessions(user.ID); err != nil {
			return fmt.Errorf("清理旧登录会话失败，密码未更新：%w", err)
		}
	}
	return nil
}

func normalizePage(page, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}
