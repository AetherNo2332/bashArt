# S2 关联、审计与脱敏施工合同

> **现状校正（2026-12-11）**：本文是 S2 施工合同快照。落地包为 `backend/internal/correlation`、`backend/internal/audit`、`backend/internal/redact`、`backend/internal/logging`；`internal/app` 已删除（step 18，`9aada8da2`）。§迁移编号规则仍成立：fork 新迁移在 v78 之后各自编号，不得复用上游已用号。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察报告：[运维合同](../foundational-capability-recon-2026-12-06/04-ops-contracts.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`；当前工作树 HEAD 为 `02d593c8a`，施工前按路径和符号复核行号。
> 状态：施工合同；本轮只新增规划文档，不改生产代码，不运行 test/build/lint/迁移。

## 0. 结论先行

| 结论 | 施工口径 |
| --- | --- |
| 当前没有 `correlation`、`audit`、`redact` 三个包 | 新建三个窄包，只承担 ID 传递、审计事件、脱敏规则；不建“运维平台”或“安全中台” |
| `logging` 已经是后端唯一日志出口 | 只扩展字段常量和安全投影 helper，不新增第二个日志出口、不改 `Setup` 语义 |
| Handler 已生成 request/trace ID，但应用层拿不到 | 新增 `correlation` 上下文合同，由中间件写入、`app`/`handler`/`task`/`agent` 只读消费 |
| 审计是自由字符串 + `map[string]any`，且 5 处恢复路径静默吞错 | 引入 typed `Action`/`TargetType`/`Reason` 与事务内写入；审计失败必须进入操作错误 |
| 脱敏有 6+ 套局部实现和 3 种占位符 | 统一到 `redact` 的 Header/Query/Body/Text/URL/DSN 六类规则与单一占位符 `[REDACTED]` |
| 用户可见文案 `[链接已隐藏]`/`[地址已隐藏]` 与内部占位符混用 | 内部统一 `[REDACTED]`；用户文案仅作为展示别名保留，不得反向污染日志/审计 |
| 新增顶层包会被架构守卫拦截 | `correlation`/`audit`/`redact` 必须在 `architecture/package_roles.go` 登记为 `domain`，不得往 `baseline.json` 加豁免 |

一句话：S2 交付四个可被其他面直接消费的窄合同——`correlation`、`audit`、`redact`、`logging` 字段与安全投影——不是一套新的运维/安全基础设施。

## 1. 目标、非目标与主要落点

### 1.1 目标

- 建立 `backend/internal/correlation`：在 `context.Context` 中携带 `request_id`/`trace_id`，提供生成、归一化、读取和派生能力。
- 建立 `backend/internal/audit`：typed 事件、动作目录、目标类型、原因、元数据构建器和同事务写入合同。
- 建立 `backend/internal/redact`：统一 Header/Query/Body/Text/URL/DSN 脱敏，统一占位符，支持跨分片流式脱敏。
- 扩展 `backend/internal/logging`：稳定字段常量、`WithRequestContext`、`RequestAttrs`、`SafeError`、`SafeExcerpt`、`Error`。
- 把系统渠道 CRUD 和 5 条人工恢复路径接入真实审计，消除 `_ = s.appendAdminAudit(...)`。
- 把现有分散脱敏实现收敛到 `redact`，保留诊断白名单、供应商错误分类、登录脱敏等域内语义。

### 1.2 非目标

- 不实现 S7 的 observability 事件、TaskLog schema、指标读取面或 `/metrics`；S2 只提供 ID、脱敏和日志字段。
- 不修改 task/identity 状态机、`CreateTaskRequest`/`Task` 的既有 `TraceID`/`RequestID` 语义，只做写入与继承。
- 不实现插件权限、Agent 工具授权、审批或计费；这些属于 S6/S8 与外部轨道。
- 不修改前端、`web/`、OpenAPI 生成物或 UI 展示；用户可见占位符只作为既有展示别名保留。
- 不新建审计查询 API、审计归档任务、SIEM 导出、日志聚合或告警平台。
- 不引入新的数据库驱动、ORM、迁移框架或第三方脱敏库。
- 不把 `app` 变成能力包：`internal/app` 只做组合根、适配器和既有调用点的薄迁移。

### 1.3 路径边界

| 类型 | 路径 | 规则 |
| --- | --- | --- |
| 本面主要落点 | `backend/internal/correlation/**` | ID 合同、上下文 helper、归一化与测试 |
| 本面主要落点 | `backend/internal/audit/**` | 事件、动作目录、元数据构建器、事务写入端口与测试 |
| 本面主要落点 | `backend/internal/redact/**` | Header/Query/Body/Text/URL/DSN、流式脱敏与测试 |
| 本面扩展落点 | `backend/internal/logging/**` | 字段常量与安全投影 helper；不改日志出口、级别和格式 |
| 本面消费迁移 | `backend/internal/app/admin_channels.go`、`media_transport.go`、`provider_task_recovery.go`、`task_media_recovery.go` | 只接入审计与 correlation，不新增能力子包 |
| 本面消费迁移 | `backend/internal/platform/api_call_payload.go`、`backend/internal/task/runtime/redaction.go`、`backend/internal/app/diagnostics*.go`、`backend/internal/handler/custom_proxy.go`、`backend/internal/handler/response.go`、`backend/internal/generation/errors.go` | 改为调用 `redact`，保留域内语义 |
| 本面消费迁移 | `backend/internal/handler/request-context.go`、`backend/internal/handler/user_data.go`、`backend/internal/app/canvas_storyboard_split.go`、`backend/internal/app/canvas_task_submitter.go`、`backend/internal/app/cloud_agent_run_create.go` | 只做 correlation 传递与继承 |
| 外部轨道保护路径 | `backend/internal/model/models.go` 的 `AdminAuditEvent`、审计迁移、`backend/internal/repository/admin_audit.go` | 由 schema/repository owner 合并；S2 交字段与验收条件 |
| 外部轨道保护路径 | `backend/internal/observability/**`、TaskLog 模型/写入器 | S7 主要落点；S2 不修改 |
| 外部轨道保护路径 | task/identity 控制面、Agent worker 协议 | 对应轨道负责；S2 只交 ID 继承合同 |
| 禁改 | `web/`、`README.md`、其他设计文档、`docs/content/docs/**`（除数据库专题由 schema owner 同步） | 不把展示、索引或专题文档混进本面 |

`internal/app` 下不新增 `correlation`/`audit`/`redact` 子包、DTO 或 helper。确需接线时，只在既有文件内做薄适配，并把能力实现留在对应顶层包。

## 2. 现状证据

以下为 2026-12-06 静态核对结果，行号只用于定位，施工前必须按符号重新确认。

| 事实 | 证据 | 施工影响 |
| --- | --- | --- |
| Handler 为每个请求生成 `request_id`，并保留/生成 `trace_id`；响应头为 `X-Request-ID`、`X-Canvas-Trace-ID` | `backend/internal/handler/request-context.go` 的 `RequestCorrelationMiddleware`、`RequestID`、`TraceID`、`normalizeCorrelationID` | 已有 ID 源；缺的是应用层上下文 helper，不需要重造中间件 |
| 业务代码无法从 `context.Context` 读取上述 ID | `backend/internal/app`、`backend/internal/task` 无 `correlation` 包或等价 helper | 需要 S2-1 的 `WithRequest`/`IDsFrom` |
| 画布分镜拆分在 `ReadSnapshot`、`Prepare`、`Submit` 三处使用 `context.Background()` | `backend/internal/app/canvas_storyboard_split.go:120,155,200,260` | 请求 ID 在这里断链；需要把 `ctx` 贯穿 `SplitCanvasStoryboard` |
| `SplitCanvasStoryboard` 签名不含 `context.Context` | `backend/internal/app/canvas_storyboard_split.go:50`；调用方 `backend/internal/handler/user_data.go` | 需要改签名并同步 handler 与测试 |
| `canvasTaskSubmitter.Prepare` 接收 `ctx`，但 `CreateTask` 未写入 `TraceID`/`RequestID` | `backend/internal/app/canvas_task_submitter.go:57-63` | 任务创建后无法回溯请求；需要在 Prepare 内读取 correlation 并写入请求 |
| Agent 根 holding task 的 `CreateTaskRequest` 没有 ID | `backend/internal/app/cloud_agent_run_create.go:486` | Agent 根任务需继承触发请求的 ID |
| Agent observability 用 `run.ID`/`task.ID` 冒充 trace | `backend/internal/app/cloud_agent_runtime.go`、`backend/internal/app/cloud_agent_tool_dispatch.go` 的 `TraceID: run.ID` / `task.ID` | S2 只提供真实 trace；S7 负责事件字段语义，不在本面改事件 |
| `AdminAuditEvent` 只有 `ActorUserID/Action/TargetType/TargetID/Summary/MetadataJSON/CreatedAt` | `backend/internal/model/models.go:29-39` | 缺 `Reason`、`RequestID`、`TraceID`；需 schema owner 扩列 |
| 审计写入是 `json.Marshal(map[string]any)` + 字符串 action | `backend/internal/app/admin_audit.go:38-62`、`backend/internal/repository/admin_audit.go:28-30` | 无编译期约束、无脱敏、无关联 ID |
| 系统渠道 CRUD 没有审计 | `backend/internal/app/admin_channels.go` 的 `CreateSystemChannel`、`DuplicateSystemChannel`、`UpdateSystemChannel`、`DeleteSystemChannel` | 管理员改渠道密钥/上游地址不可追溯；S2-4 补齐 |
| 渠道保存已有事务边界 | `backend/internal/app/media_transport.go:57` 的 `saveChannelWithMediaTransport` 使用 `s.repo.Transaction`；`backend/internal/repository/repository.go:76` 提供 `Transaction` | 审计可以并入同一事务 |
| 5 条恢复路径静默吞审计错误 | `backend/internal/app/provider_task_recovery.go:80,132,220,226`；`backend/internal/app/task_media_recovery.go:426` | 审计失败被丢弃；S2-4 必须改为进入操作错误 |
| 已存在同事务审计范例 | `backend/internal/repository/agent_admission.go` 的 `SaveAgentSchedulerSetting(..., audit *model.AdminAuditEvent)`；`backend/internal/repository/logical_models.go` 的 `ArchiveLogicalModel` | 事务内写审计有先例，不需要新机制 |
| 脱敏实现分散且占位符不一致 | `platform/api_call_payload.go`、`task/runtime/redaction.go`、`app/diagnostics.go`、`app/diagnostics_headers.go`、`handler/custom_proxy.go`、`handler/response.go`、`generation/errors.go` | 需要 S2-5 统一规则，保留域内白名单/分类 |
| 用户文案与内部占位符混用 | `task/runtime/redaction.go:19-21` 定义 `[链接已隐藏]`/`[地址已隐藏]`；`platform/api_call_payload.go`、`handler/custom_proxy.go`、`app/diagnostics_headers.go` 使用 `[REDACTED]` | 内部统一 `[REDACTED]`；用户文案只做展示别名 |
| `logging` 是唯一出口，但字段名不统一 | `backend/internal/logging/logging.go` 包注释；`logging/http.go` 用 `latency_ms`，`logging/gorm.go` 用 `duration_ms`，GORM 直接写 `err.Error()` | S2-6 冻结字段常量与 `SafeError`，旧字段按切片迁移 |
| 当前 schema 版本为 117 | `backend/internal/database/migrations_zzzzzzzz_task_canvas_scope.go` | 文档不写死下一个版本号；由 schema owner 分配，禁止复用已用号。注意两条编号线：上游 schema 到 v77，fork Agent 运行时独立用 **v78**（`forkAgentRuntimeMigrationVersion`） |

## 3. 依赖与接口冻结点

### 3.1 S1：错误投影

- S2 的 `logging.SafeError` 必须优先消费 S1 的安全错误投影（稳定 `reason`/`code`/用户可见消息），不得自行解析 `err.Error()` 猜类型。
- S2 不定义 HTTP status、`reason` 枚举或 retryable；审计的 `Reason` 是“管理员操作原因/结果分类”，与 S1 的 API reason 不同命名空间，不能混用常量。
- S1 未落地时，`SafeError` 退化为 `redact.Text(err.Error())`，并在字段中标记 `error_type`；该退化路径必须在 S1 接入后删除。

### 3.2 S7：可观测性与 TaskLog

- S2 提供：`correlation.IDs`、`redact.*`、`logging` 字段常量与 `SafeError`/`SafeExcerpt`。
- S2 不修改 `backend/internal/observability/**`、TaskLog 模型/写入器、事件 kind 或 snapshot 语义。
- S7 的事件 `TraceID` 必须来自 `correlation.IDsFrom(ctx).TraceID`；`run.ID`/`task.ID` 只能作为业务实体 ID，不能冒充 trace。
- S7 若需要新增日志字段，先在 `logging` 常量表登记，再消费；不得在 `observability` 内另起 snake_case 字符串。

### 3.3 外部 task/identity 轨道

- S2 消费既有 `CreateTaskRequest.TraceID`/`RequestID` 与 `model.Task.TraceID`/`RequestID`，不新增字段、不改状态机。
- 任务创建时由调用方把 `correlation.IDsFrom(ctx)` 写入请求；task 轨道只负责持久化与回读，不负责生成 ID。
- 身份/权限由既有认证中间件提供；S2 不新增 actor 解析，不信任请求体里的用户 ID。
- 后台人工恢复的 actor 仍来自已认证管理员；审计事件必须记录真实 `ActorUserID`。

### 3.4 Agent

- 根 holding task 继承触发请求的 `request_id`/`trace_id`；子 run 默认继承根任务 ID，除非 Agent 轨道显式派生新 trace。
- Worker 通过 `/internal-agent` 领取运行后，从运行载荷绑定 ID 到 `context.Context`；不得在 worker 内重新生成 request ID。
- 外部 Worker 协议字段由 Agent 轨道维护；S2 只要求“载荷可携带 ID、worker 可绑定”，不改协议版本。

### 3.5 数据库迁移

- `AdminAuditEvent` 需要新增：
  - `Reason string`（`size:120`，可空）
  - `RequestID string`（`size:96`，`index`，可空）
  - `TraceID string`（`size:96`，`index`，可空）
- 迁移由 schema owner 分配版本号；本文档不写死版本，禁止复用任何已用号（原文「v75+」为当日边界；2026-12-11 实测 fork Agent 运行时为 v78）。
- 旧行允许三列为空；查询与导出必须容忍空值，不做回填猜测。
- 数据库专题 `docs/content/docs/backend/backend-database.mdx` 由 schema owner 同步；S2 不直接改该文档。

### 3.6 本面冻结 API

以下是语义合同，首版命名可等价，但字段语义和边界不能改变：

```go
// backend/internal/correlation
type IDs struct {
	RequestID string
	TraceID   string
}

func NewRequestID() string
func NormalizeTraceID(raw string) string
func WithRequest(ctx context.Context, ids IDs) context.Context
func IDsFrom(ctx context.Context) IDs
```

```go
// backend/internal/audit
type Action string
type TargetType string
type Reason string

type Event struct {
	ActorUserID string
	Action      Action
	TargetType  TargetType
	TargetID    string
	Summary     string
	Reason      Reason
	RequestID   string
	TraceID     string
	Metadata    Metadata
}

type Metadata map[string]any

type Tx interface {
	CreateAuditEvent(ctx context.Context, event Event) error
}

func NewEvent(actorID string, action Action, targetType TargetType, targetID string) Event
func WithAudit(tx Tx, event Event) error
```

```go
// backend/internal/redact
const Placeholder = "[REDACTED]"

func Headers(values map[string][]string) map[string][]string
func HeaderValue(key, value string) string
func Query(values url.Values) url.Values
func URL(raw string) string
func DSN(raw string) string
func Text(raw string) string
func Body(contentType string, raw []byte) []byte
func NewStream(secrets ...string) *Stream
```

```go
// backend/internal/logging（扩展，不替换现有 API）
const (
	FieldRequestID         = "request_id"
	FieldTraceID           = "trace_id"
	FieldTaskID            = "task_id"
	FieldRunID             = "run_id"
	FieldProviderRequestID = "provider_request_id"
	FieldChannelID         = "channel_id"
	FieldUserID            = "user_id"
	FieldAction            = "action"
	FieldTargetType        = "target_type"
	FieldTargetID          = "target_id"
	FieldErrorType         = "error_type"
	FieldErrorCode         = "error_code"
	FieldRetryable         = "retryable"
	FieldDurationMS        = "duration_ms"
	FieldStatus            = "status"
	FieldMethod            = "method"
	FieldPath              = "path"
	FieldModel             = "model"
	FieldProvider          = "provider"
	FieldEvent             = "event"
	FieldStage             = "stage"
	FieldOutcome           = "outcome"
	FieldCorrelationMissing = "correlation_missing"
)

func WithRequestContext(ctx context.Context) context.Context
func RequestAttrs(ctx context.Context) []slog.Attr
func SafeError(err error) (string, []slog.Attr)
func SafeExcerpt(value string, limit int) string
func Error(ctx context.Context, msg string, err error, attrs ...slog.Attr)
```

## 4. 原子施工切片

### S2-1：correlation 合同与 handler 适配

**涉及路径**

- 新增 `backend/internal/correlation/*.go`
- 修改 `backend/internal/handler/request-context.go`
- 修改 `backend/cmd/server/main.go`（`RequestCorrelationMiddleware` 注册处）
- 新增 `backend/internal/correlation/*_test.go`

**改动**

1. 定义 `IDs`、`NewRequestID`、`NormalizeTraceID`、`WithRequest`、`IDsFrom`。
2. `NormalizeTraceID` 复用现有字符集约束（`[A-Za-z0-9._:-]{1,96}`），非法输入返回空串，由调用方决定是否生成新 trace。
3. `RequestCorrelationMiddleware` 生成 ID 后，把 `correlation.IDs` 写入 `c.Request.Context()`；`RequestID(c)`/`TraceID(c)` 保留为兼容读取面，内部改为从 context 读取。
4. 响应头继续写 `X-Request-ID`/`X-Canvas-Trace-ID`，不改变现有协议。
5. 在 `architecture/package_roles.go` 登记 `"correlation": "domain"`。

**退出条件**

- handler 测试证明：请求进入业务前，`correlation.IDsFrom(c.Request.Context())` 非空；非法 trace 头被替换为新值；客户端不能覆盖 request ID。
- 现有 `RequestID`/`TraceID` 调用点行为不变。
- 架构守卫通过，`baseline.json` 无新增条目。

**回退**

- 只回退中间件写入与 handler 读取改动；`correlation` 包可保留为未消费合同。

### S2-2：task/provider/Agent 显式继承

**涉及路径**

- 修改 `backend/internal/app/canvas_storyboard_split.go`
- 修改 `backend/internal/handler/user_data.go`
- 修改 `backend/internal/app/canvas_task_submitter.go`
- 修改 `backend/internal/app/cloud_agent_run_create.go`
- 修改 `backend/internal/app/cloud_agent_runtime.go`、`backend/internal/app/cloud_agent_tool_dispatch.go`（只读取 ID，不改事件）
- 修改相关 `*_test.go`

**改动**

1. `SplitCanvasStoryboard` 增加 `ctx context.Context` 参数；`ReadSnapshot`、`Prepare`、`Submit` 全部使用传入 `ctx`，删除三处 `context.Background()`。
2. `frozenStoryboardSubmitter.Prepare` 使用传入 `ctx`，不再忽略。
3. `canvasTaskSubmitter.Prepare` 从 `correlation.IDsFrom(ctx)` 读取 ID，写入 `CreateTaskRequest.TraceID`/`RequestID`；缺失时写空串，不在 app 内生成。
4. `cloud_agent_run_create.go` 的根 holding `CreateTaskRequest` 写入同一组 ID；若上游没有 ctx，则显式传空并在日志标记 `correlation_missing=true`。
5. Agent worker 在 claim 后把载荷中的 ID 绑定到运行 ctx；子 run 继承根任务 ID。
6. 不改 `model.Task` 字段，不改任务状态机。

**退出条件**

- 新增测试：带 ID 的 ctx 经 `SplitCanvasStoryboard` 后，创建的 task 行 `TraceID`/`RequestID` 与输入一致。
- 静态检查：`canvas_storyboard_split.go` 不再出现 `context.Background()`。
- 静态检查：`rg "TraceID:\s*(run|task)\.ID" backend/internal/app` 不再命中 Agent 事件构造（由 S7 接管语义）。
- 现有任务创建测试通过。

**回退**

- 回退签名与调用点改动；已写入 task 的 ID 列允许为空，不需要数据回滚。

### S2-3：typed audit 事件、动作目录与事务写入

**涉及路径**

- 新增 `backend/internal/audit/*.go`
- 修改 `backend/internal/model/models.go`（`AdminAuditEvent` 扩列，schema owner 合并）
- 修改 `backend/internal/repository/admin_audit.go`（事务内写入）
- 修改 `backend/internal/app/admin_audit.go`（适配 typed event）
- 新增迁移文件（schema owner 分配版本）
- 新增 `backend/internal/audit/*_test.go`

**改动**

1. 定义 `Action`、`TargetType`、`Reason` 常量目录；首批至少覆盖：
   - `channel.create`
   - `channel.duplicate`
   - `channel.update`
   - `channel.delete`
   - `channel.import`
   - `api_log.query_provider_task`
   - `api_log.recover_video_url`
   - `api_log.recover_task_media`
2. 现有 `skill.*`、`user.*`、`logical_model.*`、`payment_*` 等 action 逐步迁入目录；迁移前允许 `Action(raw)` 转换，但新代码必须使用常量。
3. `Metadata` 提供 typed builder（`String`、`Int`、`Bool`、`StringSlice`），禁止直接塞 `map[string]any` 到新事件。
4. `NewEvent` 校验 actor、action、target；空 actor 返回错误，不写默认用户。
5. `WithAudit(tx, event)` 在调用方事务内写入；repository 增加 `CreateAuditEvent(ctx, event)`，复用现有 `AppendAdminAudit` 的 GORM 写入。
6. `Event` 序列化前调用 `redact`：summary 走 `redact.Text`，metadata 走 `redact.Body("application/json", ...)`；密钥、Header、完整上游 URL 不得进入 metadata。
7. `AdminAuditEvent` 增加 `Reason`、`RequestID`、`TraceID` 列；`newAdminAuditEvent` 从 `Event` 映射，旧调用点先保留兼容签名。
8. 在 `architecture/package_roles.go` 登记 `"audit": "domain"`。

**退出条件**

- 审计事件构造有编译期 action/target 约束；未知 action 不能静默写入。
- 单测覆盖：空 actor 拒绝、metadata 脱敏、ID 透传、同事务回滚时审计不落库。
- 迁移在 SQLite 与 PostgreSQL 回放通过（由 schema owner 执行）。
- `baseline.json` 无新增条目。

**回退**

- 保留旧 `appendAdminAudit` 签名作为 bridge；回退新调用点即可，不删列、不降迁移版本。

### S2-4：系统渠道 CRUD 与恢复路径审计

**涉及路径**

- 修改 `backend/internal/app/admin_channels.go`
- 修改 `backend/internal/app/media_transport.go`
- 修改 `backend/internal/repository/repository_channels_settings.go`
- 修改 `backend/internal/repository/finance_channel_models.go`
- 修改 `backend/internal/app/provider_task_recovery.go`
- 修改 `backend/internal/app/task_media_recovery.go`

**改动**

1. `CreateSystemChannel`：把渠道、媒体传输配置、初始模型和 `channel.create` 审计放进同一事务。
2. `DuplicateSystemChannel`：复制渠道、模型、价格档和 `channel.duplicate` 审计同事务。
3. `UpdateSystemChannel`：渠道保存、媒体传输、模型同步和 `channel.update` 审计同事务。
4. `DeleteSystemChannel`：软删除/隐藏与 `channel.delete` 审计同事务。
5. 审计 metadata 只记录可公开字段：渠道 ID、名称、provider、模型 key 数量、启用状态、变更字段名；禁止 APIKey、SecretKey、Header、完整上游 URL。
6. 删除 `provider_task_recovery.go` 与 `task_media_recovery.go` 中全部 `_ = s.appendAdminAudit(...)`：
   - 成功/失败/跳过都要有明确 outcome；
   - 审计写入失败时返回/合并到操作错误，不得静默成功；
   - 批量路径逐条审计，单条失败不能回滚已成功的上游操作，但必须汇总为可报告错误。
7. 事务适配：为渠道相关 repository 方法增加接收 `*repository.Repository` 或 `Tx` 的变体，避免在事务外二次开事务。

**退出条件**

- 静态检查：`rg "_ = s\.appendAdminAudit" backend/internal/app` 无输出。
- 强制审计失败测试：渠道创建/更新/删除返回错误，且业务行未提交。
- 恢复路径测试：审计失败时返回错误；成功路径写入带 `request_id`/`trace_id` 的事件。
- 审计 metadata 快照测试断言不含密钥、Header、完整 URL。

**回退**

- 回退调用点到旧 `appendAdminAudit`；已写入事件保留，不删除。

### S2-5：redact 统一规则与消费者迁移

**涉及路径**

- 新增 `backend/internal/redact/*.go`
- 修改 `backend/internal/platform/api_call_payload.go`
- 修改 `backend/internal/task/runtime/redaction.go`
- 修改 `backend/internal/app/diagnostics.go`
- 修改 `backend/internal/app/diagnostics_headers.go`
- 修改 `backend/internal/handler/custom_proxy.go`
- 修改 `backend/internal/handler/response.go`
- 修改 `backend/internal/generation/errors.go`

**改动**

1. 统一占位符 `Placeholder = "[REDACTED]"`；Header/Query/Body/Text/URL/DSN 全部使用它。
2. 敏感键表集中维护：`authorization`、`cookie`、`set-cookie`、`x-api-key`、`x-goog-api-key`、`api_key`、`apikey`、`secret`、`secret_key`、`token`、`password`、`access_token`、`refresh_token`、`signature`。
3. `Headers` 按大小写不敏感匹配；保留非敏感头原值。
4. `Query` 对敏感参数替换值，保留参数名；`URL` 对 userinfo、敏感 query、路径中的 token 段脱敏。
5. `DSN` 处理 `postgres://`/`postgresql://`/`redis://` 的 userinfo 与 password。
6. `Body` 按 content-type：
   - JSON：递归替换敏感键；
   - form-urlencoded：按 query 规则；
   - multipart：只保留字段名与文件元数据，正文替换；
   - 其他：`Text` 兜底。
7. `Text` 复用现有 URL/IP/网络地址规则，但输出 `[REDACTED]`；用户可见文案通过 `redact.UserLinkPlaceholder`/`UserHostPlaceholder` 别名映射到 `[链接已隐藏]`/`[地址已隐藏]`，仅用于响应体。
8. `NewStream(secrets...)` 提供跨分片匹配，替换 `handler/custom_proxy.go` 的 `relayStreamRedactor`；保留最大 pending 长度上限，防止无界缓冲。
9. 消费者迁移：
   - `api_call_payload.go` 删除本地敏感键表与 `sanitizeAPICallJSON`，改调 `redact.Body`；
   - `task/runtime/redaction.go` 改调 `redact.Text`，保留用户文案别名；
   - `diagnostics.go`/`diagnostics_headers.go` 改调 `redact`，保留诊断字段白名单与长度限制；
   - `custom_proxy.go` 改调 `redact.NewStream`/`redact.Text`；
   - `response.go` 的 `redactHandlerError` 改调 `redact.DSN`/`redact.Text`；
   - `generation/errors.go` 的 `ErrorDetail` 改调 `redact.Text`，保留供应商错误分类与用户消息映射。
10. 在 `architecture/package_roles.go` 登记 `"redact": "domain"`。

**退出条件**

- 全仓静态检查：`rg "\[链接已隐藏\]|\[地址已隐藏\]" backend/internal` 只命中用户展示别名定义与响应体映射，不再命中日志/审计/诊断写入路径。
- 单测覆盖：Header 大小写、query 重复键、JSON 嵌套、multipart、DSN、跨分片 secret、超长 pending。
- 诊断包快照仍通过现有白名单测试。
- `baseline.json` 无新增条目。

**回退**

- 保留各消费者原函数作为薄 wrapper，内部改调 `redact`；回退 wrapper 即可，不一次性删除旧实现。

### S2-6：logging 字段与安全投影

**涉及路径**

- 修改 `backend/internal/logging/logging.go`
- 修改 `backend/internal/logging/http.go`
- 修改 `backend/internal/logging/gorm.go`
- 新增 `backend/internal/logging/safe.go`
- 新增 `backend/internal/logging/*_test.go`

**改动**

1. 冻结 snake_case 字段常量（见 3.6），禁止调用方散写字符串。
2. `WithRequestContext(ctx)` 把 `correlation.IDs` 转为 `slog.Attr`；`RequestAttrs(ctx)` 返回 `request_id`/`trace_id`，缺失时返回 `correlation_missing=true`。
3. `SafeError(err)` 返回安全消息与属性：
   - 优先使用 S1 安全投影的 `error_code`/`error_type`；
   - 否则 `redact.Text(err.Error())`；
   - 永不返回原始 `err.Error()` 作为日志 message。
4. `SafeExcerpt(value, limit)` 先 `redact.Text` 再按 rune 截断，避免先截断后泄露。
5. `Error(ctx, msg, err, attrs...)` 统一 error 级日志：自动附加 request 属性、`SafeError` 属性；若缺少 request/trace，附加 `correlation_missing=true`。
6. `http.go` 的 `latency_ms` 迁移为 `FieldDurationMS`（`duration_ms`）；保留旧字段一个版本作为过渡，随后删除。
7. `gorm.go` 的 `error` 字段改走 `SafeError`；SQL 文本走 `SafeExcerpt(sql, 2000)`。
8. 不改 `Setup`、`ConfigFromEnv`、`AccessLog` 的级别/格式语义；不新增输出目标。

**退出条件**

- 单测覆盖：缺失 correlation 时 `correlation_missing=true`；`SafeError` 不泄露 DSN/URL/密钥；`SafeExcerpt` 先脱敏后截断。
- 静态检查：`rg "log\.Printf" backend/internal/app backend/internal/handler backend/internal/logging` 结果只允许存量 bridge，新增代码为零。
- 现有日志格式测试通过。

**回退**

- 字段常量为增量；回退 `Error`/`SafeError` 调用点即可，不影响 `Setup`。

## 5. 消费者迁移顺序与旧路径删除

### 5.1 迁移顺序

1. S2-1 先落地 `correlation` 与中间件，保证后续切片有 ID 可读。
2. S2-6 先落地 `logging` 字段与 `SafeError`，让 S2-3/S2-4 的审计失败日志有统一出口。
3. S2-5 落地 `redact`，因为 S2-3 的 metadata 脱敏和 S2-6 的 `SafeError` 都依赖它。
4. S2-3 落地 typed audit 与迁移；S2-4 再接渠道和恢复路径。
5. S2-2 可先落地；S2-3/S2-4 必须在 S2-1、S2-2 之后按顺序推进。

### 5.2 旧路径删除条件

| 旧路径 | 删除条件 | 责任 |
| --- | --- | --- |
| `handler/request-context.go` 内的本地 ID 生成/归一化 | `correlation.NewRequestID`/`NormalizeTraceID` 覆盖同等测试后 | S2 |
| `canvas_storyboard_split.go` 的 `context.Background()` | 所有调用点传入 ctx，测试通过 | S2 |
| `admin_audit.go` 的自由 `map[string]any` 入口 | 所有新调用点使用 `audit.Event`/`Metadata`；旧调用点迁移完成 | S2 + 各 admin 面 |
| `provider_task_recovery.go`/`task_media_recovery.go` 的 `_ = s.appendAdminAudit(...)` | S2-4 全部替换并测试审计失败路径 | S2 |
| `platform/api_call_payload.go` 的本地敏感键表 | `redact.Body` 覆盖 JSON/form/multipart 测试 | S2 |
| `task/runtime/redaction.go` 的本地 URL/IP 正则 | `redact.Text` 覆盖同等用例，用户文案别名保留 | S2 |
| `handler/custom_proxy.go` 的 `relayStreamRedactor` | `redact.NewStream` 通过跨分片测试 | S2 |
| `handler/response.go` 的 `redactHandlerError` 本地 DSN 前缀表 | `redact.DSN` 覆盖 postgres/postgresql/redis | S2 |
| `logging/http.go` 的 `latency_ms` | 一个版本过渡后无消费者 | S2 |
| `logging/gorm.go` 的原始 `err.Error()` | `SafeError` 接入且测试通过 | S2 |

删除旧路径前必须先确认没有跨面消费者；S7/S9 的读取面不在本表内，由对应面自行迁移。

## 6. 日志字段与安全合同

### 6.1 字段规范

- 所有结构化日志字段使用 snake_case，复用 3.6 常量。
- 关联字段：`request_id`、`trace_id`、`task_id`、`run_id`、`provider_request_id`、`channel_id`、`user_id`。
- 操作字段：`action`、`target_type`、`target_id`、`event`、`stage`、`outcome`。
- 错误字段：`error_type`、`error_code`、`retryable`、`correlation_missing`。
- 请求字段：`method`、`path`、`status`、`duration_ms`。
- 业务字段：`model`、`provider`。

### 6.2 安全合同

- 禁止写入：API Key、SecretKey、Cookie、Authorization、完整上游 URL、DSN、请求/响应正文中的敏感字段。
- error 级日志必须包含 `request_id`/`trace_id`，或显式 `correlation_missing=true`。
- `SafeError` 不得返回原始 `err.Error()`；`SafeExcerpt` 必须先脱敏后截断。
- 审计 metadata 与日志共用 `redact` 规则，但审计额外要求 typed builder，禁止任意 `map[string]any`。
- 用户可见占位符只出现在响应体；日志、审计、诊断包统一 `[REDACTED]`。

## 7. 门禁

### 7.1 硬门禁

- `backend/internal/correlation`、`backend/internal/audit`、`backend/internal/redact` 已登记 `package_roles.go`，架构守卫通过。
- `baseline.json` 无新增条目；改善项按失败信息下调或删除。
- `rg "_ = s\.appendAdminAudit" backend/internal/app` 无输出。
- `rg "context\.Background\(\)" backend/internal/app/canvas_storyboard_split.go` 无输出。
- 审计事件不含密钥/Header/完整 URL；有快照测试。
- 渠道写路径审计与业务写入同事务；有强制失败测试。
- 日志 error 路径有 correlation 或 `correlation_missing=true`。

### 7.2 软门禁

- 现有 action 目录迁移覆盖率逐步提升；未迁移的旧 action 允许短期存在，但新代码不得新增自由字符串。
- 诊断包脱敏版本号递增，并保留旧版本可读。
- 用户文案别名与内部占位符的映射有注释和测试，避免再次混用。

## 8. 交接矩阵

| 交接对象 | S2 交付 | 对方交付 | 冻结点 |
| --- | --- | --- | --- |
| S1 API 错误 | `SafeError` 消费安全投影的接口约定 | `reason`/`code`/用户消息投影 | S1 接口冻结后删除 `err.Error()` 退化 |
| S7 可观测性 | `correlation.IDs`、`redact.*`、`logging` 字段常量 | 事件/TaskLog 字段语义与发射点 | S2 API 冻结后 S7 才能替换临时 sanitizer |
| 外部 task 轨道 | ID 写入/继承合同、审计字段需求 | `CreateTaskRequest`/`Task` 持久化、迁移、回读 | 不改状态机 |
| identity/authz | 审计 actor 来源约定 | 已认证 actor、权限校验 | 不新增 actor 解析 |
| Agent 轨道 | 根任务继承、worker 绑定合同 | 载荷字段、claim 流程 | 不改协议版本 |
| S8 插件权限 | `redact`/`audit` 可复用接口 | 插件 manifest/权限执行 | 不共享权限模型 |
| S9 Web | 无（S2 不改前端） | 用户可见占位符展示 | 仅通过响应体文案 |
| schema/repository owner | `AdminAuditEvent` 三列需求、同事务写入验收 | 迁移版本、GORM 模型、数据库专题 | 不写死版本号 |
| 汇总阶段 | 本面窄检查命令与静态检查清单 | 全量 `go test ./...`、架构守卫、迁移回放 | 汇总阶段统一执行 |

## 9. 验证计划（后续施工/汇总阶段执行，本轮不执行）

### 9.1 窄检查

```powershell
cd backend
go test ./internal/correlation ./internal/audit ./internal/redact ./internal/logging -count=1
go test ./internal/app -run 'Test.*(Correlation|Audit|SystemChannel|ProviderTaskRecovery|TaskMediaRecovery)' -count=1
go test ./internal/handler -run 'Test.*(Correlation|Redact|Diagnostic|Log)' -count=1
go test ./internal/platform ./internal/task/runtime ./internal/generation -run 'Test.*(Redact|Sanitize|Error)' -count=1
```

### 9.2 静态检查

```powershell
rg "_ = s\.appendAdminAudit" backend/internal/app
rg "context\.Background\(\)" backend/internal/app/canvas_storyboard_split.go
rg "TraceID:\s*(run|task)\.ID" backend/internal/app
rg "log\.Printf" backend/internal/app backend/internal/handler backend/internal/logging
rg "\[链接已隐藏\]|\[地址已隐藏\]|\[REDACTED\]" backend/internal
```

### 9.3 汇总阶段

```powershell
cd backend
go test ./...
go test -count=1 ./internal/architecture
```

- 迁移在 SQLite 与 PostgreSQL 回放。
- 强制审计失败：渠道写路径回滚、恢复路径返回错误。
- 脱敏回归：Header/Query/Body/Text/URL/DSN/流式跨分片。
- 架构守卫：新包角色登记、`baseline.json` 无新增。

## 10. 风险与反模式

| 风险/反模式 | 规避 |
| --- | --- |
| 在 `app` 新建 `correlation`/`audit`/`redact` 子包或 helper | 能力只放顶层包；`app` 只做装配和薄适配 |
| 用 `run.ID`/`task.ID` 冒充 trace | trace 只来自 `correlation.IDsFrom(ctx)`；实体 ID 单独字段 |
| 审计失败静默吞掉 | 审计与业务同事务；失败进入操作错误 |
| 审计 metadata 塞入完整渠道配置 | typed builder + `redact` + 快照测试 |
| 先截断后脱敏 | `SafeExcerpt` 先 `redact.Text` 再截断 |
| 为每个消费者保留一套敏感键表 | 统一 `redact`；域内只保留白名单/分类语义 |
| 用户文案占位符写进日志/审计 | 内部统一 `[REDACTED]`；用户文案只在响应体映射 |
| 新包未登记 `package_roles.go` | 每个切片把登记作为退出条件 |
| 往 `baseline.json` 加豁免 | 只允许下调/删除；新代码按上限写 |
| 文档写死迁移版本号 | 由 schema owner 分配；本文档只写字段需求 |

## 11. 完成定义与交付检查

- [ ] `correlation`、`audit`、`redact` 三个包存在并有单测。
- [ ] `logging` 字段常量与 `SafeError`/`SafeExcerpt` 可用。
- [ ] 画布分镜拆分不再使用 `context.Background()`，task 行带 request/trace ID。
- [ ] Agent 根任务继承 ID，worker 绑定 ID。
- [ ] 系统渠道 CRUD 与 5 条恢复路径有真实审计，无 `_ = s.appendAdminAudit`。
- [ ] 审计与业务同事务，强制失败测试通过。
- [ ] 6 个脱敏消费者改调 `redact`，用户文案别名保留。
- [ ] 日志 error 路径有 correlation 或 `correlation_missing=true`。
- [ ] `package_roles.go` 已登记三个新包，`baseline.json` 无新增。
- [ ] 窄检查与静态检查通过；全量检查留给汇总阶段并如实记录。
