package app

import (
	"encoding/json"
	"fmt"
	"strings"
)

// 预执行（prewarm）：run 首条模型请求发出前，由服务端按创建方（人类前端或父会话
// conversation_create）声明的内容先跑一遍。
//
// 形态（21 号 §4.2）：`prewarm` 是**一段 canvas 程序**，不是预读清单。
// 语义是「创建这个会话时，它需要先知道什么」；载荷是多行只读命令。
// 执行期只有程序一种形态：一次编译、一次执行、一条回执（回执 steps 逐条带结果）。
// 程序本身的编译 / 只读校验 / 合并在 cloud_agent_prewarm_program.go。
//
// 程序之外还有一类**内部工具预执行项**：平台补位的聚焦节点正文
// （canvas_get_state）与配方声明的 nodeTypes 能力卡（canvas_list_node_types）。
// 它们不是 shell 命令、程序表达不了，所以继续以「一次内部工具调用」的形态存在，
// 与程序合并执行、但记录形态各自一条（见 cloudAgentCanonicalPrewarmRecords）。
//
// **结果不是"后端专属数据帧"，而是会话里的一段普通消息记录**：一条 assistant 的
// 工具调用 + 每个调用一条 toolResult，与模型自己在运行中发出的只读调用在产品语义上
// 完全相同（同一个工具、同一份结果、同样的配对关系）。因此：
//   - 它走的是普通消息通路（建 run 时进 canonical 最前、之后与其它消息一样进上下文、
//     参与压缩与缓存前缀），不存在"预执行帧"这种独立身份，也没有专属的过滤/保留规则；
//   - 只在**一个 conversation 的首条**生效——它省的是首轮那次侦察往返。续轮用上一轮
//     的历史开工，记录已经在里面，不会重跑、也不会再注入一遍；
//   - Skill 正文不在业务预热中读取，始终由 Worker 原生 read 读取本轮授权快照；
//   - 首轮程序执行不通过即拒绝建 run：错误回执里点明第几步、
//     命令原文与原因，父会话照着改完用同一 name 重试即可；服务端派生的内部项
//     （聚焦节点精读、nodeTypes 能力卡）创建方改不动，失败只降级成 isError 条目。
//
// 动机（2026-09-30 三会话请求日志）：子会话首轮 LLM 调用几乎全是侦察 ——
// canvas_get_state / skill_read_file / canvas_list_node_types 各花掉一次完整模型往返
// （每次约 1.7-2.6 万 input tokens 加数秒延迟）。这些读取参数是创建方在创建时就知道的，
// 属于确定性前缀，不需要模型自己再花一轮调用去发现。
//
// 安全与上下文边界：
//   - 程序里只允许只读命令（pwd / ls / cat / grep / wc / head / tail / find / log / help）；
//     写命令与有副作用的命令（preset save / preset delete）一律拒绝，指名行号与命令名。
//     预执行发生在 run 创建路径上，先于任何审批与计费，必须零副作用。
//   - 内部工具预执行项只允许只读工具（canvas_get_state / canvas_list_node_types）；
//     写工具与有副作用/计费的工具（run、director_preview、remember_lesson、
//     image_annotation_render 等）一律拒绝。
//   - 可缓存只读工具的结果按版本键（画布 revision / 技能版本）播种进运行期的
//     ToolReadResults：模型运行中用同一参数重复读取时，既有缓存语义照常生效，
//     不会绕过只读循环预算。
const (
	// 全部预执行结果注入上下文的总字节预算。超出后剩余项跳过并记录原因，
	// 由模型在运行中按需读取。宽上限：实测单技能入口 ~11KB、单章节正文可达 ~48KB，
	// 显式预读多节点时原 64KB 会过早截断；放宽到 256KB 留足余量。预算仍是上限，
	// 不引入 per-node maxChars 之类的额外截断逻辑（按用户要求保持简单）。
	cloudAgentPrewarmResultBudgetSize = 256 << 10
)

