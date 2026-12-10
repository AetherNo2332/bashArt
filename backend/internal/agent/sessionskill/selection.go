package sessionskill

import (
	"fmt"
	"slices"
	"yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/skills"
	"yingce/backend/internal/skills/defaults"
)

func (s *Service) Defaults(definition Definition) ([]skills.SkillSelectionItem, error) {
	if len(definition.DefaultSkillScopes)+len(definition.SkillIDs) == 0 {
		return nil, nil
	}
	if err := s.available(); err != nil {
		return nil, err
	}
	rows, err := s.Store.EnabledAgentSkillDefaults()
	if err != nil {
		return nil, err
	}
	var selected []skills.SkillSelectionItem
	for _, row := range rows {
		scope := defaults.EffectiveScope(row.SkillID, row.Scope)
		explicit := slices.Contains(definition.SkillIDs, row.SkillID) && (scope == "global" || scope == definition.BusinessType)
		if !explicit && !slices.Contains(definition.DefaultSkillScopes, scope) {
			continue
		}
		item, err := s.DefaultItem(row.SkillID, row.SkillVersionID)
		if err != nil {
			return nil, err
		}
		selected = append(selected, item)
	}
	for _, id := range definition.SkillIDs {
		if !slices.ContainsFunc(selected, func(item skills.SkillSelectionItem) bool { return item.SkillID == id }) {
			return nil, kernel.BadAuthRequest("注册的 Agent 技能未启用或不适用于业务：" + id)
		}
	}
	return skills.ResolveSkillSelection(selected)
}

func (s *Service) DefaultItem(id, versionID string) (skills.SkillSelectionItem, error) {
	if err := s.available(); err != nil {
		return skills.SkillSelectionItem{}, err
	}
	version, err := s.Store.SkillVersion(versionID)
	if err != nil {
		if s.Store.Missing(err) {
			return skills.SkillSelectionItem{}, invalidDefault(id, fmt.Sprintf("默认技能 %s 引用的版本已失效，请联系管理员重新配置", id))
		}
		return skills.SkillSelectionItem{}, err
	}
	if version == nil {
		return skills.SkillSelectionItem{}, invalidDefault(id, "默认技能版本不可用")
	}
	skill, err := s.Store.Skill(id)
	if err != nil {
		if s.Store.Missing(err) {
			return skills.SkillSelectionItem{}, invalidDefault(id, fmt.Sprintf("默认技能 %s 不存在或已删除，请联系管理员重新配置", id))
		}
		return skills.SkillSelectionItem{}, err
	}
	if skill == nil || skill.IsPrivate || version.SkillID != id {
		return skills.SkillSelectionItem{}, invalidDefault(id, "默认技能可见性或版本归属已变化")
	}
	return skills.SkillSelectionItem{SkillID: id, VersionID: versionID, ContentHash: version.ContentHash, Source: skills.SkillSourceGlobal}, nil
}

func invalidDefault(id, message string) error {
	return kernel.AgentSkillDefaultsInvalid(message, map[string]any{"skillId": id})
}

func (s *Service) UserItem(userID, id string) (skills.SkillSelectionItem, error) {
	if err := s.available(); err != nil {
		return skills.SkillSelectionItem{}, err
	}
	detail, err := s.Library.SkillDetail(userID, id)
	if err != nil {
		return skills.SkillSelectionItem{}, err
	}
	if detail == nil || !detail.IsAdded || detail.Status != 1 {
		return skills.SkillSelectionItem{}, kernel.BadAuthRequest("只能使用用户技能库中已安装且启用的技能")
	}
	return skills.SkillSelectionItem{SkillID: id, VersionID: detail.VersionID, ContentHash: detail.ContentHash, Source: skills.SkillSourceUser}, nil
}

func (s *Service) LayerUser(userID string, ids []string, base []skills.SkillSelectionItem) ([]skills.SkillSelectionItem, error) {
	layer := make([]skills.SkillSelectionItem, 0, len(ids))
	for _, id := range ids {
		item, err := s.UserItem(userID, id)
		if err != nil {
			return nil, err
		}
		layer = append(layer, item)
	}
	return skills.ResolveSkillSelection(base, layer)
}

func (s *Service) Existing(userID, conversationID string, ids []string) ([]skills.SkillSelectionItem, error) {
	if err := s.available(); err != nil {
		return nil, err
	}
	rows, err := s.Store.AgentConversationSkills(conversationID)
	if err != nil {
		return nil, err
	}
	resolved := make([]skills.SkillSelectionItem, 0, len(rows)+len(ids))
	positions := make(map[string]int, len(rows))
	for _, row := range rows {
		if row.Source == "workspace" {
			continue
		}
		positions[row.SkillID] = len(resolved)
		resolved = append(resolved, skills.SkillSelectionItem{SkillID: row.SkillID, VersionID: row.SkillVersionID, ContentHash: row.ContentHash, Source: row.Source})
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		at, exists := positions[id]
		if exists && resolved[at].Source == skills.SkillSourceUser {
			continue
		}
		item, err := s.UserItem(userID, id)
		if err != nil {
			return nil, err
		}
		if exists {
			resolved[at] = item
		} else {
			positions[id] = len(resolved)
			resolved = append(resolved, item)
		}
	}
	return resolved, nil
}

func FilterIsolated(selected []skills.SkillSelectionItem, definition Definition, change *prewarm.MountChange) ([]skills.SkillSelectionItem, error) {
	result := slices.DeleteFunc(slices.Clone(selected), func(item skills.SkillSelectionItem) bool {
		if item.Source == skills.SkillSourceUser {
			return !definition.AllowUserSkills
		}
		return len(definition.DefaultSkillScopes) == 0 && !slices.Contains(definition.SkillIDs, item.SkillID)
	})
	if change == nil {
		return result, nil
	}
	for _, id := range change.Removed {
		if slices.Contains(definition.SkillIDs, id) || slices.ContainsFunc(result, func(item skills.SkillSelectionItem) bool {
			return item.SkillID == id && item.Source != skills.SkillSourceUser
		}) {
			return nil, kernel.BadAuthRequest("不能卸载 Agent 配置要求的默认技能：" + id)
		}
	}
	return slices.DeleteFunc(result, func(item skills.SkillSelectionItem) bool { return slices.Contains(change.Removed, item.SkillID) }), nil
}

func ValidateMount(previous []Snapshot, next []string, change *prewarm.MountChange) error {
	if change == nil {
		return nil
	}
	var ids []string
	for _, snapshot := range previous {
		if snapshot.Source == skills.SkillSourceUser {
			ids = append(ids, snapshot.ID)
		}
	}
	added, removed := prewarm.MountDiff(ids, next)
	if !prewarm.StringSetContains(added, change.Added) || !prewarm.StringSetContains(removed, change.Removed) {
		return kernel.BadAuthRequest("挂载变更事件与上一轮的技能选择不一致，请刷新会话后重试")
	}
	return nil
}
