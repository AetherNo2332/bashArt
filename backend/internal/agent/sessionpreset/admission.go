package sessionpreset

import (
	"errors"
	"strings"
	agentpreset "yingce/backend/internal/agent/preset"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

func (e *Engine) validateDeclared(req *runtime.CloudAgentRequest) (map[string]bool, error) {
	if len(req.PresetTools) == 0 {
		req.PresetTools = nil
		return e.compiledSet(*req), nil
	}
	declared := PresetToolNames(req.PresetTools)
	if len(declared) == 0 {
		req.PresetTools = nil
		return e.compiledSet(*req), nil
	}
	active, _ := PresetDropRetiredTools(declared)
	declared = active
	if len(declared) == 0 {
		req.PresetTools = nil
		return e.compiledSet(*req), nil
	}
	if err := agentpreset.ValidateScope(declared, e.platformSet()); err != nil {
		var out *agentpreset.OutOfScopeError
		if errors.As(err, &out) {
			return nil, kernel.BadAuthRequest("配方声明了平台没有的工具：" + strings.Join(out.Tools, "、") + "。工具名以 /agent/capabilities 的 baseTools 与 extensionTools 为准")
		}
		return nil, kernel.BadAuthRequest(err.Error())
	}
	req.PresetTools = e.OrderDeclaredTools(declared)
	compiled := e.compiledSet(*req)
	var missing []string
	for _, name := range active {
		if !compiled[name] && !PresetContains(missing, name) {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, kernel.BadAuthRequest("配方声明的工具在本轮编译不出来：" + strings.Join(missing, "、") + "。常见原因：未绑定画布、未挂载技能、模型不支持看图或内部只读配置禁用写工具")
	}
	return compiled, nil
}

func PresetToolNames(names []string) []string {
	return agentpreset.NormalizeToolNames(names)
}

func PresetMissingTools(preset agentpreset.Preset, tools []string) []string {
	return agentpreset.MissingTools(preset.Tools, tools)
}

func PresetContains(names []string, want string) bool {
	return agentpreset.Contains(names, want)
}

func RetiredToolName(name string) bool {
	switch name {
	case "spawn_subagent", "wait_subagents", "message_subagent", "subagent_status", "send_parent_message", "finish_subagent", "skill_read_file", "skill_search", "generate_media_batch":
		return true
	}
	return false
}

func PresetDropRetiredTools(declared []string) (active, dropped []string) {
	return agentpreset.DropRetired(declared, RetiredToolName)
}

func PresetAppendNote(existing, note string) string {
	return agentpreset.AppendNote(existing, note)
}

func PresetNameList(names []string, limit int) string {
	return agentpreset.NameList(names, limit)
}

func unavailablePresetTools(compiled map[string]bool, declared, prewarm []string) []string {
	return agentpreset.Unavailable(compiled, declared, prewarm)
}
