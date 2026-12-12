# Agent / Cloud Agent 拆包细分审计与能力分包设计（2026-12-07 侦察）

> **现状校正（2026-12-11）**：本文是 2026-12-07 的侦察与设计审计，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中「app 624 个生产文件 / 14.4 万行」「仍在 app」「`app/service.go:254-291`」等坐标；`internal/app` 已于 step 18 删除（`app_shrink_baseline.json` = `target: 0`），Agent 运行时在 `backend/internal/agent/**`（根 `doc.go`+`ports.go`，45 个直接子包）。
> 已过时：工具合同制品测试路径 `cloud_agent_tool_schema_artifact_test.go`，现为 `backend/cmd/server/bootstrap/legacy_cloud_agent_tool_schema_artifact_test.go`。
> 已过时：画布写入口写作 `UpsertCanvasProject`；该符号不存在，实际是 `Repository.UpsertCanvasDocument`（`repository/repository_assets_canvases.go:130`）/ `Repository.DeleteCanvasProject`（`:203`），投影 `projectCanvasWrite`（`repository/canvas_command_projection.go`）。
> 仍有效：§12 终态裁决的目录三分（业务域 / 能力域 / `internal/agent`）与 §9.4 O3 依赖方向守卫设计；F1 平台全集已被 12-09 裁决取代（见文内更新）。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 性质：设计审计 + 规划草案。**不改生产代码、不派发施工**。
> 触发：用户怀疑最近两三天的拆 app 文档只提了 agent/cloudagent 拆包，缺乏细分审计与规划。
> 证据口径：7 路只读侦察；codegraph 全量重建 5095 文件 / 87306 节点 / 310214 边；git HEAD `319d401dc`（工作区干净）。
> 状态更新（2026-12-07 晚）：§9 记录了用户对 §6 的当面裁决与两路补充核查，含对"只有 canvas 在用"的纠正。
> **终态裁决（2026-12-07 23:35）见 §12**：域级差异保持"平台全集选集（编译期配方）"、Go/Pi 边界维持反推现状、app 组合根彻底退役清零、目录按业务/能力/agent 三分。**§9 D1（取消平台级 tool）已被本次裁决收敛，以 §12 为准。**（历史口径，见下方 12-09 更新）
> **裁决更新（2026-12-09，取代 F1）**：用户翻转上述 F1——**平台全集后续不存在，只存在域级全集；域下具体事务从所属域全集选级；允许域包自带 schema 变体**。F1 中"平台全集选集 + 禁止域包 schema 变体"的口径不再有效，仅作历史保留。详细裁决与影响面见 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md)；F2–F5 不受影响。
> **工程问题收口（2026-12-07 晚三）**：§9.4 O3 依赖方向守卫已落定可执行设计（能力包禁 import 业务域/app/repository，46 处存量走独立基线）；O5 回滚策略按用户裁决关闭（巨变级重构不做回滚）。§12.5 澄清：通用事件总线定位为**基础能力层 / 统一通道**（统一传输/游标/订阅/scope/去重/心跳，不吞业务语义）；当前未建、未授权施工（R15 进度暂停，非永久否决）。
> 上游文档：[app 拆解波次台账](app-dismantling-waves-2026-12-07.md)、[app 拆空规划](app-composition-root-cutover-plan.md)、[拆除与抽包顺序](app-teardown-vs-extraction-ordering.md)、[S6 Agent runtime](foundational-capability-construction-2026-12-06/06-agent-runtime.md)、[F6 前置总纲](foundational-capability-prerequisites.md)。

## 0. 结论（先行）

| # | 结论 | 对用户原判断的修正 |
| --- | --- | --- |
| 1 | 拆 app 文档已有 B5/W6/W7 波次、S6 Agent runtime 合同、F6 前置条件，不是"只提一句" | 原判断**部分不成立** |
| 2 | 但 agent/cloudagent 专属的逐文件审计、子包职责/依赖图、迁移切片、B5 验收与回滚确实缺失 | 原判断**核心成立** |
| 3 | Go/Pi 边界由文档/代码反推得出 | 已由 §12 F2 确认为终态 |
| 4 | Tool schema 注入的 4 个决策点在现有代码中已有答案，不重做 | 曾由 §12 F1 确认为终态；**12-09 裁决取代 F1 中"平台全集唯一"部分**（见 [新裁决文档](./domain-level-tool-schema-variants-2026-12-09.md)），4 个决策点中②的口径已改 |
| 5 | 工具目录/schema/loadout/dispatch 是 app 内全局单例 | 随 app 清零（§12 F3/F4）迁往 `internal/agent/` |

**一句话**：骨架已有、细分缺失；全部开放问题已裁决，终态合同见 §12。

---

## 1. 现有文档覆盖审计

### 1.1 已有骨架（不是空白）

| 文档 | 已覆盖 |
| --- | --- |
| `app-dismantling-waves-2026-12-07.md` | W6 cloud（261 文件）/ W7 agent（23 文件）波次；cloudagent 内部按 conversation/run/storyboard/media/tools 分子批 |
| `app-composition-root-cutover-plan.md:30,49-50,60,70-72` | B5 迁出 2834 符号 / 220 测试文件；"业务编排域包 cloudagent"；run 循环留各业务域包 |
| `app-composition-root-cutover-plan.md:188-193` | B5 门面 / 别名 / 守卫 / 验收框架 |
| `foundational-capability-construction-2026-12-06/06-agent-runtime.md:14-21,69-91` | S6 Agent runtime 细分合同；agentprofiles/app 依赖方向；"internal/app 只保留组合根" |
| `foundational-capability-prerequisites.md:65,334-355,451-460` | F6 Agent runtime 前置条件与 Phase2；"Agent 配置、权限、工具能力随 cloud agent 拆出" |

### 1.2 缺口（本次侦察要补的）

| 项 | 状态 | 说明 |
| --- | --- | --- |
| 逐文件 / 调用点审计 | 完全缺失 | 无 agent/cloudagent 专属文件清单 |
| 子包职责 / 依赖图 | 部分 | 有总链，无 B5 import 矩阵 |
| 能力清单 | 部分 | 有 F6/B5 概要，无 cloudagent 子域表 |
| 迁移切片 | 部分 | 有 W6/W7 波次，无 W6 子批细分 |
| 验收门禁 | 部分 | 无 B5 契约 / 基线细则 |
| 回滚策略 | 完全缺失 | B5 无；S6 仅自身有 |
| 并行写域 / owner | 部分 | W6 未拆 owner |
| 兼容 / 幂等、风险 / 债务 / 退出条件 | 部分 | 已有框架，未针对 agent/cloudagent 细化 |

---

## 2. Go / Pi 能力边界（反推，非用户原话）

> **重要**：对话历史检索无可用命中（`conversation_search` 近 7 天 0 结果，指定更早日期报 HTTP 400；`knowledge_search` 仅命中无关专利文档）。因此"用户明确要求过"不可考。下表与"原则"均为当前 `AGENTS.md` / 文档 / 代码反推，与 `06-agent-plugin.md:207`"不要把授权引擎搬到 Worker"一致。

| 能力 | 归属 | 证据 |
| --- | --- | --- |
| 运行领取、Worker 身份、grant/租约、对象授权 | Go | `AGENTS.md:27`、`agent-sdk.mdx:19,63`、`task-control-plane-construction.md:271-274` |
| 权限、审批、计费、模型请求校验、工具执行、画布写入 | Go | `agent-tools.mdx:8,16`、`SYSTEM_POLICY.md:101`、`agent-sdk.mdx:105,172` |
| 模型上游、凭据、渠道、压缩事务提交 | Go（Worker 不直连上游） | `agent-context-compaction.mdx:6,52`、`bridge.ts:560` |
| 系统策略、工具说明、冻结目录下发 | Go 源；harness 仅镜像 | `agent-prompt-policy.mdx:61,63,67,69-71`、`system-prompt.ts:18-21` |
| Pi 会话树、工具调用编排、原生 `compact()` 触发与序列化、用户交互引导 | Pi/Node | `agent-context-compaction.mdx:6,10,52`、`runner.ts:940` |
| 本地 harness 提示（AGENTS.md/SYSTEM.md 等）装配 | Pi/Node | `system-prompt.ts:5-21,237-243` |
| 恢复策略 | Go 决策；Node 只上报故障、停会话、按快照重建 | `agent-worker-recovery.md:49,80` |
| 共享协商：工具 schema、压缩 preparation | Go 冻结下发，Pi 按清单执行 | `agent-tools.mdx:20-22`、`agent-sdk.mdx:10` |

