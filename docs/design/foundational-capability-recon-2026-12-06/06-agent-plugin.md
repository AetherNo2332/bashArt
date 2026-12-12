# PR3 基础能力缺口侦察：候选清单与证据

> **现状校正（2026-12-11）**：本文是 2026-12-06 的 Agent 与插件侦察快照。Agent 运行时现落在 `backend/internal/agent/**`（根包 + 45 个子包），画像在 `backend/internal/agentprofiles`，记忆在 `backend/internal/agentmemory`；插件宿主在 `backend/internal/plugincenter/**` 与 `backend/internal/payment/**`。文中 `app/agent_message_dispatch.go` 等路径已随 `internal/app` 删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 日期：2026-12-06
> 工作树：`F:\Trae projects\open-ai-canvas-pr3`
> 分支：`codex/pr3-takeover`
> HEAD：`827416222`
> 性质：只读侦察报告。除本文件外未修改、格式化、暂存或提交任何文件；未运行测试、构建或部署命令。

## 1. 方法与证据边界

### 1.1 方法

- 使用 PowerShell 7 和 `rg` 在 PR3 工作树内做静态源码复核，优先读取入口、调用方、相邻测试和现有设计文档。
- 先读现有设计/实施文档，建立“已覆盖、同源扩展、新发现”的去重基线，再回到源码确认现状；不把文档里的目标写成已实现事实。
- 对每个候选至少保留 2–4 个可直接定位的 `file:line` 证据；行号均指本次复核时的 PR3 工作树。
- 只读检查 `git status --short`，确认工作树里已有他人未提交修改和 untracked 文件；本报告不覆盖、不回滚、不清理这些变更。
- 没有把 codegraph 查询作为证据来源；本报告的结论来自源码、测试和文档的直接阅读。

### 1.2 证据边界

- **静态复核，不是运行验收。** 没有执行 `go test`、`bun test`、`bun run build`、浏览器验收或任何部署命令；因此本报告能证明“代码路径和声明存在缺口”，不能证明“线上已经出现某个用户可见故障”。
- **置信度定义。** 高：源码直接显示矛盾或缺口，且生产调用路径存在；中：路径存在但当前影响受配置/边界限制；中低：结构性风险或未来能力，尚未确认活跃消费者。
- **“受影响消费者”只列生产路径。** 测试夹具、旧 helper、兼容迁移会单独标注，不混入主候选。
- **现有设计文档不是现状证明。** `agentprofiles/README.md`、ADR-0005、editor preset plugin 计划等描述的是目标或待办；本报告以当前源码为准，并明确标出“扩展”还是“新发现”。
- **未确认项明确标注。** 例如运行等待字段是否造成用户可见问题，当前没有找到把 stale `approval` 当活动等待的生产消费者，因此只列为中低置信观察项。
- **不把展示层重复当安全基础能力。** 插件权限中文标签等只影响文案，除非同时承担权限判定，否则不进入主候选。

### 1.3 去重结论

| 既有计划/文档 | 已覆盖内容 | 本报告的处理 |
| --- | --- | --- |
| `docs/design/task-control-plane-construction.md` | identity/authz、OwnerScope、Capability、Grant、task 控制面、ProjectID、SSRF、D2 SessionScope、app 组合根 | Agent Profile/权限模式属于 cloud agent 领域；不并入通用 authz，只作为 Agent 域扩展 |
| `docs/design/tool-receipt-contract-normalization-proposal.md` | 工具回执形态、按工具语义分族、统一出口收缩 | 工具能力元数据（effect/approval/commit）是更上游的一层；与回执提案同源但不重复 |
| `docs/design/universal-event-bus-module-proposal.md` | 传输帧、游标续传、订阅扇出、scope、去重、心跳；明确排除 Agent wake/SSE | 运行等待状态只做 Agent 生命周期不变量，不并入事件总线 |
| `docs/design/partial-consolidation-bypass-audit.md` | A8 前端面板配置“声明多、消费少”；agentprofiles TODO 已做过初筛 | 本报告第 1、2 条是 Agent Profile 运行时接线的具体证据；第 2 条与 A8 同型但对象是服务端 capabilities，不是 `configs/*` |
| ADR-0005 / `docs/plans/editor-preset-plugin-implementation.md` | v2 清单、editorSlots、权限执行的目标与 M1–M3 任务 | 本报告第 4、5 条是“目标已写、执行点未落地/投影不完整”的现状证据，属于扩展 |
| `backend/internal/agentprofiles/README.md` | P3 接线前不被生产引用、待核对 Definition 差异 | 当前源码已部分接线（panel/budgets），但运行时仍以 Definition 为主；本报告把 P3 视为既有计划并补充缺口证据 |

