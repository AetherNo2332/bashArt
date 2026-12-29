# Agent SDK 2.0 接口设计

本文以 `codex/agent-sdk-v2` 的 `412d6ae64` 为实现快照。第 5 节描述统一面板的目标接口，第 6.4 节说明现有 Runtime 的迁移边界。会话规则见 [Agent SDK 2.0 设计草案](./agent-sdk-v2.md)。

## 1. 包边界

| 包 | 角色 | 依赖约束 |
| --- | --- | --- |
| `backend/internal/agent/sdk` | 业务方唯一需要 import 的合同包 | 只依赖标准库与 `identity`；不 import 业务域、持久化、Host 或 Agent 内核子包 |
| `backend/internal/agent/sdkapp` | 生产桥：注册计划、执行闸门、上下文运行器、会话适配 | 依赖 `sdk`、`agent/context`、`agent/sessioncontrol`、`identity` |
| `backend/internal/agent/context` | 预算、去重、来源与装配 | 依赖 `sdk`，不依赖业务域 |
| `backend/internal/agent/sessioncontrol` | Agent 内部会话控制，现阶段实现 `sdk.Runtime` | 通过窄端口访问消息、运行与审批 |
| `backend/internal/library/agentadapter` | 验收消费者：只注册工具与上下文提供器 | 只依赖 `sdk`、`library`、`identity` |
| `backend/cmd/server` | 启动时直接注入独立服务与存储端口 | Runtime 禁止依赖 `bootstrap.Host`，包括捕获 Host 的闭包和方法值 |

`agent` 根包仍是第三个根，不 import `canvas`、`drama`、`shortplay`、`ecommerce*`、`platform`、`creationplatform`。业务适配器只能依赖 `sdk`，不能依赖 `sdkapp` 的内部实现。

## 2. 业务定义

```go
type Definition struct {
    ID           string
    Version      int
    BusinessType string
    ReadOnly     bool
    Skills       Skills
    Memory       MemoryPolicy
    Interaction  InteractionPolicy
    Tools        []Tool
    Context      []Provider
}
```

注册期校验：

- `ID` 为小写分段标识，不超过 80 字符；`Version > 0`；`BusinessType` 合法。
- `Tools` 必须显式声明；无工具时用空切片，不能为 nil。
- 只读定义不得绑定 `AccessWrite` 工具。
- 同一 `(ID, Version)` 内工具不得重名；不同定义可共享同名只读工具。
- 工具名、提供器名、业务类型、令牌长度统一走 `sdk/validate.go` 与 `sdk/name.go`。
- 注册表构建后只读；`Registry.Resolve` 按 `(ID, Version)` 解析，`Latest` 只用于显式选择。

## 3. 工具合同

```go
type Execute[In, Out any] func(context.Context, Call, In) (Out, error)

type ToolResult struct {
    Visible     json.RawMessage
    Internal    json.RawMessage
    Observation *Observation
}

type Access int
const (
    AccessRead Access = iota
    AccessWrite
)

type Approval int
const (
    ApprovalNone Approval = iota
    ApprovalRequired
)
```

构造：

```go
read := sdk.ReadTool("library_read_document", 1, "读取章节", adapter.Read)
write := sdk.WriteTool("library_rename_document", 1, "修改章节标题", adapter.Rename, sdk.RequireApproval)
```

约束：

- `WriteTool` 恒为 `ApprovalRequired`；在读工具上写 `RequireApproval` 会被注册拒绝。
- `In`、`Out` 必须是具名结构体或受支持的标量；Schema 从 json tag 生成，拒绝 `map[string]any`、`any`、未知字段、非严格数字。
- `Call` 只含服务端事实：主体、作用域、运行 ID、稳定操作 ID。模型不能填写这些字段。
- `Tool.Execute` 接收 `json.RawMessage`，内部完成严格解码后调用类型化执行器。
- `Visible` 必须是合法 JSON；`Internal` 永不进入模型；`Observation` 只用于去重与提醒。
- 业务实现只返回自己的错误类型；SDK 负责映射为 `argument`、`unauthorized`、`conflict`、`unavailable`、`unverified`。

## 4. 上下文合同

```go
type Turn struct { /* principal, scope, round, selection */ }

type ProviderStage int
const (
    StageOnTurn ProviderStage = iota
    StageBeforeStep
)

type Requirement int
const (
    Required Requirement = iota
    Optional
)

type Fetch func(context.Context, Turn, *ContextBuilder) error

type Provider struct { /* name, stage, requirement, fetch */ }

func OnTurn(name string, requirement Requirement, fetch Fetch) Provider
func BeforeStep(name string, requirement Requirement, fetch Fetch) Provider
```

```go
type Observation struct {
    Source  string
    Object  string
    Version ObservationVersion
    Range   ReadRange
}

type Reference struct {
    Name  string
    Value json.RawMessage
}

type Fragment struct {
    References   []Reference
    Observations []Observation
}
```