**反推原则**：Go 持有全部"权力与状态"，Pi 只做"编排与交互"。这条原则要作为后续分包裁决的默认口径，直到用户当面确认或推翻。

---

## 3. Go 后端 Agent 能力分布

### 3.1 分层结论

Agent 能力主体仍在 `app`；`handler` 只挂路由，`service` 是 app 别名门面（`backend/internal/service/aliases_types.go:317`）。无 domain→app/handler 反向 import，但 app 承担大量业务编排，边界偏厚。

| 能力 | 定位 | 所属层 |
| --- | --- | --- |
| 路由 / 协议 | `handler/agent.go:18`、`handler/internal_agent.go:27,48` | handler |
| 能力视图 / 定义 | `app/agent_capabilities_view.go:130`、`agent_definition_registry.go:44,153` | app |
| Run / 合同 | `app/cloud_agent.go:385`、`cloud_agent_runtime.go:103`、`cloud_agent_contract.go:135,397` | app |
| 模型 / 工具 | `cloud_agent_pi_model_step.go:15`、`pi_tool_batch.go:30,195`、`tool_dispatch.go:124` | app |
| 调度 / 唤醒 | `agent_scheduler.go:92,139,146`、`agent_wake_notify.go:36`、`agent_worker_auth.go:12`；`identity/worker/grants.go:40` | app + domain |
| 压缩 / 记忆 | `agentcontext/checkpoint.go:61,119`、`agentmemory/document/service.go:161,237`、`cloud_agent_context_compaction.go:387` | domain + app |
| 画布 / 媒体 / 引用 | `canvas/commands/service.go:93,110`、`mediaversions/service.go:124,356`、`references/resolve.go:127`；app 适配 `cloud_agent_canvas_command.go:111`、`cloud_agent_media.go:131` | domain + app |
| Schema 导出 | `cmd/export-agent-tool-schema/main.go:16` | cmd |

### 3.2 已下沉 vs 仍留 app

| 已下沉到域包 | 仍在 app（阻塞点） |
| --- | --- |
| checkpoint、agentmemory、worker grants/registry | 能力视图 / 定义 |
| commands/planner/upstream、mediaversions、references | run / 审批 / 会话 / 队列 |
| | Pi 协议、工具 schema / loadout / dispatch |
| | storyboard / previs / vision / media 适配、调度唤醒 |

### 3.3 体量（判断拆分成本，不作"该不该留"依据）

| 范围 | 文件 / 行 |
| --- | --- |
| app-cloud | 480 文件 / 108,466 行（非测试 260 / 59,252，占相关代码 74%） |
| app-agent | 46 / 8,342 |
| handler | 33 / 5,817 |
| 域包合计 | 118 / 25,211（`commands` 占 18,933） |
| 热点文件 | `cloud_agent_vision.go` 1089 行、`cloud_agent_media.go` 655 行、`cloud_agent_storyboard.go` 594 行 |

---

## 4. 细分分包蓝图

### 4.1 现状：半落地

`agentprofiles` 已声明分域的 tools / prompts / dynamicContext / budgets，但运行时仍由 app 的 `AgentDefinition` 与硬编码分支驱动。两条真相并存。

| 面 | 现状 | 定位 |
| --- | --- | --- |
| tool / schema | registry 按 `businesses/allowed/version` 冻结，离线导出全集（35 工具 / v31） | `agent_tool_registry.go:16`、`cloud_agent_tool_compile.go:28`、`cmd/export-agent-tool-schema/main.go:16` |
| system | canvas / general 两套策略，按 businessType 分支内联媒体 / 节点规则；Node 侧装配 base+workspace | `prompts/agent_policy.go:54`、`cloud_agent_policy.go:158`、`agent/src/system-prompt.ts:100` |
| 上下文 | 每轮冻结用户指令 / 画布目录 / 剧集 / 记忆 / 执行快照；压缩与 journal 已独立 | `agent_run_context.go:97,288`、`agentcontext/checkpoint.go:1`、`agentmemory/document/service.go:28` |
| 预算 | token 预算在 app，Profile 预算仅投影面板 | `cloud_agent_context_budget.go:34`、`agentprofiles/profiles/canvas.default.yaml:75` |

### 4.2 建议三层

| 层 | 归属 | 职责 | 边界 |
| --- | --- | --- | --- |
| L1 基础上下文包 | Go 域包（已有雏形） | checkpoint / journal / 预算算法 / 来源生命周期 / fail-closed 校验 | 不依赖 app / service / repository（`agentcontext/checkpoint.go:1-6`） |
| L2 域配置 | canvas 等业务大域 | 提供 tool specs、schema 片段、system fragments、dynamic builders、budget policy | 通过 ports 注入，参照 `canvascommand/facade/facade.go:1,31`、`ecommerceagent/prompts.go:4` |
| L3 组合与冻结 | app（临时） | 只做组合、授权冻结 | `app` 禁止新增生产文件；顶层包须登记角色（`architecture/README.md:53`、`package_roles.go:5`） |

### 4.3 可行的域级差异点（均已具备接口）

| 差异点 | 接口证据 |
| --- | --- |
| 不同 tool 集 | `agent_definition_registry.go:64` |
| readOnly schema 变体 | `agent_tool_registry.go:177` |
| 条件化 system 片段 | `agentprofiles/types.go:56` |
| 每轮动态上下文 | `agent_run_context.go:304` |
| 预算策略 | `cloud_agent_context_budget.go:21` |

### 4.4 风险

- app 624 文件 / 14.4 万行、cloud_agent 约 6 万行，迁移成本高；
- policy hash / tool version / prompt cache 变更会使旧 run 拒绝续聊（`cloud_agent_tools.go:66`、`agent_tool_registry.go:231`）；
- workspace 不得扩权（`system-prompt.ts:92`）；
- Profile 与 writeOnly 未交叉校验（`agentprofiles/validate.go:93`）；
- schema 制品需同步（`cloud_agent_tool_schema_artifact_test.go:22`）。

---

## 5. Tool Schema 注入机制：既有合同与决策点对账

> 历史口径（12-07 F1）：tool 自带 schema + 平台目录固定顺序 + 原生 `tools` 字段 + 编译期配方选集，现状即终态，不重做。证据见 §5.1–5.2。
> **12-09 更新**：F1 的"平台目录固定顺序 + 平台全集选集"已被 [域级裁决](./domain-level-tool-schema-variants-2026-12-09.md) 取代——改为每域一份全集、域下选级、允许域级 schema 变体。§5.1–5.2 的现状取证仍有效，仅不再作为终态合同。

### 5.1 现状链路

- 生成：`cmd/export-agent-tool-schema/main.go:16` → `app.CloudAgentToolSchemaArtifact`（`app/agent_tool_catalog.go:15,52-57`），产物 `agent/harness/TOOL_SCHEMA.json` 仅供离线 / 测试校验，"不参与 worker 准入"（同文件 `:8-9`）。
- 编译：运行时 schema 由 `compileCloudAgentTools(req)` 逐 run 编译（`cloud_agent_tools.go:91-93`），冻结进 `state.Canonical.Tools`，随 `PiSnapshot.Tools` 下发（`cloud_agent_pi_bridge.go:85`）。
- 进请求：worker 按快照注册工具（`agent/src/runner.ts:684`、`session-tools.ts:33-102`），Go 逐字段严格校验与冻结目录一致（`cloud_agent_pi_model_step.go:216-253`），provider 放入**原生 `tools` 字段**（`provider_agent_protocol.go:164,196`），非 system 文本。
- 缓存：键由 system + tools 字节哈希（`cloud_agent_tools.go:78-89`、`cloud_agent_pi_model_step.go:259`），刻意按 tools 字节而非配方名分桶（`cloud_agent_skill_preset.go:26-28`）。
- 顺序：`cloudAgentOrderDeclaredTools` 按平台全集归一（`cloud_agent_skill_preset.go:145-164`），`cloudAgentToolsNamed` 按目录序输出（`cloud_agent_tool_loadout.go:53-68`）。

### 5.2 四个决策点的既有答案