## 2. 候选总表

> 按初步价值排序。共 6 条：第 1–4 条为高置信基础能力缺口；第 5 条为边界项；第 6 条为中低置信观察项。

| # | 缺口/现象 | 源码证据 | 受影响消费者 | 为什么是基础能力而非业务规则 | 风险 | 置信度 | 与现有计划关系 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | Profile 注释声称是“P3 起的唯一业务配置来源”，但运行时仍从硬编码 `AgentDefinition` 冻结工具、权限模式、技能、记忆和交互策略；Profile 的 `SystemTools`、`PinnedSkillIDs`、`ModelRequirements`、`Permissions.Modes` 没有生产运行时消费 | `backend/internal/app/agent_capabilities_view.go:18`、`backend/internal/app/agent_definition_registry.go:44`、`backend/internal/app/cloud_agent_run_create.go:129`、`backend/internal/app/agent_profiles_wiring_test.go:25` | Agent capabilities、运行准入、工具目录、默认技能、系统提示 | 这是“业务配置 → 运行时能力快照”的跨业务合同，所有 canvas/drama/platform Agent 都消费；不是某一个业务的规则 | UI 可能宣称后端不会授予的能力；Profile 改动可能静默不生效；模型要求、交互/记忆策略可能与 UI 不一致 | 高 | 扩展 P3 `agentprofiles` 接线；不属于通用 authz |
| 2 | 后端 capabilities 返回 `defaultPermissionMode`，前端零消费；面板默认自选 `auto`；本地会话记录硬编码 `request_approval`；权限模式枚举和只读规则至少复制在 4 处 | `backend/internal/app/agent_capabilities_view.go:289`、`web/src/sdk/agent/contract.ts:222`、`web/src/components/agent/agent-panel.tsx:272`、`web/src/services/agent/conversation-controller.ts:61` | Agent 面板、会话恢复、运行中权限切换、Profile 校验 | 权限模式是前后端共享的 Agent 策略合同，跨画布/短剧/平台复用；不是页面级交互 | 当前三条 Profile 恰好与前端选择一致；未来 Profile 默认 `request_approval` 且 `auto` 可用时，面板会仍自动选 `auto`；本地记录与服务端 run 快照可能短暂不一致 | 高（当前属潜在漂移） | 扩展 P3；与 `partial-consolidation-bypass-audit.md` 的 A8 同型但对象不同 |
| 3 | 工具“是否写、是否审批、是否落画布、回执族、只读可用性”由多份按工具名的清单分别判定；`canvas_preflight` 文档明确是“批量只读检查”，却被标成 `writeOnly`；`canvas` 可写却被 CLI 标为 `read`；`canvas_build_board` 进入审批写名单但不在画布写名单 | `backend/internal/app/agent_tool_registry.go:16`、`backend/internal/app/agent_tool_catalog.go:90`、`backend/internal/app/cloud_agent_tools.go:290`、`backend/internal/agentreceipt/receipt.go:27` | 审批闸门、只读过滤、工具回执、CLI `tool list`、读缓存失效 | 工具能力元数据是 Agent 工具协议的一部分，新增/改名/组合工具都要用；不是单个工具的业务实现 | 新工具只改一处会漏审批、漏只读过滤、漏回执投影或把 CLI kind 标错；同类工具可能一边被审批、一边未被识别为画布写 | 高（结构漂移确认；当前多为边界/展示影响） | 新发现；与 tool receipt 提案同源但不同层，不应合并 |
| 4 | 插件权限只有声明和纯判定：manifest 接受任意字符串、不校验权限枚举；`pluginMayRenderEditorSlot` 等函数没有生产调用者；asset source/自动上传只把权限 Set 传进上下文，不执行检查；editor slot 注册不校验权限 | `backend/internal/protocol/types.go:238`、`backend/internal/protocol/manifest.go:269`、`web/src/lib/plugins/plugin-registry.ts:25`、`web/src/services/plugin-host.ts:7` | 插件中心、Prompt Optimizer、Eagle 素材源、自动上传、editor slots | 插件权限是宿主与第三方插件之间的安全边界，所有 contribution 共享；不是某一个插件的功能 | 外部插件可以声明/使用未声明能力；editor slot 可无权限渲染；文档写“没有权限的 contribution 不会被激活”，但代码没有执行层 | 高（执行缺口确认；当前外部插件未开放，影响面受限） | 扩展 ADR-0005 / editor preset plugin 计划 M1–M3 |
| 5 | 后端接受 `yingce.plugin/v2`，但 `ManifestContributions` 没有 `editorSlots`，API view 固定回 `yingce.plugin/v1`；前端 v2 类型只能从后端拿到 v1 清单 | `backend/internal/protocol/types.go:331`、`backend/internal/app/protocol_plugins.go:851`、`web/src/lib/plugins/plugin-types.ts:23`、`web/src/lib/plugins/plugin-registry.ts:63` | 插件中心远程插件、未来外部 editor 插件、统一 manifest 合同 | manifest 版本投影是宿主合同；所有上传插件都经过它，不是某个插件的业务字段 | v2 信息被静默丢弃；外部 editor 插件无法通过后端路径获得插槽；前后端对同一 manifest 的理解不一致 | 中低（当前内置 editor-shell 走 Web 静态注册，不是活跃数据丢失） | 边界项；若外部 v2 插件不在当前范围，可暂缓 |
| 6 | 运行等待字段 `runtimePhase/waitKind/waitId/waitReason` 由多条路径直接赋值；审批批准只把 `status` 改成 `running`，checkpoint 只负责写 `waiting_approval`，没有统一清理；无集中状态转移 | `backend/internal/app/cloud_agent_checkpoint.go:173`、`backend/internal/app/cloud_agent_run_control.go:141`、`backend/internal/app/cloud_agent_director_preview.go:87`、`backend/internal/app/cloud_agent_worker_recovery.go:243` | run view / SSE、conversation list、director recovery、watchdog | 运行等待状态是所有 Agent 运行共享的生命周期不变量，不是某个工作流的业务状态 | 审批通过后到 Worker 下次 phase 上报前，等待字段可能残留；目前未找到把它当活动等待的生产消费者，但 UI/恢复逻辑存在未来踩坑面 | 中低（未确认用户可见影响） | 新发现；不要并入 universal event bus（Agent wake/SSE 已排除） |

