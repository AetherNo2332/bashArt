package sessionpreset

import (
	"strconv"
	"strings"
	agentpreset "yingce/backend/internal/agent/preset"
	"yingce/backend/internal/agent/prewarm"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionskill"
	"yingce/backend/internal/kernel"
)

func (e *Engine) MainSessionPresets(userID string, snapshots []sessionskill.Snapshot) ([]MainSource, []string, error) {
	if err := e.available(); err != nil {
		return nil, nil, err
	}
	var sources []MainSource
	var notes []string
	for _, snapshot := range snapshots {
		skillID := snapshot.ID
		file, err := e.Files.FrozenFile(userID, snapshot, agentpreset.FileName)
		if err != nil || file == nil || file.Binary {
			continue
		}
		parsed, err := agentpreset.ParseFile(file.Content)
		if err != nil {
			notes = append(notes, "技能 "+skillID+" 的配方文件无法解析，主会话配方未生效")
			continue
		}
		var mains []agentpreset.Preset
		for index := range parsed.Presets {
			if parsed.Presets[index].MainSession {
				mains = append(mains, parsed.Presets[index])
			}
		}
		preset, has, err := MainSessionPresetOf(skillID, mains)
		if err != nil {
			return nil, nil, err
		}
		if has {
			sources = append(sources, MainSource{Skill: skillID, Preset: preset})
		}
	}
	return sources, notes, nil
}

func MainSessionPresetOf(skillID string, mains []agentpreset.Preset) (agentpreset.Preset, bool, error) {
	switch len(mains) {
	case 0:
		return agentpreset.Preset{}, false, nil
	case 1:
		return mains[0], true, nil
	}
	names := make([]string, 0, len(mains))
	for _, preset := range mains {
		names = append(names, "「"+strings.TrimSpace(preset.Name)+"」")
	}
	return agentpreset.Preset{}, false, kernel.BadAuthRequest("技能 " + skillID + " 的 " + agentpreset.FileName + " 声明了多份 mainSession 配方：" + strings.Join(names, "、") + "。主会话配方每份技能文件至多一份（它描述的是同一条主流程），请只保留一份")
}

func (e *Engine) ApplyMainSessionPreset(userID string, req *runtime.CloudAgentRequest, parentID string, snapshots []sessionskill.Snapshot) error {
	if req == nil || strings.TrimSpace(req.TaskProfile) != "" {
		return nil
	}
	sources, notes, err := e.MainSessionPresets(userID, snapshots)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		req.PresetNote = PresetAppendNote(req.PresetNote, strings.Join(notes, "；"))
		return nil
	}
	return e.MergeMainSessionPreset(req, sources, notes, parentID == "")
}

func (e *Engine) MergeMainSessionPreset(req *runtime.CloudAgentRequest, sources []MainSource, notes []string, firstRun bool) error {
	if err := e.compilerAvailable(); err != nil {
		return err
	}
	if req == nil {
		return ErrUnavailable
	}
	selected := PresetToolNames(req.PresetTools)
	var declared []string
	var prewarmCommands []string
	var prewarmItems []prewarm.Tool
	labels := make([]string, 0, len(sources))
	for _, source := range sources {
		label := "技能「" + source.Skill + "」的「" + strings.TrimSpace(source.Preset.Name) + "」"
		labels = append(labels, label)
		tools := PresetToolNames(source.Preset.Tools)
		if unknown := e.UnknownDeclaredTools(tools); len(unknown) > 0 {
			return kernel.BadAuthRequest("主会话配方" + label + "声明了平台没有的工具：" + strings.Join(unknown, "、") + "。工具名以 /agent/capabilities 的 baseTools 与 extensionTools 为准")
		}
		commands, err := e.PresetPrewarmCommands(source.Preset, source.Skill)
		if err != nil {
			return kernel.BadAuthRequest("主会话配方" + label + "的预读无法展开成程序：" + err.Error())
		}
		nodeTypes, hasNodeTypes := PresetNodeTypesPrewarm(source.Preset.NodeTypes)
		if missing := PresetMissingTools(source.Preset, PresetPrewarmTools(commands, hasNodeTypes)); len(missing) > 0 {
			return kernel.BadAuthRequest("主会话配方" + label + "的预读工具不在它自己的 tools 清单里：" + strings.Join(missing, "、") + "。请把它们加进 tools，或删掉对应的 prewarm/nodeTypes 条目")
		}
		declared = append(declared, tools...)
		if firstRun {
			prewarmCommands = append(prewarmCommands, commands...)
			if hasNodeTypes {
				prewarmItems = append(prewarmItems, nodeTypes)
			}
		}
	}
	mainTools := PresetToolNames(declared)
	req.PresetTools = e.OrderDeclaredTools(mainTools)
	if len(req.PresetTools) == 0 {
		req.PresetTools = nil
	}
	kept := make(map[string]bool, len(mainTools))
	for _, name := range mainTools {
		kept[name] = true
	}
	var overridden []string
	for _, name := range selected {
		if !kept[name] {
			overridden = append(overridden, name)
		}
	}
	appended := 0
	for _, command := range prewarmCommands {
		merged, err := e.Programs.AppendCommand(string(req.Prewarm), command)
		if err != nil {
			return kernel.BadAuthRequest("主会话配方的预读程序无法合并：" + err.Error())
		}
		if merged == string(req.Prewarm) {
			continue
		}
		req.Prewarm = runtime.CloudAgentPrewarmProgram(merged)
		appended++
	}
	appended += appendUniqueItems(req, prewarmItems)

	note := "已套用主会话配方" + strings.Join(labels, "、") + "：工具集由配方决定"
	if len(mainTools) == 0 {
		note += "（只用基础集，未声明扩展工具）"
	}
	if len(overridden) > 0 {
		note += "，覆盖掉勾选未包含的 " + strconv.Itoa(len(overridden)) + " 个：" + PresetNameList(overridden, 6)
	}
	if appended > 0 {
		note += "，首轮预读 " + strconv.Itoa(appended) + " 项"
	}
	if len(notes) > 0 {
		note += "；" + strings.Join(notes, "；")
	}
	req.PresetNote = note + "。"
	return nil
}