| 问题 | 既有答案 | 证据 |
| --- | --- | --- |
| ① schema 进原生 `tools` 还是 system 文本 | 原生 `tools`；system 只放策略 / Harness | `provider_agent_protocol.go:164,196`；重复工具说明曾浪费 11.8k token（`agent-prompt-policy.mdx:63`） |
| ② preset 静态声明还是运行时解析 | 静态配方存在，但降级为编译前输入，归一到平台目录序；缓存键不含配方名（**12-09 更新**：归一参照系改为所属域全集，平台目录序作废；缓存键按域隔离，仍不含配方名 — 见 [新裁决](./domain-level-tool-schema-variants-2026-12-09.md)） | `cloud_agent_skill_preset.go:64-76,97-130,145-164`、`cloud_agent_tool_loadout.go:53-68` |
| ③ session override 边界 | 建 run 冻结前生效，冻结后单调收窄，进行中步不改 | `cloud_agent_tool_loadout.go:14-51` |
| ④ 动态上下文不破缓存 | 带 source 的 user 消息插在当前 prompt 前，投影不写回 transcript | `agent/src/user-instructions.ts:59-82`、文档 `:107-113`；`internal/agentcontext` 只管压缩检查点（`checkpoint.go:36-50`），不承载 schema |

### 5.3 裁决

F1 定稿（历史）：域级差异 = 平台全集选集（编译期配方），现状即终态；原 A/B 方案对比已裁决，不再保留。
**12-09 裁决取代 F1**：平台全集不存在，改为域级全集 + 域下选级 + 域级 schema 变体；以 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md) 为准。本节仅保留现状链路作为取证。

---

## 6. 原开放问题（已全部裁决）

原 4 条开放问题（域级差异路径、Go/Pi 边界、L3 组合层归属、回滚策略）已全部裁决：前三条见 §12 F1/F2/F3；回滚策略经用户裁决**不制定**——本次是巨变级重构，不做回滚预案（见 §9.4）。相关对比与待定表述已移除。

---

## 7. 登记项：文档与实现不一致（不要在规划中当真相使用）

| # | 不一致 | 证据 |
| --- | --- | --- |
| 1 | `sync-harness.mjs:4-7` 注释称"Pi worker 自己装配系统提示"，与 `agent-prompt-policy.mdx:63`、`system-prompt.ts:18-21` 相反（实际不装配） | 第三路侦察 |
| 2 | `AGENTS.md:31` 称工具 schema "CI 会比对"，`quality.yml` 无此步；真正守卫是 `cloud_agent_tool_schema_artifact_test.go:26`。另 `agent-tools.mdx:22` 称 Worker 启动不读本地制品——需区分运行时与 CI | 第三路侦察 |
| 3 | `task-control-plane-construction.md:824,1040` 记载 prewarm / CLI 非 Pi 运行仍用用户 principal，与"Agent 身份全走 Go grant"口径有差距 | 第三路侦察 |
| 4 | `AGENTS.md` 提 `internal/canvas/tasks` 负责生成任务绑定回写，但侦察显示**该包不存在** | 第二路侦察 |

## 8. 侦察方法与证据索引

| 侦察面 | 方法 | 产物 |
| --- | --- | --- |
| 文档审计 | Glob/Grep/Read 最近 2-3 天 md + git log | §1 |
| Go 能力分布 | codegraph 全量重建 + Grep/Glob/Read | §3 |
| 能力边界考证 | conversation_search / knowledge_search + 文档检索（历史检索无命中） | §2 |
| 域分包论证 | 现状侦察 + 架构守卫约束对照 | §4 |
| Schema 注入论证 | 生成链路 / 请求链路 / 缓存链路全跟踪 | §5 |
| Agent 业务域使用面核查 | handler / web 页面 / profile registry / policy 交叉检索 | §9.2 |
| 压缩能力 Go/Pi 边界核查 | 压缩全链路 + 三指定文件 + 协议面 | §9.3 |

> 所有侦察均为只读，未修改任何源码。本文件是设计审计，不构成施工授权。

---

## 9. 用户裁决与补充核查（2026-12-07 晚）

> 本节记录决策演进与补充核查，作历史追溯保留。§9.1 的 D1/D2（取消平台级 tool、域包自带顺序/schema 变体）曾被 §12 F1 收敛；
> **12-09 更新**：D1/D2 的方向已被 [域级裁决](./domain-level-tool-schema-variants-2026-12-09.md) 重新激活并精确化为"域级全集 + 域下选级"，F1 的收敛口径不再有效；D3–D5 与补充核查（§9.2–9.3）仍成立。

### 9.1 用户裁决（当面确认）

| # | 裁决 | 对应 §6 问题 | 影响 |
| --- | --- | --- | --- |
| D1 | **取消平台级 tool**：以后不存在平台级工具，特色 tool 统一由各域包带入；tool 本身提供的就是特殊能力 | Q1 | 架构从"平台全集 + 配方选集"改为"基座 + N 域包"；preset 声明层（B 方案）不再需要 |
| D2 | 域包可声明自己的顺序 / schema 变体；域包 tool 实现可模仿现有 app 内单例实现模式 | Q1 | 顺序真相源从平台目录下沉到域包；缓存键算法不变（本就按字节哈希） |
| D3 | 通用机制（tool 注册逻辑、上下文进入方法）在 Go 侧抽为**单独包 / 嵌套包组**；域包消费能力包、只负责声明配置 + 提供 executor | Q1（延伸） | 新增 L1 能力包组；域包不重复造轮子 |
| D4 | 业务相关特色内容由 Go 提供；Pi 只保留上下文压缩等**纯 agent harness 能力** | Q2 | 压缩边界确认为现状（见 §9.3），不是"整体归 Pi" |
| D5 | 不同业务域包本质是不同功能的软件，消费项目基座的统一能力 | Q3 背景 | 基座与域包的职责划分正式成立 |

**机制/策略分离（D3 精确化）**：域包交付 ① tool executor 实现（操作域内状态与权限，能力包无法代劳）② 声明配置（tool specs、顺序、schema 变体、system fragments、context builders、budget policy）；能力包提供注册目录、schema 编译、顺序归一、上下文装配、预算算法、检查点事务。

> **裁决更新一（12-07 23:35，见 §12）**：D1/D2 中"取消平台级 tool、域包自带全新 tool + 顺序 + schema 变体"被收敛为**保持现状的"平台全集选集（编译期配方）"**——后续消费者业务域包仍按此实现。上述机制/策略分离的整体框架保留，但"域包自带顺序/schema 变体"不再作为方向。
> **裁决更新二（12-09，取代更新一）**：用户再次翻转——平台全集后续不存在，只存在域级全集，域下具体事务从所属域全集选级，**域包自带 schema 变体在设计中被允许**。D1/D2 方向重新激活；详见 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md)。

### 9.2 补充核查一："只有 canvas 在用"——不成立

用户断言"现在好像只有 canvas 在使用 agent 能力"。核查结论：**真实 cloud agent run 消费者为 canvas / drama / platform 三域，ecommerce/shortplay 未接入该体系**。

| 域 | 入口 / profile | 权限 | 证据 |
| --- | --- | --- | --- |
| canvas | `/agent/runs` + 画布页，`canvas.default` | 读写 | `handler/agent.go:164-217`、`web/src/pages/canvas/project.tsx:507-511`、`agent_definition_registry.go:64-75` |
| drama | 短剧详情页 / 面板，`drama.analysis` | 只读 | `web/src/pages/projects/detail.tsx:108,121-125`、`services/agent/adapters/drama.ts:6-23`、`agent_definition_registry.go:46-56` |
| platform | 创建页平台对话，`platform.default` | 只读 | `web/src/pages/create/index.tsx:127`、`services/agent/adapters/platform.ts:6-19`、`agent_definition_registry.go:57-61` |
| ecommerce | `/agent/quote|analyze`，自有 `EcommerceAgentRun` | 独立 | `app/ecommerce_agent_generate.go:15-52`、`handler/ecommerce_agent_planning_routes.go:10-67` |
| shortplay | 无独立 run，仅作为 canvas 工具 | — | `app/agent_tool_catalog.go:111-116`、`cloud_agent_run_create.go:280-282` |

- `general` 策略确实在用且默认生效（drama / platform 走它），`CANVAS_AGENT_PROFILE_PROMPTS` 默认关（`prompts/agent_policy.go:54-73`、`cloud_agent_policy.go:17-18,158-171`）。
- prewarm 与 CLI 均 canvas-only（`cloud_agent_prewarm_program.go:3-8`、`handler/agent_cli.go:15-21`、`cloud_agent_canvas_cli.go:1-6`）。
- **取消平台级 tool 的实际影响面 = canvas + drama + platform**，不是单一 canvas。
- 只读域（drama / platform）的 tool 集须受限，复用现有 readOnly schema 变体（`agent_tool_registry.go:177`）。

**推论关闭**：三域各有 profile + adapter，无跨域调用，故 **run 与域包 1:1 绑定成立**（§上一轮悬置问题关闭）。ecommerce 走独立 run 体系，本次改造不碰。