## 3. 候选详情与最小基础能力

### 3.1 Agent Profile 与运行时 Definition 的双真相

**现状**

- `agent_capabilities_view.go:18` 的注释写的是“P3 起的唯一业务配置来源；加载失败时保留 nil，能力视图回退到现有 Definition 映射”。
- 实际运行时入口 `cloud_agent_run_create.go:129` 仍调用 `ResolveAgentDefinition`，把 `definition.ReadOnly` 冻结进请求；`compileAgentRunCapabilityDirectory` 继续从 `draft.definition` 编译工具目录。
- `agent_definition_registry.go:44` 在 `init()` 里硬编码 canvas/drama/platform 的工具列表、默认技能 scope、只读性、交互/记忆策略。
- `agent_capabilities_view.go:178` 的 `permissionModes` 硬编码为 `request_approval|auto`；`:190` 的 `ModelRequirements` 硬编码 `Text/ToolCalling/StreamOutput=true`，只有 canvas 额外 `Vision=true`；`:187-191` 的 `Skills`、`BusinessTools`、`InteractionPolicy`、`MemoryPolicy` 来自 Definition。
- `agentPanelSurface`（`:262`）确实优先从 Profile 投影 panel/features/budgets，但只覆盖 UI 面；运行时的工具、权限模式、技能和模型要求没有同源。
- `agent_profiles_wiring_test.go:25` 只比对 `BusinessType`、`ReadOnly`、`BusinessTools`，没有比对权限模式、默认模式、技能、记忆、交互、system tools、features、model requirements、budgets。

