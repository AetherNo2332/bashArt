package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// 技能配方（preset）：技能包里可选的 presets.json。一个技能可以声明多份配方，份数
// 等于它要派出去的子工序种类——技能里那些只服务某个子流程的说明书（references/*.md）
// 由 Worker 原生 read 按需读取；配方来源技能随同一授权快照挂载。
//
// 工具集模型（2026-10 拍板）：
//   - 基础集无条件编译（读画布、规划、提问、记忆、技能读取、会话间消息）；
//   - 其余全部是扩展域工具，只有声明才存在：子工序配方的声明是"基础集 ∪ 配方"，
//     主会话则分两态——没有 mainSession 配方时"基础集 + 前端勾选（默认全集）"，
//     有 mainSession 配方时配方 tools **覆盖**前端勾选（见 cloudAgentApplyMainSessionPreset）。
//     覆盖的那一态正是省 schema 的开关：主流程不需要的扩展工具不写，就不会进 tools 前缀。
//   - 配方清单不是"从平台编译结果里做交集裁剪"，而是"声明这一段流程要用的扩展能力"，
//     声明的基础集工具属无害并集。
//   - 配方文件自身站不住（工具名不存在、预读工具不在自己的 tools 里）在建 run 时报具体
//     原因拒绝，绝不静默裁剪或回落。会话形态差异（只读 / 无识图 / 未绑画布）只在主会话
//     入口按门控收窄并记账（cloudAgentNarrowMainSessionTools），不算作者错误。
//   - 缓存桶的标识是 tools 的字节内容，不是配方名字：两个技能写了相同清单就是同一个
//     桶、互相加热。桶数 = 去重后的工具集种类数，而常用工序就那几种，不是无界。
//   - 配方的代价（清单生僻导致缓存 miss、多烧额度）由配方作者承担，不是平台风险。
//
// 见 validateCloudAgentDeclaredTools 与 cloudAgentApplyPreset。声明范围以
// /agent/capabilities 的 baseTools 与 extensionTools 为准。
//
// 配方是**作者的契约**，不是平台的待修正输入：配方自身站不住（声明的工具编译不出来、
// 预读要用的工具不在声明里）时直接报具体原因并拒绝建 run，不做静默修补。理由是把错误
// 藏起来只会让配方作者永远发现不了——正确做法是写配方时就核对工具表（见 docs 的
// 《技能配方编写指南》自检清单）。

const (
	cloudAgentPresetFileName = "presets.json"
	// 配方文件的版本门：版本号不符整份跳过（回落全量），不做向前兼容猜测。
	cloudAgentPresetFileVersion = 1
	// 刻意不设配方文件体积上限：配方份数 = 子工序种类，工序数是业务规模而不是需要
	// 平台裁量的风险。按字节数设门时的实际后果是"加一个工序就整份失配"——8647 字节
	// 的短剧配方撞上 8192 上限后，14 份配方全部静默回落基础集，子会话拿不到写画布的
	// 工具只能用文字把草稿推回父会话。前缀成本由 schema 预算测试与预读清单控制，
	// 配方文件本身不进 system 前缀。
)

// 工具数不需要单独的"声明上限"常量：平台可编译全集（基础集 ∪ 全部扩展域，见
// buildCloudAgentToolTable）本身就是上界。声明的每个工具名都必须存在于该全集
// （validateCloudAgentDeclaredTools 的存在性校验），去重后编译结果必然是它的子集，
// "总数超上限"是恒不成立的死分支。前缀体积纪律由 cloud_agent_tool_schema_budget_test.go
// 的字节预算把守，数量本身不是独立风险。

