package modelaccess

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const (
	userGroupCacheTTL       = 30 * time.Second
	maxUserGroupRatioBPS    = 1_000_000
	maxPointsPerCurrency    = 1_000_000 * billing.CreditScale
	maxUserGroupOverrides   = 500
	DefaultPointsPerCNYSeed = 1 * billing.CreditScale
	DefaultPointsPerUSDSeed = 7 * billing.CreditScale
)

var normalizePriceCurrency = billing.NormalizePriceCurrency

type UserGroupView struct {
	model.UserGroup
	IsDefault      bool                           `json:"isDefault"`
	ChannelIDs     []string                       `json:"channelIds"`
	ModelOverrides []model.UserGroupModelOverride `json:"modelOverrides"`
	UserCount      int64                          `json:"userCount"`
}

// UserGroupRequest 是创建/更新分组的入参。编码创建后不可修改。
type UserGroupRequest struct {
	Code             string                         `json:"code"`
	Name             string                         `json:"name"`
	Description      string                         `json:"description"`
	BadgeLabel       string                         `json:"badgeLabel"`
	BadgeStyle       string                         `json:"badgeStyle"`
	SortOrder        int                            `json:"sortOrder"`
	RatioBasisPoints int64                          `json:"ratioBasisPoints"`
	PointsPerUSD     int64                          `json:"pointsPerUsdMicrocredits"`
	PointsPerCNY     int64                          `json:"pointsPerCnyMicrocredits"`
	AllChannels      bool                           `json:"allChannels"`
	ChannelIDs       []string                       `json:"channelIds"`
	ModelOverrides   []model.UserGroupModelOverride `json:"modelOverrides"`
}

// PublicUserGroup 是用户端会话里的分组展示信息，不含渠道绑定。
type PublicUserGroup struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	BadgeLabel       string `json:"badgeLabel"`
	BadgeStyle       string `json:"badgeStyle"`
	RatioBasisPoints int64  `json:"ratioBasisPoints"`
}

func NormalizeUserGroupCode(code string) string {
	value := strings.ToLower(strings.TrimSpace(code))
	if value == "" {
		return model.DefaultUserGroupCode
	}
	return value
}

// storedUserGroupCode 是写入 users.user_group 的值；默认分组保存为空串，与历史用户一致。
func storedUserGroupCode(code string) string {
	value := NormalizeUserGroupCode(code)
	if value == model.DefaultUserGroupCode {
		return ""
	}
	return value
}

// EnsureDefaultUserGroup 在启动时补齐 default 分组；它默认开放全部系统渠道，旧部署升级后目录不变。
func (s *GroupService) EnsureDefaultUserGroup() error {
	if err := s.ready(); err != nil {
		return err
	}
	_, err := s.store.UserGroupByCode(model.DefaultUserGroupCode)
	if err == nil {
		return nil
	}
	if !errors.Is(err, ErrGroupNotFound) {
		return err
	}
	group := &model.UserGroup{
		ID: kernel.NewID(), Code: model.DefaultUserGroupCode, Name: "默认分组", BadgeStyle: model.UserGroupBadgeNone,
		RatioBasisPoints: 10_000, PointsPerUSD: DefaultPointsPerUSDSeed, PointsPerCNY: DefaultPointsPerCNYSeed,
		AllChannels: true, ModelOverridesJSON: "[]",
	}
	if err := s.store.SaveUserGroupWithChannels(group, nil, true); err != nil {
		return err
	}
	s.Invalidate()
	return nil
}

func (s *GroupService) Invalidate() {
	if s == nil {
		return
	}
	s.state.mu.Lock()
	s.state.snapshot = nil
	s.state.mu.Unlock()
}