**为什么是基础能力**

这不是某个业务的配置字段，而是“声明式 Profile → 运行时能力快照”的统一合同。只要还存在第二套 `AgentDefinition`，任何新业务 Agent 都要同时改两处；UI、准入、工具目录、技能默认层和提示词会出现不同步。

**最小基础能力**

- 引入不可变的 `AgentRuntimeDescriptor` / `AgentCapabilitySpec`，由 Profile 在启动时生成并校验；运行时只冻结、只消费这份快照。
- `AgentDefinition` 退化为查找键或旧路径回退，不再作为第二业务真相。
- 合同测试必须覆盖 Profile 的每个字段：要么被快照消费，要么显式标注 unsupported；不能只比对 3 个字段。

**边界**

- 本项是 P3 接线的扩展，不是新通用 authz；Agent 权限模式、写审批仍留在 cloud agent 领域，符合 `task-control-plane-construction.md:219,227-228` 的边界。
- 未运行 `go test`，因此不能宣称当前接线测试通过或失败；结论仅来自源码比对。

### 3.2 Agent 权限模式与默认模式

**现状**

- 后端 `agent_capabilities_view.go:289` 把 `profile.Permissions.DefaultMode` 放进 `budgets.defaultPermissionMode`；前端 `contract.ts:222` 定义了 `AgentBudgets.defaultPermissionMode`。
- 全 `web/src` 的 `rg defaultPermissionMode` 只命中合同定义，没有消费点；`agent-panel.tsx:272` 的初始化逻辑是“有 auto 就选 auto，否则取第一个模式”，没有读服务端默认值。
- `conversation-controller.ts:61`、`:359`、`:804` 在新会话/恢复记录时硬编码 `request_approval`；服务端 run 快照回填（`:979`）之后才可能修正。
- 模式字面量和规则分散在：`cloud_agent_permission.go:41`、`cloud_agent_request_validate.go:52`、`agentprofiles/validate.go:28`、`agent_tool_registry.go:284`；前端 `contract.ts:4` 还有一份 union。
- `agentRunPermissionPermitted`（`agent_tool_registry.go:284`）又按 platform/drama/只读 profile 判断 `auto` 是否允许，规则与 Profile 校验不是同一处。

**为什么是基础能力**

权限模式决定工具是否进入审批、是否允许自动执行，是跨页面、跨会话、跨业务的共享策略；默认值解析、合法模式集合和只读约束不应由每个页面/控制器各写一份。

**最小基础能力**

- 一个 Agent 域内的 `AgentPermissionPolicy`：模式常量、合法集合、默认模式解析、Profile/业务类型/只读约束、前后端合同。
- 固定优先级：运行中状态 > 会话持久配置 > 服务端 Profile 默认 > 安全默认。
- 前端删除硬编码 `request_approval` 占位；本地旧 `read_only` 迁移保留在存储层，不扩散到策略层。

**边界**

- 当前 `canvas.default` 的 `defaultMode` 是 `auto`，drama/platform 是只读且只有 `request_approval`，所以现有三条 Profile 下前端“有 auto 选 auto”恰好没有暴露错误；这是合同缺口，不是已确认的全量线上故障。
- 不并入通用 authz；`task-control-plane-construction.md` 明确 Agent 权限模式属于 cloud agent 领域。

