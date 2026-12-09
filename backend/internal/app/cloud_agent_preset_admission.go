package app

import (
	"errors"
	"strings"
	agentpreset "yingce/backend/internal/agent/preset"
	"yingce/backend/internal/kernel"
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
			return kernel.BadAuthRequest("配方来源技能不在本轮授权快照中：" + id)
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

func cloudAgentToolGateReason(req CloudAgentRequest, name string) string {
	if !cloudAgentPlatformToolNames()[name] {
		return "（平台已不支持该工具）"
	}
	if !cloudAgentToolNameSet(req)[name] {
		return "（本轮门控不可用：未绑定画布 / 未挂载技能 / 模型不支持看图等）"
	}
	return ""
}

func cloudAgentToolNameSet(req CloudAgentRequest) map[string]bool {
	names := make(map[string]bool)
	for _, tool := range compileCloudAgentToolsForRuntime(req, cloudAgentSkillRuntimeNative) {
		function, _ := tool["function"].(map[string]any)
		if name, _ := function["name"].(string); name != "" {
			names[name] = true
		}
	}
	return names
}

func validateCloudAgentDeclaredTools(req *CloudAgentRequest) (map[string]bool, error) {
	if len(req.PresetTools) == 0 {
		req.PresetTools = nil
		return cloudAgentToolNameSet(*req), nil
	}
	declared := cloudAgentPresetToolNames(req.PresetTools)
	if len(declared) == 0 {
		req.PresetTools = nil
		return cloudAgentToolNameSet(*req), nil
	}
	// 历史退役名单与未知拼写分开处理。
	active, _ := cloudAgentPresetDropRetiredTools(declared)
	declared = active
	if len(declared) == 0 {
		req.PresetTools = nil
		return cloudAgentToolNameSet(*req), nil
	}
	if err := agentpreset.ValidateScope(declared, cloudAgentPlatformToolNames()); err != nil {
		var out *agentpreset.OutOfScopeError
		if errors.As(err, &out) {
			return nil, kernel.BadAuthRequest("配方声明了平台没有的工具：" + strings.Join(out.Tools, "、") + "。工具名以 /agent/capabilities 的 baseTools 与 extensionTools 为准")
		}
		return nil, kernel.BadAuthRequest(err.Error())
	}
	// 画布域等形态门控由 4AI 的 compileCloudAgentTools 单点裁决：未绑定画布时这类工具
	// 根本不进本轮编译结果，下面的 "编译不出来" 检查会逐名点名拒绝。这里不照搬
	// shortplay 的 RequiresCanvas Policy 表（4AI 无此表，禁止造平行门控）。
	req.PresetTools = cloudAgentOrderDeclaredTools(declared)
	// "能编译出来"的门控差异（如技能工具需要挂载技能、只读轮的门控）由调用方在
	// 冻结技能与权限之后跑这一步时自然体现：这里再按实际编译结果拦一道，
	// 保证下发出去的工具集与声明逐名对得上。
	compiled := cloudAgentToolNameSet(*req)
	var missing []string
	for _, name := range active {
		if !compiled[name] && !cloudAgentPresetContains(missing, name) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, kernel.BadAuthRequest("配方声明的工具在本轮编译不出来：" + strings.Join(missing, "、") + "。常见原因：未绑定画布、未挂载技能、模型不支持看图或内部只读配置禁用写工具")
	}
	return compiled, nil
}

func cloudAgentPresetToolNames(names []string) []string {
	return agentpreset.NormalizeToolNames(names)
}

func cloudAgentPresetMissingTools(preset cloudAgentPreset, tools []string) []string {
	return agentpreset.MissingTools(preset.Tools, tools)
}

func cloudAgentPresetContains(names []string, want string) bool {
	return agentpreset.Contains(names, want)
}

func cloudAgentRetiredToolName(name string) bool {
	switch name {
	case "spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent", "skill_read_file", "skill_search", "generate_media_batch":
		return true
	}
	return false
}

func cloudAgentPresetDropRetiredTools(declared []string) (active, dropped []string) {
	return agentpreset.DropRetired(declared, cloudAgentRetiredToolName)
}

func cloudAgentPresetAppendNote(existing, note string) string {
	return agentpreset.AppendNote(existing, note)
}

func cloudAgentPresetTrimDefinition(definition AgentDefinition, req CloudAgentRequest) AgentDefinition {
	if len(req.PresetTools) == 0 && req.TaskProfile == "" && req.PresetNote == "" {
		return definition
	}
	definition.BusinessTools = agentpreset.FilterTools(definition.BusinessTools, req.PresetTools, []string{cloudAgentCanvasToolName, "canvas_get_state", "canvas_list_node_types"})
	return definition
}