// CloudAgentPrewarmTool 是**配方 wire 与内部预执行项**的公共形态。
//
// 它不再是会话请求里 `prewarm` 字段的载荷（那一项现在是一段程序，见
// CloudAgentPrewarmProgram）。它现在的两个用途：
//   - 配方 wire：`presets.json` 的 `prewarm` 仍是条目数组（每条一条 canvas 命令），
//     展开期合并成程序，已发配方零改动；
//   - 内部预执行项：程序表达不了的只读调用（聚焦节点正文、nodeTypes 能力卡），
//     各自记一条工具调用。
//
// Arguments 在解码时统一归一化为规范 JSON 对象串：模型经 conversation_create 传对象，
// 服务端/前端也可传规范字符串，两种形态进入指纹（cloudAgentFingerprint）前必然一致。
type CloudAgentPrewarmTool struct {
	Tool      string `json:"tool"`
	Arguments string `json:"arguments"`
}

func (t *CloudAgentPrewarmTool) UnmarshalJSON(data []byte) error {
	var raw struct {
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	t.Tool = strings.TrimSpace(raw.Tool)
	arguments := strings.TrimSpace(string(raw.Arguments))
	if arguments == "" || arguments == "null" {
		t.Arguments = "{}"
		return nil
	}
	// 模型传对象；服务端/前端兼容规范 JSON 字符串形态。
	var object map[string]any
	if err := json.Unmarshal(raw.Arguments, &object); err != nil {
		var text string
		if stringErr := json.Unmarshal(raw.Arguments, &text); stringErr != nil {
			return fmt.Errorf("预执行参数 arguments 必须是 JSON 对象")
		}
		object = map[string]any{}
		if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &object); err != nil {
			return fmt.Errorf("预执行参数 arguments 必须是 JSON 对象")
		}
	}
	canonical, err := marshalJSONNoHTMLEscape(object)
	if err != nil {
		return err
	}
	t.Arguments = string(canonical)
	return nil
}

// cloudAgentPrewarmAllowed 是预执行工具白名单：与 cloudAgentReadToolReadOnly 同集。
// 云端 Agent 的只读边界只有这一个，预执行不另设第二套口径。
func cloudAgentPrewarmAllowed(name string) bool {
	return cloudAgentReadToolReadOnly(name)
}

// CloudAgentSkillMountChange 是一次显式的挂载变更声明：added 是本轮新增、removed 是本轮
// 移除。集合语义（顺序无关）。服务端不按它决定读什么——读什么由服务端按上一轮落库的
// SkillIDs 自己算出的增量决定；声明只表达"创建方认为这一轮发生了什么"。
//
// 它取代了"每轮都带一份 prewarm 清单"的做法：清单每轮重传等于让同一份 SKILL.md 每轮
// 读一遍、注入一遍（同一份正文付三次钱：执行、注入、再被裁剪后重读）。挂载变更是稀疏
// 事件，就该用稀疏的表达。
type CloudAgentSkillMountChange struct {
	Added   []string `json:"added"`
	Removed []string `json:"removed"`
}

// cloudAgentSkillMountDiff 算两轮挂载增量，顺序沿用 next / previous 的出现顺序，
// 让日志与事件展示稳定。
func cloudAgentSkillMountDiff(previous, next []string) (added, removed []string) {
	before := make(map[string]bool, len(previous))
	for _, id := range previous {
		before[id] = true
	}
	after := make(map[string]bool, len(next))
	for _, id := range next {
		after[id] = true
	}
	for _, id := range next {
		if !before[id] {
			added = append(added, id)
		}
	}
	for _, id := range previous {
		if !after[id] {
			removed = append(removed, id)
		}
	}
	return added, removed
}

// cloudAgentStringSetContains 判断 want 的每一项都在 have 里（子集判据，不看顺序）。
// 空 want 恒成立：没声明新增就不会补读。
func cloudAgentStringSetContains(have, want []string) bool {
	set := make(map[string]bool, len(have))
	for _, id := range have {
		set[id] = true
	}
	for _, id := range want {
		if !set[id] {
			return false
		}
	}
	return true
}

