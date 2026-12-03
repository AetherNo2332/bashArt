package app

import (
	"strings"
	"yingce/backend/internal/skills"
)

// cloudAgentPresetFreeze 把 taskProfile 命中的配方冻结进请求并裁剪 4AI definition。
// 剪在 freezeCloudAgentRunInputs 里 Vision/Shortplay 推导之后、能力目录编译之前：
// preset 声明随 scope declared 进 registry definitions，裁剪后的工具集才进 tools 前缀。
func (s *Service) cloudAgentPresetFreeze(draft *cloudAgentRunDraft) error {
	req := &draft.req
	lookup := append([]cloudAgentSkill(nil), draft.skillSnapshots...)
	if draft.scope != nil {
		for _, snapshot := range draft.scope.PresetLookupSnapshots {
			found := false
			for _, current := range lookup {
				if current.ID == snapshot.ID {
					found = true
					break
				}
			}
			if !found {
				lookup = append(lookup, snapshot)
			}
		}
	}
	if strings.TrimSpace(req.TaskProfile) == "" {
		if err := s.cloudAgentApplyMainSessionPreset(draft.userID, req, draft.parentID, draft.skillSnapshots); err != nil {
			return err
		}
	} else if len(req.PresetTools) == 0 && req.PresetNote == "" {
		if err := s.cloudAgentApplyPreset(draft.userID, req, lookup, draft.parentID == ""); err != nil {
			return err
		}
	}
	if err := s.cloudAgentMountPresetSources(draft, lookup); err != nil {
		return err
	}
	if _, err := validateCloudAgentDeclaredTools(req); err != nil {
		return err
	}
	draft.definition = cloudAgentPresetTrimDefinition(draft.definition, *req)
	return nil
}

func (s *Service) cloudAgentMountPresetSources(draft *cloudAgentRunDraft, lookup []cloudAgentSkill) error {
	req := &draft.req
	appendedSource := false
	for _, id := range req.PresetSkills {
		found := false
		for _, snapshot := range draft.skillSnapshots {
			if snapshot.ID == id {
				found = true
				break
			}
		}
		if found {
			continue
		}
		for _, snapshot := range lookup {
			if snapshot.ID == id {
				draft.skillSnapshots = append(draft.skillSnapshots, snapshot)
				found = true
				appendedSource = true
				break
			}
		}
		if !found {
			return BadAuthRequest("配方来源技能不在本轮授权快照中：" + id)
		}
	}
	if appendedSource {
		// Reuse the ordinary package validation and aggregate capacity boundary.
		// Version IDs come from the authorized snapshots, never the live install.
		rows := cloudAgentConversationSkillRows(draft.conversationID, draft.skillSnapshots)
		selections := make([]skills.SkillSelectionItem, 0, len(rows))
		for _, row := range rows {
			selections = append(selections, skills.SkillSelectionItem{SkillID: row.SkillID, VersionID: row.SkillVersionID, ContentHash: row.ContentHash, Source: row.Source})
		}
		snapshots, err := s.freezeRunSkillSnapshots(draft.userID, selections)
		if err != nil {
			return err
		}
		draft.skillSnapshots = snapshots
	}
	return nil
}