### 9.3 补充核查二：压缩边界——用户裁决是对现状的确认，不要求改动

用户裁决 D4 与现行实现一致：**Pi 持有压缩的纯 harness 机制，Go 持有业务事实与权力状态**。"压缩整体归 Pi"是误读路径——检查点内含业务事实，必须 Go 提供。

| 阶段 | Go 职责 | Pi 职责 | 证据 |
| --- | --- | --- | --- |
| 触发 / 预算 | 提供 modelLimits；preflight 仅在有持久化操作时返回 compact | SDK 按预算自判；`session.compact()` | `cloud_agent_pi_model_step.go:65-73`、`native-compaction.ts:15-23`、`runner.ts:710,1088` |
| Preparation | 校验源版本 / 切点、从持久树重建消息体、无效降级 | `prepareNativeCompaction` 调 SDK；`serializePreparation` 序列化边界元数据 | `cloud_agent_pi_compaction.go:64-124,177-190`、`cloud_agent_pi_native_compaction.go:89-145` |
| 摘要调用 | 渠道 / 凭据 / 计费 / 任务队列，Worker 不直连上游 | streamFn 转发 SDK 摘要请求、注入 harness 提示 | `cloud_agent_pi_native_compaction.go:217-299`、`agent-context-compaction.mdx:6,32` |
| 完成 | 验收子调用、合并摘要一致性、usage 对账、合成检查点 | 提交 summary / fallback / usage | `cloud_agent_pi_native_compaction.go:307-326,359-398,445-489` |
| 事务提交 | 验签 entry、比对源 / 切点 / usage，同事务追加 entry + 落 canonical / 历史 / 事件 | `session_compact` 钩子要求 Go 推进 revision | `cloud_agent_pi_compaction.go:260-312,344-392`、`cloud_agent_context_compaction.go:419-495`、`runner.ts:591-606` |
| 保底 / 恢复 | 业务事实检查点、冻结 preparation、中断收口 | 用冻结 preparation 重跑 | `cloud_agent_context_compaction.go:289-349,396-403` |

**建议最小边界表述（写入合同）**：
> 压缩的 harness 机制归 Pi（触发、切点、序列化、摘要子调用编排、合并、`compact()`）；检查点中的业务事实（创意锚点 / 决策 / 事件 / 任务身份）与权威提交（版本校验、entry 验签、落库、恢复、保底）归 Go；Worker 不直连模型上游，摘要任务由 Go 渠道 / 计费体系统一发出。

- `agentcontext/checkpoint.go` 是纯合同 / 算法（`:38-50,72,109-127`），不依赖 app/repository——正好是§9.1 L1 能力包组可直接纳入的落点。
- `agentmemory/document/service.go` 与压缩无直接调用关系，属长期记忆文档（授权 `:38,237-253`、事务 `:135,307`），是业务特色内容，归 Go 符合 D4。
- 若误走"压缩整体归 Pi"路径，会影响到 B5 迁出范围（`cloud_agent_*.go` 从 B5 消失）、`agentcontext` 域包存废、S6 `RunStateTransition` 失去状态源——**不走此路径**。

### 9.4 能力包依赖方向守卫设计（O3 落定 / O5 关闭）

原 O1（能力包落点）、O2（schema 制品下沉）、O4（基座级 tool）曾由 §12 F1/F4/F5 裁决——能力包归 `internal/agent/`、schema 维持平台级 v31、平台全集即基座目录。**12-09 更新**：后两条随 F1 被 [域级裁决](./domain-level-tool-schema-variants-2026-12-09.md) 取代——平台全集作废、schema 制品按域组织；能力包归 `internal/agent/` 的结论不变。

**O5 关闭**：B5 / W6 回滚策略**不制定**。本次是巨变级重构（§12 F3 app 清零），回滚预案不具备可行性，用户裁决不做——这是明确的 scope 决定，不是缺口。

**O3 落定**：为 §12 F5 目录三分加一道机器可校验的依赖方向守卫。以下为可执行设计（侦察证据：HEAD `1a36f118a`）。

#### 9.4.1 规则合同

| 角色 | 可 import | 禁止 import |
| --- | --- | --- |
| 能力包（capability） | model、kernel、其他能力包 | **业务域包、app、repository、service** |
| agent 包（第三总目录 `internal/agent/`） | 同上，与能力包同等待遇（F5） | 同上 |
| 业务域包（businessDomain，显式登记） | 能力包、agent 包、model | app、repository（由能力包门面隔断） |
| `cmd/server` | 一切（组合根） | — |

**关键约束**：必须**显式**登记 `businessDomain`（canvas / platform / ecommerce* / drama），不能一律禁 `role=domain`——现有 159 处合法 domain 调用会被误伤（证据：`check.go:123-132,140-169`）。

#### 9.4.2 落地机制（复用现有守卫，不另起炉灶）

| 步骤 | 改动 | 证据 / 复用点 |
| --- | --- | --- |
| 1. 加角色 | `package_roles.go:5-25` 新增 `capability` 角色；子包继承机制已存在 | `package_roles.go:5-41`、`check.go:123-132` |
| 2. 加检查 | `dependencyFindings` 增 `capabilityImportViolation`，AST import 解析复用现有扫描 | `check.go:229-307,348-373` |
| 3. ID / rule | 沿用 `path:import:pkg`、`rule=dependency`；依赖违规**不登记例外**（不进 `baseline.json`） | `check.go:171-227`、AGENTS.md 依赖违规零例外原则 |
| 4. 存量基线 | 另建 `capability_dependency_baseline.json`，参照 app-shrink 只降不增、按 Git revision 生成 | `app_shrink.go:14-20,193-264`、`baseline_changes.go:29-82` |
| 5. 基线生成器 | `cmd/check-architecture-baseline/main.go:37-93` 接入 | 同文件 |
| 6. CI | **无需改 `quality.yml`**——`verification-plan.mjs:275-281,297-303` 已自动覆盖守卫包 | — |

测试范式：内联 temp 源码（无 testdata 目录），参照 `check_test.go:221-237`、`backend_scope_test.go:29-109`。

工作量：约 1 人日（侦察评估）。

#### 9.4.3 存量处理

新增规则上线时存量违规 **46 处**，必须先登记基线豁免，否则上线即全红：

按被 import 的违规目标：

| 违规目标 | 数量 |
| --- | --- |
| repository | 23 |
| canvas | 17 |
| platform | 6 |
| **合计** | **46** |

按违规发起方抽样：ark 7、task 39；tools / provider / billing / agentprofiles **干净**；app / service **无违规**。`internal/agent/`、drama / ecommerce 目录**尚不存在**（新包从零守规则，不带存量）。

**策略**：存量进 `capability_dependency_baseline.json` 只降不增；新包（`internal/agent/`）不进基线、直接守全规则；迁移每删一处违规就下调基线，形成反向迁移压力——这正好补上 app-shrink「只冻结不推动」的缺口。

---

## 10. 新 HEAD 对账：PR5 同步后规划仍适用性（2026-12-07 晚二）

> 背景：同步 bashArt PR #5（HEAD `319d401dc` → `1a36f118a`，46 提交 / 235 文件）后重新对账。用户问"新工作区还适用刚做的 agent 拆包规划吗？准备把 agent 全部从 app 抽出"。四路只读侦察结论如下。

### 10.1 总判断

| 维度 | 结论 |
| --- | --- |
| 产品架构裁决（§9 D1–D5） | **仍适用**，与具体 HEAD 无关 |
| "拆空 app"终态 | **未变**，新 Wave A/B/C closeout 文档口径一致 |
| 地基 | **补了**：Wave B 抽出 agentprofiles / tools 纯规则层，Wave C 抽出 provider 协议规则 |
| 主体 | **没动**：cloud_agent 运行时本体 481 文件 / 约 10.9 万行几乎原封不动 |
| 规划落点 | **要重做**：直接建 `agentruntime` 会与已抽包重叠；W6 子批切片仍缺 |
| 实施债 | **加重**：出现镜像定义、平台 tool 硬编码违反 D1 |

**一句话**：这轮 Wave A/B/C 抽的是"地基纯规则层"，agent 编排主体纹丝未动；方向不变，但"全部抽出"要重新立一个针对 cloud_agent 主体的拆除波次，不是接着 Wave C 往后做。

### 10.2 新旧文件对比（关键事实）