`ContextBuilder` 只允许：

- `AddReference(name, value)`：加入具名数据。
- `AddObservation(Observation)`：报告对象、版本与读取范围。
- `Seal()`：成功返回后封存。
- `Discard()`：失败时丢弃本次全部输出。

业务方不能指定模型消息角色、插入位置、系统指令或历史切点。`RunProvider` 执行单个提供器；`sdkapp.ProviderRunner` 负责按声明顺序、预算与去重运行整组。

## 5. 统一面板与管理接口

### 5.1 业务页面只传作用域和选择

```tsx
<AgentPanel scope={{ type: "canvas", id: canvasId }} selection={selectedNodes} />
<AgentPanel scope={{ type: "drama", id: projectId }} selection={selectedEpisode} />
<AgentPanel scope={{ type: "platform", id: "self" }} />
```

以上为三个页面各自的接入示例。页面不传 `UserID`、`Owner`、`SessionID` 或 `RunID`。`selection` 是可选定位信息，面板按本轮发送时的值取快照。服务端从可信上下文取得用户身份，按作用域解析允许使用的定义并校验访问权。`self` 始终由当前登录身份解析。

### 5.2 面板独占的管理 API

以下是 Agent 管理服务的目标方法，供统一面板通过公共 HTTP 客户端调用。业务接入 SDK 只面向工具和上下文提供器，不要求业务方实现或调用这些方法。

| 门面 | 方法 | 面板行为 |
| --- | --- | --- |
| `Sessions` | `Create`、`List`、`Get`、`History`、`Rename`、`Archive`、`Delete` | 加载当前作用域下的会话，管理最近使用的会话和历史。`Create` 由首发事务调用 |
| `Messages` | `Send`、`Queue`、`Withdraw` | 提交首条消息或续聊，查看队列，撤回尚未投递的消息 |
| `Runs` | `Get`、`Subscribe`、`Decide`、`Cancel` | 查询具体运行，按游标续读事件，处理审批与取消 |

`Owner + ScopeType + ScopeID + DefinitionID` 定位会话集合。后端给每段对话分配独立的 `SessionID`，给每次执行分配 `RunID`。Pi 会话标识只在内核和 Worker 之间使用。所有查询与变更都按当前主体复核会话、消息和运行的归属关系。

### 5.3 首发与续聊

```go
// 管理 API 的目标 DTO，字段名用于说明面板与后端的交互。
type ScopeRef struct {
    Type string
    ID   string
}

type SendRequest struct {
    Scope          ScopeRef
    SessionID      string // 新对话首发留空，续聊必填
    IdempotencyKey string
    Text           string
    Selection      Selection
}

type SendResult struct {
    SessionID string
    MessageID string
    RunID     string // 排队尚未启动时可为空
}
```

1. 点击新建只重置面板草稿。首次发送由面板生成幂等键，后端在一个事务中记录首发请求、创建会话并接收消息。提交后才能调度执行。
2. 首发响应丢失时，面板用相同作用域、消息内容、选择和幂等键重试。后端按账户、业务类型、业务对象和首发键找回原会话与消息，重试前重新授权。同键不同请求返回 `conflict`。另开对话使用新键。
3. 续聊按会话隔离幂等键。请求作用域和原绑定不一致时拒绝，不允许切换归属。已归档、删除中或不可访问的会话不能接收新消息。
4. 面板按运行保存最后消费的事件序号，`Subscribe` 的 `After` 严格续读。切换作用域或账号时废弃旧订阅和迟到响应。审批使用 `RunID` 和 `ApprovalID`，不重新读取页面选择作为执行目标。

## 6. 生产桥 `sdkapp`

### 6.1 注册计划

```go
type Plan struct {
    Definitions []DefinitionPlan
    Tools       []ToolPlan
}

type DefinitionPlan struct {
    ID              string
    Version         int
    BusinessType    string
    Default         bool
    ReadOnly        bool
    ToolNames       []string
    SkillIDs        []string
    AllowUserSkills bool
    Memory          string
    Interaction     string
}

type ToolPlan struct {
    Name         string
    Version      int
    BusinessType string
    Write        bool
    Schema       json.RawMessage
    SchemaDigest string
    Execute      ToolExecute
}
```

`PlanRegistry(registry, executor, options)` 生成计划，`PlanSnapshot` 按注册顺序冻结。目标实现由 Agent 内核直接消费计划。进程级工具声明只记录静态能力，不能替代当前运行的目录、身份和对象授权。

### 6.2 执行闸门