### 3.3 工具能力元数据分散

**现状**

- `agent_tool_registry.go:16` 的注册项已有 `writeOnly`、`readOnlySchema`、`allowed`、`execute`；`agent_tool_catalog.go:90` 又按工具名在 switch 里设置 `writeOnly` 和条件可用性。
- `cloud_agent_tools.go:290` 的 `cloudAgentWrite` 是“需要审批的写入类工具”；`:306` 的 `cloudAgentCanvasWriteTool` 是“调用返回即表示已经落到画布上”的另一套名单。
- `agentreceipt/receipt.go:27` 还有第三套 `writeTools` 回执族名单；`cloud_agent_tool_categories.go:22` 还有第四套分类表。
- 具体矛盾一：`agent_tool_catalog.go:122-123` 把 `canvas_preflight` 和 `canvas_build_board` 等一起标成 `writeOnly`，但 `agent-tool-descriptions.md:407` 明确写 `canvas_preflight` 是“批量只读检查”；同时 `cloud_agent_tools.go:290` 的审批写名单不包含 `canvas_preflight`。
- 具体矛盾二：`cloud_agent_canvas_command_write.go:34-51` 会动态编译 canvas 命令并报告是否含写；但 `cloud_agent_canvas_cli_tool.go:83-87` 只用静态名单判断 CLI kind，`canvas` 不在 `cloudAgentWrite`/`cloudAgentCanvasWriteTool` 中，所以 `tool list` 会把可写的 `canvas` 标成 `read`。
- 具体矛盾三：`cloud_agent_tools.go:291` 把 `canvas_build_board` 放进审批写，但 `:306-313` 的画布写名单不包含它；`agentreceipt/receipt.go:36` 又把 `canvas_build_board` 放进写回执族。三个“写”语义各自回答不同问题，但没有一个结构化能力位统一表达。

**为什么是基础能力**

新增、改名、组合一个工具时，审批、只读过滤、回执投影、CLI 展示、读缓存失效都必须同步。把“effect/approval/commit”固定在注册表里，是工具协议层能力，不是某个工具的业务逻辑。

**最小基础能力**

- 在 `agentToolRegistration` 增加结构化能力位：`effect(read/write/generate/control)`、`approval(never/always/by_mode)`、`commit(canvas/generation/other)`、schema variants、业务归属和条件可用性。
- 由注册表派生 `writeOnly`、`cloudAgentWrite`、`cloudAgentCanvasWriteTool`、`agentreceipt.Classify`、工具分类、CLI kind 和读缓存失效；执行器仍留在 app。
- 为 `canvas` 这类复合命令保留“按编译结果动态判定”的能力，但把默认 kind 和动态覆盖规则放在同一份元数据里。

**边界**

- 当前用户可见影响主要是 CLI kind、只读 profile 的可用工具和回执口径；没有据此宣称已有越权写入。真正的风险在新增工具时漏改名单。
- 与 `tool-receipt-contract-normalization-proposal.md` 同源但不同层：回执提案解决“给模型看什么”，本项解决“工具是什么/何时审批/是否落画布”；不要合并成一个包。

### 3.4 插件权限没有执行宿主

**现状**

- 后端 `protocol.Manifest.Permissions` 是 `[]string`（`protocol/types.go:238`）；`ValidateManifest`（`protocol/manifest.go:269`）校验了 API version、metadata、provider/payment 字段，但没有权限枚举白名单或 contribution → 权限一致性校验。
- 前端 `plugin-registry.ts:25` 只检查权限重复；`plugin-host.ts:7,17` 只把权限放进 Set，并在文本模型调用处检查 `ai.text`。
- `external-asset-sources.ts:29-45` 创建 asset source 时把 `permissions: new Set(...)` 传进上下文，但没有 `asset.read/search/import/upload` 检查；`:53-92` 自动上传生成结果也没有权限断言。
- `plugin-permission-check.ts` 有 fail-closed 的纯判定函数（`:42` 的 `pluginMayRenderEditorSlot`、`:55` 的 `assertEditorPermission`），但全 `web/src` 没有生产调用者；`editor-slot-registry.ts:46` 注册插槽时也不校验权限。
- `plugin-development-guide.md` 写“没有对应权限的 contribution 不会被激活”，与当前执行层不一致。