// cloudAgentPreset 是一份子工序配方。Name 是 conversation_create 的 taskProfile 取值，
// 在同一会话挂载的技能范围内按名字寻址。
//
// MainSession 标记「主会话配方」：它不是派给子会话的工序，而是技能对**人类新会话**
// 该带哪些扩展工具与首轮预读的声明。主会话没有配方时工具集 = 基础集 + 前端勾选（默认
// 全集）；一旦技能声明了主会话配方，**配方 tools 覆盖前端勾选**（见
// cloudAgentApplyMainSessionPreset）——主流程需要什么由技能说了算，也正因为如此，
// "主流程不需要某个扩展工具"时配方不写它就能省掉那份 schema 上下文。每份配方文件
// 至多一份，多份即作者错误。
type cloudAgentPreset struct {
	Name        string                  `json:"name"`
	Title       string                  `json:"title,omitempty"`
	MainSession bool                    `json:"mainSession,omitempty"`
	Tools       []string                `json:"tools"`
	NodeTypes   []string                `json:"nodeTypes,omitempty"`
	Prewarm     []CloudAgentPrewarmTool `json:"prewarm,omitempty"`
}

type cloudAgentPresetFile struct {
	Version int                `json:"version"`
	Presets []cloudAgentPreset `json:"presets"`
}

// cloudAgentParsePresetFile 解析配方文件；版本不符与语法错误都返回 error，由调用方
// 降级为"这份技能没有配方"，不阻断建 run。
func cloudAgentParsePresetFile(raw string) (cloudAgentPresetFile, error) {
	var parsed cloudAgentPresetFile
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &parsed); err != nil {
		return cloudAgentPresetFile{}, err
	}
	if parsed.Version != cloudAgentPresetFileVersion {
		return cloudAgentPresetFile{}, fmt.Errorf("配方文件版本不支持：%d", parsed.Version)
	}
	return parsed, nil
}

// (s *Service) cloudAgentResolvePreset 按配方名在技能清单里查找：按 skillIDs 顺序取第一份
// 同名配方。取名第一份而不是合并多份，是因为合并会让生效工具集变成"技能组合数"，
// 桶随之分裂；顺序取第一份让桶数等于配方数，且行为不依赖技能挂载顺序以外的任何东西。
//
// 未命中或任何技能的配方文件不可读都返回 reason（供注入消息说明去向），调用方据此
// 回落全量工具，建 run 不受影响。
func (s *Service) cloudAgentResolvePreset(userID string, snapshots []cloudAgentSkill, name string) (preset *cloudAgentPreset, sourceSkill string, reason string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, "", ""
	}
	// 没挂任何技能时也要给出去向：创建方传了配方名却静默无效，比报错更难排查。
	if len(snapshots) == 0 {
		return nil, "", "本会话没有挂载任何技能（配方只能声明在挂载的技能里）"
	}
	var notes []string
	for _, snapshot := range snapshots {
		skillID := snapshot.ID
		file, err := s.cloudAgentFrozenSkillFile(userID, snapshot, cloudAgentPresetFileName)
		if err != nil || file == nil || file.Binary {
			continue
		}
		parsed, err := cloudAgentParsePresetFile(file.Content)
		if err != nil {
			notes = append(notes, skillID+" 的配方文件无法解析")
			continue
		}
		for index := range parsed.Presets {
			if strings.TrimSpace(parsed.Presets[index].Name) != name {
				continue
			}
			found := parsed.Presets[index]
			return &found, skillID, ""
		}
	}
	if len(notes) > 0 {
		return nil, "", strings.Join(notes, "；")
	}
	return nil, "", "挂载技能里没有名为「" + name + "」的配方"
}

// cloudAgentUnknownDeclaredTools 返回声明里平台没有的工具名（声明顺序、去空去重）。
// 它只用于报错文案：存在性校验由 validateCloudAgentDeclaredTools 承载，这里不裁剪。
func cloudAgentUnknownDeclaredTools(declared []string) []string {
	full := cloudAgentPlatformToolNames()
	out := make([]string, 0, len(declared))
	for _, name := range cloudAgentPresetToolNames(declared) {
		if !full[name] {
			out = append(out, name)
		}
	}
	return out
}