```go
type ExecuteRequest struct {
    Tool      sdk.Tool
    Call      sdk.Call
    Arguments json.RawMessage
    Ports     CallPorts
}

type CallPorts struct {
    Approvals ApprovalPort
    Receipts  ReceiptPort
}

type Approval struct {
    Approved bool
    CallHash string
    Owner    identity.OwnerScope
}

type Receipt struct {
    ToolName    string
    ToolVersion int
    Write       bool
    RunID       string
    OperationID string
    Arguments   json.RawMessage
    OK          bool
    Kind        sdk.ErrorKind
    Err         error
    Visible     json.RawMessage
    Internal    json.RawMessage
    Observation *sdk.Observation
}
```

`Executor.Execute` 的顺序：

1. 校验工具、调用、参数与端口。
2. 写工具必须已批准；`CallHash` 与当前调用不一致、Owner 不匹配、未批准均拒绝。
3. 调用 `Tool.Execute`。
4. 校验 `Visible` 是合法 JSON。
5. 通过 `ReceiptPort` 记录恰好一次回执。

默认审批摘要使用工具名和 `json.Compact` 处理过的参数。摘要只校验调用内容。`ApprovalPort` 必须按已授权的运行、作用域和操作 ID 查找当前决定，并核对冻结定义与工具版本。单凭摘要相同不能跨运行使用审批。

### 6.3 上下文运行器

```go
type ProviderRunner struct { /* limit, dedupe */ }

func NewProviderRunner(limit int, dedupe sdk.Dedupe) (*ProviderRunner, error)

func (r *ProviderRunner) Run(ctx context.Context, turn sdk.Turn, providers []sdk.Provider) (ProviderResult, error)
```

`ProviderResult` 含有序 `Fragments`、`Omitted`、`Limit`、`Used`。必需项失败返回 `ProviderFailure`，定位到提供器、阶段与索引，且不返回部分输出；可选项失败或超预算记录省略原因。

### 6.4 现有 Runtime 的迁移边界

`412d6ae64` 中 `sdk.Runtime.Open` 返回 `Run`，`sdk.SendRequest` 仍要求 `RunID`。下列接口记录该实现快照。目标设计将 `Runtime`、`OpenRequest`、`SendRequest`、`SubscribeRequest`、`Decision` 和 `CancelRequest` 归入 Agent 内部管理合同，业务方无需依赖它们。

```go
type SessionRuntime interface {
    sdk.Runtime
    Ready() error
}

func NewRuntime(inner SessionRuntime) (*Runtime, error)
```

