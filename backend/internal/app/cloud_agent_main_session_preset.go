package app

import (
	"strconv"
	"strings"
	"yingce/backend/internal/kernel"
)

type cloudAgentMainSessionSource struct {
	Skill  string
	Preset cloudAgentPreset
}

// (s *Service) cloudAgentMainSessionPresets 收集本轮挂载技能里声明 mainSession 的配方。
// 多技能的声明按挂载顺序并集：每份技能只描述「用我这个技能做主流程图时需要什么」，
// 同时挂两个技能就是两份主流程声明的并集，合并后整体覆盖前端勾选。**同一个技能里写
// 两份 mainSession 则直接拒绝**：那是同一个技能对同一条主流程给出两套相互矛盾的声明，
// 静默并集会让人以为生效的是自己刚改的那份。
//
// 配方文件不可解析不阻断主会话（它本来就不该比"没有配方"更差），但会把原因带回
// PresetNote，免得作者以为声明生效了。
func (s *Service) cloudAgentMainSessionPresets(userID string, snapshots []cloudAgentSkill) ([]cloudAgentMainSessionSource, []string, error) {
	var sources []cloudAgentMainSessionSource
	var notes []string
	for _, snapshot := range snapshots {
		skillID := snapshot.ID
		file, err := s.cloudAgentFrozenSkillFile(userID, snapshot, cloudAgentPresetFileName)
		if err != nil || file == nil || file.Binary {
			continue
		}
		parsed, err := cloudAgentParsePresetFile(file.Content)
		if err != nil {
			notes = append(notes, "技能 "+skillID+" 的配方文件无法解析，主会话配方未生效")
			continue
		}
		var mains []cloudAgentPreset
		for index := range parsed.Presets {
			if parsed.Presets[index].MainSession {
				mains = append(mains, parsed.Presets[index])
			}
		}
		preset, has, err := cloudAgentMainSessionPresetOf(skillID, mains)
		if err != nil {
			return nil, nil, err
		}
		if has {
			sources = append(sources, cloudAgentMainSessionSource{Skill: skillID, Preset: preset})
		}
	}
	return sources, notes, nil
}

// cloudAgentMainSessionPresetOf 从一份配方文件里取出唯一的主会话配方：零份 = 这个技能
// 不描述主流程，一份 = 正常；多份直接拒绝。缺少这一道，作者改过的那份与忘了删的旧份
// 会静默并集，谁也说不清生效的到底是哪一套。
func cloudAgentMainSessionPresetOf(skillID string, mains []cloudAgentPreset) (cloudAgentPreset, bool, error) {
	switch len(mains) {
	case 0:
		return cloudAgentPreset{}, false, nil
	case 1:
		return mains[0], true, nil
	}
	names := make([]string, 0, len(mains))
	for _, preset := range mains {
		names = append(names, "「"+strings.TrimSpace(preset.Name)+"」")
	}
	return cloudAgentPreset{}, false, kernel.BadAuthRequest("技能 " + skillID + " 的 " + cloudAgentPresetFileName + " 声明了多份 mainSession 配方：" + strings.Join(names, "、") + "。主会话配方每份技能文件至多一份（它描述的是同一条主流程），请只保留一份")
}

// (s *Service) cloudAgentApplyMainSessionPreset 把技能声明的主会话配方并进本轮请求：
// 工具 = 基础集 + 配方 tools，首轮预读 = 前端显式清单 ∪ 配方预读。
//
// 与子工序配方相比有两条不同的语义：
//   - **覆盖而不是并集**：主流程需要哪些扩展工具由技能声明决定，前端勾选整份让位。
//     这正是省 schema 的机制——配方不写某个工具，主会话的 tools 前缀就少一份；配方
//     完全不写扩展工具时主会话就是纯基础集。被覆盖掉的勾选项写进 PresetNote，免得
//     用户以为自己勾的工具还在。
//   - **按本轮门控收窄，不报错**：同一份配方要服务只读 / 未绑定画布 / 不支持看图的
//     会话，那些工具在本轮本来就不存在（Policy 的既有门控），属于会话形态差异而不是
//     作者写错；收窄统一在 cloudAgentNarrowMainSessionTools 完成。作者契约类错误
//     （工具名拼错、预读工具不在自己的 tools 里）仍然直接拒绝。
//
// 显式传了 TaskProfile 的请求不走这条路径：那是在指定某份子工序配方，工具集只有它。
func (s *Service) cloudAgentApplyMainSessionPreset(userID string, req *CloudAgentRequest, parentID string, snapshots []cloudAgentSkill) error {
	if req == nil || strings.TrimSpace(req.TaskProfile) != "" {
		return nil
	}
	sources, notes, err := s.cloudAgentMainSessionPresets(userID, snapshots)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		req.PresetNote = cloudAgentPresetAppendNote(req.PresetNote, strings.Join(notes, "；"))
		return nil
	}
	return s.cloudAgentMergeMainSessionPreset(req, sources, notes, parentID == "")
}

