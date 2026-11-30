# 4AI Agent 上下文分层设计

基准：`AetherNo2332/open-ai-canvas4AI` 远端 main `141afab23ac984a149087025eb0960b9070c55a1`。这是已确认设计的落地规格，尚未实施。

## 目标结构

1. 平台与业务策略：进入 Pi `preamble`，包括明确配置的运维 Harness 指令；使用 4AI customPrompt，不恢复 Pi 默认 coding 身份。
2. 能力目录：技能索引由 Pi 原生 `<skills>` 生成；工具协议放在独立 `tools`；不把技能索引复制到 preamble。`<cwd>` 是 Pi 的运行元数据段，不是额外策略层。
3. 用户指令：账户四项共享偏好、当前画布面板的 Agents.md；以独立 user 消息投影，不再拼进 system。
4. 任务与事实：历史、当前用户消息、画布目录、业务记忆、执行上下文、工具回执与运行状态；以有来源的消息投影。执行快照是模型可读事实，真实权限仍由 Go 执行边界决定。

Pi 的历史树、压缩与检查点是上下文生命周期机制，不是额外的指令层。

## System 与 Pi 原生 Harness

4AI 自己的服务端策略编译结果和明确配置的运维 Harness 文件共同进入 system `preamble`。使用 `DefaultResourceLoader` 的 `systemPrompt`/customPrompt 替换默认 coding assistant 内容，但 Pi 后续仍独立构造 `<skills>` 和 `<cwd>`；不能把技能索引复制到 preamble，也不能误以为 customPrompt 会禁用 Pi 的 skills sections。当前用户偏好和画布规则不属于 Harness 文件，不跟随 worker 磁盘重载。

## 来源与生命周期矩阵

| 来源 | 权威所有者 | 每步构造 | 持久化规则 |
| --- | --- | --- | --- |
| `agent_user_instructions` | Go 冻结的账户偏好与画布 Workspace snapshot | 是；有内容才产生一条合并消息 | 仅保存在 Run snapshot，不进 Pi entries、跨 Run TextHistory 或压缩摘要 |
| `execution_snapshot` | 当前 Go Run 请求、policy/capability snapshot 与有效输出上限 | 是；按服务端状态完整重建 | 不信任 Worker 正文；不进 Pi entries、跨 Run TextHistory 或压缩摘要 |
| `canvas_catalog`、`drama_episode` | typed `cloudAgentRunContextSnapshot` 中冻结的业务输入；短剧目标来自 Run request | 是；从 Go 持久 Run snapshot 重建 | 不复制到 Pi entries、跨 Run TextHistory 或压缩摘要；只在当前 Run 投影 |
| `agent_memory_doc` | 当前 Run 冻结的 memory snapshot，并纳入 typed Run-context snapshot | 是；从 Go snapshot 重建 | 不复制到 Pi entries、跨 Run TextHistory 或压缩摘要；正文仍是参考事实，不是权限 |
| `plan_state`、`runtime`、调用限制/错误提醒 | Go 当前 Run 执行状态 | 是；投影当前状态，替代过期状态消息 | 不作为用户指令或摘要权威；运行记录保留在 Go events/state |
| 无保留来源标记的 user/assistant/tool 往返、真实 `user_interjection` | 用户与 Pi 对话树 | 由 transcript 恢复 | 按既有 session/checkpoint/工具配对合同持久化；普通用户正文不得被来源过滤器改写 |
| `continuation`、`checkpoint`、工具回执 | Go 已记录的跨轮 handoff、压缩 frame、真实执行回执 | 按现有语义参与需要它们的请求；不把它们误判为当前用户指令 | continuation 是新 Run 的历史事实，checkpoint 是压缩结构，回执用于证明已发生操作；不得凭空重发写工具 |

未登记来源不可按标签前缀猜测生命周期。增加新 source 必须同时给出权威所有者、是否每步重建、是否允许进 Pi 持久 entries/TextHistory/checkpoint 及专用测试。

## 已确认决定

- 删除旧账户自由文本系统提示词的产品功能、CRUD 接口及专用代码。
- 保留账户共享偏好：language、tone、verbosity、format。
- 保留当前画布面板规则的编辑 API 和存储合同；不把 Workspace 理解成磁盘 workspace.md。
- 用户指令中发生冲突时：当前任务明确要求优先于当前画布规则，当前画布规则优先于账户默认偏好；这些内容不能扩大平台权限、预算和审批授权。
- Skill 正文依旧通过受限 read 按需进入模型消息；入口全文提前传给 Worker 用于 Pi 发现是现有实现，不在本次改造中优化这段传输。
- 不引入专用技能激活工具，不升级 Pi SDK，不重做工具注册和付费任务执行。

## 生命周期合同

