package sessionpreset

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	agentpreset "yingce/backend/internal/agent/preset"
	"yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionprewarm"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/kernel"
)

func (e *Engine) ResolvePreset(userID string, snapshots []sessionskill.Snapshot, name string) (preset *agentpreset.Preset, sourceSkill string, reason string) {
	if e == nil || missing(e.Files) {
		return nil, "", ErrUnavailable.Error()
	}
	if strings.TrimSpace(name) == "" {
		return nil, "", ""
	}
	candidates := make([]agentpreset.Candidate, 0, len(snapshots))
	for _, snapshot := range snapshots {
		file, err := e.Files.FrozenFile(userID, snapshot, agentpreset.FileName)
		if err != nil || file == nil || file.Binary {
			continue
		}
		candidates = append(candidates, agentpreset.Candidate{SkillID: snapshot.ID, Content: file.Content})
	}
	return agentpreset.Resolve(candidates, name)
}

func (e *Engine) UnknownDeclaredTools(declared []string) []string {
	return agentpreset.UnknownToolNames(declared, e.platformSet())
}

func (e *Engine) OrderDeclaredTools(declared []string) []string {
	return agentpreset.OrderToolNames(declared, e.Tools.SupportedTools())
}

func (e *Engine) PresetPrewarmCommands(preset agentpreset.Preset, sourceSkill string) ([]string, error) {
	commands := make([]string, 0, len(preset.Prewarm))
	for _, item := range preset.Prewarm {
		command, err := e.PresetPrewarmCommand(item, sourceSkill)
		if err != nil {
			return nil, err
		}
		if command == "" {
			continue
		}
		commands = append(commands, command)
	}
	return commands, nil
}

func (e *Engine) PresetPrewarmCommand(item prewarm.Tool, sourceSkill string) (string, error) {
	switch strings.TrimSpace(item.Tool) {
	case "canvas":
		var arguments map[string]any
		if err := json.Unmarshal([]byte(item.Arguments), &arguments); err != nil || arguments == nil {
			return "", fmt.Errorf("配方的预读条目 arguments 不是 JSON 对象")
		}
		command, _ := arguments["command"].(string)
		command = strings.TrimSpace(command)
		if command == "" {
			return "", fmt.Errorf("配方的预读条目缺少 command")
		}
		return strings.ReplaceAll(command, "@self", sourceSkill), nil
	case "skill_read_file":
		return "", fmt.Errorf("Skill 正文由 Worker 原生 read 读取本轮授权快照；配方 prewarm 只接受业务数据读取，请从 prewarm 移除 skill_read_file")
	default:
		return "", fmt.Errorf("配方的预读条目只支持画布命令（收到 %q）；其余读工具在程序形态下表达不了，请改写成画布命令（如 cat ./<节点ID>/<字段>），或删掉这条预读让子会话首轮自己调", strings.TrimSpace(item.Tool))
	}
}

func PresetPrewarmTools(commands []string, nodeTypes bool) []string {
	tools := make([]string, 0, 2)
	if len(commands) > 0 {
		tools = append(tools, "canvas")
	}
	if nodeTypes {
		tools = append(tools, "canvas_list_node_types")
	}
	return tools
}

func PresetNodeTypesPrewarm(nodeTypes []string) (prewarm.Tool, bool) {
	types := make([]string, 0, len(nodeTypes))
	seen := make(map[string]bool, len(nodeTypes))
	for _, name := range nodeTypes {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		types = append(types, name)
	}
	if len(types) == 0 {
		return prewarm.Tool{}, false
	}
	arguments, err := sessionprewarm.Marshal(map[string]any{"types": types})
	if err != nil {
		return prewarm.Tool{}, false
	}
	return prewarm.Tool{Tool: "canvas_list_node_types", Arguments: string(arguments)}, true
}

func (e *Engine) ApplyPreset(userID string, req *runtime.CloudAgentRequest, lookupSkills []sessionskill.Snapshot, firstRun bool) error {
	if err := e.available(); err != nil {
		return err
	}
	if req == nil {
		return ErrUnavailable
	}
	name := strings.TrimSpace(req.TaskProfile)
	if name == "" {
		return nil
	}
	preset, source, reason := e.ResolvePreset(userID, lookupSkills, name)
	if preset == nil {
		if reason != "" {
			req.PresetNote = "配方「" + name + "」未生效：" + reason + "；本次按基础工具集运行。"
		}
		return nil
	}
	commands, err := e.PresetPrewarmCommands(*preset, source)
	if err != nil {
		return kernel.BadAuthRequest("配方「" + name + "」（技能 " + source + "）的预读无法展开成程序：" + err.Error())
	}
	mountSource(req, source)
	nodeTypesItem, hasNodeTypes := PresetNodeTypesPrewarm(preset.NodeTypes)
	if hasNodeTypes && toolCovered(req.PrewarmItems, "canvas_list_node_types") {
		hasNodeTypes = false
	}
	if missing := PresetMissingTools(*preset, PresetPrewarmTools(commands, hasNodeTypes)); len(missing) > 0 {
		return kernel.BadAuthRequest("配方「" + name + "」（技能 " + source + "）的预读工具不在它自己的 tools 清单里：" + strings.Join(missing, "、") + "。预读由服务端代跑，工具不在声明里模型也无法复核：请把它们加进 tools，或删掉对应的 prewarm/nodeTypes 条目")
	}
	declared := PresetToolNames(preset.Tools)
	if len(declared) == 0 {
		return kernel.BadAuthRequest("配方「" + name + "」（技能 " + source + "）的 tools 为空：至少要声明一个工具")
	}
	req.PresetTools = e.OrderDeclaredTools(declared)
	compiled, err := e.validateDeclared(req)
	if err != nil {
		return kernel.BadAuthRequest("配方「" + name + "」（技能 " + source + "）无法生效：" + err.Error())
	}
	unavailable := unavailablePresetTools(compiled, declared, PresetPrewarmTools(commands, hasNodeTypes))
	if len(unavailable) > 0 {
		return kernel.BadAuthRequest("配方「" + name + "」（技能 " + source + "）声明的工具在本轮编译不出来：" + strings.Join(unavailable, "、") + "。常见原因：未绑定画布、未挂载技能、模型不支持看图或内部只读配置禁用写工具")
	}
	if !firstRun {
		commands, hasNodeTypes = nil, false
	}
	appended := 0
	for _, command := range commands {
		merged, mergeErr := e.Programs.AppendCommand(string(req.Prewarm), command)
		if mergeErr != nil {
			return kernel.BadAuthRequest("配方「" + name + "」（技能 " + source + "）的预读程序无法合并：" + mergeErr.Error())
		}
		if merged != string(req.Prewarm) {
			appended++
		}
		req.Prewarm = runtime.CloudAgentPrewarmProgram(merged)
	}
	if hasNodeTypes {
		req.PrewarmItems = append(req.PrewarmItems, nodeTypesItem)
		appended++
	}
	note := "已套用技能「" + source + "」的配方「" + name + "」：基础工具集并上声明的 " + strconv.Itoa(len(declared)) + " 个工具"
	if appended > 0 {
		note += "，首轮预读 " + strconv.Itoa(appended) + " 项"
	}
	req.PresetNote = note + "。"
	return nil
}

func mountSource(req *runtime.CloudAgentRequest, source string) {
	if !PresetContains(req.SkillIDs, source) {
		req.SkillIDs = append(req.SkillIDs, source)
	}
	if !PresetContains(req.PresetSkills, source) {
		req.PresetSkills = append(req.PresetSkills, source)
	}
}