// validateCloudAgentPrewarm 校验并就地归一化预执行程序。
//
// 载荷现在是一段 canvas 程序（不是条目数组）。校验两件事：
//   - 程序是只读的（编译层 write op 为空 + 不在副作用名单里），见
//     validateCloudAgentPrewarmProgram；
//   - 体积与步数在上限内。
//
// 工具成员资格（程序用的画布命令面 `canvas` 要在本轮工具集内）不在这里判：
// 配方尚未冻结时（TaskProfile 已传但 PresetTools 还空）会用纯基础集误判，
// 由 CreateCloudAgentRun 在配方冻结之后按最终工具集裁决（会话形态差异走
// 「跳过 + 写进 PresetNote」，不是硬拒）。
func validateCloudAgentPrewarm(req *CloudAgentRequest) error {
	if req == nil {
		return nil
	}
	program := strings.TrimSpace(string(req.Prewarm))
	if program == "" {
		req.Prewarm = ""
		return nil
	}
	if err := validateCloudAgentPrewarmProgram(program); err != nil {
		return err
	}
	req.Prewarm = CloudAgentPrewarmProgram(program)
	return nil
}

// cloudAgentPrewarmToolCovered 判断内部预执行项里是否已有某个工具（不比较参数）：配方补条目时用
// 它避免重复读同一类东西（能力卡读一次就够，读两次是纯浪费）。
func cloudAgentPrewarmToolCovered(items []CloudAgentPrewarmTool, tool string) bool {
	for _, item := range items {
		if item.Tool == tool {
			return true
		}
	}
	return false
}

// cloudAgentPrewarmHasItem 判断清单里是否已有完全相同的条目（工具名 + 规范化参数）。
// 配方条目与创建方显式清单撞车时 validateCloudAgentPrewarm 的重复项校验会直接报错，
// 所以并入前先去重。
func cloudAgentPrewarmHasItem(prewarm []CloudAgentPrewarmTool, item CloudAgentPrewarmTool) bool {
	for _, existing := range prewarm {
		if existing.Tool == item.Tool && existing.Arguments == item.Arguments {
			return true
		}
	}
	return false
}