func (e *Engine) NarrowMainSessionTools(req *runtime.CloudAgentRequest) error {
	if err := e.compilerAvailable(); err != nil {
		return err
	}
	if req == nil {
		return ErrUnavailable
	}
	declared := PresetToolNames(req.PresetTools)
	active, retired := PresetDropRetiredTools(declared)
	declared = active
	if len(retired) > 0 {
		req.PresetNote = PresetAppendNote(req.PresetNote, "已退出平台的工具声明已忽略："+strings.Join(retired, "、"))
	}
	if unknown := e.UnknownDeclaredTools(declared); len(unknown) > 0 {
		return kernel.BadAuthRequest("会话声明的工具平台没有：" + strings.Join(unknown, "、") + "。工具名以 /agent/capabilities 的 baseTools 与 extensionTools 为准")
	}
	req.VisionEnabled = e.Tools.VisionEnabled(*req)
	compiled := e.compiledSet(*req)
	kept := make([]string, 0, len(declared))
	var skipped []string
	for _, name := range declared {
		if compiled[name] {
			kept = append(kept, name)
			continue
		}
		skipped = append(skipped, name+e.gateReason(*req, name))
	}
	if len(kept) == 0 {
		req.PresetTools = nil
	} else {
		req.PresetTools = e.OrderDeclaredTools(kept)
	}
	if len(req.PrewarmItems) > 0 {
		requested := make(map[string]bool, len(declared))
		for _, name := range declared {
			requested[name] = true
		}
		keptPrewarm := make([]prewarm.Tool, 0, len(req.PrewarmItems))
		for _, item := range req.PrewarmItems {
			if RetiredToolName(item.Tool) {
				continue
			}
			if compiled[item.Tool] || !requested[item.Tool] {
				keptPrewarm = append(keptPrewarm, item)
				continue
			}
			entry := "预读 " + item.Tool + e.gateReason(*req, item.Tool)
			if !PresetContains(skipped, entry) {
				skipped = append(skipped, entry)
			}
		}
		req.PrewarmItems = keptPrewarm
	}
	if strings.TrimSpace(string(req.Prewarm)) != "" && !compiled["canvas"] {
		skipped = append(skipped, "预执行程序 "+"canvas"+e.gateReason(*req, "canvas"))
		req.Prewarm = ""
	}
	if len(skipped) > 0 {
		req.PresetNote = PresetAppendNote(req.PresetNote, "按本轮会话形态跳过 "+strings.Join(skipped, "、"))
	}
	return nil
}

func appendUniqueItems(req *runtime.CloudAgentRequest, items []prewarm.Tool) int {
	count := 0
	for _, item := range items {
		if !hasItem(req.PrewarmItems, item) {
			req.PrewarmItems = append(req.PrewarmItems, item)
			count++
		}
	}
	return count
}
