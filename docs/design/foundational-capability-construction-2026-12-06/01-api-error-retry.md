# S1 API 错误 / reason / 重试施工合同（2026-12-06）

> **现状校正（2026-12-11）**：本文是 S1 施工合同快照。落地包为 `backend/internal/apierr`、`backend/internal/retrypolicy`、`backend/internal/kernel`（错误码）；`internal/app` 已删除（step 18，`9aada8da2`），文中 `app/errors.go` 等证据路径失效。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察依据：[运维合同](../foundational-capability-recon-2026-12-06/04-ops-contracts.md)、[codegraph 交叉扫描](../foundational-capability-recon-2026-12-06/07-codegraph-crosscut.md)、[前端平台](../foundational-capability-recon-2026-12-06/05-frontend-platform.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`
> 状态：施工规划；本轮只新增本文件，不改生产代码，不运行 test/build/lint/迁移/浏览器验收。

## 1. 目标与非目标

### 1.1 目标

把“一个错误在不同链路得到不同重试结论”的现状收口为可消费的窄合同：

- `backend/internal/apierr` 负责把领域错误投影为稳定的 HTTP/canvas/agent 传输结果；
- `backend/internal/retrypolicy` 负责纯分类与纯退避数学，不拥有队列、租约、任务状态机或 provider 知识；
- 后端 reason 注册表按 **HTTP envelope / canvas command / Agent event** 三个 surface 分开登记，不建一个全局业务枚举；
- HTTP 失败信封显式输出 `retryable`、`retryDisposition`、`retryAfterMs`，让客户端不再靠 HTTP status 或 `msg` 猜重试；
- 上游可能接单时进入 `retryable_uncertain`，禁止自动重复提交、重复扣费；
- OpenAPI 与契约测试冻结 surface、重试结论和字段形状；
- 新包只落 `backend/internal/<capability>`，`internal/app` 只做组合根，禁止新增 `internal/app/apierr`、`internal/app/retrypolicy` 或任何能力子目录。

### 1.2 非目标

- 不写前端 `ApiError`、reason union、`presentApiError()` 或页面 presenter；这些归 S9a。
- 不替换 `kernel.AppError`、`creationplatform.Error`、`task.LifecycleError`、`canvas/commands.Error`；它们仍是领域错误类型，只增加统一投影。
- 不把 provider、storage、polling、protocol 的错误分类搬进公共包；公共包只消费域内给出的稳定事实。
- 不建统一 worker、队列、claim/lease 或 scheduler；这些归 S3 `durablejob`。
- 不要求本轮把所有 handler、worker、SDK 消费者迁完；W1 只要求合同可消费、单消费者验收通过。
- 不改数据库、迁移、README、`docs/index.md` 或其他专题文档。
- 不把 HTTP、canvas、Agent 三个 surface 合成一个 reason 闭集；跨 surface 的同名字面量必须显式声明共享关系。

## 2. 现状证据与问题边界

| 现状 | 证据 | 本面处理 |
| --- | --- | --- |
| `kernel.AppError` 有 `Retryable`，但通用 HTTP 投影不输出它 | `backend/internal/kernel/errors.go:5-13`、`backend/internal/handler/response.go:44-83` | `apierr.Projection` 输出 `retryable` 与 `retryDisposition`；handler 接线作为消费迁移 |
| `ModelError.Details` 在 HTTP 投影时丢失 | `backend/internal/app/errors.go:65-95`、`backend/internal/handler/response.go:44-83` | `apierr.ProjectWithDetails` 提供显式详情入口；`ModelError.WithDetails` 的同步修复由 app owner 交接 |
| 创作平台是另一套稳定错误合同，`reason` 是平台错误码、`details.retryable` 表示重试 | `backend/internal/creationplatform/errors.go:29-83`、`backend/internal/handler/creation_platform.go:160-179` | 保留平台类型；`apierr` 增加顶层重试投影，平台 `details.retryable` 只作过渡别名 |
| canvas 命令错误是 `commands.Error{Reason string}`，桥接层把它转成 `kernel.AppError` | `backend/internal/canvas/commands/contracts.go:195-206`、`backend/internal/app/canvas_events_bridge.go:34-49`、`backend/internal/app/canvas_storyboard_split.go:52-67` | 建立 canvas reason 注册表与投影适配；不改命令语义 |
| Agent 事件 reason 主要藏在 `map[string]any` payload 或裸字符串中 | `backend/internal/app/cloud_agent_runtime.go:21-28`、`backend/internal/app/cloud_agent_media.go:583-625`、`backend/internal/app/agent_message_queue.go:59-65` | 建立 agent reason 注册表与事件投影；不改 Agent 运行时 |
| 可重试判断分散在 storage、polling、protocol、task diagnostic、media recovery | `backend/internal/storage/errors.go:53-124`、`backend/internal/generation/polling/poll.go:204-251`、`backend/internal/generation/protocol_runtime.go:312-326`、`backend/internal/app/task_diagnostic.go:61-76`、`backend/internal/app/task_media_recovery.go:254-266` | `retrypolicy` 只接收域内事实；域内分类保留 |
| 退避公式至少 7 套，attempt 起算、cap、jitter 不一致 | `backend/internal/app/resource_deletion_worker.go:197-200`、`backend/internal/app/resource_offload_worker.go:29-31`、`backend/internal/app/cloud_agent_worker_recovery.go:226-247`、`backend/internal/app/payment_worker.go:70` | 只抽纯函数；各队列参数和重试资格仍归域内 |
| 前端 `ApiError` 已有机器字段，但 `STANDARD_API_ERROR_REASONS` 缺少部分 Agent reason，页面仍常退化为 `error.message` | `web/src/services/api/request.ts:21-43`、`web/src/services/api/error-codes.ts:15-43`、`web/src/lib/generation-error.ts:27` | 本面只冻结后端 wire 字段与注册表快照；union/presenter 交 S9a |

### 2.1 为什么必须按 surface 分开

- HTTP envelope 的 `reason` 是“客户端 HTTP 分支键”；
- canvas command 的 `reason` 是“命令/工具/回执分支键”；
- Agent event 的 `reason` 是“运行事件展示与恢复分支键”。

三者可以共享少量字面量（例如 `invalid_argument`、`permission_denied`），但语义、生命周期和消费者不同。把它们合并成一个全局枚举会让 canvas 的 `entity_version_conflict` 和 Agent 的 `agent_run_finished` 被迫共享 owner、文档和删除条件。

本合同的折中：

- Go 侧按 surface 建注册表，各自有 owner、是否进入 OpenAPI、是否与其他 surface 共享；
- wire 上保留既有稳定字面量，不强制加前缀，避免破坏已发布客户端和回放数据；
- HTTP 信封增加可选 `reasonSurface`；缺省为 `http`，canvas/agent 桥接必须显式写出；
- 同一字面量跨 surface 时必须登记 `SharedWith`，并有双方测试；不允许“看起来一样就自动共用”。

## 3. 主要落点与保护路径

### 3.1 S1 主要落点

| 路径 | 允许改动 |
| --- | --- |
| `backend/internal/apierr/**` | 新建 surface/reason 注册表、投影类型、纯适配函数与单元测试 |
| `backend/internal/retrypolicy/**` | 新建 `Disposition`、`Facts`、`Decision`、`ParseRetryAfter`、`CappedExponentialDelay` 与单元测试 |
| `backend/internal/apierr/reasons_http.go` | HTTP surface 注册表 |
| `backend/internal/apierr/reasons_canvas.go` | canvas surface 注册表 |
| `backend/internal/apierr/reasons_agent.go` | Agent surface 注册表 |
| `backend/internal/handler/openapi.yaml` | 只改 `Envelope` / `ErrorEnvelope` / `PlatformErrorEnvelope` 的错误字段与描述 |
| `backend/internal/handler/openapi_contract_test.go` 或新增 `openapi_error_contract_test.go` | OpenAPI 字段、surface、disposition 契约测试 |
| `backend/internal/architecture/package_roles.go` | 只新增 `apierr: domain`、`retrypolicy: domain` 两行；该文件是跨面共享文件，合并时由汇总阶段核对 |

### 3.2 保护路径

- `backend/internal/app/**`，尤其禁止新增 `backend/internal/app/apierr`、`backend/internal/app/retrypolicy` 或任何能力子目录。
- `backend/internal/service/**`：S1 不新增别名或函数；service 继续只做既有再导出。
- `backend/internal/canvas/commands/**`、`backend/internal/canvas/**`：S1 不改变命令 reason 语义；canvas owner 后续按注册表迁移。
- `backend/internal/app/cloud_agent*.go`、`backend/internal/app/agent_*.go`、`backend/internal/handler/agent*.go`、`backend/internal/handler/internal_agent.go`：S1 不改变 Agent 运行时和事件结构。
- `backend/internal/storage/**`、`backend/internal/generation/**`、`backend/internal/protocol/**`、`backend/internal/task/**`：S1 不搬域内分类。
- `web/**`：前端 reason 消费、union、presenter 全部归 S9a。
- `agent/**`、`backend/internal/repository/**`、`backend/internal/model/**`、`backend/internal/database/**`。
- 根 `README.md`、`docs/index.md`、其他 `docs/**` 文件；本轮只新增本文件。

### 3.3 组合根硬规则

- `internal/app` 只允许装配、端口注入和迁移期 bridge；不得新增能力实现、公共 DTO 或新子包。
- 新包必须登记 `architecture/package_roles.go`；未知包不能以 app 为默认父级，也不能登记基线豁免。
- 消费者适配器放 `internal/taskadapters/<consumer>` 或对应业务域；S1 的适配器只放 `apierr` 的纯函数面，不碰业务域。

## 4. 依赖与接口冻结点

### 4.1 `retrypolicy`：叶子包，只依赖标准库

`retrypolicy` 不 import `kernel`、`apierr`、`app`、`handler`、`storage`、`generation`、`protocol`、`task` 或任何 provider 包。

```go
package retrypolicy

type Disposition string

const (
    NotSubmitted       Disposition = "not_submitted"
    Retryable          Disposition = "retryable"
    RetryableUncertain Disposition = "retryable_uncertain"
    Terminal           Disposition = "terminal"
)

type Operation string

const (
    OperationRead            Operation = "read"
    OperationIdempotentWrite Operation = "idempotent_write"
    OperationSubmit          Operation = "submit"
)

type Facts struct {
    StatusCode              int
    RequestWritten          bool
    ResponseReceived        bool
    TransportFailure        bool
    Timeout                 bool
    UpstreamRejected        bool
    UpstreamMayHaveAccepted bool
    IdempotencyKey          bool
    RetryAfter              time.Duration
    Source                  string
}

type Decision struct {
    Disposition Disposition
    Retryable   bool
    RetryAfter  time.Duration
    Source      string
}

func Decide(operation Operation, facts Facts) Decision
func ParseRetryAfter(value string, now time.Time) time.Duration
func CappedExponentialDelay(attempt int, base, cap time.Duration, jitter float64, randFloat func() float64) time.Duration
func EffectiveDelay(backoff, retryAfter time.Duration) time.Duration
```

冻结语义：

- `attempt` 是“此前已尝试次数”，0 表示第一次重试；`delay = min(base * 2^attempt, cap)`。
- `jitter` 取值 `[0,1]`；`randFloat == nil` 表示不加 jitter；加 jitter 时结果落在 `[1-jitter, 1+jitter]`，再夹到 `[0, cap]`。
- `ParseRetryAfter` 只接受正整数秒或未来 HTTP 日期；空、非法、过去时间、负数一律返回 0。
- `EffectiveDelay` 返回 `max(backoff, retryAfter)`；它不替调用方决定最大等待，调用方若不能等超过 `retryAfter`，必须终止或延后，不得缩短服务端要求。
- `Decision.Retryable` 只对 `NotSubmitted` / `Retryable` 为 true；`RetryableUncertain` 和 `Terminal` 为 false。
- 未知错误、空 `Facts`、未识别的 4xx 一律 `Terminal`；不得默认重试。

### 4.2 四种结论的判定规则

| 结论 | 判定 | 消费者行为 |
| --- | --- | --- |
| `not_submitted` | 提交类操作尚未写出请求（DNS、连接建立失败、请求体未发送） | 可安全重试；不得计费、不得提示“已提交” |
| `retryable` | 读/幂等写遇到 408、425、429、5xx、传输失败；或提交类操作被上游明确拒收且无副作用 | 可自动重试；仍受 `Retry-After` 与最大次数约束 |
| `retryable_uncertain` | 提交类操作已写出请求但未收到确定响应，或上游可能已接单 | 不自动重复提交；先查询原任务/原幂等键，结果不确定时交人工或延迟核对 |
| `terminal` | 参数、鉴权、权限、冲突、明确 4xx、未知错误 | 不重试；按 reason 展示或修正输入 |

提交类操作的保守规则：

- `!RequestWritten`：优先 `not_submitted`；
- `RequestWritten && !ResponseReceived`：优先 `retryable_uncertain`；
- `UpstreamMayHaveAccepted`：强制 `retryable_uncertain`，即使调用方有自动重试配置；
- `UpstreamRejected` 且无副作用：`retryable` 或 `terminal` 由域内事实决定；域内未声明时按 `terminal`；
- `429` 只有在幂等键存在且域内明确“未接单”时才可 `retryable`；否则按 `retryable_uncertain` 处理。

### 4.3 `apierr`：投影与注册表

`apierr` 只 import 标准库、`kernel` 和 `creationplatform`；不 import `app`、`service`、`handler`、`canvas/commands`、`task` 或任何 provider 包。

```go
package apierr

type Surface string

const (
    SurfaceHTTP   Surface = "http"
    SurfaceCanvas Surface = "canvas"
    SurfaceAgent  Surface = "agent"
)

type ReasonSpec struct {
    Surface     Surface
    Value       string
    Owner       string
    SharedWith  []Surface
    OpenAPI     bool
    Description string
}

type Projection struct {
    Status           int
    Code             int
    Surface          Surface
    Reason           string
    Message          string
    Retryable        bool
    RetryDisposition retrypolicy.Disposition
    RetryAfter       time.Duration
    Details          map[string]any
    Cause            error
}

func Project(err error) Projection
func ProjectWithDetails(err error, details map[string]any) Projection
func ProjectWithDecision(err error, decision retrypolicy.Decision) Projection
func CanvasProjection(status, code int, reason, message string, details map[string]any, decision retrypolicy.Decision) Projection
func AgentProjection(reason, message string, decision retrypolicy.Decision, details map[string]any) Projection

func Lookup(surface Surface, value string) (ReasonSpec, bool)
func Validate(surface Surface, value string) error
func Snapshot() []ReasonSpec
```

冻结语义：

- `Project` 识别 `*kernel.AppError` 和 `*creationplatform.Error`；其他错误一律 500、`internal`、`terminal`、不泄露 `Cause`。
- `ProjectWithDetails` 只用于显式详情传递；`ModelError.Details` 的调用方在 handler 接线时传入，不通过反射读取。
- `ProjectWithDecision` 允许提交/任务链路传入 `retrypolicy.Decide` 的结果；未传时只按 `AppError.Retryable` 回退为 `retryable`/`terminal`，不推断 `not_submitted` 或 `uncertain`。
- `CanvasProjection` 与 `AgentProjection` 只接收已确定的字段，不 import 域包；桥接层负责从 `commands.Error` 或事件 payload 取值。
- `Lookup` 未命中返回 false；`Validate` 未命中返回错误。迁移期运行时可以不强制拒绝，但新增 reason 的契约测试必须失败。
- `Snapshot` 返回稳定排序的副本，供 S9a 生成前端 union 或做契约比对；不暴露可变全局切片。

### 4.4 wire 冻结点

HTTP 失败信封在既有 `{ code, data, msg, reason }` 上增加：

| 字段 | 类型 | 出现条件 | 语义 |
| --- | --- | --- | --- |
| `reasonSurface` | `http` / `canvas` / `agent` | 可选；缺省 `http` | 声明 `reason` 所属 surface；canvas/agent 桥接必须显式写 |
| `retryDisposition` | `not_submitted` / `retryable` / `retryable_uncertain` / `terminal` | 失败时建议必出；迁移期可缺省 | 四种重试结论的唯一来源 |
| `retryable` | boolean | 失败时建议必出；迁移期可缺省 | 便捷投影：仅 `not_submitted` / `retryable` 为 true |
| `retryAfterMs` | integer >= 0 | 可选 | 服务端要求的最早重试间隔；来自 `Retry-After` 或域内提示 |
| `details` | object | 可选 | 业务详情；平台 `details.retryable` 只作过渡别名 |

兼容规则：

- 旧客户端忽略新字段，仍可按既有 `reason` 分支；新客户端不得用 `retryable` 反推 `retryable_uncertain`。
- `creationplatform` 的 `reason` 继续是平台错误码；`failPlatform` 在迁移期同时写顶层 `retryable` 与 `details.retryable`，两者必须来自同一 `Projection`。
- `reason` 的 wire 值不因 surface 改名；`reasonSurface` 只做命名空间消歧。

## 5. 原子施工切片

### 切片 1：冻结 `retrypolicy` 纯原语

**路径**

- `backend/internal/retrypolicy/policy.go`
- `backend/internal/retrypolicy/backoff.go`
- `backend/internal/retrypolicy/retry_after.go`
- `backend/internal/retrypolicy/policy_test.go`
- `backend/internal/retrypolicy/backoff_test.go`
- `backend/internal/retrypolicy/retry_after_test.go`
- `backend/internal/architecture/package_roles.go`（只加 `retrypolicy: domain`）

**改动**

- 实现 `Disposition`、`Operation`、`Facts`、`Decision`、`Decide`。
- 实现 `ParseRetryAfter` 与 `CappedExponentialDelay`、`EffectiveDelay`。
- 不接任何消费者，不 import 任何域包。

**退出条件**

- 四种结论的表驱动测试通过，包含：未知错误 -> `terminal`；提交未写出 -> `not_submitted`；提交已写出无响应 -> `retryable_uncertain`；明确 4xx -> `terminal`；幂等读 5xx -> `retryable`。
- `Retry-After` 秒数、HTTP 日期、过去日期、非法值、负值用例通过。
- 退避的 0/1/多次 attempt、cap、jitter 上下界、`nil randFloat` 用例通过。
- `go test ./internal/retrypolicy -count=1` 与 `go test ./internal/architecture -count=1` 通过（后续执行，本轮不跑）。

**回退**

删除整个 `backend/internal/retrypolicy` 目录并移除 `package_roles.go` 的两行登记；无消费者，无 wire 变化。

### 切片 2：建立三 surface reason 注册表

**路径**

- `backend/internal/apierr/reason.go`
- `backend/internal/apierr/reasons_http.go`
- `backend/internal/apierr/reasons_canvas.go`
- `backend/internal/apierr/reasons_agent.go`
- `backend/internal/apierr/reason_test.go`
- `backend/internal/architecture/package_roles.go`（只加 `apierr: domain`）

**改动**

- 定义 `Surface`、`ReasonSpec`、`Lookup`、`Validate`、`Snapshot`。
- HTTP 注册表先覆盖：`kernel` 标准 reason、模型错误码、创作平台错误码、当前 OpenAPI `ErrorEnvelope.reason` 已列出的值。
- canvas 注册表先覆盖实际跨 HTTP/工具边界的字面量：`invalid_operation`、`permission_denied`、`entity_deleted`、`entity_version_conflict`、`revision_conflict`、`history_conflict`、`operation_id_reused`、`receipt_missing`、`canvas_events_epoch_required`、`canvas_edit_lease_conflict`、`canvas_concurrent_write`、`canvas_field_conflict`、`canvas_object_missing`、`canvas_media_assets_pending`、`canvas_mutation_id_reused`、`canvas_document_format_conflict`、`canvas_invalid_base`、`canvas_history_resources_missing`、`reference_migration_*`、`shot_migration_*`。
- Agent 注册表先覆盖：`kernel/agent_errors.go` 的 8 个 reason、`agent_interjection_*`、`agent_run_state_busy`、`agent_scope_invalid`、`agent_conversation_stale_parent`、`agent_protocol_mismatch`、`director_preview_not_found`、`director_viewport_unavailable`、`model_step_timeout`、`model_request_timeout`、`model_connection_reset`、`model_connection_refused`、`model_stream_stalled`、`model_task_failed`、`truncated_output`、`tool_retry_exhausted`、`completion_blocked`。
- 跨 surface 的字面量必须写 `SharedWith`；例如 `invalid_argument`、`permission_denied` 同时在 HTTP/canvas 注册时，双方都要有测试。

**退出条件**

- 重复登记、未知 surface、空 owner、共享未声明都有负例测试。
- HTTP 注册表覆盖当前 `openapi.yaml` 中 `ErrorEnvelope.reason.enum` 的全部值；若 OpenAPI 改成 string，则覆盖 `apierr` 自带的 HTTP 快照。
- canvas/agent 注册表覆盖测试用显式清单核对源码字面量；新增未登记字面量必须失败。
- `Snapshot()` 顺序稳定、返回副本，调用方修改不污染注册表。
- `go test ./internal/apierr -count=1` 通过（后续执行）。

**回退**

删除 `backend/internal/apierr` 目录并移除 `package_roles.go` 的 `apierr` 行；不接消费者，不影响运行时。

### 切片 3：实现 `apierr` 投影

**路径**

- `backend/internal/apierr/project.go`
- `backend/internal/apierr/project_test.go`

**改动**

- 实现 `Project`、`ProjectWithDetails`、`ProjectWithDecision`、`CanvasProjection`、`AgentProjection`。
- 对 `*kernel.AppError` 保留 `Status/Code/Reason/Message/Retryable/Details`；对 `*creationplatform.Error` 保留平台错误码与 `Retryable`。
- 未知错误统一 500/`internal`/`terminal`，不把 `Cause` 写入 `Message` 或 `Details`。
- `Retryable` 由 `RetryDisposition` 派生，不允许两个字段各自计算。

**退出条件**

- `AppError` 的 `Details`、平台 `details.retryable`、`ProjectWithDetails` 的显式详情都能到达投影。
- `ProjectWithDecision` 的 `retryable_uncertain` 映射为 `retryable=false`，且保留 `retryAfterMs`。
- 未知错误、nil error、空 reason、非法 status 都有负例。
- `go test ./internal/apierr -run 'TestProject' -count=1` 通过（后续执行）。

**回退**

删除 `project.go`/`project_test.go`，保留注册表；无消费者，不影响 wire。

### 切片 4：OpenAPI 与契约测试

**路径**

- `backend/internal/handler/openapi.yaml`
- `backend/internal/handler/openapi_contract_test.go` 或新增 `openapi_error_contract_test.go`

**改动**

- `Envelope` / `ErrorEnvelope` 增加 `reasonSurface`、`retryDisposition`、`retryable`、`retryAfterMs`。
- `reason` 从闭集 enum 改为 string，描述指向 `apierr` 注册表；surface 和 disposition 仍用 enum 冻结。
- `PlatformErrorEnvelope` 增加顶层 `retryable`；`details.retryable` 标记为过渡别名。
- `ErrorEnvelope.code` 补上当前已使用的 `40401`、`40902` 等业务 code，避免文档与信封继续漂移。

**退出条件**

- 契约测试解析 YAML，断言 `reasonSurface` 的 enum 与 `apierr.Surface` 常量一致，`retryDisposition` 的 enum 与 `retrypolicy.Disposition` 常量一致。
- 契约测试断言 `retryable`、`retryAfterMs` 存在，且 `reason` 不再维护独立闭集。
- `TestOpenAPIRouteContract` 仍通过；新增字段不要求新增路由，也不往 `openapi-route-baseline.txt` 加行。
- `go test ./internal/handler -run 'TestOpenAPI|TestFailService' -count=1` 通过（后续执行）。

**回退**

恢复 `openapi.yaml` 的错误 schema 和对应测试；不影响 Go 运行时。

### 切片 5：单消费者验收（交接片，非 S1 主要落点）

**路径**

- `backend/internal/handler/response.go`
- `backend/internal/handler/creation_platform.go`
- `backend/internal/app/errors.go`（只做 `ModelError.WithDetails` 同步内嵌 `AppError.Details`）
- 对应 handler/app 测试

**改动**

- `failService` / `writeAppError` / `writeFailure` 改调 `apierr.Project` 或 `ProjectWithDetails`；HTTP 失败信封统一写 `retryable`、`retryDisposition`、`retryAfterMs`、`reasonSurface`。
- `failPlatform` 用同一个 `Projection` 写顶层 `retryable`，迁移期保留 `details.retryable`。
- `ModelError.WithDetails` 同步 `AppError.Details`，确保 `ProjectWithDetails` 不再需要特殊分支。

**退出条件**

- `TestFailServiceRegistrationCooldown`、`TestFailServiceProjectsAppError`、`TestFailServiceProjectsProjectNameConflictReason`、`TestFailServicePreservesPlatformRejections` 全部通过。
- 新增负例：`retryable_uncertain` 在 HTTP 信封中 `retryable=false`、`retryDisposition=retryable_uncertain`；未知错误 `terminal`；平台信封顶层与 `details.retryable` 一致。
- 不改变现有 reason 字面量；不新增 `internal/app` 子包。
- `go test ./internal/handler ./internal/app -run 'TestFailService|TestModelError' -count=1` 通过（后续执行）。

**回退**

恢复 handler/app 的旧投影调用；`apierr` 包和测试保留，不影响其他切片。

## 6. 消费者迁移顺序与旧路径删除条件

### 6.1 迁移顺序

1. **HTTP handler 单消费者**：先接 `failService` / `writeAppError` / `failPlatform`，证明 `Projection` 可消费；这是 W1 的验收点。
2. **canvas 桥接**：`app/canvas_events_bridge.go`、`app/canvas_storyboard_split.go` 等把 `commands.Error` 投影为 `CanvasProjection`，显式写 `reasonSurface=canvas`；canvas 命令生产者逐步改用注册表常量。
3. **Agent HTTP 与事件**：`kernel.AppError` 路径接 `apierr.Project`；`run_failed` / `tool_failed` / `model_step_stop` 等事件通过 `AgentProjection` 补 `retryDisposition`/`retryable`；Agent 内部工具分类仍留在 Agent 域。
4. **task lifecycle**：`task.LifecycleError` 在 app 适配层映射为 `Projection`；`Retryable` 与 `RetryDisposition` 由同一决策产生，不另写一套。
5. **provider/storage/polling**：域内先输出 `retrypolicy.Facts`，再接 `Decide`；只替换“重试布尔判断”，不替换 provider 状态码分类、轮询状态机或媒体恢复流程。

### 6.2 旧路径删除条件

| 旧路径 | 删除条件 |
| --- | --- |
| handler 里按 HTTP status 重算 `retryable` | `apierr.Projection` 成为唯一来源，且 handler 测试覆盖四结论后删除 |
| 平台 `details.retryable` | S9a 改为读顶层 `retryable`/`retryDisposition`，并有一个发布周期的兼容验证后删除 |
| `AppError.Retryable` 直接写响应 | 所有 HTTP 投影走 `Projection` 后保留为域内输入，不再直接决定 wire |
| `generation.ParseRetryAfter` 的本地实现 | 所有调用方改用 `retrypolicy.ParseRetryAfter`，且 polling/protocol 测试通过后删除 |
| 各队列的 `retryDelay`/`resourceDeletionRetryDelay`/`piScheduleWorkerRecovery` 数学 | 对应队列改用 `CappedExponentialDelay`，且保留各自 base/cap/jitter 参数与测试后删除 |
| canvas 裸 reason 字面量 | canvas 注册表覆盖且命令测试通过；新字面量由契约测试阻断后逐步替换 |
| Agent 裸 reason 字面量 | Agent 注册表覆盖且事件/回执测试通过；新增字面量由契约测试阻断后逐步替换 |
| 前端 `STANDARD_API_ERROR_REASONS` 手写漂移 | S9a 改为从 `apierr.Snapshot()` 生成或校验后删除手写并集 |

### 6.3 不得删除的类型

- `kernel.AppError`、`creationplatform.Error`、`task.LifecycleError`、`canvas/commands.Error` 继续保留。
- 本面只统一“如何投影/如何判定重试”，不统一领域错误类型本身。

## 7. 硬门禁与软门禁

### 7.1 硬门禁

- 未知错误默认 `terminal`，`retryable=false`；不得默认重试。
- 提交类操作已写出请求但无确定响应时必须是 `retryable_uncertain`；不得自动重复提交或重复扣费。
- `retryable=true` 只能来自 `not_submitted` / `retryable`；`retryable_uncertain` / `terminal` 必须为 false。
- `Retry-After` 不得被缩短；非法/过去值不得产生负延迟；`retryAfterMs` 不得为负。
- reason 注册表不得有重复项；跨 surface 共享必须显式 `SharedWith`；新增 HTTP reason 必须登记。
- canvas/agent 新增 reason 字面量必须进入对应注册表；未登记由契约测试阻断。
- OpenAPI 的 `reasonSurface` / `retryDisposition` enum 必须与 Go 常量一致；`reason` 不再维护第二套闭集。
- `apierr` / `retrypolicy` 不得 import `app`、`service`、`handler`、`repository`、`model`、`database` 或 provider 域包；`retrypolicy` 只依赖标准库。
- 不得新增 `internal/app` 子目录；新包必须登记 `package_roles.go`，且不能登记基线豁免。
- 错误响应不得包含 `Cause`、DSN、密钥、Header、上游 URL 或原始响应体。

### 7.2 软门禁

- W1 不要求全量消费者迁移；HTTP handler 单消费者通过即可，但 canvas/agent 注册表必须覆盖当前跨边界字面量，未覆盖项要有债务 ID、owner、退出切片。
- 前端 union 漂移在 S9a 完成前可暂时存在，但 S1 必须提供 `Snapshot()` 与 wire 字段；不得声称前端已同步。
- 各队列的退避数学迁移可分批；未迁移的队列保留原测试，但不得新增第二套“可重试”布尔判断。
- 全量 `go test ./...`、web build/test、docs build 属汇总阶段；S1 只跑窄检查。

## 8. 后续窄检查命令（只写，不执行）

以下命令是后续施工/汇总阶段的门禁清单，本轮规划未运行，不能当作已通过证据。

```powershell
cd backend
go test ./internal/retrypolicy -count=1
go test ./internal/apierr -count=1
go test ./internal/handler -run 'TestOpenAPI|TestFailService' -count=1
go test ./internal/architecture -count=1
```

切片 2 的注册表覆盖测试（按实际测试名替换）：

```powershell
cd backend
go test ./internal/apierr -run 'TestReasonRegistry|TestCanvasReason|TestAgentReason' -count=1
```

切片 5 接线后：

```powershell
cd backend
go test ./internal/handler -run 'TestFailService|TestOpenAPI' -count=1
go test ./internal/app -run 'TestModelError|TestCloudAgent.*Reason' -count=1
```

消费者迁移到 polling/storage/protocol 后，按改动范围补：

```powershell
cd backend
go test ./internal/generation/polling -run 'TestRetryable|TestRunWaits' -count=1
go test ./internal/storage -run 'TestClassifyError' -count=1
go test ./internal/generation -run 'TestRetryable|TestProtocol' -count=1
```

格式化与架构基线（只在本次改动文件上执行，不跑全目录 format）：

```powershell
cd backend
gofmt -l internal/apierr internal/retrypolicy
go run ./cmd/check-architecture-baseline --base <可信基准SHA>
```

## 9. 与其他面的交接与冲突规避

| 面 | 交接点 | 冲突规避 |
| --- | --- | --- |
| S2 关联/审计/脱敏 | `Projection` 不写 `requestId`/`traceId`；S2 在日志/审计层读取 correlation | S1 不改 `logging`、`correlation`、`audit`、`redact` |
| S3 持久作业 | S3 消费 `CappedExponentialDelay`、`EffectiveDelay`、`Decision` | S1 不实现 claim/lease/attempt/terminal；S3 自己选 base/cap/jitter 和重试资格 |
| S5 配置/策略 | 重试参数由调用方传入；S1 不读 env、不建全局配置 | S1 不碰 `config`、`policysettings`、`platform` |
| S6 Agent 运行时 | S6 提供工具/模型错误事实；S1 提供 `AgentProjection` 与 agent reason 注册表 | S1 不改 `cloud_agent_*`、`agent_*`、工具审批/回执 |
| S7 可观测性/TaskLog | S7 消费 `Reason`/`RetryDisposition` 做结构化事件 | S1 不改 `observability`、TaskLog 模型或发射点 |
| S9a Web 能力与 scope | S9a 消费 `reasonSurface`、`retryDisposition`、`retryable`、`retryAfterMs` 和 `Snapshot()`；实现 `presentApiError()` 与 union | S1 不改 `web/**`；S9a 不改后端 reason 注册表 |
| S9b Web 展示 | 只消费错误展示结果，不新增 reason 语义 | S1 不碰任务/Agent/资源 presentation |
| S10 薄工具 | `ParseRetryAfter` 可替代重复解析；S10 不建第二套重试 helper | S1 不建大一统 utils；S10 不复制 `retrypolicy` 数学 |
| task 控制面 | `task.LifecycleError` 保留；S1 只做投影映射 | S1 不建第二套任务状态机、ExecutionLease 或结果路由 |
| canvas 计划 | canvas 命令 reason 由 canvas owner 迁移到注册表 | S1 不改命令语义、快照、事件投影；canvas 新增 reason 必须同步注册表 |
| 架构守卫 | `package_roles.go` 是共享文件，S1 只加两行 | 其他面也在改时由汇总阶段统一核对；S1 不把该文件算作主要落点 |

## 10. 第一片可开工的最小范围

第一片只做 **`backend/internal/retrypolicy` 纯原语**，不碰任何消费者、wire、OpenAPI 或前端：

- 新建 `backend/internal/retrypolicy/policy.go`：`Disposition`、`Operation`、`Facts`、`Decision`、`Decide`。
- 新建 `backend/internal/retrypolicy/retry_after.go`：`ParseRetryAfter`。
- 新建 `backend/internal/retrypolicy/backoff.go`：`CappedExponentialDelay`、`EffectiveDelay`。
- 新建三个对应测试文件，覆盖四结论、未知错误、提交不确定、`Retry-After`、cap/jitter。
- 在 `backend/internal/architecture/package_roles.go` 只加 `"retrypolicy": "domain"`；若该文件正被其他面修改，先与汇总阶段协调，不覆盖他人改动。

开工即验收：

- `go test ./internal/retrypolicy -count=1` 通过；
- `go test ./internal/architecture -count=1` 通过；
- 没有新增 import 到 `app`/`handler`/provider 域包；
- 没有新增 `internal/app` 子目录；
- 没有任何 wire 或消费者行为变化。

这一片风险最低，但先把“未提交 / 可重试 / 结果不确定 / 终止”和 `Retry-After`、退避数学冻结下来；后续 `apierr`、OpenAPI 和 handler 接线都只消费这组结果，不再各自解释。