// cloudAgentPrewarmExecute 在 run 创建路径上执行预执行项。
//
// 两类项的成功/失败口径刻意不同，判据是「创建方能不能照着改」：
//   - program 是首轮创建方带来的（父会话、配方作者或前端按挂载技能生成），失败原因
//     它改得动 → strict（首轮）时直接返回 error，让整次建 run（即整次
//     conversation_create）失败，不落半个会话；
//   - items 是服务端自己派生的（聚焦节点精读、nodeTypes 能力卡），创建方改不动 →
//     失败只降级成 isError 条目，绝不因为一条派生项把创建变成随机失败。
//
// 返回注入项、播种用只读缓存（仅可缓存工具有值），
// 以及预读里那次画布读取的账本（预读含 canvas_get_state 时非 nil）——账本是写入
// 新鲜度判据的权威来源，不播种它会让「预读正文、不必再调工具读画布」这个收益失效。
func (s *Service) cloudAgentPrewarmExecute(userID string, req CloudAgentRequest, program string, items []CloudAgentPrewarmTool, strict bool, skills []cloudAgentSkill) ([]map[string]any, map[string]cloudAgentCachedToolResult, *cloudAgentCanvasReadLedger, error) {
	if strings.TrimSpace(program) == "" && len(items) == 0 {
		return nil, nil, nil, nil
	}
	// 临时运行态只服务只读工具：canvas 工具读 Request.CanvasID，skill 工具读
	// Skills 与版本缓存键。它不落库；可缓存的工具结果随返回值播种进正式运行期。
	temp := &cloudAgentRuntime{RuntimeRunID: "prewarm", SkillRuntimeMode: cloudAgentSkillRuntimeNative, Request: req, Skills: skills, Decisions: map[string]string{}}
	results := make([]map[string]any, 0, len(items)+1)
	total := 0
	var attempted *cloudAgentRuntime
	// 调用 ID 必须与会话记录一一对应：程序是第 1 条，内部项依次排在它之后。
	execute := func(item CloudAgentPrewarmTool) (map[string]any, any, []cloudAgentCanvasOpOutcome, error) {
		entry := map[string]any{"tool": item.Tool}
		// Account only results actually admitted into model history. A skipped
		// oversized or failed read must not grant write authority or seed cache.
		raw, cloneErr := json.Marshal(temp)
		if cloneErr != nil {
			return entry, nil, nil, cloneErr
		}
		attempted = &cloudAgentRuntime{}
		if cloneErr := json.Unmarshal(raw, attempted); cloneErr != nil {
			return entry, nil, nil, cloneErr
		}
		var arguments any
		if err := json.Unmarshal([]byte(item.Arguments), &arguments); err == nil {
			entry["arguments"] = arguments
		}
		call := cloudAgentCall{ID: fmt.Sprintf("prewarm-%d", len(results)+1)}
		call.Function.Name = item.Tool
		call.Function.Arguments = item.Arguments
		if item.Tool == cloudAgentCanvasToolName {
			// 画布程序走同一条执行路径，但保留逐步结果：严格判据要用未脱敏的原始错误。
			compiled, compileErr := cloudAgentCanvasCompile(call)
			if compileErr != nil {
				return entry, nil, nil, compileErr
			}
			// 与只读通道同一条判据：程序在合并后已校验过只读，这里再兜一次，
			// 防止后续新增的合并路径绕过校验把写命令带进来。
			if writes := cloudAgentCanvasWriteOps(compiled.Ops); len(writes) > 0 {
				return entry, nil, nil, canvasShellError("invalid_value", fmt.Sprintf(
					"%s 是写命令，不能走预执行通道；预执行必须零副作用", writes[0].Step.Name))
			}
			result, outcomes, runErr := cloudAgentCanvasCommandRunCompiledOutcomes(s.repo, userID, strings.TrimSpace(req.CanvasID), attempted, call, compiled, RuntimePolicySetting{}, nil, s)
			return entry, result, outcomes, runErr
		}
		result, err := cloudAgentReadToolCached(s.repo, userID, attempted, call, s)
		return entry, result, nil, err
	}
	if strings.TrimSpace(program) != "" {
		item, itemErr := cloudAgentPrewarmProgramItem(program)
		if itemErr != nil {
			return nil, nil, nil, itemErr
		}
		entry, result, outcomes, execErr := execute(item)
		// 判据在「写结果」之前：程序失败时不能留下一条看起来正常的记录，
		// 严格模式下直接让整次创建失败（此时 CreateTask 还没调用，不会有半个 run）。
		if strict {
			if failure := cloudAgentPrewarmProgramFailure(program, outcomes, execErr); failure != nil {
				return nil, nil, nil, failure
			}
		}
		if execErr != nil {
			entry["error"] = cloudAgentSafeToolError(execErr)
			results = append(results, entry)
		} else if encoded, marshalErr := marshalJSONNoHTMLEscape(result); marshalErr != nil {
			if strict {
				return nil, nil, nil, cloudAgentPrewarmProgramSerializationFailure()
			}
			entry["error"] = "预执行结果无法序列化，请在运行中按需读取"
			results = append(results, entry)
		} else if total+len(encoded) > cloudAgentPrewarmResultBudgetSize {
			// 预算溢出只对程序算失败：创建方缩小读取范围就能重试；内部项溢出只是跳过。
			if strict {
				return nil, nil, nil, cloudAgentPrewarmProgramBudgetFailure()
			}
			entry["error"] = "预执行结果超出总字节预算，已跳过；请在运行中按需读取"
			results = append(results, entry)
		} else {
			total += len(encoded)
			temp = attempted
			entry["result"] = json.RawMessage(encoded)
			results = append(results, entry)
		}
	}
	for _, item := range items {
		entry, result, _, err := execute(item)
		if err != nil {
			entry["error"] = cloudAgentSafeToolError(err)
			results = append(results, entry)
			continue
		}
		encoded, marshalErr := marshalJSONNoHTMLEscape(result)
		if marshalErr != nil {
			entry["error"] = "预执行结果无法序列化，请在运行中按需读取"
			results = append(results, entry)
			continue
		}
		if total+len(encoded) > cloudAgentPrewarmResultBudgetSize {
			entry["error"] = "预执行结果超出总字节预算，已跳过；请在运行中按需读取"
			results = append(results, entry)
			continue
		}
		total += len(encoded)
		temp = attempted
		entry["result"] = json.RawMessage(encoded)
		results = append(results, entry)
	}
	return results, temp.ToolReadResults, temp.CanvasRead, nil
}