相对基线 `319d401dc`，新 HEAD `1a36f118a` **没有新增或删除任何一个 app 内 agent/cloud_agent 相关 `.go` 文件**（两版均 558 个，一一对应）。变化是"就地掏空 + 域包新建"：app 内 agent 生产代码净减 878 行，总量 124,782 → 123,922 行（**-0.7%**）。

| 能力 | 旧位置 | 新位置 | 状态 |
| --- | --- | --- | --- |
| 能力视图 DTO（10 类） | app 内联 | `agentprofiles/capabilities.go`（220 行） | 已抽出 + 别名门面 `agent_capabilities_view.go:31-42` |
| Definition 注册规则 | app 内联 | `agentprofiles/registry.go:8-50`（191 行） | 已抽出 + adapter；app 留 authorizer/tools hook |
| Tool schema 制品编译 | app 内联 | `tools/catalog.go`（135 行） | 门面化 `agent_tool_catalog.go:10-12,31-38` |
| 工具注册/校验 | app `agent_tool_registry.go` | 仍在 app，仅引用 `tools` 类型 | 完整实现 `:15-30,39-70` |
| Agent 协议展开 | app `provider_agent_protocol.go`（461 行） | `provider/text/agent.go`（571 行） | **纯门面** `provider_agent_protocol.go:8-34` |
| tool mention 还原 | app `provider_agent_mentions.go`（65 行） | `provider/text/agent.go:21-38` | **纯门面** `:3-13` |
| SSE 事件状态机 | app `provider_text_agent_stream_parser.go`（122→87 行） | `provider/text/agent.go` 等 | 门面（嵌入 `text.AgentStreamParser`）`:9-18` |
| Agent 任务编排 | app `provider_text_agent.go` 588→373 行 | 部分下沉 `provider/text/agent_payload.go` | 完整实现 `:16-41` |
| cloud_agent run / 工具 / 画布 / 压缩 | app `cloud_agent_*.go` | 仍在 app | 完整实现，少量 adapter 引用域包 |

### 10.3 当前 app 内 agent 文件清单（按职责分组）

| 组 | 文件数（生产/测试） | 行数（生产/测试） | 代表文件 |
| --- | --- | --- | --- |
| `cloud_agent_*` 运行时/工具/画布/storyboard/previs/media/vision | 481（261/220） | 59,724 / 49,232 | `cloud_agent_vision.go`(1089)、`cloud_agent_media.go`(655)、`cloud_agent_storyboard.go`(594)、`cloud_agent_tool_dispatch.go`(579) |
| `agent_*` 能力视图/定义/调度/消息/上下文 | 46（23/23） | 3,961 / 4,232 | `agent_capabilities_view.go:44`、`agent_definition_registry.go:12`、`agent_tool_registry.go:30`、`agent_message_queue.go`(579) |
| ecommerce/shortplay/creation/settings/admin/provider 业务 agent | 31 | 3,735 / 3,038 | `ecommerce_agent.go:1`、`shortplay_agent_tools.go:1`、`provider_text_agent.go:16` |
| **合计** | **558（301/258）** | **67,420 / 56,502** | — |

- `cloud_agent_*` 生产代码占 **88.6%**（59,724/67,420），是绝对主体。
- 纯门面仅 3 处、半门面 5 处，其余均为完整实现。
- 硬骨头：① run/审批/会话/队列（`cloud_agent_runtime.go`578、`cloud_agent_run_create.go`578、`cloud_agent_read_set.go`582）；② 工具 dispatch/schema（`cloud_agent_tool_dispatch.go`579、`cloud_agent_tool_schema.go`524、`agent_tool_registry.go:30`）；③ 画布/媒体/storyboard/previs/vision 适配（200+ 文件）；④ Pi 桥接与压缩（`cloud_agent_pi_*.go` 约 50 文件）。

### 10.4 已抽域包 vs 规划能力包组（O1 需据此处重裁）

| 已抽包 | 职责/边界 | 与规划对应 |
| --- | --- | --- |
| `agentprofiles`（5 文件） | Profile/Definition 注册表、片段条件、面板/特性/预算视图、权限/预算 fail-closed 校验；**Descriptor 不在包内** | 覆盖部分 L2 声明；app 硬编码定义仍在 `agent_definition_registry.go:48`，回退 `agent_capabilities_view.go:185`，真实预算仍在 `cloud_agent_context_budget.go:21` |
| `tools` / `tools/workflow` | 工具 CRUD 域 + Agent 工具 schema union/能力快照纯编译；workflow 仅纯规则，I/O 由 app 编排 | `toolregistry` 仅雏形（`tools/catalog.go:111`）；ports 见 `tools.Repository`；注册/执行器仍在 app |
| `provider` / `provider/text` | 根包承接协议 DTO/错误/URL/媒体/请求取消规则；text 承接 wire、agent 请求体、SSE/回放，不经网络/DB | 与能力包组无直接重叠；`provider` 经 generation/task 传递依赖 repository |

**结论**：已抽的是"纯规则/DTO/投影/编译"层，**不是完整嵌套能力包组**；`checkpoint` 仍在 `agentcontext/checkpoint.go:1`，`contextassembly`/独立 `budget` 未成包。直接新建 `agentruntime` 会与 agentprofiles/tools 重叠，需先明确"能力包组 = 在已抽纯规则之上补执行编排 + ports"，而非另起炉灶。

### 10.5 与新 HEAD 的冲突点（施工前必须处理）

| # | 冲突 | 证据 | 处理 |
| --- | --- | --- | --- |
| C1 | ~~违反 D1：平台工具硬编码~~ **已随 D1 收敛关闭**，不再视为冲突；是否保留无条件注入留作后续 tuning | `tools/catalog.go:90-105` | 不阻塞拆包 |
| C2 | 镜像定义：`AgentDefinition`（app）与 `agentprofiles.Definition` 并存 | `agent_definition_registry.go:48` vs `agentprofiles/registry.go:8-50` | 收口为单一真相，app 退为只读 adapter |
| C3 | app 仍绕过 Profile 提示词 | `cloud_agent_policy.go:164`、`prompts/agent_policy.go` | 由域包 system fragments 消费 |
| C4 | 真实预算在 app，Profile 预算仅投影 | `cloud_agent_context_budget.go:21` vs `agentprofiles/profiles/canvas.default.yaml:75` | budget 算法下沉能力包 |
| C5 | `AGENTS.md` service 别名表述滞后（非冲突，需更新） | `AGENTS.md:61` vs `service/aliases_agent_tool_catalog.go:5-7` | 施工时同步文档 |

### 10.6 规划调整建议

> 本节已被 §12 终态裁决取代，保留作对账依据：第 1、2、4 条分别由 §12 F1、F5、F1 收敛，第 3、5 条已采纳进 §12.4。**12-09 更新**：F1 中"D1 取消平台级 tool 不再作为方向"的收敛已被翻转，见 [域级裁决](./domain-level-tool-schema-variants-2026-12-09.md)。

1. ~~不改 §9 D1–D5~~ → 曾由 §12 F1 收敛；**12-09 起 D1 取消平台级 tool 的方向重新成立**（域级全集取代平台全集）。
2. ~~重做 O1 能力包落点~~ → 由 §12 F5 定稿：归 `internal/agent/` 第三总目录。
3. 为 `cloud_agent_*` 主体（261 生产文件）单独立拆除波次，按 run/工具/画布/压缩/Pi 桥接分组——已采纳进 §12.4。
4. ~~前置处理 C1~~ → 曾在 D1 收敛后不再是阻塞；12-09 平台全集作废后需按域重新审视（待核对）。
5. ecommerce 独立 run 体系本次仍不碰；drama/platform 只读域复用 readOnly schema 变体——已采纳进 §12.4。

---

## 11. app 残留文件性质审计：billing / ark / task（2026-12-07 晚三）

> 背景：用户发现 app 下仍留大量 billing / ark / task 开头的 go 源码，问是"薄接线层"还是"迁移中间态"；进一步问"为什么 app 还要保留"，目标是让不同业务包作为消费者直接消费不同能力包。三路只读侦察判定，统一口径：①纯门面（单行转发/类型别名，无业务判断）②半门面中间态（部分下沉，仍有判断或状态）③完整实现（GORM/状态机/外部调用仍在 app）。

### 11.1 三组对照结论