// cloudAgentOrderDeclaredTools 把声明清单按平台全集顺序归一。编译输出顺序由
// buildCloudAgentToolTable 的 add() 书写顺序决定，与声明顺序无关；归一后同一集合
// 无论以什么顺序声明都得到同一份 PresetTools（"冻结清单顺序恒等于编译输出顺序"
// 的既有不变量），不分裂缓存桶。
func cloudAgentOrderDeclaredTools(declared []string) []string {
	// 顺序表就地按平台全集现算，刻意不读记忆化的平台目录（cloudAgentPlatformCatalogOnce）：
	// 那条路会在首个调用者身上插入一次全量建表（40 个 schema + 由能力注册表派生的 patch 键
	// 清单），而本函数与"审批后媒体等待协程"共享同一条建 run / 恢复路径——首建尖峰落在谁身上
	// 会改变两个写者（手动推进 vs 后台等待协程）的先后。本函数调用次数极少（每次建 run 两三回），
	// 记忆化在这里没有收益，保持纯局部派生：既不依赖全局缓存状态，也不给并发路径引入尖峰。
	order := make(map[string]int, 64)
	// 4AI 的 CloudAgentSupportedToolNames 是平台全集的稳定顺序表，等价 shortplay 的
	// cloudAgentToolNames()（后者定义在已退役的 cloud_agent_tool_profiles.go）。
	for index, name := range CloudAgentSupportedToolNames() {
		order[name] = index
	}
	ordered := append([]string(nil), declared...)
	sort.SliceStable(ordered, func(i, j int) bool { return order[ordered[i]] < order[ordered[j]] })
	return ordered
}