**为什么是基础能力**

这是宿主与第三方插件之间的安全边界：manifest 声明、宿主服务、asset source、editor slot 渲染都要走同一个权限检查。它不是某个插件的功能，也不能靠每个插件自己自觉。

**最小基础能力**

- 一个 `PluginCapabilityRegistry` / `PluginHost`：版本化权限枚举、contribution → 所需权限映射、manifest 校验（前后端同源）、宿主服务统一 `requirePermission`。
- asset source、自动上传、editor slot 渲染、命令代发都调用同一检查；未知权限/缺失权限 fail-closed。
- 后端至少验证权限值属于当前 API 版本的合法集合；外部插件未开放前也要把合同定死。

**边界**

- 当前插件多为内置/trusted，外部插件安装尚未开放，所以影响面受限；但权限执行层缺失会在外部插件开放时直接变成安全边界问题。
- 不要把它和 Agent 工具权限合并；两者主体、生命周期和失败语义不同。

### 3.5 v2 manifest 投影（边界项）

**现状**

- 后端 `protocol.Manifest` 接受 `yingce.plugin/v2`（`protocol/manifest.go:277`），但 `ManifestContributions`（`protocol/types.go:331`）没有 `editorSlots` 字段。
- `protocol_plugins.go:851-855` 构造 view 时固定 `APIVersion: "yingce.plugin/v1"`，`Contributes` 直接使用后端结构，因此 v2 的 editorSlots 不会出现在 API view。
- 前端 `plugin-types.ts:23-31` 定义 v2 清单和 editorSlots；`plugin-registry.ts:63-65` 只在 `apiVersion === "yingce.plugin/v2"` 时提取 editorSlots。
- `web/src/services/api/plugins.ts:5` 的 `BackendPlugin.manifest` 仍类型为 v1 `PluginManifest`；当前内置 editor-shell 在 `web/src/lib/plugins/builtin/editor/editor-shell.tsx:16` 直接静态注册，不经过后端插件中心。

**为什么是基础能力**

manifest 版本投影是宿主合同：所有上传插件都经过同一 view/registry。如果 v2 字段被静默丢弃，未来外部 editor 插件无法通过统一路径工作。

**最小基础能力**

- 二选一：让 `PluginManifestView` 保留 `apiVersion`、权限枚举和 `editorSlots`；或显式声明后端插件中心仅支持 v1 并拒绝 v2，而不是静默降级。
- 用同一份投影函数和合同测试覆盖 `v1`/`v2`，不要让后端结构、API 类型、前端类型各演一套。

**边界**

- 当前上传包定位是 provider-only，editor 预设是 Web 静态插件；所以这不是活跃数据丢失，只是统一 manifest 合同的边界缺口。若外部 v2 插件不在当前范围，可暂缓。

### 3.6 运行等待状态转移（中低置信观察项）

**现状**

- `cloud_agent_checkpoint.go:173-177` 只在 `run.Status == "waiting_approval" && state.Approval != nil` 时写 `RuntimePhase/WaitKind/WaitID/WaitReason`，没有在 `running` 时清理。
- `cloud_agent_run_control.go:141` 审批批准后把 `current.Status = "running"`，但没有显式清空 wait 字段；`cloud_agent_run_output.go:30` 又原样返回这些字段。
- `cloud_agent_director_preview.go:87`、`:103`、`:163` 和 `cloud_agent_worker_recovery.go:243-246` 各自直接赋值 waiting/running 字段；`agent_scheduler.go:97-122` 的 Worker phase 上报是另一条写入路径。
- 当前未找到把 stale `approval` 当活动等待的生产消费者：`agent-panel.tsx:63-68` 主要按 `status` 和 `waiting_model/tool/resource` 展示；`agent-director-recovery.ts:20` 只认 `director_preview`；`cloud_agent_run_output.go:87` 也只认 `director_preview`。