| 组 | 生产文件 / 行数 | 纯门面 | 半门面 | 完整实现 | 判定 |
| --- | --- | --- | --- | --- | --- |
| ark | 6 / 250 行（+1 测试 507 行） | 6（100%） | 0 | 0 | **薄接线层，已拆干净** |
| billing（严格 `billing*.go`） | 2 / 205 行（+1 测试 177 行） | 0 | 1 | 1 | **迁移中间态 + 完整实现** |
| billing（放宽到全部 billing 命名） | 8 / 649 行（+11 测试 2124 行） | 88 行（13.6%） | 143 行（22%） | 418 行（64.4%） | 同上，纯门面是少数 |
| task | 21 / 4290 行（+22 测试 4284 行） | 4（8%） | 3（6%） | 14（85%） | **迁移中间态，主体未拆** |

**一句话**：ark 是拆干净的样板；billing 和 task 都是"域包抽了纯规则、app 留着编排与持久化"的中间态，远不是薄层。

### 11.2 ark：薄接线层（已拆干净）

6 个生产文件全部纯转发/定时调度，业务判断、DB、外部调用、状态机均为 0：

| 文件 | 行数 | 证据 / 指向 |
| --- | --- | --- |
| `ark_portrait_admin.go` | 40 | 8 处单行 `return s.arkService().X` → `ark/admin.go` |
| `ark_portrait_admin_review.go` | 20 | 3 处单行转发 → `ark/review.go` |
| `ark_portrait_groups.go` | 41 | 8 处单行转发 → `ark/groups.go` |
| `ark_portrait_sessions.go` | 29 | 5 处单行转发 → `ark/sessions.go` |
| `ark_portrait_worker.go` | 30 | `:12-24` 仅 ticker + `RunMaintenance` → `ark/worker.go:17` |
| `ark_portraits.go` | 90 | `:38-40` `ark.New(repo,Host)`、`:42-82` 闭包注入、`:84-89` 转发 |

真实逻辑在 `ark` 域包（`controlplane.go:71,126` 外部 HTTP、`worker.go:19-35` 查询/退款）。注意非 `ark*` 前缀仍有 `provider_ark_private_assets.go:31-107` 编排、`settings_ark_assets.go:11-26` 别名——同一能力在别的命名下仍有残留。

### 11.3 billing：迁移中间态 + 完整实现

| 文件 | 行数 | 性质 | 证据 |
| --- | --- | --- | --- |
| `billing_auto_refund.go` | 154 | ③ | `:68` scan 持有 mu/cursor/failures、`:80` recordFailure、`:120` GORM 经 repo 查单、`:132` 退款事务、`:148` 游标推进；域包已有 `order.FailureBackoff`（`billing/order/refund.go:99-156`）但**全仓仅自身测试使用**，app 重复实现 |
| `billing_review.go` | 51 | ② | 查询留 app `:14`、格式下沉 `:18`、`if !ok` `:25`、worker 循环 `:38-50` |
| `creation_platform_billing.go` | 216 | ③ | 费用授权 `:44-70`、报价签名 `:73-87`、事务提交 `:118-152`、重试上限 `:190-207`；import `creationplatform`+`gorm`，无 billing 域包 |
| `drama_billing.go` | 48 | ③ | 状态判定 switch `:20-26`、repo 查询 `:30`、终态时间 if `:44-47` |
| `video_reference_billing.go` | 92 | ② | 别名/转发 `:15,:22-24,:66-74,:90-92`，但 ffprobe 实测 + 4 处业务拒绝 `:40-64`、闭包装配 `:27-36`、if 判定 `:78-86` |
| `logical_model_billing.go` | 11 | ① | 仅一行 `return logicalmodel.BillingAmount(...)` |
| `task_billing.go` | 60 | ① | 8 方法全单行 `return c.runtime.X(...)` |
| `video_token_billing.go` | 17 | ① | type alias + 错误包装转发 |

未迁走的业务：自动退回扫描全链路（40 分钟 RUNNING 阈值、退避状态机、游标分页、重叠保护 `billing_auto_refund.go:80-153`）、陈旧订单 DB 统计、creation platform 费用授权/报价/重试、drama 花费口径、参考视频 ffprobe 实测。测试 11 个/2124 行均为 app 侧集成测试，未随域包迁移（`billing_auto_refund_test.go:108,122` 直接断言 app 内部 cursor/failures）。CHANGELOG:26 的 Wave A 自述即为"仍为重构中间态"。

### 11.4 task：迁移中间态，主体未拆

| 性质 | 文件数 | 行数 | 占比 |
| --- | --- | --- | --- |
| ①纯门面 | 4（task_output / task_billing / task_terminal / task_lifecycle） | 351 | 8% |
| ②半门面 | 3（task_media_assets / task_diagnostic / task_idempotency） | 276 | 6% |
| ③完整实现 | 14 | 3663 | 85% |

完整实现代表：`task_creation.go`(594，多分支 + 计费上限 + 系统渠道重建)、`task_media_recovery.go`(582，GORM `:275/:320/:402` + 检查点状态机)、`task_worker.go`(548，领取循环 ClaimNextTask `:86` + 租约 + 全流程编排)、`task_media_storage.go`(430)、`task_render.go`(303 ffmpeg 全流程)、`task_timeline.go`(298 whisper/ffmpeg)。依赖：18/21 import model、4/21 import repository、9/21 import task 域包、3/21 import task/runtime；`durablejob` 未被任何 app task*.go 引用。

**与 closeout 的差距**：`task-control-plane-cutover-closeout-2026-12-07.md:11-55` 只声明 CI 红灯与 canvas 控制面纵切收口，`:57-68` 明确列出仍开放债务。一致处：app 仍 `ClaimNextTask`（`task_worker.go:86`）+ `FenceClaimed`（`:132-147`）对应 `:62`；`OwnerScopes()`/`ServiceOptions{}` 生产为 0 与 `:54-55/:62` 一致。**差距**：`handoff-2026-12-07.md:63` 与 `closeout:72` 约定的 T4「删 app/task_worker.go 旧领取」未执行；`TASK-CONTROL-WIRING-01` 非 canvas 段（`:61`）、`TASK-DELIVERY-01`（`:62`）、`TASK-WORKER-GRANT-01`（`:63`）、`TASK-COMPOSEROOT-02`（`:68`）仍开放。

### 11.5 架构守卫为什么不推动迁移（关键机制）

全部 8 个 billing 生产文件仍在 app-shrink 基线 v2（`app_shrink_baseline.json:61,62,354,364,458,585,619,620`，共 624/625 条）；测试文件被 `ScanAppShrink` 跳过（`app_shrink.go:152`）。守卫**只禁止新增文件**（`app_shrink.go:207-215`），基线过期仅告警（`:223-228`）。**结论：app-shrink 是"只减不增"的冻结门禁，不是"必须迁走"的推动力——它保证 app 不膨胀，但不产生迁移压力。** 这解释了为什么 Wave 收口后 app 文件数仍是 624。

### 11.6 "为什么 app 还要保留"——结构性回答

用户目标：不同业务包作为消费者直接消费不同能力包，app 层应消失。基于现状的结构性回答：

| app 现有职责 | 按目标应去哪 | 是否构成保留理由 |
| --- | --- | --- |
| 组合根（wire repo/model/配置/外部服务） | `cmd/server`——`AGENTS.md` 原本就写"唯一组合根在 cmd/server"；且 `cmd/server/task_runtime.go:17-55` 已是现成范式（直接组装 `task.ControlService`、`taskcenter.Service`、`SinkRouter` + 各 taskadapters，注释明确"唯一权威状态"） | **否** |
| 跨能力编排（如 billing_auto_refund 同时碰权限/DB/审计/调度） | 业务包自己编排——它是消费者，本就应 import 多个能力包；编排逻辑属业务语义，不属任何单一能力包 | **否** |
| service 别名门面、半门面 | 删掉，调用方直接改 import 能力包；`service` 全包 22 文件，若 app 删除可直接别名到域包 | **否** |
| 架构守卫 | app-shrink 基线冻结清单，守卫不要求 app 存在 | **否** |

**结论**：app 不是架构必需，是迁移债务的容器。"业务包直接消费能力包"与"域包 → 能力包单向依赖"完全兼容——canvas/drama/platform 本身就是域包，import 能力包门面天经地义。阻塞核查见 §11.7，终态见 §12。

### 11.7 app 清零阻塞核查（定稿）

结论：**当前 HEAD 下 app 不能直接清零，但守卫不强制 app 存在**；最小剩余边界是 `cmd/server` 装配 + 跨能力编排宿主，而**不是 app 包本身**。§11.6 的方向成立，阻塞是接线层的量，不是架构层的墙。

