package modelaccess

import (
	"encoding/json"
	"sort"
	"strings"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func (s *GroupService) applyUserGroupRequest(group *model.UserGroup, req UserGroupRequest) ([]string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || len([]rune(name)) > 80 {
		return nil, kernel.BadAuthRequest("分组名称不能为空且不能超过 80 字")
	}
	description := strings.TrimSpace(req.Description)
	if len([]rune(description)) > 500 {
		return nil, kernel.BadAuthRequest("分组说明不能超过 500 字")
	}
	badgeLabel := strings.TrimSpace(req.BadgeLabel)
	if len([]rune(badgeLabel)) > 16 {
		return nil, kernel.BadAuthRequest("徽章文字不能超过 16 字")
	}
	badgeStyle := strings.ToLower(strings.TrimSpace(req.BadgeStyle))
	switch badgeStyle {
	case "", model.UserGroupBadgeNone:
		badgeStyle = model.UserGroupBadgeNone
	case model.UserGroupBadgeVIP, model.UserGroupBadgeSVIP:
	default:
		return nil, kernel.BadAuthRequest("徽章样式无效")
	}
	if req.RatioBasisPoints <= 0 || req.RatioBasisPoints > maxUserGroupRatioBPS {
		return nil, kernel.BadAuthRequest("分组倍率必须在 0.0001-100 之间")
	}
	if req.PointsPerUSD < 0 || req.PointsPerUSD > maxPointsPerCurrency || req.PointsPerCNY < 0 || req.PointsPerCNY > maxPointsPerCurrency {
		return nil, kernel.BadAuthRequest("货币兑换积分比例必须在 0 至 100 万积分之间")
	}
	overrides, err := normalizeUserGroupOverrides(req.ModelOverrides)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(overrides)
	if err != nil {
		return nil, err
	}
	channelIDs := []string{}
	if !req.AllChannels {
		channelIDs = kernel.UniqueNonEmpty(req.ChannelIDs)
		if len(channelIDs) > 0 {
			channels, channelErr := s.store.SystemChannelsByIDs(channelIDs, true)
			if channelErr != nil {
				return nil, channelErr
			}
			if len(channels) != len(channelIDs) {
				return nil, kernel.BadAuthRequest("分组绑定的系统渠道不存在或已删除")
			}
		}
		sort.Strings(channelIDs)
	}
	group.Name = name
	group.Description = description
	group.BadgeLabel = badgeLabel
	group.BadgeStyle = badgeStyle
	group.SortOrder = req.SortOrder
	group.RatioBasisPoints = req.RatioBasisPoints
	group.PointsPerUSD = req.PointsPerUSD
	group.PointsPerCNY = req.PointsPerCNY
	group.AllChannels = req.AllChannels
	group.ModelOverridesJSON = string(encoded)
	return channelIDs, nil
}

func normalizeUserGroupOverrides(items []model.UserGroupModelOverride) ([]model.UserGroupModelOverride, error) {
	if len(items) > maxUserGroupOverrides {
		return nil, kernel.BadAuthRequest("单个分组最多配置 500 个模型倍率")
	}
	result := make([]model.UserGroupModelOverride, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		key := strings.TrimPrefix(strings.TrimSpace(item.ModelKey), "models/")
		if key == "" || len([]rune(key)) > 120 {
			return nil, kernel.BadAuthRequest("模型倍率的模型标识不能为空且不能超过 120 字")
		}
		if seen[key] {
			return nil, kernel.BadAuthRequest("模型 " + key + " 重复配置了倍率")
		}
		seen[key] = true
		if item.RatioBasisPoints < 0 || item.RatioBasisPoints > maxUserGroupRatioBPS {
			return nil, kernel.BadAuthRequest("模型 " + key + " 的倍率必须在 0.0001-100 之间")
		}
		if item.PointsPerUSD < 0 || item.PointsPerUSD > maxPointsPerCurrency || item.PointsPerCNY < 0 || item.PointsPerCNY > maxPointsPerCurrency {
			return nil, kernel.BadAuthRequest("模型 " + key + " 的货币兑换积分比例无效")
		}
		if item.RatioBasisPoints == 0 && item.PointsPerUSD == 0 && item.PointsPerCNY == 0 {
			continue
		}
		result = append(result, model.UserGroupModelOverride{ModelKey: key, RatioBasisPoints: item.RatioBasisPoints, PointsPerUSD: item.PointsPerUSD, PointsPerCNY: item.PointsPerCNY})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ModelKey < result[j].ModelKey })
	return result, nil
}

func userGroupAuditMetadata(group *model.UserGroup, channelIDs []string) json.RawMessage {
	raw, _ := json.Marshal(struct {
		Code     string   `json:"code"`
		Ratio    int64    `json:"ratioBasisPoints"`
		USD      int64    `json:"pointsPerUsdMicrocredits"`
		CNY      int64    `json:"pointsPerCnyMicrocredits"`
		All      bool     `json:"allChannels"`
		Channels []string `json:"channelIds"`
		Badge    string   `json:"badgeStyle"`
	}{group.Code, group.RatioBasisPoints, group.PointsPerUSD, group.PointsPerCNY, group.AllChannels, channelIDs, group.BadgeStyle})
	return raw
}