`sdkapp.Runtime` 校验服务端主体并调用 `sessioncontrol.Runtime`。迁移时由下列独立服务承接管理入口，详见[身份与授权设计](./agent-sdk-v2.md#51-谁在操作数据归谁可以做什么)。

| 入口 | 直接依赖 | 校验位置 |
| --- | --- | --- |
| `Sessions` | 身份与目标授权服务、会话存储 | 按当前账户加载列表、历史和归属，首发时保存授权后的绑定 |
| `Messages.Send` | 会话存储、消息队列 | 校验访问权，按第 5.3 节区分首发和续聊的幂等范围 |
| `Subscribe` | 运行事件读取器 | 按归属和运行读取，每次续读复核权限，游标只定位进度 |
| `Decide` | 审批事务服务 | 在授权运行内查找审批，校验决定权和原操作，按版本提交 |
| `Cancel` | 运行控制服务 | 复核运行归属和取消权限，再提交状态变更 |

`RuntimePorts` 的实现由对应服务提供。组合根只传入具体实例，不绑定 Host 方法。无 HTTP 请求的 Pi 接管可复用 `sessionprincipal.ForRun` 的账户与租约检查，再核验当前业务目标授权。Worker 身份不能代替用户授权。

## 7. 书架消费者示例

定义：

```go
func (a *Adapter) ReaderDefinition() sdk.Definition {
    return sdk.Definition{
        ID:           "library.reader",
        Version:      1,
        BusinessType: "library",
        ReadOnly:     true,
        Tools:        []sdk.Tool{a.readTool()},
        Context:      a.contextProviders(),
    }
}
```

工具：

```go
func (a *Adapter) renameTool() sdk.Tool {
    return sdk.WriteTool(
        "library_rename_document",
        1,
        "按读取到的版本重命名当前书架的一章；写入前需要用户审批",
        a.renameDocument,
        sdk.RequireApproval,
    )
}
```

提供器：

```go
func (a *Adapter) contextProviders() []sdk.Provider {
    return []sdk.Provider{
        sdk.OnTurn("selection", sdk.Required, a.injectSelection),
        sdk.BeforeStep("changes", sdk.Optional, a.injectChanges),
    }
}
```

业务实现只信任 `Call` 中的作用域，不接受模型传入的书架 ID；改名以 `OperationID` 幂等，以 `ExpectedVersion` 检测冲突。外部测试包只 import `sdk`、`library`、`identity`，证明业务方不需要 Agent 内核类型。

## 8. 执行流程

### 8.1 读取

1. 统一面板按作用域恢复会话或展示空白草稿。
2. `Messages.Send` 提交真人消息与选择，首发时创建会话，续聊携带 `SessionID`。运行开始时冻结定义版本。
3. 内核在首步前运行 `OnTurn` 提供器，`selection` 注入选中章节。
4. 模型请求 `library_read_document`。
5. `sdkapp.Executor` 校验参数，调用业务读取，返回 `Visible` 与 `Observation`。
6. 回执记录一次；下一步模型输入包含章节正文与版本。

### 8.2 审批改名

1. 模型请求 `library_rename_document`，参数含目标、版本与新标题。
2. 写工具进入审批；审批记录绑定工具名、参数摘要、作用域、运行 ID 与操作 ID。
3. 批准前不写入；用户改选其他章节不影响已绑定的目标。
4. 批准后只执行原调用；版本冲突返回 `conflict`，需要重新读取并生成新操作。
5. 重复批准或重复推进不重复写入；提交后断线按操作 ID 找回原结果。

### 8.3 上下文变化

1. `BeforeStep` 运行 `changes` 提供器，报告书架与章节版本。
2. 去重账本区分已读、已提醒、自身写入；局部读取不推进整图版本。
3. 提醒只随模型任务 CAS 成功才落账；失败重试不能吞掉提醒。
4. 提供器失败时整份 fragment 丢弃；错误文本不包含业务正文。

## 9. 当前接线状态

| 能力 | 状态 |
| --- | --- |
| SDK 定义、工具、Schema、严格参数校验 | ✅ 已落地并有单测 |
| 上下文 Builder、预算、去重、提供器运行器 | ✅ 已落地并有单测 |
| 现有 Runtime、事件游标、调度键 | 已有单测，统一面板的三组管理接口和延迟建会话仍待实现 |
| 书架只读 + 审批改名 + 跨账号负例 | ✅ 外部测试包通过 |
| Go 侧 Pi 步骤、工具批次和审批 | `bootstrap` 测试夹具使用旧 Host，只证明过渡路径 |
| SDK 工具注册 | `sdkapp.Registration` 已有实现，生产尚未注册具体业务 |
| 独立 Runtime | 待直接装配窄端口并完成无 Host 验收，禁止将旧测试夹具提升为生产接线 |
| 通用业务写审批 | ✅ `runops.BusinessWriteApproval` 已落地；画布/媒体旧路径保持原样 |
| 上下文提供器接入 Pi 模型步 | ⏳ 未接线；当前只有运行器与测试调用 |
| Worker 工具目录/制品同步 | ⏳ 未接线；`agent/harness` 未改 |
| 真实 Worker 跨进程 smoke | ⏳ 未执行 |
| 旧 `canvas/agentadapter` 退役 | ⏳ 等新消费者切换后整批删除 |

迁移时用首条真人消息启动运行，禁止合成占位提示词。面板的选择定位需覆盖多选和单选，非画布选择不得写入 `FocusNodeIDs`。现有 `Decision` 尚无 `reason` 字段。

## 10. 验收与守卫

- 单元测试：`go test ./internal/agent/sdk ./internal/agent/sdkapp ./internal/agent/context ./internal/agent/sessioncontrol ./internal/library/...`
- 旧路径回归使用 `go test ./cmd/server/bootstrap -run 'TestAgentSDK' -count=1`。独立 Runtime 验收不得构造 Host，真实 Worker 跨进程验收另行执行。
- 架构守卫：`go test ./internal/architecture -count=1`；`sdk` 不得 import 业务域或内核子包。
- 工具合同变化时同步 `agent/harness/TOOL_SCHEMA.json`、`ToolSchemaVersion`、`DirectoryVersion` 与 Worker 契约测试；本文不授权升版。
- 每个旧入口在替代路径通过对应验收后随调用点删除；禁止保留双写路径或第二份回执实现。
# R02b 归属变更（2026-12-17，已实施）：Go `capability/agent` 管理/调度/存储与 `/internal-agent` 已退役；Node/Pi Worker 为唯一 Agent 写者，Go 保留公共 `/agent/*` 网关与平台 v1 端口。现行拓扑见 `docs/greenfield/04-r02b-agent-worker-process-migration.md`。

> **Loop 提供方边界（2026-12-24，AL-01~05 已裁决；Phase 1 跨进程 provider 已落地）**：接口分工在 R02b 之上保持不变；agent loop 收为 Node Worker 内可替换 provider（只做循环本体），默认 `pi-process` 经 stdio NDJSON 每 run 一子进程，租约/存储/平台调用/规范内容/事件确认/恢复/压缩确认仍归 Node 宿主，Go 对 loop 实现零知情。详见 `docs/design/gen2/agent-loop-provider-boundary-2026-12-24.md`。
