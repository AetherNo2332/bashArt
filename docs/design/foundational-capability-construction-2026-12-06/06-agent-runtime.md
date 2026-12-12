# S6 Agent 运行时能力施工文档

> **现状校正（2026-12-11）**：本文是 S6 施工合同快照，「`internal/app` 只保留组合根」已完结——该目录于 step 18（`9aada8da2`）删除。Agent 运行时现落在 `backend/internal/agent/**`（根 `doc.go` + `ports.go` 与 45 个子包：runtime、pi、tool、receipt、context、memory、profiles 等），画像在 `backend/internal/agentprofiles`。包规则：Agent 根包与全部子包不得 import business_domain（守卫 `agent_domain_dependency`），导出 API 不得暴露非类型化 map（`untyped_protocol_map`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察依据：[Agent 与插件](../foundational-capability-recon-2026-12-06/06-agent-plugin.md)、[前端平台](../foundational-capability-recon-2026-12-06/05-frontend-platform.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `02d593c8a`
> 状态：施工规划。本文只定义目标合同、切片顺序和门禁，不改生产代码，不要求现在运行 test、build、lint 或迁移。

## 1. 目标、非目标与主要落点

### 1.1 目标

S6 把 Agent 运行时能力从“Profile 声明、Definition 硬编码、按工具名的多份名单、分散的等待字段写入”收口为一组可验证的 Agent 域合同：

1. `Profile` 在启动时生成不可变 `AgentRuntimeDescriptor`，运行时只消费描述符；`AgentDefinition` 退化为旧运行查找键或迁移期只读适配器，不再是第二业务真相。
2. `AgentPermissionPolicy` 统一权限模式常量、合法集合、只读约束、默认模式解析和前后端消费契约。Agent 权限留在 Agent 域，不并入 `identity` / `authz`。
3. `ToolCapability` 用结构化元数据表达 `effect`、`approval`、`commit`、`schema variants`、`availability`，由它派生 `writeOnly`、审批、回执族、CLI kind 和读缓存策略；删除按工具名维护的多份名单。
4. `RunStateTransition` 统一 `status`、`runtimePhase`、`waitKind`、`waitId`、`waitReason` 的转移，保证进入 `running` 或终态时清空等待字段，并保留 director preview、审批等更高优先级等待。
5. 全字段合同测试保证 `Profile` 的每个字段要么被描述符或真实消费者使用，要么显式标记 `unsupported` 并登记退出债务；新增字段不能静默失效。
6. `internal/app` 只保留组合根和旧路径调用点适配。新的描述符、权限、工具能力、状态转移实现不得放 `internal/app/...`。

### 1.2 非目标

- 不写通用 `identity` / `authz`、Principal、Grant、OwnerScope 或对象授权内核。
- 不写插件权限宿主（S8）、插件 manifest 或前端 plugin host。
- 不写前端 Agent 面板、会话控制器、权限选择器或展示组件（S9b）；本文只冻结服务端 wire 合同和消费规则。
- 不写 cloud agent wake、SSE、事件总线、worker 领取或调度协议。
- 不重做 task 控制面、`durablejob`、计费、媒体生成协议或 provider 协议。
- 不为旧 `AgentDefinition` 增加长期双真相；迁移窗口只允许一个明确可删除的只读适配器。
- 不把工具执行器、参数校验、回执正文、画布写入实现搬进元数据层。

### 1.3 主要落点与保护路径

| 范围 | 允许改动 | 说明 |
| --- | --- | --- |
| `backend/internal/agentprofiles/**` | 新增描述符、权限策略、工具能力、运行状态转移和合同测试 | S6 的主实现落点；不得 import `internal/app`、`repository`、`database`、`handler`、`service`。 |
| `backend/internal/agentreceipt/**` | 删除按工具名的回执族名单，改为消费上游 `ReceiptFamily` | 只改回执契约层，不承载审批、画布写入或工具执行。 |
| Agent 域后端文件 | `agent_capabilities_view.go`、`agent_definition_registry.go`、`agent_tool_registry.go`、`agent_tool_catalog.go`、`cloud_agent_permission.go`、`cloud_agent_request_validate.go`、`cloud_agent_run_create.go`、`cloud_agent_run_state.go`、`cloud_agent_checkpoint.go`、`cloud_agent_run_control.go`、`cloud_agent_director_preview.go`、`cloud_agent_worker_recovery.go`、`cloud_agent_media_batch_completion.go`、`cloud_agent_generations.go`、`cloud_agent_canvas_cli_tool.go`、`cloud_agent_read_cache.go`、`cloud_agent_tools.go`、`agent_tool_categories.go`、相关测试 | 只做调用点适配：删除旧判断，改为调用 `agentprofiles` 合同方法；不新增规则实现。 |
| `backend/internal/architecture/**` | 汇总阶段新增守卫规则 | S6 切片只提出规则，不在本面直接改；由汇总阶段统一落盘。 |
| `web/src/**` | 禁止 | 前端消费由 S9b 实施；本文只给合同和验收清单。 |
| `backend/internal/identity/**`、`backend/internal/authz/**` | 禁止 | Agent 权限模式不是通用 authz capability。 |
| `backend/internal/protocol/**`、`web/src/lib/plugins/**` | 禁止 | 插件权限属于 S8。 |
| `agent/**` Worker、wake/SSE、事件总线 | 禁止 | 不属于 S6；工具能力元数据只影响 Go 侧冻结目录和回执，不改 Worker 协议。 |

## 2. 依赖与接口冻结点

### 2.1 上游依赖

| 依赖面 | 冻结接口 | S6 的消费方式 |
| --- | --- | --- |
| S1 API 错误 / reason | 现有 `kernel.AppError` 与 `{code,data,msg,reason}` 投影 | Agent 域只新增 reason 字符串，不新建 envelope、不解析 `msg`。 |
| S5 配置 / 策略 | 请求级 `PolicySnapshot` 或等价只读视图 | 描述符只承载 Profile 静态声明；web search 可用性、step 上限、worker 策略仍从策略快照读取，不写进描述符。 |
| identity / authz | 对象归属授权入口 | Profile 的 `authorizer` 只作为 key；app 组合根映射到现有对象授权器。Agent 权限模式、工具审批不进入 authz。 |
| S9b 前端展示 | `capabilities.permission` 与 `capabilities.panel.controls` | 本文冻结 wire；S9b 删除前端硬编码 `auto` / `request_approval` 并消费默认模式。 |
| S8 插件权限 | 无共享类型 | 插件 permission 与 Agent tool capability 主体、生命周期、失败语义不同，禁止合并。 |
| S3 durablejob | 无 | run 状态转移不是 job claim/lease；不引入第二套任务控制面。 |

### 2.2 必须冻结的合同

1. `AgentRuntimeDescriptor`：不可变、可哈希、只读访问器；字段来源可追溯到 `Profile` 和 `ToolCatalog`。
2. `AgentPermissionPolicy`：模式常量、合法集合、默认模式、只读约束、切换规则。
3. `ToolCapability`：`effect`、`approval`、`commit`、`schema variants`、`availability`，以及派生 getter。
4. `RunStateTransition`：状态、阶段、等待字段的唯一写入规则。
5. `DescriptorRef`：写入 `AgentCapabilitySnapshot` 的描述符 ID、版本、哈希、权限策略版本、工具目录版本。
6. Agent 域 reason：`agent_runtime_descriptor_invalid`、`agent_permission_mode_not_allowed`、`agent_tool_capability_invalid`、`agent_run_state_transition_invalid`；沿用现有 `agent_capability_directory_unavailable`。
7. wire 合同：`capabilities.permission.{modes,defaultMode,policyVersion}` 为规范字段；`permissionModes` 和 `budgets.defaultPermissionMode` 是迁移期别名。

### 2.3 包落点与依赖方向

```text
backend/internal/agentprofiles
  runtime_descriptor.go      Profile -> AgentRuntimeDescriptor
  runtime_registry.go        不可变注册表与 DescriptorRef 解析
  permission_policy.go       AgentPermissionPolicy
  tool_capability.go         ToolCapability 与派生规则
  run_state.go               RunStateTransition
  *_contract_test.go         全字段、权限、工具、状态合同测试

backend/internal/agentreceipt
  只消费调用方传入的 ReceiptFamily；不再按工具名分类

backend/internal/app
  组合根：注入 ToolCatalog、对象授权器、PolicySnapshot
  调用点：调用 agentprofiles 合同方法；不新增规则实现
```

- `agentprofiles` 不 import `internal/app`、`repository`、`database`、`handler`、`service`；包角色已登记为 `domain`（`backend/internal/architecture/package_roles.go`）。
- `agentprofiles` 需要工具目录时只依赖本包定义的 `ToolCatalog` 接口；由 app 组合根实现并注入。
- `ToolCapability.Availability` 使用中性的 `AvailabilityContext`（业务类型、readOnly、vision、webSearch、shortplay、contextScope），不直接引用 `CloudAgentRequest`，避免反向依赖。
- 如果 `agentprofiles` 继续增长，只允许在 `agentprofiles/` 下拆子包（如 `agentprofiles/runstate`），由顶层包角色继承 `domain`；不得新建第三个 Agent 定义顶层包。

## 3. 现状与根因

| 缺口 | 现状证据 | 根因 |
| --- | --- | --- |
| Profile 与 Definition 双真相 | `agentprofiles` 注释称 Profile 是唯一来源，但 `cloud_agent_run_create.go` 仍 `ResolveAgentDefinition`；`agent_definition_registry.go` 在 `init()` 硬编码三业务工具、只读、技能和交互策略；`agent_capabilities_view.go` 硬编码权限模式与模型要求。 | 没有“声明式 Profile -> 不可变运行时快照”的单一构建点；UI 投影和运行准入各读一套。 |
| 权限模式与默认值分散 | 后端 `agent_capabilities_view.go` 返回 `budgets.defaultPermissionMode`；前端 `contract.ts` 有类型但零消费；`agent-panel.tsx` 按“有 auto 就选 auto”；`conversation-controller.ts` 新会话硬编码 `request_approval`；模式字面量散落在 `cloud_agent_permission.go`、`cloud_agent_request_validate.go`、`agentprofiles/validate.go`、`agent_tool_registry.go`。 | 没有 Agent 域权限策略对象；默认值优先级未定义，前端只能猜。 |
| 工具能力按名字多份维护 | `agent_tool_registry.go` 的 `writeOnly`、`agent_tool_catalog.go` 的条件写入、`cloud_agent_tools.go` 的 `cloudAgentWrite` / `cloudAgentCanvasWriteTool`、`agentreceipt/receipt.go` 的 `writeTools`、`cloud_agent_read_cache.go` 的只读/可缓存名单、`cloud_agent_canvas_cli_tool.go` 的 CLI kind 各自判断。 | 工具协议缺少结构化能力位；新增或改名工具必须同时改多处，已经出现 `canvas_preflight`、`canvas`、`canvas_build_board` 漂移。 |
| run 等待字段分散写入 | `cloud_agent_checkpoint.go` 只在 `waiting_approval` 时写等待字段；`cloud_agent_run_control.go` 审批通过只改 `status=running`；`cloud_agent_director_preview.go`、`cloud_agent_worker_recovery.go`、`cloud_agent_media_batch_completion.go`、`cloud_agent_generations.go` 各自赋值；`agent_scheduler.go` 的 Worker phase 上报是另一条写入路径。 | 没有单一状态转移 helper；进入 running/terminal 时是否清空等待字段靠调用方自觉。 |

## 4. 目标合同

### 4.1 AgentRuntimeDescriptor

逻辑形状如下；实现应使用未导出字段和只读访问器，避免调用方修改切片或 map：

```go
type AgentRuntimeDescriptor struct {
    SchemaVersion string
    ID            string
    Version       int
    BusinessType  string
    IsDefault     bool
    AuthorizerKey string

    Tools             ToolPolicy
    Prompts           PromptPolicy
    Permission        AgentPermissionPolicy
    Budgets           BudgetPolicy
    Skills            SkillPolicy
    ModelRequirements ModelRequirements
    Panel             PanelPolicy

    ToolCatalogVersion string
    DescriptorHash     string
}

type ToolPolicy struct {
    ReadOnly      bool
    BusinessTools []string
    SystemTools   SystemToolPolicy
    Features      FeaturePolicy
}

type SystemToolPolicy struct {
    PlanUpdate bool
    FinishRun  bool
    AskUser    bool
    SkillRead  bool
}

type FeaturePolicy struct {
    VisionFromModel     bool
    WebSearch           bool
    ShortplayFromCanvas bool
}
```

构建规则：

1. `BuildRuntimeDescriptor(compiled CompiledProfile, catalog ToolCatalog) (AgentRuntimeDescriptor, error)` 是唯一入口。
2. 构建时完成跨引用校验：业务工具存在、业务归属匹配、只读 Profile 不含写工具、系统工具与交互策略一致、schema variant 与工具能力一致。
3. `BusinessTools`、`Modes`、`DefaultScopes`、`PinnedSkillIDs`、`Slots`、`ContextScopes` 必须排序或按 Profile 声明顺序克隆；访问器返回副本。
4. `DescriptorHash = sha256(canonicalJSON(descriptorWithoutHash) + profileHash + toolCatalogVersion + permissionPolicyVersion)`；两次加载、不同 map 迭代顺序必须得到同一哈希。
5. 描述符只承载静态 Profile；web search 是否启用、step 上限、worker 策略、模型渠道能力等动态事实由请求级 `PolicySnapshot` 提供，构建时不读取 env 或数据库。
6. `AgentRuntimeRegistry.Resolve(businessType, id)` 返回最新描述符；`ResolveRef(DescriptorRef)` 只解析冻结引用，不允许回退到实时 Profile。

`ToolCatalog` 接口由 `agentprofiles` 定义：

```go
type ToolCatalog interface {
    Capability(name string) (ToolCapability, bool)
    Names() []string
    Version() string
}
```

app 组合根用现有 schema、executor、`readOnlySchema` 和 order 实现该接口；`agentprofiles` 只持有元数据和校验规则。

### 4.2 全字段合同测试

测试目标不是“结构体字段都被赋值”，而是每个字段都有明确处置：

- `consumed`：描述符或真实运行时消费者读取该字段，并有行为断言。
- `wire-only`：后端投影到 capabilities wire，消费者是 S9b 前端；本面只保证字段被发出且值正确。
- `unsupported`：当前明确不消费；必须在生产 Profile 中保持零值/关闭，并登记债务 ID、原因和退出条件。

测试机制：

1. 生产代码维护 `profileFieldDispositions` 表，键为 Go 字段路径（如 `Profile.Tools.SystemTools.PlanUpdate`）。
2. 合同测试用反射遍历 `Profile` 的全部导出字段和嵌套结构，检查每个路径都在表中；新增字段未登记即失败，删除字段留下陈旧条目也失败。
3. 对每个 `consumed` 字段，测试表提供断言：描述符访问器等于 Profile 值，或真实消费者行为随字段变化。
4. 对每个 `unsupported` 字段，测试所有内置 Profile 必须为零值/关闭；否则 `ValidateProfile` 失败，防止“声明支持但运行时不生效”。
5. 合同测试同时固定 `DescriptorHash`、wire JSON 和 `DescriptorRef` 的稳定性。

| Profile 字段 | 处置 | 消费者 / 原因 |
| --- | --- | --- |
| `schemaVersion`、`id`、`version`、`businessType`、`isDefault` | consumed | 描述符身份、注册表默认选择和冻结引用。 |
| `authorizer` | consumed | 描述符 `AuthorizerKey`；app 组合根映射到现有对象授权器。 |
| `tools.readOnly`、`tools.businessTools` | consumed | 工具目录裁剪、只读约束和准入校验。 |
| `tools.systemTools.planUpdate`、`finishRun`、`askUser`、`skillRead` | consumed | 系统工具披露；`askUser` 与 `permissions.interactionPolicy` 必须一致。 |
| `tools.features.visionFromModel`、`webSearch`、`shortplayFromCanvas` | consumed | 工具可用性；分别与模型 vision、策略 web search、画布 shortplay 事实取与。 |
| `prompts.compilerVersion` | consumed | 提示词策略快照版本；不匹配时 fail closed。 |
| `prompts.systemFragments` 及 `when.permissionModeIn`、`permissionModeNotIn`、`featureEnabled` | consumed | 系统提示片段编译；补齐 `shortplayFromCanvas` 条件分支。 |
| `prompts.dynamicContext.builders` | consumed | 动态上下文注入器；`canvas_catalog`、`drama_episode`、`scope_memory` 各对应一个受保护来源。 |
| `prompts.dynamicContext.includeSharedPreferences` | consumed | 条件注入共享偏好；删除当前 `_ = preferences` 的静默忽略。 |
| `prompts.dynamicContext.includeExecutionSnapshot` | consumed | 条件注入执行快照；关闭时不得由其他路径无条件补回。 |
| `permissions.modes`、`defaultMode`、`memoryPolicy`、`interactionPolicy` | consumed | `AgentPermissionPolicy`、上下文策略、`ask_user` 工具和系统提示。 |
| `budgets.credits.defaultMax`、`min`、`max` | consumed | capabilities wire；准入时零值取默认、越界拒绝。 |
| `budgets.steps.defaultMax`、`max` | consumed | capabilities wire；有效 step 上限与策略快照取小。 |
| `budgets.generation.maxTasksDefault`、`maxTasksCeiling`、`maxVideoSecondsDefault`、`maxVideoSecondsCeiling` | consumed | capabilities wire；生成任务和视频秒数默认值与上限。 |
| `skills.allowUserSkills`、`defaultScopes`、`pinnedSkillIds` | consumed | 用户技能准入、默认技能层、固定技能始终注入且用户不可移除。 |
| `modelRequirements.text`、`toolCalling`、`vision`、`streamOutput` | consumed | capabilities wire、模型筛选、准入；不再硬编码 `true` 或只按业务类型给 vision。 |
| `modelRequirements.minContextWindowTokens` | unsupported | 当前模型目录没有稳定的 context window 合同；生产 Profile 必须为 `0`。债务 `AGENT-DESC-01`，退出条件是模型目录提供 context window 且 S9b 消费。 |
| `panelCapabilities.title`、`placeholder`、`welcome`、`docking`、`slots`、`contextScopes` | consumed | capabilities panel wire。 |
| `panelCapabilities.controls.model`、`reasoning`、`skills`、`contextUsage`、`sendMode`、`permissionMode` | consumed | capabilities panel wire。 |
| `panelCapabilities.controls.budget` | wire-only | 后端补入 `panel.controls.budget`；S9b 消费。债务 `AGENT-UI-02`，退出在 S9b。 |

### 4.3 AgentPermissionPolicy

```go
type PermissionMode string

const (
    PermissionRequestApproval PermissionMode = "request_approval"
    PermissionAuto            PermissionMode = "auto"
)

type AgentPermissionPolicy struct {
    Version      int
    Modes        []PermissionMode
    DefaultMode  PermissionMode
    ReadOnly     bool
    BusinessType string
}
```

规则：

1. 模式集合只允许 `request_approval`、`auto`；未知值 fail closed。
2. `defaultMode` 必须属于 `modes`。
3. `readOnly=true` 时 `modes` 必须恰好是 `[request_approval]`，默认值必须是 `request_approval`；`auto` 一律拒绝。
4. 非只读 Profile 可以声明 `auto`；是否允许自动执行由 Profile 的 `modes` 决定，不再在 `agentRunPermissionPermitted` 里硬编码 platform/drama 分支。
5. 运行中切换权限只影响下一次工具调用；已冻结的目录、预算和系统提示不变。
6. 现有 `read_only` 前端旧值只在存储迁移层映射为 `request_approval`，不进入策略层。

默认模式优先级：

| 场景 | 优先级（高到低） | 说明 |
| --- | --- | --- |
| 服务端新建 run | 请求显式 `permissionMode` 且被策略允许 -> Profile `defaultMode` -> `request_approval` | 请求值为空时允许服务端解析；非法值拒绝，不静默降级为 auto。 |
| 服务端已有 run | 冻结的 run 权限 -> 运行中切换请求且被策略允许 -> Profile `defaultMode` -> `request_approval` | 冻结值始终是当前事实；切换只改下一次工具调用。 |
| 前端新会话 | 活动 run 的 `permissionMode` -> 会话持久模式且被 `permission.modes` 允许 -> `capabilities.permission.defaultMode` -> `request_approval` | 不得再写“有 auto 就选 auto”；不得在新会话硬编码 `request_approval` 并覆盖服务端默认。 |
| 前端恢复会话 | 服务端 run 快照 -> 会话持久模式且被允许 -> `capabilities.permission.defaultMode` -> `request_approval` | 本地旧值只在存储层迁移，不在 UI 层猜测。 |

capabilities wire：

```json
{
  "permission": {
    "modes": ["request_approval", "auto"],
    "defaultMode": "auto",
    "policyVersion": 1
  },
  "permissionModes": ["request_approval", "auto"],
  "budgets": {
    "defaultPermissionMode": "auto"
  }
}
```

- `permission` 是规范字段；`permissionModes` 和 `budgets.defaultPermissionMode` 是迁移期别名。
- 合同测试必须断言三者一致；别名删除条件是 S9b 完成消费迁移且无旧客户端依赖。
- S9b 消费规则：只渲染 `permission.modes`；默认值取 `permission.defaultMode`；当前选择不在集合内时回退默认值，不回退第一个模式；活动 run 的模式优先于 capabilities 默认值。
- `panel.controls.permissionMode=false` 时隐藏选择器，但服务端仍按冻结模式执行。

### 4.4 ToolCapability

```go
type ToolEffect string
const (
    ToolEffectRead     ToolEffect = "read"
    ToolEffectWrite    ToolEffect = "write"
    ToolEffectGenerate ToolEffect = "generate"
    ToolEffectControl  ToolEffect = "control"
)

type ToolApproval string
const (
    ToolApprovalNever  ToolApproval = "never"
    ToolApprovalByMode ToolApproval = "by_mode"
    ToolApprovalAlways ToolApproval = "always"
)

type ToolCommit string
const (
    ToolCommitNone         ToolCommit = "none"
    ToolCommitCanvas       ToolCommit = "canvas"
    ToolCommitGeneration   ToolCommit = "generation"
    ToolCommitConversation ToolCommit = "conversation"
)

type ToolReceiptFamily string
const (
    ToolReceiptUnchanged ToolReceiptFamily = "unchanged"
    ToolReceiptWrite     ToolReceiptFamily = "write"
    ToolReceiptCompound  ToolReceiptFamily = "compound"
)

type ToolCapability struct {
    Name         string
    Version      int
    Effect       ToolEffect
    Approval     ToolApproval
    Commit       ToolCommit
    Receipt      ToolReceiptFamily
    CLI          ToolCLIPolicy
    Cache        ToolCachePolicy
    Schema       ToolSchemaPolicy
    Availability ToolAvailability
    Category     string
}
```

`ToolAvailability` 使用中性上下文：

```go
type AvailabilityContext struct {
    BusinessType string
    ReadOnly     bool
    Vision       bool
    WebSearch    bool
    Shortplay    bool
    ContextScope []string
}

type ToolAvailability struct {
    Businesses        []string
    Platform          bool
    RequiresVision    bool
    RequiresWebSearch bool
    RequiresShortplay bool
    DynamicRead       bool
}
```

派生规则：

| 派生项 | 规则 |
| --- | --- |
| `writeOnly` | `Effect` 为 `write` 或 `generate`，且工具不是纯控制工具；只读 Profile 不披露。 |
| 审批 | `ApprovalNever` 不进审批；`ApprovalByMode` 在 `request_approval` 下进审批；`ApprovalAlways` 始终进审批。 |
| 画布提交 | `Commit=canvas` 表示调用成功即产生画布新版本；用于 snapshot 重基和“已写入画布”口径。 |
| 生成提交 | `Commit=generation` 表示创建生成任务；用于生成预算、回写和媒体审批，不混同画布提交。 |
| 回执族 | `Receipt` 显式声明；`agentreceipt` 不再维护 `writeTools` / `compoundTools` 名单。 |
| CLI kind | `CLI.Kind=read` 或 `write`；`CLI.Runnable=false` 的工具不出现在 `tool list`。 |
| 读缓存 | `Cache.Policy=never`、`canvas_revision`、`run_scoped`；只有只读调用可命中缓存。 |
| 缓存失效 | `Cache.Invalidates` 取 `none`、`canvas`、`generation`、`conversation`；写入成功后按此清理。 |

复合与动态工具：

1. `canvas`：默认 `Effect=write`、`Approval=by_mode`、`Commit=canvas`、`Receipt=compound`、`CLI.Kind=write`、`DynamicRead=true`。只有编译后的调用是只读时才允许读缓存；CLI 不得再标成 `read`。
2. `director`：`Effect=write`、`Approval=by_mode`、`Commit=canvas`、`Receipt=unchanged`、`DynamicRead=true`；读动作不进入画布写审批。
3. `storyboard`：`Effect=write`、`Approval=by_mode`、`Commit=canvas`、`Receipt=unchanged`、`DynamicRead=true`；保持现有回执形态，不在本切片改变。
4. `canvas_preflight`：修正为 `Effect=read`、`Approval=never`、`Commit=none`、`Receipt=unchanged`、`CLI.Kind=read`；读缓存暂为 `never`，避免顺带改变性能行为。
5. `canvas_build_board`：`Effect=write`、`Approval=by_mode`、`Commit=canvas`、`Receipt=write`、`CLI.Kind=write`，补上当前缺失的画布写名单。
6. `generate_media`、`media_batch_control`：`Effect=generate`、`Approval=by_mode`、`Commit=generation`、`Receipt=unchanged`；媒体独立审批和计费仍由生成域负责。

迁移安全网：

- 删除旧名单前，先加“旧实现 vs 新元数据”对照测试。旧函数 `cloudAgentWrite`、`cloudAgentCanvasWriteTool`、`agentreceipt.Classify`、`cloudAgentReadToolReadOnly`、`cloudAgentReadToolCacheable`、`canvasCLIToolKind` 的结果与新派生值逐工具比较。
- 允许的差异必须显式登记：`canvas_preflight` 从写改读、`canvas` CLI 从读改写、`canvas_build_board` 补画布提交。其他差异一律失败。
- `agentreceipt` 改为 `Project(toolName, family, value)` 或等价形式；`agentprofiles.ReceiptFamily` 到 `agentreceipt.Family` 的映射放在 app 组合根，测试穷举所有工具。
- 读缓存、审批、CLI、回执、只读过滤只允许调用 `ToolCapability` getter；新增按工具名的 `map[string]bool` 或 switch 名单由汇总阶段守卫拒绝。

### 4.5 RunStateTransition

```go
type RunState struct {
    Status       string
    RuntimePhase string
    WaitKind     string
    WaitID       string
    WaitReason   string
}

func (s *RunState) ToQueued()
func (s *RunState) ToRunning()
func (s *RunState) ToWaitingApproval(approvalID, reason string) error
func (s *RunState) ToWaitingRuntime(phase, kind, id, reason string) error
func (s *RunState) ToTerminal(status string)
func (s *RunState) ClearWait()
func (s RunState) Validate() error
```

状态常量至少覆盖：`queued`、`running`、`waiting_approval`、`completed`、`failed`、`cancelled`、`rejected`；阶段覆盖 `ready`、`running`、`waiting_approval`、`waiting_model`、`waiting_tool`、`waiting_resource`、`terminal`。

| 转移 | status | runtimePhase | waitKind / waitId / waitReason |
| --- | --- | --- | --- |
| 入队 | `queued` | `ready` | 全部清空。 |
| 开始执行 | `running` | `running` | 全部清空。 |
| 等待审批 | `waiting_approval` | `waiting_approval` | `approval` / approvalID / 非空原因。 |
| 等待工具 | 保持 `running` | `waiting_tool` | 运行期等待 kind / 可选 id / 原因。 |
| 等待资源 | 保持 `running` | `waiting_resource` | 运行期等待 kind / 可选 id / 原因。 |
| 终态 | `completed`、`failed`、`cancelled`、`rejected` | `terminal` | 全部清空。 |

不变量：

1. 进入 `running` 或终态必须清空 `waitKind`、`waitId`、`waitReason`。
2. `waiting_approval` 必须有非空 `approvalID`；`approvalID` 为空时 `ToWaitingApproval` 返回错误。
3. `waitId` 只能与 `waitKind` 同时出现；运行期等待允许空 `waitId`，但审批等待不允许。
4. `waitReason` 超长或包含控制字符时拒绝；长度上限沿用现有列宽。
5. 终态之后不得再写入等待字段；`Validate` 对终态残留等待字段报错。
6. Worker phase 上报不得覆盖更高优先级等待：`director_preview` 和 `approval` 的优先级高于通用 `waiting_tool`；`PiRuntimePhase` 只在该规则内更新。

迁移调用点：

- `cloud_agent_checkpoint.go` 的 `cloudAgentApplySaveIndexes`：改为 `runState.ApplyCheckpoint(state)`；`running` 清空等待，`waiting_approval` 写审批等待，终态清空。
- `cloud_agent_run_control.go`：审批通过 `ToRunning()`；拒绝 `ToTerminal("rejected")`。
- `cloud_agent_director_preview.go`：开始预演 `ToWaitingRuntime("waiting_tool", "director_preview", requestID, label)`；超时、浏览器回传 `ToRunning()`。
- `cloud_agent_worker_recovery.go`：调度恢复 `ToWaitingRuntime("waiting_resource", "worker_recovery", "", reason)`；恢复成功或失败按 `ToRunning()` / `ToTerminal(...)`。
- `cloud_agent_media_batch_completion.go`、`cloud_agent_generations.go`：完成回写后 `ToRunning()`。
- `agent_scheduler.go` 的 `PiRuntimePhase`：使用 `ApplyWorkerPhase`，保留 director preview / approval 等待。
- 所有终态写入点用 `rg` 审计 `RuntimePhase`、`WaitKind`、`WaitID`、`WaitReason` 赋值；除 helper 外不得新增直接赋值。

## 5. 原子施工切片

### Slice 1：描述符类型与全字段合同

**涉及路径**

- `backend/internal/agentprofiles/runtime_descriptor.go`
- `backend/internal/agentprofiles/runtime_registry.go`
- `backend/internal/agentprofiles/runtime_descriptor_contract_test.go`
- `backend/internal/agentprofiles/types.go`、`loader.go`、`validate.go`（只加构建入口和交叉校验，不改 Profile YAML 语义）

**改动**

1. 增加 `AgentRuntimeDescriptor`、`ToolPolicy`、`PromptPolicy`、`BudgetPolicy`、`SkillPolicy`、`ModelRequirements`、`PanelPolicy`、`DescriptorRef`。
2. 增加 `ToolCatalog` 接口和 `BuildRuntimeDescriptor`；不接生产调用。
3. 增加 `profileFieldDispositions` 和反射合同测试；所有字段按 §4.2 登记。
4. 增加不可变性、哈希稳定性和 `unsupported` 字段零值测试。

**退出条件**

- `go test -count=1 ./internal/agentprofiles` 通过。
- 新增一个 Profile 字段但未登记时合同测试失败。
- 两次加载、不同 map 顺序、LF/CRLF 输入得到同一 `DescriptorHash`。
- 生产 Profile 的 `minContextWindowTokens` 全为 `0`；否则验证失败。

**回退**

- 只新增文件，不改现有调用点；删除新增文件即可回退。

### Slice 2：AgentPermissionPolicy 与 capabilities wire

**涉及路径**

- `backend/internal/agentprofiles/permission_policy.go`
- `backend/internal/agentprofiles/permission_policy_test.go`
- `backend/internal/app/agent_capabilities_view.go`
- `backend/internal/app/cloud_agent_request_validate.go`
- `backend/internal/app/cloud_agent_permission.go`
- `backend/internal/app/agent_tool_registry.go`（只改 `agentRunPermissionPermitted` 调用策略）
- `backend/internal/app/agent_profiles_wiring_test.go`

**改动**

1. 增加 `AgentPermissionPolicy` 常量、构造函数、`Allows`、`DefaultMode`、`CanSwitch`、`ResolvePermissionMode`。
2. `AgentCapabilities` 从描述符生成 `permission` 对象；保留 `permissionModes` 和 `budgets.defaultPermissionMode` 别名，并断言三者一致。
3. 请求校验、运行中切换、工具审批统一调用策略；删除 `agentRunPermissionPermitted` 里的 platform/drama 硬编码分支。
4. 前端消费规则写入本文件并交给 S9b；本切片不改 `web/src`。

**退出条件**

- 只读 Profile 只允许 `request_approval`；非法模式、空默认值、默认值不在集合内全部失败。
- capabilities wire 的 `permission.modes`、`permission.defaultMode`、`permissionModes`、`budgets.defaultPermissionMode` 一致。
- 请求显式 `auto` 但 Profile 不允许时返回 `agent_permission_mode_not_allowed`，不降级。
- 现有 `canvas.default` 仍返回 `auto` 默认；drama/platform 仍只返回 `request_approval`。

**回退**

- 保留旧 `permissionModes` 和 `budgets.defaultPermissionMode` 生成逻辑作为单个提交回退点；策略对象不接调用点即可回退。

### Slice 3：ToolCapability 与派生规则

**涉及路径**

- `backend/internal/agentprofiles/tool_capability.go`
- `backend/internal/agentprofiles/tool_capability_test.go`
- `backend/internal/agentreceipt/receipt.go`、`receipt_test.go`
- `backend/internal/app/agent_tool_registry.go`
- `backend/internal/app/agent_tool_catalog.go`
- `backend/internal/app/cloud_agent_tools.go`
- `backend/internal/app/cloud_agent_tool_categories.go`
- `backend/internal/app/cloud_agent_canvas_cli_tool.go`
- `backend/internal/app/cloud_agent_read_cache.go`
- `backend/internal/app/cloud_agent_write_approval.go`
- 相关工具测试

**改动**

1. 增加 `ToolCapability` 及派生 getter；内置工具能力表放 `agentprofiles`，执行器、schema、order 仍留 app。
2. `agentToolRegistration` 嵌入 `agentprofiles.ToolCapability`；`builtinAgentToolPolicy` 改为查表并附执行器/schema。
3. `agentreceipt` 删除 `writeTools`、`compoundTools` 和 `Classify` 名单；改为消费调用方传入的 `ReceiptFamily`。
4. 审批、画布提交、回执、CLI kind、读缓存、只读过滤全部改为 getter；删除旧函数或降为测试用 legacy comparator。
5. 增加“旧名单 vs 新元数据”对照测试，只允许 §4.4 登记的三处差异。

**退出条件**

- 每个注册工具都有完整 `ToolCapability`；缺字段、未知 effect/approval/commit、schema variant 不匹配全部失败。
- `canvas_preflight` 为读、无审批、无提交；`canvas` CLI 为 write；`canvas_build_board` 为 canvas commit。
- `agentreceipt` 不再含工具名 allowlist；回执族由上游元数据决定。
- 读缓存只对 `Cache.Policy=canvas_revision` 的只读调用生效；`model_list` 仍不缓存。
- 工具 schema 合同制品同步：`go run ./cmd/export-agent-tool-schema` 后 `agent/harness` 无未提交差异。

**回退**

- 保留旧名单函数作为单个提交回退点；新元数据不接调用点即可回退。对照测试必须先于删除旧名单落地。

### Slice 4：RunStateTransition 与等待字段收口

**涉及路径**

- `backend/internal/agentprofiles/run_state.go`
- `backend/internal/agentprofiles/run_state_test.go`
- `backend/internal/app/cloud_agent_checkpoint.go`
- `backend/internal/app/cloud_agent_run_control.go`
- `backend/internal/app/cloud_agent_director_preview.go`
- `backend/internal/app/cloud_agent_worker_recovery.go`
- `backend/internal/app/cloud_agent_media_batch_completion.go`
- `backend/internal/app/cloud_agent_generations.go`
- `backend/internal/app/agent_scheduler.go`
- 相关 run 状态测试

**改动**

1. 增加 `RunState`、状态/阶段常量和转移方法。
2. 所有等待字段写入改为 helper；`cloudAgentApplySaveIndexes` 不再只处理 `waiting_approval`。
3. `PiRuntimePhase` 使用 `ApplyWorkerPhase`，保留 director preview / approval 等待优先级。
4. 终态写入统一 `ToTerminal`，审批拒绝进入 `rejected` 终态并清空等待。

**退出条件**

- 表驱动测试覆盖入队、运行、审批等待、工具等待、资源等待、终态和非法转移。
- 审批通过、审批拒绝、director 超时/回传、媒体回写、旧 generations 恢复后无残留 `waitKind` / `waitId` / `waitReason`。
- `waiting_approval` 缺 approvalID 时失败；终态残留等待字段时 `Validate` 失败。
- director preview 期间通用 Worker phase 上报不得覆盖 `director_preview` 等待。

**回退**

- helper 先以纯函数落地，不接调用点；逐个调用点迁移，每个调用点可单独回退。

### Slice 5：准入与 capabilities 切到描述符

**涉及路径**

- `backend/internal/agentprofiles/runtime_registry.go`
- `backend/internal/app/agent_definition_registry.go`
- `backend/internal/app/cloud_agent_run_create.go`
- `backend/internal/app/agent_capabilities_view.go`
- `backend/internal/app/agent_tool_registry.go`
- `backend/internal/app/cloud_agent_capability_snapshot.go`
- `backend/internal/app/agent_profiles_wiring_test.go`

**改动**

1. app 组合根构造 `agentprofiles.AgentRuntimeRegistry` 和 `ToolCatalog`；`Service` 注入注册表。
2. `AgentCapabilities`、`createCloudAgentRun`、`freezeCloudAgentRunInputs`、`compileAgentRunCapabilityDirectory` 改为读描述符。
3. `AgentCapabilitySnapshot` 增加 `DescriptorID`、`DescriptorVersion`、`DescriptorHash`、`PermissionPolicyVersion`、`ToolCatalogVersion`；保留现有 `definitionId` / `definitionVersion` wire 名作为别名。
4. `AgentDefinition` 降为旧运行只读适配器：只从 `DescriptorRef` 或旧版本表构造，不再作为新 run 的配置来源。
5. 新 run 的预算、技能、模型要求、系统工具、feature 开关和权限模式全部来自描述符；动态策略从 `PolicySnapshot` 合并。

**退出条件**

- 生产新 run 不再调用 `ResolveAgentDefinition` 读取业务配置。
- `AgentCapabilities` 的 panel、permission、budgets、skills、model requirements 全部来自描述符；旧硬编码映射只在 legacy 分支。
- 活动 run 的冻结描述符哈希变化时拒绝继续；实时 Profile 修改不影响已冻结 run。
- 旧 `AgentDefinition` 兼容只覆盖旧目录版本；新 run 不使用。

**回退**

- 注册表和描述符先以 additive 字段接入；`AgentDefinition` 适配器保留一个提交窗口，回退时切回旧解析函数。

### Slice 6：旧名单、旧定义与消费者清理

**涉及路径**

- `backend/internal/app/agent_tool_registry.go`
- `backend/internal/app/agent_tool_catalog.go`
- `backend/internal/app/cloud_agent_tools.go`
- `backend/internal/app/cloud_agent_read_cache.go`
- `backend/internal/app/cloud_agent_canvas_cli_tool.go`
- `backend/internal/app/agent_definition_registry.go`
- `backend/internal/agentreceipt/receipt.go`
- `backend/internal/architecture/**`（汇总阶段）

**改动**

1. 删除 `cloudAgentWrite`、`cloudAgentCanvasWriteTool`、`cloudAgentReadToolReadOnly`、`cloudAgentReadToolCacheable`、`canvasCLIToolKind` 等按工具名的判断，改为元数据 getter。
2. 删除 `agentreceipt` 的写/复合工具名单。
3. 删除 `defaultAgentDefinitionRegistry` 的硬编码三业务定义；旧 run 只保留显式 legacy 适配器。注意 Definition 还承载旧运行的 `authorize` 函数字段，不能随硬编码表一起删除。
4. 汇总阶段新增架构守卫：禁止 `internal/app` 新增子目录、禁止新的 Agent 工具名单、禁止绕过描述符读取 Profile 运行时字段。

**退出条件**

- 生产代码中不存在第二套业务工具、权限模式、回执族、CLI kind 或读缓存名单。
- `AgentDefinition` 只作为旧运行查找键或 legacy 适配器存在，且带删除阶段。
- go test -count=1 ./internal/architecture 通过；app-shrink 硬拦新增生产文件，只看文件清单。
- `docs/content/docs/backend/code-map.mdx` 和相关专题文档在实现阶段同步；本规划阶段不改文档。

**回退**

- 旧函数在删除前保留一个提交；清理提交只删除调用点和函数，不混入行为变更。

## 6. 消费者迁移顺序与旧路径删除条件

### 6.1 迁移顺序

| 顺序 | 消费者 | 依赖 | 退出条件 |
| --- | --- | --- | --- |
| 1 | `agentprofiles` 描述符与合同测试 | 无 | 描述符可构建、哈希稳定、字段合同完整；`agentprofiles` 的 `domain` 包角色已存在，无新增登记项。 |
| 2 | `AgentCapabilities` 只读投影 | Slice 1、2 | capabilities 的 permission、panel、budgets、skills、model requirements 来自描述符；别名一致。 |
| 3 | `createCloudAgentRun` / `freezeCloudAgentRunInputs` | Slice 2、5 | 新 run 的权限、技能、预算、系统工具、feature 和模型要求来自描述符。 |
| 4 | `compileAgentRunCapabilityDirectory` / 工具注册表 | Slice 3、5 | 工具目录由 `ToolCapability` 裁剪；只读 Profile 不披露写工具。 |
| 5 | `agentreceipt` / CLI / 读缓存 | Slice 3 | 回执族、CLI kind、缓存策略由元数据派生；旧名单删除。 |
| 6 | run 状态写入点 | Slice 4 | 所有等待字段写入走 helper；终态和 running 清空等待。 |
| 7 | 旧 `AgentDefinition` 与硬编码注册表 | Slice 5、6 | 新 run 不再读旧定义；legacy 适配器有删除阶段。 |

### 6.2 旧路径删除条件

以下条件全部满足后，才能删除对应旧路径：

1. 新 run 的 `AgentCapabilities`、准入、工具目录、回执、CLI、读缓存、run 状态全部消费新合同。
2. “旧名单 vs 新元数据”对照测试通过，差异只有 `canvas_preflight`、`canvas` CLI、`canvas_build_board` 三处已登记修正。
3. 旧 `AgentDefinition` 只被 legacy 适配器引用；`rg 'definition\.(BusinessTools|ReadOnly|MemoryPolicy|InteractionPolicy|AllowUserSkills|DefaultSkillScopes|SkillIDs)'` 在生产路径无命中。
4. 旧目录版本的活跃 run 已排空，或已明确失败并提示“发起新一轮”；不存在长期双读。
5. 架构守卫能阻止新增按工具名的写/审批/回执/CLI/缓存名单。
6. 前端 S9b 已消费 `permission.defaultMode`；`permissionModes` 和 `budgets.defaultPermissionMode` 别名可以删除。

## 7. 门禁与验证

### 7.1 硬门禁

| 门禁 | 证据 |
| --- | --- |
| 描述符全字段合同 | 反射字段遍历 + 每字段断言；新增字段未登记即失败。 |
| 描述符不可变与哈希稳定 | 访问器返回副本；两次加载、不同 map 顺序、LF/CRLF 输入哈希一致。 |
| 权限策略一致 | 只读 Profile 只有 `request_approval`；默认值在集合内；请求、切换、工具审批、capabilities 全部走同一策略。 |
| 工具能力完整 | 每个注册工具有完整元数据；旧名单对照测试通过；三处允许差异已登记。 |
| 回执/CLI/缓存派生 | `agentreceipt` 无工具名名单；CLI kind、缓存策略、审批、画布提交由 getter 决定。 |
| run 状态不变量 | running/terminal 清空等待；审批等待有 ID；director preview 不被通用 phase 覆盖。 |
| 冻结引用 | 新 run 写入 `DescriptorRef`；活动 run 不因实时 Profile 变化而改变能力。 |
| 架构边界 | `internal/app` 不新增能力实现或子目录；`agentprofiles` 不 import app/repository/database/handler/service。 |
| 安全边界 | Agent 权限模式不进入 authz；插件权限不进入 Agent 工具能力；错误/日志不泄露密钥或上游地址。 |

### 7.2 软门禁与债务

| ID | 现象 | 归属 | 退出条件 |
| --- | --- | --- | --- |
| `AGENT-DESC-01` | `minContextWindowTokens` 暂不消费 | `agentprofiles` + 模型目录 | 模型目录提供稳定 context window，S9b 消费后移除 unsupported。 |
| `AGENT-UI-01` | 前端仍硬编码 `auto` / `request_approval` | S9b | S9b 按 §4.3 消费 `permission.defaultMode` 并删除硬编码。 |
| `AGENT-UI-02` | `panel.controls.budget` 只到 wire | S9b | S9b 渲染预算控件。 |
| `AGENT-LEGACY-01` | 旧 `AgentDefinition` / 旧目录版本适配器 | S6 + 汇总阶段 | 旧 run 排空后删除适配器和旧版本表；`authorize` 函数字段同步迁入描述符注册表。 |
| `AGENT-GUARD-01` | 新架构守卫尚未落盘 | 汇总阶段 | 守卫能阻止新增工具名单和 app 内能力实现。 |

软门禁不得通过删除断言、跳过负例、放宽 fail-closed 或只跑 happy path 来“转绿”。

### 7.3 后续窄检查命令（规划阶段不执行）

```powershell
cd backend
gofmt -l internal/agentprofiles internal/agentreceipt internal/app
go vet ./internal/agentprofiles ./internal/agentreceipt
go test -count=1 ./internal/agentprofiles
go test -count=1 ./internal/agentreceipt
go test -count=1 ./internal/app -run 'TestBusinessProfilesMatchRegisteredDefinitions|TestCapabilitiesPanelComesFromBusinessProfile|TestAgentDefinitionRegistry|TestCloudAgentPermission|TestCloudAgentRunState|TestCloudAgentDirectorPreview|TestCloudAgentWorkerRecovery|TestAgentToolSchemaArtifactMatchesRuntime'
go test -count=1 ./internal/architecture
go run ./cmd/export-agent-tool-schema
git diff -- agent/harness
```

- 工具能力变更必须同步 `agent/harness` 制品；`git diff` 有差异时先提交制品再宣称合同通过。
- S6 切片只跑上述窄检查；全量 `go test ./...`、前端 build、E2E、部署脚本和 `bun scripts/verify-before-push.mjs` 留在汇总阶段。
- S9b 的前端合同测试由 S9b 负责；S6 只提供 wire 断言和消费规则。

## 8. 交接点、冲突规避与汇总阶段责任

| 面 | 交接点 | 冲突规避 |
| --- | --- | --- |
| S1 错误/reason | 使用现有 `kernel.AppError`；新增 Agent 域 reason 字符串 | 不新建错误 envelope；不把 reason 解析成 `msg`。 |
| S5 配置/策略 | 描述符只放静态 Profile；动态策略由请求级快照提供 | 不在 `agentprofiles` 读 env、数据库或 system settings。 |
| identity/authz | Profile 的 `authorizer` 只做 key；对象授权仍由现有授权器执行 | 不把权限模式、工具审批、Agent capability 并入 authz。 |
| S8 插件权限 | 无共享类型 | 插件 permission 与 Agent tool capability 分开；不共用名单或宿主。 |
| S9b 前端展示 | `permission.{modes,defaultMode}`、`panel.controls.budget` | S9b 删除“有 auto 选 auto”和新会话硬编码；S6 不改 `web/src`。 |
| S7 可观测性 | 可选记录描述符哈希、权限切换、工具能力版本 | 不在本切片新增事件总线或 wake/SSE。 |
| S3 durablejob | 无 | run 状态转移不是 job lease；不引入 claim/attempt。 |
| 汇总阶段 | 全量测试、构建、架构守卫、baseline、文档 | S6 只交窄检查结果和债务；不宣称全量通过。 |

## 9. 风险与回退

| 风险 | 处置 |
| --- | --- |
| 描述符与旧 Definition 行为漂移 | 先加全字段合同和旧名单对照测试，再逐个消费者切换；允许差异显式登记。 |
| 权限默认值改变用户预期 | 保留 `permissionModes` / `budgets.defaultPermissionMode` 别名；S9b 迁移后再删除。 |
| 工具元数据遗漏导致审批或只读过滤失效 | 每个工具必须有完整元数据；旧名单对照测试和架构守卫双保险。 |
| run 状态 helper 覆盖 director preview | `ApplyWorkerPhase` 带等待优先级；保留现有 director preview 测试并补负例。 |
| 旧 run 因目录版本升级无法继续 | 先排空旧 run，再 bump 目录版本；兼容窗口只允许只读 legacy 适配器，并登记删除阶段。 |
| `agentprofiles` 变成新的大包 | 只放 Agent 域合同；执行器、schema、数据库、HTTP 留在 app/域包；必要时拆 `agentprofiles/` 子包，不新建第三个顶层 Agent 定义包。 |
| 前端未消费默认模式，服务端已切换 | `AGENT-UI-01` 阻断汇总交付；S9b 完成前不删除别名。 |
| 回退困难 | 每个切片保持 additive 或单提交可回退；先落合同和测试，再接调用点，最后删旧路径。 |
