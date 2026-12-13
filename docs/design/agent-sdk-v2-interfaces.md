# Agent SDK 2.0 接口设计

状态：接口设计稿，与代码分支 `codex/agent-sdk-v2` 的 `412d6ae64` 同步。目标与边界见 [Agent SDK 2.0 设计草案](./agent-sdk-v2.md)。本文只描述已经落地或已定型的接口，不把计划中的接线写成现状。

## 1. 包边界

| 包 | 角色 | 依赖约束 |
| --- | --- | --- |
| `backend/internal/agent/sdk` | 业务方唯一需要 import 的合同包 | 只依赖标准库与 `identity`；不 import 业务域、持久化、Host 或 Agent 内核子包 |
| `backend/internal/agent/sdkapp` | 生产桥：注册计划、执行闸门、上下文运行器、会话适配 | 依赖 `sdk`、`agent/context`、`agent/sessioncontrol`、`identity` |
| `backend/internal/agent/context` | 预算、去重、来源与装配 | 依赖 `sdk`，不依赖业务域 |
| `backend/internal/agent/sessioncontrol` | `sdk.Runtime` 的会话实现 | 通过窄端口访问消息、运行与审批 |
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

## 5. 会话与运行

```go
type Runtime interface {
    Open(ctx context.Context, request OpenRequest) (Run, error)
    Send(ctx context.Context, request SendRequest) (SendResult, error)
    Subscribe(ctx context.Context, request SubscribeRequest) (EventReader, error)
    Decide(ctx context.Context, request Decision) error
    Cancel(ctx context.Context, request CancelRequest) error
}
```

```go
type OpenRequest struct {
    Principal         identity.Principal
    Scope             Scope
    DefinitionID      string
    DefinitionVersion int
}

type SendRequest struct {
    RunID          string
    IdempotencyKey string `json:"idempotencyKey"`
    Text           string
    Selection      Selection
}

type Decision struct {
    RunID      string
    ApprovalID string
    Approved   bool
}
```

- `Scope` 由 `Owner`、`BusinessType`、`BusinessID` 组成；用户 ID 不能替代 `OwnerScope`。
- `OpenRequest` 是 Go 内部合同。对外请求只提交业务定位信息和定义选择。服务端从认证上下文取得主体，填入 `Principal` 和 `Scope.Owner`。已有值不一致时拒绝请求。客户端不能提交这两项作为身份证明。
- 每个入口重新校验运行归属；空主体、空 Owner、跨账号、跨作用域均拒绝。
- `Subscribe` 的 `After` 是事件游标；`sessionevent.Reader` 使用事件 seq，重连严格续读。
- `Send` 的幂等键由调用方生成；同键重试只产生一条消息。
- `Decision` 只表达批准或拒绝；审批记录已绑定具体目标、操作 ID 与参数摘要。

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

### 6.4 会话适配

```go
type SessionRuntime interface {
    sdk.Runtime
    Ready() error
}

func NewRuntime(inner SessionRuntime) (*Runtime, error)
```

`sdkapp.Runtime` 校验服务端主体并调用 `sessioncontrol.Runtime`。下表为目标接线，详见[身份与授权设计](./agent-sdk-v2.md#51-谁在操作数据归谁可以做什么)。

| 入口 | 直接依赖 | 校验位置 |
| --- | --- | --- |
| `Open` | 身份与目标授权服务、会话存储 | 校验当前主体、业务对象及定义，保存授权后的绑定 |
| `Send` | 会话查询、消息队列 | 按当前账户加载绑定，复核目标访问权，按会话隔离幂等键 |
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

1. `Open` 绑定主体、作用域、定义版本。
2. `Send` 提交真人消息与选择；`IdempotencyKey` 去重。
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
| 会话 Runtime、事件游标、调度键 | ✅ 已落地并有单测 |
| 书架只读 + 审批改名 + 跨账号负例 | ✅ 外部测试包通过 |
| Go 侧 Pi 步骤、工具批次和审批 | `bootstrap` 测试夹具使用旧 Host，只证明过渡路径 |
| SDK 工具注册 | `sdkapp.Registration` 已有实现，生产尚未注册具体业务 |
| 独立 Runtime | 待直接装配窄端口并完成无 Host 验收，禁止将旧测试夹具提升为生产接线 |
| 通用业务写审批 | ✅ `runops.BusinessWriteApproval` 已落地；画布/媒体旧路径保持原样 |
| 上下文提供器接入 Pi 模型步 | ⏳ 未接线；当前只有运行器与测试调用 |
| Worker 工具目录/制品同步 | ⏳ 未接线；`agent/harness` 未改 |
| 真实 Worker 跨进程 smoke | ⏳ 未执行 |
| 旧 `canvas/agentadapter` 退役 | ⏳ 等新消费者切换后整批删除 |

已知缺口：`Open` 没有初始提示词；`Decision` 没有 reason；非画布选择不能写入 `FocusNodeIDs`；业务审批预览需要通用生成器。这些在接线片中解决，不在本文假装已完成。

## 10. 验收与守卫

- 单元测试：`go test ./internal/agent/sdk ./internal/agent/sdkapp ./internal/agent/context ./internal/agent/sessioncontrol ./internal/library/...`
- 旧路径回归使用 `go test ./cmd/server/bootstrap -run 'TestAgentSDK' -count=1`。独立 Runtime 验收不得构造 Host，真实 Worker 跨进程验收另行执行。
- 架构守卫：`go test ./internal/architecture -count=1`；`sdk` 不得 import 业务域或内核子包。
- 工具合同变化时同步 `agent/harness/TOOL_SCHEMA.json`、`ToolSchemaVersion`、`DirectoryVersion` 与 Worker 契约测试；本文不授权升版。
- 每个旧入口在替代路径通过对应验收后随调用点删除；禁止保留双写路径或第二份回执实现。