| 阻塞 | 证据 | 解除方式 |
| --- | --- | --- |
| Service 巨面 | `service/aliases_types.go:317`；handler 711 处 `svc.X` | 改窄端口（handler 按能力依赖，不依赖单一巨面） |
| 装配 / 编排仍在 app | `app/service.go:254-291`、`canvas_task_submitter.go:77` | 移入 `cmd/server` |
| service 别名仍指 app | 652 处 app 引用 | 改域包别名 |

守卫确认不阻塞：`app_shrink` 只禁新增文件，删空仅告警（`app_shrink.go:207`）；facade 规则不强制 app 存在（`responsibilities.go:19`）。`AGENTS.md:72/218` 部分相符——`main.go:76` 是进程根，但 app 仍在做内部装配，与"唯一组合根在 cmd/server"的表述有落差。

**迁移路径（四步）**：
1. `cmd/server` 直装域服务与 sink（范式见 `task_runtime.go:136`）；
2. handler 换窄接口（消除 711 处巨面调用）；
3. service 别名改指向域包（消除 652 处 app 引用）；
4. 按 624 文件清单逐批迁出，ark 类薄层可直接删、billing/task 类中间态需搬完剩余逻辑。

**对用户目标的总回答**：让业务包直接消费能力包是可行终态；app 之所以还在，不是因为它必须存在，而是因为 ① 组合根尚未全部上移到 `cmd/server`、② handler 走的是单一 Service 巨面而非窄端口、③ service 别名还指向 app。这三条都是可拆迁接线，不是架构约束。优先搬 ark 样板，再啃 billing/task 中间态。

---

## 12. 终态架构裁决（2026-12-07 23:35，用户定稿）

> 本节是用户对全文所有开放问题的**最终拍板**，是本文的最高优先级结论。与 §9 冲突处**以本节为准**。此节即施工规划的合同基线。

### 12.1 五条终态裁决

| # | 裁决 | 对前文的影响 |
| --- | --- | --- |
| F1 | ~~域级差异 = 平台全集选集（编译期配方），后续消费者业务域包一律按此实现~~（12-07 历史口径）→ **12-09 裁决取代**：平台全集不存在，只有**域级全集**，域下具体事务从所属域全集**选级**；**允许域级 schema 变体**。详见 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md) | 曾收敛 D1/D2；12-09 **重新激活 D1/D2 的"域包自带差异"方向**。稳定性目标（工具编排不分裂）不变，实现手段从"共享平台全集"改为"每域自有全集 + 域内选级" |
| F2 | Go/Pi 边界**保持 §2 反推现状**：基础 agent 能力由 Pi 持有，Go 负责业务相关部分 + 上游 LLM 能力（渠道/凭据/计费/校验） | 确认 §2 + §9.3，压缩边界不动 |
| F3 | **app 组合根彻底退役，app 最终清零** | 确认 §11.6–11.7 目标态 |
| F4 | **基础能力归 `cmd/server`；领域能力包进 `internal` 独立成包；业务消费包直接 import 消费能力包门面** | 固化 §11.7 迁移路径 |
| F5 | **业务包与能力包在目录上区分；agent 相关放业务/能力之外的第三总目录**，成为独特的 agent 包目录 | 新增目录三分要求 |

### 12.2 tool 体系统一模型：F1 收敛（历史）→ 12-09 域级裁决（现行）

> **取代声明**：本节的 12-07 F1 口径已被 **2026-12-09 用户裁决**取代，完整裁决与只读取证见 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md)。下表保留作演进轨迹，**不得再作为施工合同**。

#### 12.2.1 历史口径（2026-12-07 F1，已取代）

用户 23:35 的选择与 §9 D1"取消平台级 tool"方向相反。当时的"终态"模型如下：

| 维度 | 旧 F1 口径（已取代） | 证据/依据 |
| --- | --- | --- |
| tool 全集 | 保留平台级全集与唯一目录顺序，不设域包自带全新 tool | 现状 `cloudAgentOrderDeclaredTools` 按平台全集归一（`cloud_agent_skill_preset.go:145-164`）、`tools/catalog.go:90-105` |
| 域级差异 | 通过**编译期配方**从平台全集选集（哪个域用哪些 tool），沿用现有 presets/配方机制 | 用户裁决"域包只能从平台全集选集（现状，编译期配方）" |
| 缓存键 | 不变，仍按 system+tools 字节哈希 | `cloud_agent_tools.go:78-89` |
| schema 版本/制品 | 维持平台级 v31 + 全集导出与 CI 比对（O2 关闭） | `export-agent-tool-schema`、`cloud_agent_tool_schema_artifact_test.go` |
| agent 编排主体 | 仍从 app 迁出，但**不改造 tool 体系本身** | F3 + 本次收敛 |

**旧口径下关闭的条目**：§9.4 O4（基座级 tool 是否存在）→ 平台全集即基座目录，关闭；§10.5 C1（`tools/catalog.go` 平台工具硬编码违反 D1）→ D1 已收敛，不再视为违反。

#### 12.2.2 现行口径（2026-12-09 裁决，取代上表）

| 维度 | 现行口径 | 相对旧 F1 的变化 |
| --- | --- | --- |
| tool 全集 | **平台全集不存在**；每个业务域各持一份**域级全集**，域取代平台全集的位置 | 从一份平台并集 → N 份域全集；`CloudAgentSupportedToolNames()`（平台并集）失去全集语义 |
| 域级差异 | **允许域包自带 schema 变体**；域下具体事务 / 会话从**所属域全集**选级（选子集），不跨域取工具 | 从"平台全集选集" → "域全集选级"；重新激活 §9 D1/D2 |
| 编译期配方 | 配方带域归属（域命名空间 / 域 ID），按域组织并在域内归一；编译输出只引用所属域全集 | 归一参照系从平台目录序 → 域内顺序表 |
| 缓存键 | system+tools 字节哈希可保留，但**按域隔离键空间**（域 ID 进前缀或哈希输入），配方名仍不进键 | 新增域隔离维度，防跨域串桶 |
| schema 版本/制品 | 每域一份制品与版本号，导出与比对按域组织 | 从平台级 v31 单一制品 → 域级制品族 |
| agent 编排主体 | agent 相关通用机制仍从 app 迁往 `internal/agent/` 第三总目录；**域全集与变体声明归域包**，工具目录 / schema 编译机制归 agent 目录，O3 零豁免不变 | 从"不改造 tool 体系" → tool 体系按域重构，属后续独立施工批次 |

**边界**：本裁决**不影响 F2/F3/F4/F5**；"工具编排不分裂"作为稳定性目标保留，但手段改为域内一致。旧条目 §9.4 O4 与 §10.5 C1 的结论随平台全集作废而失效，需按域重新审视（`plan_update`/`finish_run` 是否无条件注入仍属 tuning，不是拆包阻塞）。**本文只落档裁决，生产代码改造是后续独立施工批次。**

### 12.3 F2 确认后的 Go/Pi 边界（一句话合同）

- **Pi/Node 持有**：基础 agent 能力——会话树、工具调用编排、原生 `compact()`、harness 提示装配、压缩的纯 harness 机制（触发/切点/序列化/摘要编排/合并）。
- **Go 持有**：业务相关部分 + 上游 LLM 能力——授权/审批/计费、模型渠道/凭据/请求校验/任务队列、画布写入、检查点中的业务事实与权威提交、业务域的 tool executor。
- 拒绝两个极端：不把业务/授权搬进 Worker，也不把纯 harness 机制搬进 Go。
- 与 §9.3 压缩边界完全一致，不改。

### 12.4 F3/F4/F5 目录终态与清零路径

**目录三分（F5）**——本文建议的具体落点（命名可施工时定，结构不可变）：

| 总目录 | 放什么 | 消费方向 |
| --- | --- | --- |
| `backend/cmd/server/` | 基础能力装配、组合根、进程级单例（范式 `task_runtime.go`） | 组装一切，不承载业务编排 |
| `backend/internal/<业务域>/`（如 canvas/drama/platform/ecommerce） | 业务消费包，直接 import 能力包门面 | 消费方，不持有能力实现 |
| `backend/internal/<能力域>/`（如 billing/ark/tools/provider/task） | 领域能力包，独立成包 | 被消费方，不做业务编排 |
| `backend/internal/agent/`（**第三总目录，新建**） | agent 特异能力：Pi 桥接、工具目录/schema、上下文装配、压缩检查点、Profile 运行时 | 独特的 agent 域，与业务/能力平级 |

> 注：现有 `agentprofiles`/`agentcontext`/`agentmemory`/`tools` 等已在 `internal` 顶层平铺；F5 要求把"agent 相关"从业务/能力中分出到第三总目录，需在施工中统一归位（如收进 `internal/agent/...`），目录命名与归位是施工决策，但"业务 / 能力 / agent 三分"是硬要求。