func (s *GroupService) userGroupSnapshot() (*userGroupSnapshot, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	s.state.mu.RLock()
	if s.state.snapshot != nil && time.Since(s.state.at) < userGroupCacheTTL {
		snapshot := s.state.snapshot
		s.state.mu.RUnlock()
		return snapshot, nil
	}
	s.state.mu.RUnlock()
	groups, err := s.store.UserGroups()
	if err != nil {
		return nil, err
	}
	bindings, err := s.store.UserGroupChannels()
	if err != nil {
		return nil, err
	}
	snapshot := &userGroupSnapshot{byCode: make(map[string]*resolvedUserGroup, len(groups))}
	byID := make(map[string]*resolvedUserGroup, len(groups))
	for _, group := range groups {
		overrides, decodeErr := decodeUserGroupOverrides(group.ModelOverridesJSON)
		if decodeErr != nil {
			return nil, decodeErr
		}
		resolved := &resolvedUserGroup{UserGroup: group, channels: map[string]bool{}, overrides: make(map[string]model.UserGroupModelOverride, len(overrides))}
		for _, item := range overrides {
			resolved.overrides[item.ModelKey] = item
		}
		snapshot.byCode[group.Code] = resolved
		byID[group.ID] = resolved
	}
	for _, binding := range bindings {
		if group := byID[binding.GroupID]; group != nil {
			group.channels[binding.ChannelID] = true
		}
	}
	s.state.mu.Lock()
	s.state.snapshot = snapshot
	s.state.at = time.Now()
	s.state.mu.Unlock()
	return snapshot, nil
}

func decodeUserGroupOverrides(raw string) ([]model.UserGroupModelOverride, error) {
	if strings.TrimSpace(raw) == "" {
		return []model.UserGroupModelOverride{}, nil
	}
	var items []model.UserGroupModelOverride
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, errors.New("用户分组模型倍率配置格式无效")
	}
	if items == nil {
		items = []model.UserGroupModelOverride{}
	}
	return items, nil
}

func (s *GroupService) resolvedUserGroup(code string) (*resolvedUserGroup, error) {
	snapshot, err := s.userGroupSnapshot()
	if err != nil {
		return nil, err
	}
	normalized := NormalizeUserGroupCode(code)
	group := snapshot.byCode[normalized]
	if group == nil && normalized == model.DefaultUserGroupCode {
		// 默认分组是计费基线：启动时已补齐，这里兜住新库或被并发清空的窗口。
		if ensureErr := s.EnsureDefaultUserGroup(); ensureErr != nil {
			if _, lookupErr := s.store.UserGroupByCode(model.DefaultUserGroupCode); lookupErr != nil {
				return nil, ensureErr
			}
		}
		s.Invalidate()
		if snapshot, err = s.userGroupSnapshot(); err != nil {
			return nil, err
		}
		group = snapshot.byCode[normalized]
	}
	if group == nil {
		// 分组被删除前必须清空用户，所以这里只会是配置损坏；失败关闭，不回退到默认分组。
		return nil, kernel.Forbidden("当前账号分组配置无效，请联系管理员")
	}
	return group, nil
}

// AccessForUser 构造登录用户的分组上下文。管理员可见全部渠道，但价格仍按自己的分组计算。
func (s *GroupService) AccessForUser(user *model.User) (*GroupAccess, error) {
	if user == nil {
		return nil, kernel.Unauthorized("请先登录")
	}
	group, err := s.resolvedUserGroup(user.UserGroup)
	if err != nil {
		return nil, err
	}
	return &GroupAccess{userID: user.ID, group: group, bypassVisibility: user.Role == model.UserRoleAdmin}, nil
}

// userGroupAccess 按用户 ID 读取分组上下文；账单和任务准入使用它，用户不存在时失败关闭。
func (s *GroupService) UserAccess(userID string) (*GroupAccess, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, kernel.Unauthorized("请先登录")
	}
	if err := s.ready(); err != nil {
		return nil, err
	}
	user, err := s.store.User(userID)
	if errors.Is(err, ErrGroupNotFound) {
		return nil, kernel.Unauthorized("账号不存在或已删除")
	}
	if err != nil {
		return nil, err
	}
	return s.AccessForUser(user)
}