// cloudAgentPresetPrewarmCommands 把配方声明的预读展开成**画布命令清单**：每条一条
// 命令，顺序即原文顺序。展开期由调用方合并成一段程序。
//
// 配方的 wire 不变（`presets.json` 的 `prewarm` 仍是条目数组），只在展开期合并成程序：
// 已发配方零改动、配方文件版本不 bump（版本号是文件级的，一 bump 会把没声明
// prewarm 的配方一起拒掉）。
//
// @self 只替换业务命令中的来源技能 ID。Skill 文本由 Worker 原生 read
// 按本轮冻结快照读取；历史 skill_read_file 与 canvas SkillFS 均明确拒绝。
//
// nodeTypes 另由 cloudAgentPresetNodeTypesPrewarm 展开：它带类型过滤，
// 画布命令表达不了，仍是内部工具预执行项。
func cloudAgentPresetPrewarmCommands(preset cloudAgentPreset, sourceSkill string) ([]string, error) {
	commands := make([]string, 0, len(preset.Prewarm))
	for _, item := range preset.Prewarm {
		command, err := cloudAgentPresetPrewarmCommand(item, sourceSkill)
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

// cloudAgentPresetPrewarmCommand 把一条配方预读条目翻成画布命令。
//
// 非命令形态的读工具在程序形态下表达不了（21 号 §4.2.3 第 7 条）：报具体错误并给
// 替代写法，不静默忽略——忽略会让作者以为那条预读发生了，而它其实什么也没读。
func cloudAgentPresetPrewarmCommand(item CloudAgentPrewarmTool, sourceSkill string) (string, error) {
	switch strings.TrimSpace(item.Tool) {
	case cloudAgentCanvasToolName:
		var arguments map[string]any
		if err := json.Unmarshal([]byte(item.Arguments), &arguments); err != nil || arguments == nil {
			return "", fmt.Errorf("配方的预读条目 arguments 不是 JSON 对象")
		}
		command, _ := arguments["command"].(string)
		command = strings.TrimSpace(command)
		if command == "" {
			return "", fmt.Errorf("配方的预读条目缺少 command")
		}
		// @self 是本技能 ID 的占位符。作者写不了真实 ID（技能 ID 由平台发号、
		// 装到别的账号下还可能是另一个），所以这一处替换必须由服务端做。
		return strings.ReplaceAll(command, cloudAgentPresetSelfToken, sourceSkill), nil
	case "skill_read_file":
		return "", fmt.Errorf("Skill 正文由 Worker 原生 read 读取本轮授权快照；配方 prewarm 只接受业务数据读取，请从 prewarm 移除 skill_read_file")
	default:
		return "", fmt.Errorf("配方的预读条目只支持画布命令（收到 %q）；其余读工具在程序形态下表达不了，请改写成画布命令（如 cat ./<节点ID>/<字段>），或删掉这条预读让子会话首轮自己调", strings.TrimSpace(item.Tool))
	}
}

// cloudAgentPresetPrewarmTools 返回配方预读用到的工具名（程序形态下就是画布命令面
// `canvas`）：预读是服务端代跑，工具不在声明里等于配方自相矛盾（模型既无法重跑
// 也无法复核），由调用方报错而不是悄悄补回。
func cloudAgentPresetPrewarmTools(commands []string, nodeTypes bool) []string {
	tools := make([]string, 0, 2)
	if len(commands) > 0 {
		tools = append(tools, cloudAgentCanvasToolName)
	}
	if nodeTypes {
		tools = append(tools, "canvas_list_node_types")
	}
	return tools
}

// cloudAgentPresetSelfToken 是配方 prewarm 命令里指向「本技能」的占位符。
//
// 只在 `canvas` 命令的 command 字段里生效，且只在配方展开时替换一次。它不是 shell
// 语法、也不会出现在回执里——展开后的命令是普通路径，模型运行期看到的是真实技能 ID。
const cloudAgentPresetSelfToken = "@self"

// cloudAgentPresetNodeTypesPrewarm 把 nodeTypes 声明展开成一条能力卡预读。
// 只写 types 不写 fields：省略 fields 即不投影、返回该类型全部字段（默认投影
// 已于 2026-10-14 撤销），与模型自然调用的形态一致。
func cloudAgentPresetNodeTypesPrewarm(nodeTypes []string) (CloudAgentPrewarmTool, bool) {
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
		return CloudAgentPrewarmTool{}, false
	}
	arguments, err := marshalJSONNoHTMLEscape(map[string]any{"types": types})
	if err != nil {
		return CloudAgentPrewarmTool{}, false
	}
	return CloudAgentPrewarmTool{Tool: "canvas_list_node_types", Arguments: string(arguments)}, true
}

// (s *Service) cloudAgentApplyPreset 把命中的配方写进请求：冻结工具声明、并入预读清单、
// 按需隐式挂载来源技能。返回 error 时调用方必须中止建 run 并把原因回给创建方。
//
// 两段语义要分清：
//   - **没找到配方**（技能没有 presets.json / 没挂技能 / 名字对不上）→ 不报错，只写
//     PresetNote，工具集保持纯基础集。这是预期路径：没有声明就没有扩展域工具。
//   - **找到但配方自身站不住** → 报错。配方已经声明了意图，静默回落会让作者永远发现
//     不了自己写错了工具名。
//
// lookupSkillIDs 是配方查找范围（显式挂载的技能 ∪ 父会话挂载的技能）：子会话通常不挂载
// 整个技能，配方是在父会话装着的那个技能里声明的。
func (s *Service) cloudAgentApplyPreset(userID string, req *CloudAgentRequest, lookupSkills []cloudAgentSkill, firstRun bool) error {
	name := strings.TrimSpace(req.TaskProfile)
	if name == "" {
		return nil
	}
	preset, source, reason := s.cloudAgentResolvePreset(userID, lookupSkills, name)
	if preset == nil {
		if reason != "" {
			req.PresetNote = "配方「" + name + "」未生效：" + reason + "；本次按基础工具集运行。"
		}
		return nil
	}
	// 契约一：预读用到的工具必须自己声明。prewarm 是"首轮之前由服务端代跑"，工具若
	// 不在声明里，模型既无法重跑也无法复核，配方自相矛盾。基础集工具也在约束内：声明它
	// 是无害并集，漏声明则说明作者没核对过自己的预读清单。报错而不是悄悄放行。
	commands, err := cloudAgentPresetPrewarmCommands(*preset, source)
	if err != nil {
		return BadAuthRequest("配方「" + name + "」（技能 " + source + "）的预读无法展开成程序：" + err.Error())
	}
	// The recipe belongs to an authorized frozen Skill. Mount that same
	// snapshot for Worker-native read; canvas prewarm never reads Skill text.
	if !cloudAgentPresetContains(req.SkillIDs, source) {
		req.SkillIDs = append(req.SkillIDs, source)
	}
	if !cloudAgentPresetContains(req.PresetSkills, source) {
		req.PresetSkills = append(req.PresetSkills, source)
	}
	nodeTypesItem, hasNodeTypes := cloudAgentPresetNodeTypesPrewarm(preset.NodeTypes)
	if hasNodeTypes && cloudAgentPrewarmToolCovered(req.PrewarmItems, "canvas_list_node_types") {
		hasNodeTypes = false
	}
	if missing := cloudAgentPresetMissingTools(*preset, cloudAgentPresetPrewarmTools(commands, hasNodeTypes)); len(missing) > 0 {
		return BadAuthRequest("配方「" + name + "」（技能 " + source + "）的预读工具不在它自己的 tools 清单里：" + strings.Join(missing, "、") + "。预读由服务端代跑，工具不在声明里模型也无法复核：请把它们加进 tools，或删掉对应的 prewarm/nodeTypes 条目")
	}
	// 契约二：tools 不能空。声明数没有单独上限——平台可编译全集本身即上界，
	// 声明了全集之外的工具名会被契约三的存在性校验逐个点名拒绝。
	declared := cloudAgentPresetToolNames(preset.Tools)
	if len(declared) == 0 {
		return BadAuthRequest("配方「" + name + "」（技能 " + source + "）的 tools 为空：至少要声明一个工具")
	}
	// 契约三：声明校验（平台存在性、只读写工具），站不住报具体原因。
	req.PresetTools = cloudAgentOrderDeclaredTools(declared)
	compiled, err := validateCloudAgentDeclaredTools(req)
	if err != nil {
		return BadAuthRequest("配方「" + name + "」（技能 " + source + "）无法生效：" + err.Error())
	}
	// 契约四：声明与预读工具必须真的能编译出来（受各工具既有门控约束，如 skill 工具
	// 需要挂载技能、只读轮不暴露写工具）。缺了就报具体名字，绝不静默下发残缺工具集。
	unavailable := cloudAgentUnavailablePresetTools(compiled, declared, cloudAgentPresetPrewarmTools(commands, hasNodeTypes))
	if len(unavailable) > 0 {
		return BadAuthRequest("配方「" + name + "」（技能 " + source + "）声明的工具在本轮编译不出来：" + strings.Join(unavailable, "、") + "。常见原因：未绑定画布、未挂载技能、模型不支持看图或内部只读配置禁用写工具")
	}
	// 预读并进本轮程序：配方声明的每条命令按原文顺序追加，语义重复的跳过
	// （创建方已经声明过同一份正文就不读第二遍）。
	if !firstRun {
		commands, hasNodeTypes = nil, false
	}
	appended := 0
	for _, command := range commands {
		merged, mergeErr := cloudAgentPrewarmProgramAppendCommand(string(req.Prewarm), command)
		if mergeErr != nil {
			return BadAuthRequest("配方「" + name + "」（技能 " + source + "）的预读程序无法合并：" + mergeErr.Error())
		}
		if merged != string(req.Prewarm) {
			appended++
		}
		req.Prewarm = CloudAgentPrewarmProgram(merged)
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

// cloudAgentMainSessionSource 是一份命中的主会话配方及其来源技能。
func cloudAgentPresetNameList(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, "、")
	}
	return strings.Join(names[:limit], "、") + " 等 " + strconv.Itoa(len(names)) + " 个"
}

// cloudAgentToolGateReason 说明一个声明工具为什么在本轮编译不出来。它只用于
// PresetNote 的披露文案；真正的门控判据是 4AI 的 compileCloudAgentTools，这里按
// "平台全集有 / 本轮编译没有" 复述，并按少数几种会话形态给出可操作的原因。
// 4AI 没有 shortplay 的 agenttool.Of Policy 表，禁止为文案造第二张门控注册表。

func cloudAgentUnavailablePresetTools(compiled map[string]bool, declared, prewarm []string) []string {
	var unavailable []string
	for _, tool := range declared {
		if !compiled[tool] && !cloudAgentPresetContains(unavailable, tool) {
			unavailable = append(unavailable, tool)
		}
	}
	for _, tool := range prewarm {
		if !compiled[tool] && !cloudAgentPresetContains(unavailable, tool) {
			unavailable = append(unavailable, tool)
		}
	}
	return unavailable
}