**app 清零四步（F3/F4，与 §11.7 一致）**：
1. `cmd/server` 直装域服务与 sink（消除 `app/service.go:254-291` 内部装配）；
2. handler 换窄接口（消除 711 处 `svc.X` 巨面调用）；
3. service 别名改指向域包（消除 652 处 app 引用）；
4. 按 624 文件清单分批迁出：ark 类薄层直接删、billing/task 类中间态搬完逻辑、cloud_agent 主体（261 文件）按 §10.6 单立波次迁往 `internal/agent/`。

### 12.5 通用事件总线：未建，架构收缩 + 进度暂停（澄清项）

用户问"之前 md 提过要建通用事件总线能力包，是不是没做""为什么要决议排除"。二次侦察修正了上一版的定性：**"决议排除"表述过强**。准确说法是——代码确实没做；未施工是**架构收缩（不造第二套 route / 真相源）**与**进度暂停（用户 R15 流程裁决）**的叠加，且**无一份正式否决 ADR**。

#### 12.5.1 为什么不建（架构理由，非"永久否决"）

核心矛盾：**通用总线一旦吞掉业务语义，就会与已定稿的统一 CRUD 单条投递 route 冲突，等于造第二套 route / 真相源 / 事件表 / pub-sub**。

| 理由 | 证据定位 | 原文摘录 |
| --- | --- | --- |
| 不吞业务语义，否则与统一 CRUD 单 route 冲突 | `universal-event-bus-module-proposal.md:20,150` | "若把语义也吞掉，会与已定稿的统一 CRUD `Receipt.Changes` 单条投递 route 冲突，等于造第二套 route"；"不造第二 route：总线只是它的承载通道；禁止在总线里再做一遍 diff/shrink/covers" |
| 画布事件已绑定 revision/scope/去重，是最大障碍 | `canvas-perf-opportunities-recon.md:89` | "不能吞并 `Receipt.Changes` 或 Agent SSE；最大障碍是画布事件已绑定 revision/scope/去重，且统一 CRUD 已定单条投递 route" |
| 通用层只统一根能力，业务语义留域包 | `universal-event-bus-module-proposal.md:20`、`foundational-capability-prerequisites.md:416` | "能统一的只有根能力…业务语义必须留在各域包"；"只统一传输/游标/订阅/scope/去重/心跳；不把业务事件、Agent wake、任务状态机塞进总线" |
| 不造第二真相源 / 发布 route / 事件表 | `pr189-implementation-contract.md:25-28,50-55`、`pr189-d2-independent-review.md:27` | "不新造第二真相源…不新造第二发布 route…不先建第二张事件表" |
| 历史先例：旧 canvas-event-bus 提案因单 route 冲突被合并 | `universal-event-bus-module-proposal.md:151`、`pr189-implementation-contract.md:305` | "曾提议 `canvas-event-bus.ts`…当时因与统一 CRUD 单 route 冲突被合并" |
| 收益仅"中"、优先级 P2 | `canvas-perf-opportunities-recon.md:122` | "P2｜事件总线模块化…收益：中，降低硬编码散落" |

#### 12.5.2 为什么停（进度理由，与架构理由分开）

D3–D5 未施工的直接触发是**用户 R15 的流程裁决**，不是技术否定：

- `pr189-implementation-contract.md:285`（R15）：原话"**d2 做完先暂停然后开 pr**"；"暂停后续功能施工（不启动 D3/D4/D5、不继续总线抽取）"。
- `canvas-frontend-event-consumption.md:212`、`pr189-d2-independent-review.md:16,206`：D3–D5 "暂停，未实施…等待后续指令"。

D1/D2 文档里"不抽通用 eventbus（D3）"（`canvas-command-events-public-read.md:15` 等）是**阶段非目标 / 范围声明**，属施工顺序编排，不是独立论证。

#### 12.5.3 证据语境校正（重要）

上一版把 `foundational-capability-prerequisites.md:377`、`07-observability-tasklog.md:14,224` 的"不新建事件总线 / 不要引入第二套 pub/sub"列为**全局排除**证据——这是**归纳性引用，原始语境更窄**：它出现在 **S7 可观测性与 TaskLog** 专题（发射规则、`observability.Recorder` 聚合导出），针对的是**遥测事件发射**，不是 canvas 业务事件总线。不能据此得出"全系统否决 eventbus"。

#### 12.5.4 用户定位裁决：总线 = 基础能力层 / 统一通道（2026-12-07 23:54）

用户明确表态："总线本身确实只是一个基础能力层作为统一通道。" 这与提案原始边界（`universal-event-bus-module-proposal.md:20`"能统一的只有根能力…业务语义必须留在各域包"）一致，也和 §9.4 / §12.4 的能力包模型吻合。

**关键区分——统一通道 ≠ 统一语义**：

| 层 | 总线（基础能力层）负责 | 域包负责 |
| --- | --- | --- |
| 传输 / 投递 | 统一发布-订阅通道、游标、心跳 | — |
| 订阅治理 | scope、去重、ACK、配对 | — |
| 事件语义 | **不碰**：不做 diff/shrink/covers | `Receipt.Changes` 单 route、Agent wake、任务状态机、画布 revision |

这条区分正是总线能作为"统一通道"而不与单 route 冲突的原因：它统一的是**承载机制**，不是**业务语义**。因此它属于 §12.4 目录三分里的**能力域包**（被消费方），不是 agent 包、不是业务包、也不是 cmd/server 装配。

**对 §12.5 定性的影响**：这个定位**加强**了"未建但架构上成立"的结论——总线的价值定位是清晰的（统一通道、消除各域 SSE 游标/退避散落），障碍只在"如何不吞语义"的边界设计，而非"该不该有总线"。它仍**未授权施工**（R15 暂停 + 无成本收益量化），但不再是"方向存疑"，而是"方向明确、待排期"。

#### 12.5.5 现状与结论

**代码完全没做**：无 `backend/internal/eventbus`、无 `EventBus` 门面、无 `internal/*event*` import、无前端 `lib/event-bus`；`package_roles.go:5-25` 未登记。

**现有替代（各域私有，非统一总线）**：canvas 命令事件 + 投影版本（`commands/document_commit.go:407,477`）、canvas WS+Redis 扇出（`canvas/realtime.go:161-171`）、observability 七类事件聚合（`observability/contract.go:5-56`，无 pub/sub）、Agent/Task 各自 SSE 游标（`handler/agent.go:456` 等）。

**结论**：当前**不列为施工待办**——与终态裁决一致，且"先消费后平台"（`pr189-implementation-contract.md:28`"不先造无人消费的完整传输平台"）是正面口径。但这是**未授权启动**，不是永久否决；没有正式否决 ADR，也没有成本/收益量化。若未来重启（当前无此决议），按 §12.4 F5 落 `backend/internal/eventbus/` 能力域包，只抽传输/游标/订阅/scope/去重/心跳，保留 `Receipt.Changes` 单 route、Agent wake、observability 语义。

### 12.6 本文最终状态

| 章节 | 状态 |
| --- | --- |
| §1–§8 | 侦察事实，保留（证据基线 HEAD `319d401dc` + 新 HEAD `1a36f118a`） |
| §9 | 用户裁决与补充核查；D1/D2 曾被 §12 F1 收敛，**12-09 已重新激活为域级全集 + 域下选级**；§9.4 O3 守卫已落定、O5 关闭 |
| §10 | 新 HEAD 对账；C1 曾因 D1 收敛不再是阻塞，**12-09 平台全集作废后需按域重新审视** |
| §11 | app 残留审计 + 清零路径，被 §12 F3/F4/F5 采纳为终态 |
| §12 | **F2–F5 仍为终态合同**；**§12.1 F1 / §12.2 历史口径已被 2026-12-09 裁决取代**，以 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md) 为准；§12.5 通用事件总线：定位为基础能力层 / 统一通道（统一机制不吞语义），未建、未授权施工，非永久否决 |

**终态一句话（12-09 更新）**：**平台全集作废，改为每业务域一份 tool 全集、域下事务按域选级、允许域级 schema 变体**；Pi 持基础 harness、Go 持业务与 LLM 上游；app 清零，基础能力归 cmd/server、能力包独立成包、业务包直接 import 门面；目录按业务 / 能力 / agent 三分，agent 独占第三总目录（持通用工具目录 / schema 机制，域全集归域包）。tool 体系改造属后续独立施工批次，本文只落档裁决。