- 每个新 Run 从已校验业务范围冻结账户偏好与当前画布规则；同一 Run 恢复不得重读当前设置。执行快照由 Go 从该 Run 的权威运行态生成；模型只能读取，不能借消息内容改变权限、预算、审批或执行状态。
- Go Run state 持有 typed `cloudAgentRunContextSnapshot`：用户指令快照，以及 `canvas_catalog`、`drama_episode`、`agent_memory_doc` 等不可变当前 Run 事实的来源和正文。压缩改变 canonical 时仍可从这里重建；可变 `plan_state`、`runtime` 与 `execution_snapshot` 每步按最新 Go 状态再生成。
- 用户指令由独立的结构化快照保存，不依赖普通聊天记录和语义摘要保存。执行快照与画布目录、记忆文档、计划状态、短剧目标等 Go 所有的当前 Run 事实也有类型明确、可审计的来源标记。
- Go 维护来源生命周期表，明确区分持久对话、临时协议消息和每次模型视图重新投影的 Run 上下文。`agent_user_instructions`、`execution_snapshot` 及经核实为 Run 当前快照的业务事实不得混进跨 Run transcript；用户插话仍是用户对话。
- 每次模型请求最多投影一条有效用户指令消息；空指令不产生空消息。其他 Run 事实按其来源各有一条当前快照。
- 规范消息顺序：Pi system；Run 用户指令；已保存对话；当前 Run 业务事实；当前任务；assistant/tool 往返。具体事实顺序固定并由 Go、Node 共用投影规范。
- 用户指令中的文本使用 JSON 编码作为数据载荷，外层由平台说明来源、范围与覆盖关系。不能通过扫描正文标题或文本相等判断消息身份。保留来源标签属于内部投影元数据；Node 使用可经对象浅拷贝传播、不会被 JSON 序列化的 `Symbol`，来源转 canonical 时仍显式标注。
- Pi 的 context hook 为 provider 视图投影，不 append 到 transcript。Go 在 fingerprint、preflight 读数和正式模型步之前，从 Run 冻结快照权威重建所有保留来源的消息；缺失时补齐、重复时规整，带保留来源但内容不匹配时拒绝。原始用户正文和回执不按内容删除或去重。Pi section DTO 是经服务端合同检查的计量证据，不能单独覆盖 Go 的准入估算或 Run 权威快照。
- `fromCanonical`、新 Run seed、续聊、插话、恢复及压缩历史都排除临时投影来源。原始 Pi transcript、压缩材料、provider 视图三者分开；工具调用和结果的配对保持完整。
- Pi SDK 在 `prepareNextTurnWithContext` 中先根据持久 transcript 判断自动压缩，晚于 runner 的首步 preflight 且不包含 context hook 投影。首步与后续 preflight 必须使用同一 Node 投影器；Go 根据实际投影的指令、事实、技能索引和工具目录做权威准入。Go preflight 将完整投影纳入阈值判断；若其达到该模型/运行预算的压缩线，返回 `decision=compact`，阻止 provider 调用并让 Worker 经既有 Go 压缩合同压缩后重试。
- 压缩完成后从冻结快照重新投影当前 Run 上下文；Go 的 turn count、retention、legacy history、Pi-native tail 和 fallback checkpoint 都排除这些来源。摘要不是指令权威。压缩模型仍使用专用 summarizer system，不套用业务 system。
- 技能索引成本进入准入与独立 `<skills>` system segment 读数；技能正文在受限 read 回执后按普通消息计入上下文，read 次数按整个 Run 约束，不因压缩清零。若 UI 暂不展示正文单独小计，明确归在消息桶中，不宣称已单独计量。
- Go 的准入计量、Node 的 preflight 与实际 provider 请求覆盖同一份 Run 上下文。不重复计费或绕过工具调用配对。`PiModelStepRequest` 的 SDK system sections 使用有类型的 slice DTO，并与实际 `systemPrompt` 做一致性校验；不新增导出的无类型 map。

## 升级与数据

- 使用版本化上下文和 worker 协议，拒绝不匹配的 backend/worker；本次不新增长期双管线。明确盘点目前接受的所有旧 compiler/context 版本，不能只修改当前常量而意外留下一条兼容路径。
- 升级前排空在途 Run。对存量旧上下文的在途或排队 Run，安全转为终态并释放/退还未消费预留；队列自动续跑不得把不可恢复的“需新建会话”409 当瞬时错误退避重试。历史会话保留查看，旧合同会话明确提示新建会话，不能自动重写旧 system 或假装无缝续聊。
- 本次不 DROP 历史 agent_profiles 表、不删除其行、不改已应用的数据库 migration；为历史迁移保留最小 legacy schema 类型。删除功能不等于抹掉历史资料。
- 回滚必须成套回滚 backend/worker；新合同 Run 不交给旧 Worker 恢复。原业务画布数据不迁移。

## 验收

- 可观察到 preamble 不包含账户偏好/画布规则，skills 只出现一次且在 `<skills>`，tools 与允许集合一致。
- 首步、两轮续聊、同 Run 崩溃恢复、压缩后、插话后均有且仅有一份当前冻结指令。
- 改偏好/规则后新 Run 使用新版本；已开始 Run 仍使用原版本；切换画布/用户不会串入规则。
- 旧设置精确端点消失，但共享偏好、记忆和 Workspace 端点正常。
- UI、OpenAPI、上下文计量和开发文档与实际行为一致。