// cloudAgentPrewarmAutoAppendFocusNodes 在建 run 路径上为聚焦节点自动追加一次
// canvas_get_state 精读：创建方（父会话或前端）在创建时就知道这个会话要处理哪些节点，
// 而画布目录只有目录不含正文（cloudAgentCanvasSummary 的 read 字段明示），会话首轮
// 必然再花一次完整往返去读画布。
//
// 参数形态刻意只写 focusNodeIds 不写 depth：depth 省略时服务端按 1 处理，与模型
// 自然调用的形态逐字节一致，运行期同参缓存键才能命中（见 cloudAgentReadCacheKey
// 对 canvas_get_state 默认值的归一化）。这次读取同时会在服务端建起读账本，
// canvas_apply_ops 后来的写入据此对账，会话不必再为取版本单独读一次。
//
// 它不是 shell 命令、程序表达不了，所以仍然是**内部工具预执行项**，不并进程序
// （21 号 §4.2.3 第 8 条）。但记录形态与程序一致：各自一条工具调用 + 一条 toolResult。
//
// 去重判据随程序形态重写：今天判「显式清单里有没有带 nodeIds/focusNodeIds 的
// canvas_get_state」，现在判「程序里是否已经整份读过这些节点的正文」
// （`cat ./<节点>/<字段>`）——否则同一份正文会被读两遍。程序里已读过的节点不再
// 进这次的 focusNodeIds，只补没读过的。
// 返回 true 表示已追加。前端发起会话若不传 focusNodeIds 即不触发（由前端显式预读替代）。
func cloudAgentPrewarmAutoAppendFocusNodes(req *CloudAgentRequest) bool {
	if req == nil || len(req.FocusNodeIDs) == 0 {
		return false
	}
	uncovered := cloudAgentPrewarmUncoveredFocusNodes(string(req.Prewarm), req.FocusNodeIDs)
	if len(uncovered) == 0 {
		return false
	}
	arguments, err := marshalJSONNoHTMLEscape(map[string]any{"focusNodeIds": uncovered})
	if err != nil {
		return false
	}
	req.PrewarmItems = append(req.PrewarmItems, CloudAgentPrewarmTool{Tool: "canvas_get_state", Arguments: string(arguments)})
	return true
}

// cloudAgentPrewarmUncoveredFocusNodes 返回程序里还没整份读过正文的聚焦节点。
// 全部读过时返回空切片（调用方据此不补 canvas_get_state）。
func cloudAgentPrewarmUncoveredFocusNodes(program string, focusNodeIDs []string) []string {
	uncovered := make([]string, 0, len(focusNodeIDs))
	for _, id := range focusNodeIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if cloudAgentPrewarmProgramReadsNode(program, id) {
			continue
		}
		uncovered = append(uncovered, id)
	}
	return uncovered
}

// cloudAgentPrewarmFocusNote 生成聚焦节点预读结果的数据性说明。
//
// 只在**确实补位成功**时调用：没补位的那一类（本轮没有 canvas_get_state）由
// PresetNote 说明跳过原因，不能再产出「已读入上文」——那会让模型以为正文就在上下文里。
func cloudAgentPrewarmFocusNote(focusNodeIDs []string) string {
	if len(focusNodeIDs) == 0 {
		return ""
	}
	return "聚焦节点（" + strings.Join(focusNodeIDs, "、") + "）的正文与关联子图已预读在上文，改这些节点时无需再读一次（画布写入的服务端对账已基于这次读取生效）。"
}