// systemGroupAccess 只用于不面向具体用户的内部能力探测（模型名称、能力画像）；
// 它放开渠道可见性，价格按默认分组计算，不能用于账单。
func (s *GroupService) SystemAccess() (*GroupAccess, error) {
	group, err := s.resolvedUserGroup(model.DefaultUserGroupCode)
	if err != nil {
		return nil, err
	}
	return &GroupAccess{group: group, bypassVisibility: true}, nil
}

func (a *GroupAccess) AllowsChannel(channelID string) bool {
	if a == nil || a.group == nil {
		return false
	}
	if a.bypassVisibility || a.group.AllChannels {
		return true
	}
	return a.group.channels[strings.TrimSpace(channelID)]
}

func (a *GroupAccess) RequireChannel(channelID string) error {
	if a.AllowsChannel(channelID) {
		return nil
	}
	return kernel.ModelCatalogMismatch("当前账号分组无权使用该模型，请刷新后重新选择")
}

func (a *GroupAccess) GroupCode() string {
	if a == nil || a.group == nil {
		return ""
	}
	return a.group.Code
}

// groupPricing 是一次下单使用的分组价格因子。
// pricing 返回模型在当前分组下的倍率和货币兑换比例。modelKeys 按优先级匹配分组模型覆盖项。
func (a *GroupAccess) Pricing(currency string, modelKeys ...string) (billing.Pricing, error) {
	if a == nil || a.group == nil {
		return billing.Pricing{}, errors.New("缺少用户分组上下文")
	}
	// Preserve currency validation before examining overrides.
	if _, err := normalizePriceCurrency(currency); err != nil {
		return billing.Pricing{}, err
	}
	var override *model.UserGroupModelOverride
	for _, key := range modelKeys {
		if item, ok := a.group.overrides[strings.TrimSpace(key)]; ok && strings.TrimSpace(key) != "" {
			override = &item
			break
		}
	}
	return billing.GroupPricing(billing.GroupPricingFacts{Code: a.group.Code, RatioBasisPoints: a.group.RatioBasisPoints, PointsPerUSD: a.group.PointsPerUSD, PointsPerCNY: a.group.PointsPerCNY}, currency, override)
}

// convertPrice 把百万分之一货币单位的价格换算成微积分并向上取整；积分计价时原样返回。
// PublicUserGroupFor 返回会话展示用的分组；分组缺失时返回 nil，不阻断登录态读取。
func (s *GroupService) PublicUserGroupFor(user *model.User) *PublicUserGroup {
	if user == nil {
		return nil
	}
	group, err := s.resolvedUserGroup(user.UserGroup)
	if err != nil {
		return nil
	}
	return &PublicUserGroup{Code: group.Code, Name: group.Name, BadgeLabel: group.BadgeLabel, BadgeStyle: group.BadgeStyle, RatioBasisPoints: group.RatioBasisPoints}
}

// RequireExistingUserGroup 校验管理员给用户分配的分组存在，返回写入 users 表的编码。
func (s *GroupService) RequireExistingUserGroup(code string) (string, error) {
	if err := s.ready(); err != nil {
		return "", err
	}
	normalized := NormalizeUserGroupCode(code)
	if normalized == model.DefaultUserGroupCode {
		if _, err := s.resolvedUserGroup(normalized); err != nil {
			return "", err
		}
		return "", nil
	}
	if _, err := s.store.UserGroupByCode(normalized); err != nil {
		if errors.Is(err, ErrGroupNotFound) {
			return "", kernel.BadAuthRequest("用户分组不存在")
		}
		return "", err
	}
	return storedUserGroupCode(normalized), nil
}

func (s *GroupService) RequireUserChannelAccess(user *model.User, id string) error {
	access, err := s.AccessForUser(user)
	if err != nil {
		return err
	}
	return access.RequireChannel(id)
}