**为什么是基础能力**

运行等待状态是所有 Agent 运行共享的生命周期不变量；如果每个路径各自赋值，后续新增 UI、watchdog 或恢复逻辑很容易把陈旧字段当活动状态。

**最小基础能力**

- 一个 `AgentRunStateTransition` helper/类型，集中管理 terminal、running、waiting 的 `status/runtimePhase/waitKind/waitId/waitReason` 清空规则。
- 补审批批准/拒绝、checkpoint、worker recovery、director preview 的状态转移测试。
- 不碰 wake/SSE 传输；这与 universal event bus 的边界无关。

**边界**

- 因为未确认用户可见影响，本项不建议单独抽包；先做不变量测试和集中 helper，等出现真实消费者问题再升级。

## 4. 看过但不建议抽包

1. **`cloud_agent_skill_selection.go:169` 的硬编码 canvas 技能层**
   生产新 run 走 `cloud_agent_run_create.go:342` → `isolatedAgentSkillSelection`，后者使用 `draft.definition`；`resolveRunSkills` 目前只见测试调用者。更像旧 helper 清理，不是基础能力包。

2. **Agent Worker 的 `allowed` 布尔和 capability directory**
   `agent/src/session-tools.ts:42`、`agent/src/capability-directory.ts:22-37` 只是镜像/校验 Go 冻结目录；后端仍在 `agent_tool_registry.go:242-255` 再授权。不要把授权引擎搬到 Worker。

3. **前端 `read_only` 兼容映射**
   `web/src/services/agent/conversation-storage.ts:267` 明确把旧 `read_only` 映射为 `request_approval`。这是兼容迁移，不值得为它另建通用权限包；策略层只需消费迁移后的值。

4. **插件权限中文标签重复**
   `web/src/pages/plugins/index.tsx:47-58` 与 `web/src/pages/plugins/plugin-documentation.ts:3-13` 各一份标签，且缺少 payment/media/usage/timeline 标签。属于展示层；如需收敛做共享 label map 即可，不是安全基础能力。

5. **媒体 `auto` 分支**
   `cloud_agent_write_approval.go:36` 的 `generate_media` auto 直提与 `cloud_agent_tool_dispatch.go:174` 的“媒体总进审批函数”一致，是显式设计，不是绕过；不作为缺陷上报。

## 5. 已读文档

- `docs/design/task-control-plane-construction.md`
- `docs/design/partial-consolidation-bypass-audit.md`
- `docs/design/universal-event-bus-module-proposal.md`
- `docs/design/tool-receipt-contract-normalization-proposal.md`
- `docs/design/task-module-independence-assessment.md`
- `docs/design/user-diagnostic-bundle.mdx`
- `docs/design/command-engine-generate-effect-plan.md`
- `backend/internal/agentprofiles/README.md`
- `docs/adr/0005-editor-preset-plugin-architecture.md`（相关段落）
- `docs/plans/editor-preset-plugin-implementation.md`（相关段落）
- `web/src/pages/plugins/plugin-development-guide.md`

## 6. 结论摘要

- 最高优先：第 1 条（Agent Profile/Definition 双真相）和第 2 条（权限默认模式与枚举分散），它们直接影响运行准入和 UI 声明一致性。
- 第 3 条（工具能力元数据）是新增工具时最容易被漏改的基础层；建议先做注册表结构化，再让审批/回执/CLI 派生。
- 第 4 条（插件权限宿主）在外部插件开放前应补齐；当前影响面受内置/trusted 插件限制。
- 第 5 条是统一 manifest 的边界项，可随外部 v2 插件范围决定；第 6 条先补状态转移测试，不建议单独抽包。
- 不把上述任何一条并入通用 `authz`、tool receipt 契约或 universal event bus；它们分别属于 Agent 配置、工具能力、插件宿主和运行生命周期。