// cloudAgentPrewarmBeforeFingerprint 是 prewarm 在 4AI run 创建链上的前置步骤，
// 剪在指纹计算之前（Prewarm 字段随 CloudAgentRequest 进指纹，清空必须先发生）。
//
// 本地原挂 cloud_agent.go:598/623/627/633/941/1081/1084；4AI 基座 run 创建链已拆成
// createCloudAgentRunScoped → check → inherit → freeze → buildPrompt → admit，这里
// 按同一语义剪入：续轮清空（含复制继承来路）、首轮拒绝挂载变更、程序只读校验与
// 聚焦业务数据补位。Skill 挂载变更在继承父轮后校验，不产生 canvas SkillFS。
func (s *Service) cloudAgentPrewarmBeforeFingerprint(draft *cloudAgentRunDraft) error {
	req := &draft.req
	// 续轮两端都不该再传 prewarm：父轮续聊与 conversation_send 整份复制目标会话冻结
	// 的请求（含 Prewarm）都会走到这里，两条来路都必须清空。
	if draft.parentID != "" {
		req.Prewarm = ""
		req.PrewarmItems = nil
	} else if req.SkillMountChange != nil {
		// 首轮没有可比较的上一轮挂载，事件既无法校验也无法执行。
		return BadAuthRequest("skillMountChange 只能用于续轮：首轮请用 skillIds 选择技能，由原生 read 按需读取")
	}
	// 判据要在自动补位之前取：显式声明了却跑不了是失败，服务端自动补位跑不了只跳过。
	draft.prewarmDeclared = strings.TrimSpace(string(req.Prewarm)) != ""
	if err := validateCloudAgentPrewarm(req); err != nil {
		return err
	}
	if draft.parentID == "" {
		// 聚焦节点是子会话特有目标，先于通用技能入口抢槽；两者都不阻断建 run。
		cloudAgentPrewarmAutoAppendFocusNodes(req)
		// Skill bodies remain on the Worker-native read channel. Do not turn a
		// mounted Skill into a server-side canvas filesystem read.
		// 配方展开与技能补位都往程序里追加命令，合并后再跑一次只读校验。
		if err := validateCloudAgentPrewarmProgram(string(req.Prewarm)); err != nil {
			return err
		}
	}
	return nil
}

// cloudAgentPrewarmAdmit 在能力目录编译之后校验预执行成员资格：程序用的画布命令面
// 与内部项用的只读工具都必须在本轮最终工具集内。判据是「谁写的程序」——显式声明
// 的失败，服务端自动补位的跳过并记 PresetNote。
func (s *Service) cloudAgentPrewarmAdmit(draft *cloudAgentRunDraft) error {
	req := &draft.req
	compiled := cloudAgentToolNameSet(*req)
	if strings.TrimSpace(string(req.Prewarm)) != "" && !compiled[cloudAgentCanvasToolName] {
		if draft.prewarmDeclared {
			return cloudAgentFieldError("prewarm", "invalid_value",
				"prewarm 声明了要读画布，但本轮没有画布命令面（未绑定画布、也没有可读技能），这条程序无法执行。请去掉 prewarm，或先绑定画布 / 给会话挂载技能。")
		}
		req.Prewarm = ""
		req.PresetNote = cloudAgentPresetAppendNote(req.PresetNote, "本轮没有画布命令面（未绑定画布也没有可读技能），预执行程序已跳过")
	}
	for _, item := range req.PrewarmItems {
		if !cloudAgentPrewarmAllowed(item.Tool) {
			return BadAuthRequest("预执行仅支持只读工具，" + item.Tool + " 不在允许清单内")
		}
		if !compiled[item.Tool] {
			return BadAuthRequest("预执行工具不在本轮工具集内：" + item.Tool + "；请在配方 tools 里声明它，或改用基础工具集内的只读工具")
		}
	}
	return nil
}