// (s *Service) cloudAgentMergeMainSessionPreset 是覆盖的实际合并步骤：解析与合并分开，
// 合并部分因此可以在没有技能库的测试里直接喂声明。
func (s *Service) cloudAgentMergeMainSessionPreset(req *CloudAgentRequest, sources []cloudAgentMainSessionSource, notes []string, firstRun bool) error {
	// 前端勾选先记下来再让位：覆盖是这份配方的语义，但"被覆盖掉了什么"必须可追溯，
	// 否则用户勾了工具却不生效只能当成 bug。
	selected := cloudAgentPresetToolNames(req.PresetTools)
	var declared []string
	var prewarmCommands []string
	var prewarmItems []CloudAgentPrewarmTool
	labels := make([]string, 0, len(sources))
	for _, source := range sources {
		label := "技能「" + source.Skill + "」的「" + strings.TrimSpace(source.Preset.Name) + "」"
		labels = append(labels, label)
		tools := cloudAgentPresetToolNames(source.Preset.Tools)
		if unknown := cloudAgentUnknownDeclaredTools(tools); len(unknown) > 0 {
			return kernel.BadAuthRequest("主会话配方" + label + "声明了平台没有的工具：" + strings.Join(unknown, "、") + "。工具名以 /agent/capabilities 的 baseTools 与 extensionTools 为准")
		}
		commands, err := cloudAgentPresetPrewarmCommands(source.Preset, source.Skill)
		if err != nil {
			return kernel.BadAuthRequest("主会话配方" + label + "的预读无法展开成程序：" + err.Error())
		}
		nodeTypes, hasNodeTypes := cloudAgentPresetNodeTypesPrewarm(source.Preset.NodeTypes)
		if missing := cloudAgentPresetMissingTools(source.Preset, cloudAgentPresetPrewarmTools(commands, hasNodeTypes)); len(missing) > 0 {
			return kernel.BadAuthRequest("主会话配方" + label + "的预读工具不在它自己的 tools 清单里：" + strings.Join(missing, "、") + "。请把它们加进 tools，或删掉对应的 prewarm/nodeTypes 条目")
		}
		declared = append(declared, tools...)
		// 预读只在首轮并入：续轮由历史与 state.PrewarmRecords 继承，同一份文档再读一遍等于重复付费。
		if firstRun {
			prewarmCommands = append(prewarmCommands, commands...)
			if hasNodeTypes {
				prewarmItems = append(prewarmItems, nodeTypes)
			}
		}
	}
	mainTools := cloudAgentPresetToolNames(declared)
	// 覆盖：勾选整份让位给配方。空 tools 是合法声明（"主流程只用基础集"），这是省
	// schema 的极端形态；预读条目要用的工具仍受上面的作者契约约束。
	req.PresetTools = cloudAgentOrderDeclaredTools(mainTools)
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
		merged, err := cloudAgentPrewarmProgramAppendCommand(string(req.Prewarm), command)
		if err != nil {
			return kernel.BadAuthRequest("主会话配方的预读程序无法合并：" + err.Error())
		}
		if merged == string(req.Prewarm) {
			continue
		}
		req.Prewarm = CloudAgentPrewarmProgram(merged)
		appended++
	}
	for _, item := range prewarmItems {
		if cloudAgentPrewarmHasItem(req.PrewarmItems, item) {
			continue
		}
		req.PrewarmItems = append(req.PrewarmItems, item)
		appended++
	}
	note := "已套用主会话配方" + strings.Join(labels, "、") + "：工具集由配方决定"
	if len(mainTools) == 0 {
		note += "（只用基础集，未声明扩展工具）"
	}
	if len(overridden) > 0 {
		note += "，覆盖掉勾选未包含的 " + strconv.Itoa(len(overridden)) + " 个：" + cloudAgentPresetNameList(overridden, 6)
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

// cloudAgentNarrowMainSessionTools 按本轮会话形态收窄主会话的扩展声明。
//
// 主会话的声明天生来自两个来源：前端勾选（默认全集）与技能的主会话配方。两者都是
// "我想要的扩展能力"，不是"这一轮一定有的能力"：只读会话没有写工具、模型不支持看图
// 时没有 canvas_inspect_image、未绑定画布的会话没有画布域工具、画布不是集画布时没有
// 短剧域工具。这些是**会话形态差异**（Policy 的既有门控），逐条跳过并把原因写进
// PresetNote——模型因此不会以为自己手里有这个工具，建 run 也不会因为"用户忘了取消
// 勾选"而失败。
//
// 作者契约类错误仍然硬拒绝：平台没有的工具名（拼写错误）点名报错。静默丢掉一个拼错
// 的名字，作者会以为它生效了。
//
// 只用于 HTTP 主会话入口：conversation_create 派生的子会话与显式 taskProfile 的请求
// 仍走 validateCloudAgentDeclaredTools 的严格校验（子工序配方是作者契约，不该被平台
// 悄悄改成另一份）。
func (s *Service) cloudAgentNarrowMainSessionTools(req *CloudAgentRequest) error {
	declared := cloudAgentPresetToolNames(req.PresetTools)
	// 仅兼容已明确退役的历史名字；未知名字仍按作者契约拒绝。
	active, retired := cloudAgentPresetDropRetiredTools(declared)
	declared = active
	if len(retired) > 0 {
		req.PresetNote = cloudAgentPresetAppendNote(req.PresetNote, "已退出平台的工具声明已忽略："+strings.Join(retired, "、"))
	}
	if unknown := cloudAgentUnknownDeclaredTools(declared); len(unknown) > 0 {
		return kernel.BadAuthRequest("会话声明的工具平台没有：" + strings.Join(unknown, "、") + "。工具名以 /agent/capabilities 的 baseTools 与 extensionTools 为准")
	}
	// 识图工具的存在性取决于本轮渠道模型合同；建 run 会按同一份合同重新推导并覆盖，
	// 这里先算出来只是为了让收窄看到本轮真实的工具集。
	req.VisionEnabled = s.cloudAgentVisionEnabled(*req)
	compiled := cloudAgentToolNameSet(*req)
	kept := make([]string, 0, len(declared))
	var skipped []string
	for _, name := range declared {
		if compiled[name] {
			kept = append(kept, name)
			continue
		}
		skipped = append(skipped, name+cloudAgentToolGateReason(*req, name))
	}
	if len(kept) == 0 {
		req.PresetTools = nil
	} else {
		req.PresetTools = cloudAgentOrderDeclaredTools(kept)
	}
	// 预执行与工具集同源：工具已声明但被门控掉的条目一起剔除，否则预执行成员校验
	// 会在建 run 时拦下它，报的却是"工具不在本轮工具集内"这种不指向真实原因的话。
	// 注意只处理**已声明却编译不出来**的工具：预执行声明的工具根本不在 PresetTools 里
	// 是调用方写错了（作者 / 创建方可以自行修正），留给后面的成员校验点名拒绝。
	if len(req.PrewarmItems) > 0 {
		requested := make(map[string]bool, len(declared))
		for _, name := range declared {
			requested[name] = true
		}
		keptPrewarm := make([]CloudAgentPrewarmTool, 0, len(req.PrewarmItems))
		for _, item := range req.PrewarmItems {
			// 4AI 中退出平台的工具整名不在注册表里，拿它预读只会得到"编译不出来"的
			// 误导性原因；已退出平台的工具声明在上方已从 declared 剔除。
			if cloudAgentRetiredToolName(item.Tool) {
				continue
			}
			if compiled[item.Tool] || !requested[item.Tool] {
				keptPrewarm = append(keptPrewarm, item)
				continue
			}
			entry := "预读 " + item.Tool + cloudAgentToolGateReason(*req, item.Tool)
			if !cloudAgentPresetContains(skipped, entry) {
				skipped = append(skipped, entry)
			}
		}
		req.PrewarmItems = keptPrewarm
	}
	// 程序用的是画布命令面（canvas）：它已声明却被门控掉时整段程序都读不了，
	// 报的是"工具不在本轮工具集内"这种不指向真实原因的话——所以这里先剔除程序。
	if strings.TrimSpace(string(req.Prewarm)) != "" && !compiled[cloudAgentCanvasToolName] {
		skipped = append(skipped, "预执行程序 "+cloudAgentCanvasToolName+cloudAgentToolGateReason(*req, cloudAgentCanvasToolName))
		req.Prewarm = ""
	}
	if len(skipped) > 0 {
		req.PresetNote = cloudAgentPresetAppendNote(req.PresetNote, "按本轮会话形态跳过 "+strings.Join(skipped, "、"))
	}
	return nil
}

// cloudAgentPresetNameList 把名字清单压成一句可读的披露文案：超过 limit 只列前 limit
// 个并给出总数。默认勾选就是全部扩展工具，全量罗列会把 PresetNote 撑成一段墙。
