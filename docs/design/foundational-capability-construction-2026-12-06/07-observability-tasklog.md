# S7 可观测性与 TaskLog 施工合同

> **现状校正（2026-12-11）**：本文是 S7 施工合同快照。落地包为 `backend/internal/observability/**`（含 `persistence`）、`backend/internal/logging`、`backend/internal/correlation`；`internal/app` 已删除（step 18，`9aada8da2`），文中 `app/cloud_agent_runtime.go` 等观测点路径失效。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察报告：[运维合同](../foundational-capability-recon-2026-12-06/04-ops-contracts.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`
> 状态：施工合同；本轮只新增规划文档，不改生产代码，不运行 test/build/lint。

## 0. 结论先行

| 结论 | 施工口径 |
| --- | --- |
| `observability` 已有 7 类事件定义，生产只有 4 个 Agent 发射点 | 保留 7 类 kind，不新建事件总线；补 task、queue、worker、LLM/provider、tool、compaction 的发射合同 |
| TaskLog 仍是自由文本，写入方普遍吞错 | 先定义结构化 `TaskLogEvent`、失败计数、脱敏和关联合同；表结构、迁移、repository、调用点由外部 task 轨道合并 |
| `Snapshot`、`MetricLabels`、`ExportStats` 没有生产读取面 | 先提供管理员 JSON 快照读取面；`/metrics` 作为后续独立安全决策，不在首切片开放 |
| `app` 只能是组合根 | S7 不在 `internal/app/...` 新增能力、子包、DTO 或 helper；现有 Agent 调用点只做薄迁移，能力实现留在 `internal/observability` |
| correlation/audit/redact 属于 S2 | S7 只消费 S2 的 correlation、redact 和 logging 合同，不复制敏感键表、不新建日志出口 |

一句话：S7 交付的是“可被生产和任务轨道消费的事件合同、TaskLog 事件合同和读取模型”，不是一个运维平台，也不是第二套任务控制面。

## 1. 目标、非目标与路径边界

### 1.1 目标

- 冻结 7 类 observability 事件的含义、必填字段、状态/时间约束和高基数限制。
- 为 task submit、claim、terminal、queue、worker、LLM/provider、tool、compaction 提供统一事件构造器或发射端口。
- 让 `Snapshot`、`MetricLabels`、`ExportStats` 有真实读取面，并修正当前累计计数与 gauge 语义混淆。
- 定义 TaskLog 的结构化字段：
  - `event`
  - `code`
  - `stage`
  - `retryable`
  - `request_id`
  - `trace_id`
  - `level`
  - `message`
  - `payload`
- 为 TaskLog 写入失败、脱敏失败和关联缺失提供计数与降级，不允许继续用 `_ = s.log(...)` 静默吞错。
- 为外部 task 轨道提供明确的 schema/API 交接单，避免 S7 直接改任务控制面。

### 1.2 非目标

- 不实现 S2 的 correlation、audit、redact 或 logging；只消费其接口。
- 不实现 S1 的错误 taxonomy 或 retry policy；TaskLog 的 `code`/`retryable` 由调用方通过 S1 结果提供，S7 不按 HTTP 状态自行猜。
- 不修改 `backend/internal/model/models_task.go`、任务迁移、`backend/internal/repository` 或 task 控制面。
- 不修改 `web/`；任务中心、诊断包前端和 Agent 面板展示归 S9b 及其他轨道。
- 不新建事件总线、消息队列或持久化指标库。
- 首切片不开放公开 `/metrics`。
- 不把每一个 LLM/tool 高频事件都写成 TaskLog；TaskLog 只承载用户可见的任务时间线和关键恢复/失败事件。

### 1.3 路径边界

| 类型 | 路径 | 规则 |
| --- | --- | --- |
| 本面主要落点 | `backend/internal/observability/**` | 事件合同、构造器、读取模型、TaskLog 合同和本面测试 |
| 只读依赖 | `backend/internal/observability` 现有文件、`backend/internal/app` 现有 Agent 调用点、`backend/internal/task` 现有终态接口 | 施工前按路径和符号复核，不能只靠行号 |
| 禁止新增 | `backend/internal/app/**` 下任何新文件、新子目录、新 helper、新 DTO | `app` 只做装配、端口注入和旧路径 bridge |
| 外部轨道保护路径 | `backend/internal/model/models_task.go`、task 迁移、`backend/internal/repository`、TaskLog 写入器、task 生命周期调用点 | 需要外部 task 轨道合并，S7 只交合同和验收条件 |
| 外部集成保护路径 | `backend/internal/handler` 管理路由、`backend/internal/service` 别名、OpenAPI、`cmd/server` wiring | S7 提供 `ReadSnapshot`；路由和响应装配由主编排或对应消费者完成 |
| 禁改 | `web/`、`docs/` 其他文档、`README.md` | 不把展示、索引或专题文档混进本面 |

本面新增代码只能位于 `backend/internal/observability`。如果为了接线必须触碰 `app` 或 `handler`，该改动不属于 S7 主要实现，必须作为外部交接项登记，不能借此在 `app` 新建能力。

## 2. 现状证据

以下为 2026-12-06 静态核对结果，行号只用于定位，施工前必须重新按符号确认。

| 事实 | 证据 | 施工影响 |
| --- | --- | --- |
| 7 类事件已定义：`task.lifecycle`、`agent.execute`、`queue.wait`、`worker.claim`、`llm.call`、`tool.call`、`context.compaction` | `backend/internal/observability/contract.go:7-56` | 不新增 kind；补语义、验证和生产者 |
| 生产只有 4 个 Agent 发射点：task running、task failed、tool、task completed | `backend/internal/app/cloud_agent_runtime.go:360,536`；`backend/internal/app/cloud_agent_tool_dispatch.go:451,544` | `KindExecute`、`KindQueue`、`KindWorker`、`KindLLM`、`KindCompaction` 没有生产发射 |
| 现有 Agent task 事件的关联字段不一致 | running 使用 `RunID: task.ID`、`TraceID: task.ID`；后续失败/完成使用 `run.ID` | 事件身份必须在合同中固定，不能用 run/task ID 冒充原始 trace |
| `Snapshot`、`MetricLabels`、`ExportStats` 没有生产读取方 | `backend/internal/observability/aggregator.go:36-145`、`exporter.go:38-65`；`backend/internal/app/admin_system_performance.go:139-168` | 先补管理员读取面，不能宣称已有告警能力 |
| 队列和 worker 的 snapshot 语义不成立 | `aggregator.go:83-112` 对 queue 事件做累加，对 worker 事件也做累加 | 必须把 queue/worker 改为按 key 的最新 gauge，并处理心跳过期 |
| exporter 未配置端点时静默 no-op | `exporter.go:74-96`；`NewConfiguredExporter` 空 endpoint 时 `Emit` 直接返回 | `ExportStats` 必须能区分“未配置”和“已配置但无导出” |
| TaskLog 只有自由文本 `level/message/payload`，已有关联列 | `backend/internal/model/models_task.go:96-106` | 需要新增结构化事件列和稳定查询语义 |
| TaskLog 写入会为 correlation 反查 task | `backend/internal/app/service.go:412-421` | 新 API 必须显式接收 `request_id`/`trace_id`，禁止日志层反查 |
| TaskLog 调用点大量 `_ = s.log(...)`，payload 常直接写 `err.Error()` | `backend/internal/app/task_worker.go:99,180,287,317`；`provider_task_recovery.go:392-436`；`task_media_recovery.go:501` | 需要写入失败计数、脱敏入口和迁移债务 |
| 诊断导出会二次脱敏，但数据库中的原始 TaskLog 仍保留未清洗文本 | `backend/internal/app/diagnostics.go:361-362` | 脱敏必须发生在写入前，不能只依赖诊断包导出 |

## 3. 依赖与接口冻结点

### 3.1 S2：关联、脱敏、日志

S7 消费 S2 的以下最小能力；S2 未冻结前，S7 只定义兼容接口，不复制实现：

- correlation：
  - 从 `context.Context` 读取 `request_id`、`trace_id`。
  - 允许调用方显式传入 ID；禁止为了补 ID 查询 task 表。
- redact：
  - 对 TaskLog 的 `message`、`payload` 和 observability `Reason` 做写入前脱敏。
  - 提供结构化事件的字段白名单或安全投影；S7 不维护第二套 Header/Query/DSN 敏感键表。
- logging：
  - TaskLog 写入失败、脱敏失败和 exporter 失败只写安全摘要与计数，不写原始错误正文。
  - S7 不新增日志出口。

**冻结点**：S2 的 correlation/redact API 确定后，S7 才能把 TaskLog recorder 从“可注入 sanitizer”切到正式实现；在此之前不得在 `observability` 内写一套临时脱敏正则并长期保留。

### 3.2 S1：错误码与可重试

- `TaskLogEvent.code` 使用 S1 定义的稳定 reason/code；S7 不把 HTTP status、provider 原始字符串或 `err.Error()` 直接当 code。
- `TaskLogEvent.retryable` 使用三态：
  - `nil`：调用方没有可信分类。
  - `true`：当前操作可重试。
  - `false`：当前操作终止或不可重试。
- S1 未落地时，调用方可以传 `nil`，但不能在 S7 里按 status 猜 `retryable`。

### 3.3 外部 task 轨道

TaskLog schema、写入器和调用点迁移是外部 task 轨道的合并项。S7 交付以下交接物：

- `TaskLogEvent` 字段、长度、JSON 形状和事件枚举。
- TaskLog sink 接口和写入失败计数语义。
- 需要新增的数据库列、索引和迁移要求。
- 禁止反查 task、禁止写入原始 error 的验收用例。
- 任务 submit/claim/terminal 的发射时点。

外部 task 轨道必须交付：

- `model.TaskLog` 字段和 GORM/migration 变更。
- repository insert/query 的写入器和查询兼容。
- 现有 `Service.log`/各 host `Log` 适配迁移。
- `backend-database.mdx` 等数据库专题文档同步。

### 3.4 本面冻结 API

以下是语义合同，不要求首版命名逐字一致；实现时可以先落等价类型，但不能改变字段语义和边界：

```go
type Emitter interface {
    Emit(ctx context.Context, event Event)
}

type TaskLogSink interface {
    AppendTaskLog(ctx context.Context, event TaskLogEvent) error
}

type TaskLogEvent struct {
    Event     string
    Code      string
    Stage     string
    Level     string
    Retryable *bool
    RequestID string
    TraceID   string
    Message   string
    Payload   json.RawMessage
}

type TaskLogStats struct {
    Available     bool
    Attempted     int64
    Written       int64
    Failed        int64
    SanitizeFailed int64
    LastFailureAt *time.Time
}

type ReadSnapshot struct {
    Snapshot     Snapshot
    MetricLabels []string
    Export       ExportStats
    TaskLog      TaskLogStats
}
```

约束：

- `TaskLogEvent` 不依赖 `model` 或 `repository`，避免 `observability` 反向依赖持久化层。
- `TaskLogSink` 的实现由 task 轨道提供；S7 只提供 recorder/计数/安全边界。
- `ReadSnapshot` 是 HTTP-agnostic 读取模型；管理路由由外部集成层消费。
- 不把 task 业务状态机、provider payload 或数据库模型放进 `observability`。

## 4. 合同设计

### 4.1 Observability Event v2

现有 7 个 `EventKind` 字符串保持不变。首版只补充必要的关联、错误和 gauge 字段，不重命名已有字段。

| 字段 | 约束 |
| --- | --- |
| `Kind` | 必须是 7 个 kind 之一；未知 kind 拒绝或丢弃并计数 |
| `Status` | 必须是已定义状态；kind 与状态组合要合法 |
| `Key` | queue/worker 等 gauge 事件必填，作为“同一对象最新状态”的去重键；task/tool/LLM 尽量提供稳定 key |
| `TaskID` / `RunID` | 至少一个非空；普通任务用 `TaskID`，Agent run 用 `RunID`，两者都有时保留真实对应关系 |
| `TraceID` | 原始用户请求 trace；禁止用 `run.ID` 或 `task.ID` 冒充；缺失时允许为空并计入缺失统计 |
| `RequestID` | 请求关联 ID；可空，但不得由日志层反查 task 补 |
| `Provider` | LLM/provider 调用的供应商名；可空 |
| `Model` / `Pool` / `Role` | 低基数字段；不得写入 prompt、Header 或用户正文 |
| `StartedAt` / `EndedAt` | 结束事件必须有 `EndedAt`；`EndedAt` 不得早于 `StartedAt` |
| `InputTokens` / `OutputTokens` / `CachedTokens` / `ReasoningTokens` | 非负；未知用 0 并保留 cost 的未知语义 |
| `CostMicrocredits` | `nil` 表示未知，0 表示已知零成本；不得把未知当 0 |
| `RetryOf` | 指向被重试的 run/task key；可空 |
| `ErrorCode` | S1 稳定码；可空，不写原始错误正文 |
| `Retryable` | 三态 `*bool`；可空，表示未分类 |
| `Reason` | 安全、截断后的原因摘要；不得直接写 `err.Error()`、上游响应体或用户正文 |

`ValidateEvent` 或等价构造器至少检查：

- kind/status/time/key 合法性；
- 文本长度上限；
- 非负 token 计数；
- 不允许明显的高基数 label；
- 不把敏感字段写入 `Reason`。

### 4.2 七类事件的发射面

| Kind | 首版生产者 / 触发时点 | 期望状态 | 关键字段 | 去重/聚合键 |
| --- | --- | --- | --- | --- |
| `task.lifecycle` | task submit 持久化后、claim 成功后、终态 CAS 成功后 | queued / running / completed / failed / cancelled / expired | `TaskID`、trace/request、stage、code、attempt、duration | `task:<taskID>` |
| `agent.execute` | Agent run 生命周期；当前可保留为合同预留，由 S6/Agent 轨道接 | running / waiting_model / waiting_tool / completed / failed | `RunID`、`TaskID`、agent/prompt version | `run:<runID>` |
| `queue.wait` | enqueue 时发 queued；claim 时发 claimed 并带等待时长 | queued / claimed | `TaskID`、pool、queuedAt、claimedAt | `queue:<taskID>` |
| `worker.claim` | 任务 claim、worker heartbeat、释放/退出 | claimed / running / completed / expired | worker key、pool、busy、lease 时间 | `worker:<workerID>` |
| `llm.call` | 每次 provider/LLM 调用终态；优先在 APICallLog 或 usage 结果落定后发一次 | completed / failed / cancelled | provider、model、tokens、cost、latency、retry | `llm:<taskID>:<callID>` 或 provider request key |
| `tool.call` | Agent 工具结果 settle 时 | completed / failed | tool type、run/task、duration、error code | `tool:<runID>:<callID>` |
| `context.compaction` | 压缩开始/完成/失败；由 Agent 上下文轨道接 | compacting / completed / failed | run/task、before/after token、duration | `compaction:<runID>:<sequence>` |

发射规则：

1. **先业务成功，再发事件**：submit、claim、terminal 事件只在一个持久化状态已经成立后发射；不能用事件代替状态写入。
2. **一个状态转移最多一个事件**：终态事件按 task/run 去重；重试通过 `RetryOf` 表达，不重复计终态。
3. **不把 task 历史当遥测数据库**：LLM/tool/compaction 高频事件默认只进 observability/OTLP；TaskLog 只写里程碑、失败、恢复和用户可见阶段。
4. **不新增事件总线**：`observability.Recorder` 直接聚合/导出；不要引入第二套 pub/sub。
5. **Exporter 不阻塞业务**：队列满时丢弃并计数；不得在请求路径无限等待 OTLP。

### 4.3 TaskLog 结构化合同

TaskLog 的职责是“持久化的任务时间线”，不是高频指标流水。首版事件枚举建议：

| `event` | 何时写入 | 说明 |
| --- | --- | --- |
| `task.submit` | task 行和 admission 成功后 | 记录 type、operation、stage、request/trace |
| `task.claim` | claim CAS 成功后 | 记录 worker、attempt、等待时长 |
| `task.terminal` | 终态 CAS 成功后 | 记录 completed/failed/cancelled、code、retryable |
| `task.retry` | 用户/调度重试入队后 | 记录 `retryOf` 或 attempt |
| `task.recovery` | 媒体/上游恢复里程碑 | 记录恢复阶段和结果；不写原始上游正文 |

LLM/tool/compaction 的细粒度记录默认走 observability；TaskLog 只在需要用户可见或恢复追责时写一条安全摘要，不复制每个 token 调用。

字段合同：

| 字段 | 存储建议 | 约束 |
| --- | --- | --- |
| `id` | 现有主键 | 不变 |
| `user_id` / `task_id` | 现有列 | 写入前必须有归属；不从 payload 反推 |
| `trace_id` / `request_id` | 现有列 | 从 correlation 或当前任务对象显式传入；禁止日志层查询 task |
| `event` | 新增 `varchar(64)` | 稳定枚举或 `<domain>.<action>`，不能是自由文本 |
| `code` | 新增 `varchar(96)` | S1 稳定错误码或任务恢复码；未知留空 |
| `stage` | 新增 `varchar(80)` | 任务阶段；任务域提供，S7 只校验长度和字符集 |
| `retryable` | 新增 nullable `boolean` | 三态；未知必须为 `NULL`，不能默认 false |
| `level` | 现有列 | `info` / `warn` / `error` |
| `message` | 现有列 | 人读安全摘要；最大 1 KiB，按 UTF-8 截断 |
| `payload` | 现有列 | 结构化 JSON object 或安全文本；最大 4 KiB；只允许白名单字段 |
| `created_at` | 现有列 | 服务端时间 |

TaskLog schema 变更由外部 task 轨道执行：

- 建议新增列：`event`、`code`、`stage`、`retryable`。
- 建议复合索引：`(task_id, created_at)`；是否需要 `(event, created_at)` 由查询面决定，不能为了未来猜测加索引。
- 历史行：`event`/`code`/`stage` 为空，`retryable` 为 `NULL`；不从旧自由文本反向解析。
- JSON/HTTP 投影：不改变现有公开 `GET /api/tasks/:id/logs` 的权限和归属校验；是否下发 `trace_id`/`request_id` 继续遵循现有安全策略，S7 不扩大暴露面。
- 迁移和数据库专题文档属于 task 轨道合并内容，S7 不能单独宣称完成。

### 4.4 脱敏、关联与失败降级

**脱敏**

- 所有 TaskLog 写入前先经过 S2 sanitizer；sanitizer 失败时丢弃原始内容，不写入“未脱敏的 fallback”。
- 禁止字段：认证 Header、Cookie、API Key、DSN、上游 URL query、用户 prompt 正文、模型完整输出、原始 provider 响应体。
- `code`、`event`、`stage` 是短枚举/短字符串；`message`/`payload` 必须限长。
- `payload` 使用结构化对象时只保留白名单字段，例如：
  - `attempt`
  - `durationMs`
  - `providerRequestId`（若已确认非敏感）
  - `status`
  - `retryOf`
- 不把 `err.Error()` 直接作为 `message` 或 `payload`；错误先经 S1/S2 转换为 code + 安全摘要。

**关联**

- TaskLog recorder 接收显式 `RequestID`/`TraceID`，或从 S2 correlation context 读取；不得调用 repository `Task()` 反查。
- 调用点已经持有任务对象时，直接把任务上的关联字段传入。
- 缺失关联字段时：
  - 仍允许写入，但 `trace_id`/`request_id` 为空；
  - 增加 `CorrelationMissing` 计数（可放在 TaskLogStats 或内部审计）；
  - 不用 `run.ID`、`task.ID` 或新生成的 UUID 伪造 trace。

**写入失败**

```go
type TaskLogStats struct {
    Available      bool
    Attempted      int64
    Written        int64
    Failed         int64
    SanitizeFailed int64
    CorrelationMissing int64
    LastFailureAt  *time.Time
}
```

- `TaskLogRecorder.Emit` 先脱敏、再调用 `TaskLogSink.AppendTaskLog`。
- 写入失败不回滚任务状态，也不阻断用户请求；但必须：
  1. `Failed++`；
  2. 通过 S2 logging 写一条安全摘要（任务 ID、事件名、错误类型，不写敏感正文）；
  3. 在管理快照中暴露计数。
- `SanitizeFailed` 与 `Failed` 分开计数，便于判断是脱敏合同问题还是数据库问题。
- 不再新增 `_ = s.log(...)`；迁移旧调用点时，未处理失败必须有明确降级和计数。

### 4.5 读取面

首版选择**管理员 JSON 快照**，不开放公开 `/metrics`。

建议读取模型：

| 返回项 | 内容 | 安全约束 |
| --- | --- | --- |
| `snapshot` | 现有 `Snapshot`：任务、队列、worker、LLM、成本、工具、质量、最近失败 | 只读内存聚合；不返回 prompt、payload、Header |
| `metricLabels` | `MetricLabels()` 的固定低基数标签 | 禁止 `task_id`/`run_id`/`trace_id`/用户 ID |
| `export` | `ExportStats`：是否配置、导出、失败、丢弃 | 不返回 OTLP endpoint 或 Header |
| `taskLog` | TaskLog 写入/脱敏/关联缺失计数 | 不返回原始错误 |
| `alerts` | 可解释的字符串告警，如事件丢弃、导出失败、TaskLog 写失败 | 只用于管理员；不能替代持久化告警系统 |

建议管理路由（名称可随现有命名调整）：

```text
GET /api/admin/observability/snapshot?window=15m
```

- 必须复用管理员鉴权；不能把快照挂在公开路由或 `/api` 之外的未鉴权前缀。
- `window` 由服务端限制在合理范围（例如 1m–24h）；默认 15m。
- 不暴露 `recentFailures` 的敏感原因原文；`Reason` 必须已脱敏且截断。
- 路由、OpenAPI、service 别名和前端展示由外部集成层完成；S7 只提供 `ReadSnapshot`。

为什么首版不选 `/metrics`：

- `/metrics` 会引入未鉴权抓取、网络暴露、路由与 Compose/网关策略，超出本面已冻结的主要落点；
- 当前还没有稳定的 Prometheus 命名和部署消费方；
- 先让管理员快照证明事件有数据、gauge 语义正确，再决定是否增加 Prometheus exporter。

后续若增加 `/metrics`：

- 只暴露固定低基数标签；
- 不暴露 task/run/trace/user ID；
- 明确鉴权、网络 ACL、缓存/超时和 gzip 策略；
- 不把 exporter endpoint、错误正文或模型输出写进指标标签。

### 4.6 Snapshot 语义修正

当前 `Aggregator.Snapshot` 把 queue/worker 事件当作累计计数，不能表达“当前深度/在线数”。首版读取面必须同时修正：

- `task.lifecycle`：
  - 只统计终态事件；
  - 以 canonical task key（优先 `TaskID`，其次 `RunID`）去重；
  - 无 key 的事件拒绝或只计入 invalid 计数，不进入成功率。
- `queue.wait`：
  - queue depth 按 `Key` 取窗口内最新状态；
  - `StatusQueued` 计入深度，`StatusClaimed` 移出；
  - 等待时长由 `EndedAt - StartedAt` 统计，不能对累计事件求和。
- `worker.claim`：
  - worker online/busy 按 `Key` 取最新状态；
  - 超过心跳 TTL 的 worker 不计为 online；
  - `BusyRatio = busy / online`，online 为 0 时为 0。
- `llm.call`：
  - 一次 provider 调用只计一次；
  - token 为 0 与 cost unknown 分开，cost 未知保留 `Known=false`；
  - 不把未上报 usage 的调用伪装成零成本。
- `tool.call`：
  - 按工具调用 key 去重，失败率可查询；
  - 不把重放/重复回执计成第二次工具调用。
- `ExportStats`：
  - 进程生命周期计数，不是窗口计数；
  - `Configured=false` 时不能把“无导出”误报为健康或失败；
  - `Failed`/`Dropped` 非零时 snapshot 标记 `Delayed` 并产生 alert。

所有指标只保留低基数标签。`MetricLabels()` 当前 8 个标签（`environment`、`pool`、`role`、`model`、`agent_version`、`prompt_version`、`tool_type`、`status`）作为 Ceiling；不新增 `task_id`、`run_id`、`trace_id`、`request_id`、用户 ID 或自由文本。

## 5. 原子施工切片

### S7-1：事件合同与发射端口

**路径**

- `backend/internal/observability/contract.go`
- `backend/internal/observability/recorder.go`（新）
- `backend/internal/observability/recorder_test.go`（新）

**改动**

- 保留 7 个 `EventKind` 和现有状态常量。
- 增加 `RequestID`、`Provider`、`ErrorCode`、`Retryable` 等最小字段；不删除现有字段。
- 增加 `ValidateEvent`/构造校验、`Emitter` 接口和 `Recorder`（聚合 + 非阻塞导出）。
- 增加事件丢弃/非法事件计数，不让 exporter 错误反馈到业务路径。
- 明确 `Key` 在 queue/worker 事件中的 gauge 语义。

**退出条件**

- 7 个 kind 均有合同测试，非法 kind/status/time/key 被拒绝。
- exporter 未配置、队列满、关闭状态下都有可读计数。
- `MetricLabels` 不包含高基数 ID。
- 不新增 `app` 代码，不修改日志出口。

**回退**

- 删除新增文件，恢复 `contract.go` 旧字段；没有数据库变更，可独立回退。

### S7-2：TaskLog 结构化合同与失败计数

**路径**

- `backend/internal/observability/tasklog.go`（新）
- `backend/internal/observability/tasklog_test.go`（新）

**改动**

- 定义 `TaskLogEvent`、事件枚举、字段长度、JSON payload 约束。
- 定义 `TaskLogSink`、`TaskLogStats` 和 `TaskLogRecorder`。
- 接入 S2 sanitizer/correlation 接口；保持 recorder 不依赖 `model`/`repository`。
- 增加写入失败、脱敏失败、关联缺失计数和 S2 logging 摘要。
- 输出外部 task 轨道需要的 schema/API 交接单，不修改 `model`、migration 或 repository。

**退出条件**

- 合同测试覆盖：未知 event 拒绝、retryable 三态、payload 超限、敏感字段拒绝、失败计数。
- recorder 不调用任何 task 查询；缺失 correlation 可用空值写入并计数。
- 外部 task 轨道确认字段、索引、迁移和写入器接口可以合并。

**回退**

- 删除合同文件和测试；不触碰表结构。若外部 task 轨道已合并 schema，回退由该轨道按数据库迁移流程处理。

### S7-3：Task submit/claim/terminal、queue、worker 事件构造器

**路径**

- `backend/internal/observability/task_events.go`（新）
- `backend/internal/observability/task_events_test.go`（新）

**改动**

- 提供纯构造器，不执行持久化、不查询任务：
  - `TaskSubmitted`
  - `TaskQueued`
  - `TaskClaimed`
  - `TaskTerminal`
  - `TaskRetried`
  - `QueueState`
  - `WorkerState`
- 固定状态映射：
  - `queued` → `StatusQueued`
  - `running` → `StatusRunning`
  - `succeeded` → `StatusCompleted`
  - `failed` → `StatusFailed`
  - `cancelled` → `StatusCancelled`
  - `expired` 仅由明确的过期/回收事实产生，不由普通失败推导。
- 构造器强制 `TaskID`、`Key`、时间、attempt 和 correlation 字段。

**消费者交接**

- 外部 task 轨道在以下时点调用构造器并写入 recorder：
  - submit 持久化提交后；
  - claim CAS 成功后；
  - terminal CAS 成功后；
  - 重试入队后；
  - worker heartbeat/claim 成功后。
- `agent`/`app` 现有调用点只允许变成对构造器的薄调用；本切片不在 `app` 增加任何状态或 helper。

**退出条件**

- 构造器测试覆盖全部状态、attempt、等待时长、缺失 correlation。
- task 轨道用 fake sink 验证 submit/claim/terminal 恰好各一次；终态不会因重放重复计数。
- queue/worker 事件不再按累计值解释。

**回退**

- 删除构造器；task 轨道停止调用即可，不影响任务状态机。

### S7-4：LLM/provider、tool、compaction 事件

**路径**

- `backend/internal/observability/agent_events.go`（新）
- `backend/internal/observability/agent_events_test.go`（新）

**改动**

- 提供 `LLMCall`、`ToolCall`、`Compaction` 构造器。
- LLM 事件字段：
  - provider/model/pool/role；
  - task/run；
  - started/ended；
  - input/output/cached/reasoning tokens；
  - cost（未知为 nil）；
  - error code/retryable。
- Tool 事件字段：
  - run/task；
  - tool type；
  - call key；
  - duration；
  - 安全 error code。
- Compaction 事件字段：
  - before/after token；
  - trigger/phase；
  - duration。
- 现有 4 个 Agent 调用点的迁移由 Agent/S6 或主编排执行：
  - task running/failed/completed 使用统一构造器；
  - tool 使用实际开始时间，识别重复回执；
  - `TraceID` 使用原始请求 trace，不用 `run.ID` 覆盖；
  - LLM 事件在每次 provider 调用的 usage/APICallLog 落定后发一次。

**退出条件**

- 构造器测试覆盖 token 非负、cost unknown、状态/时间、错误码和去重 key。
- 不写入 prompt、模型输出、Header、URL query 或原始错误。
- 同一 provider 调用只产生一个 `llm.call`；同一 tool call 重放不产生第二个 completed。
- `agent.execute` 和 `context.compaction` 若无生产者，登记为软门禁债务，不能伪称已发射。

**回退**

- 删除构造器，保留旧 Agent 事件点；不得回退到 `TraceID=run.ID` 或原始错误入 payload。

### S7-5：Snapshot/MetricLabels/ExportStats 读取模型

**路径**

- `backend/internal/observability/aggregator.go`
- `backend/internal/observability/exporter.go`
- `backend/internal/observability/read.go`（新）
- `backend/internal/observability/aggregator_test.go`
- `backend/internal/observability/exporter_test.go`
- `backend/internal/observability/read_test.go`（新）

**改动**

- `Aggregator` 增加按 key 的最新 gauge 语义：
  - queue depth；
  - worker online/busy；
  - worker heartbeat TTL。
- task 终态按 canonical key 去重；无 key 事件拒绝或计入 invalid。
- `Snapshot` 增加 invalid/dropped 可解释告警；不把 exporter 失败伪装成业务失败。
- `ExportStats` 增加 `Configured`，或提供等价“未配置”状态。
- 增加 `ReadSnapshot`，组合 snapshot、metric labels、export stats、TaskLog stats。
- 不在此切片添加 HTTP 路由；由主编排/外部 handler 接线。

**退出条件**

- 测试覆盖 queue gauge、worker 过期、terminal 去重、unknown cost、exporter 未配置和失败。
- `MetricLabels` 固定低基数；JSON 不泄露 endpoint、prompt 或原始错误。
- 快照读取不触发 task/repository 查询。

**回退**

- 恢复旧 aggregator/exporter 行为并删除 read 文件；不会影响任务数据。

## 6. 消费者迁移顺序与旧路径删除

### 6.1 迁移顺序

1. 合并 S7-1/S7-2 合同；先证明事件和 TaskLog 合同可编译、可测试。
2. 外部 task 轨道合并 TaskLog schema、migration、repository sink 和写入器。
3. 接入 task submit/queue/claim/worker/terminal；先只接普通任务，再接 Agent 任务。
4. 迁移现有 4 个 Agent 发射点到统一构造器；修复 `TraceID=run.ID` 和身份不一致。
5. 接入 LLM/provider 调用终态事件；一次调用一条。
6. 接入 tool 去重与 compaction；compaction 无生产者时保留软债务。
7. 接入管理员 `ReadSnapshot`；最后由主编排补路由/OpenAPI/验收。

先做“任务状态已落库后的发射”，不要先做高频 LLM/Tool 事件再补任务时间线；否则成功率、队列和成本无法对齐。

### 6.2 旧路径删除条件

| 旧路径 | 删除条件 |
| --- | --- |
| `Service.log` 为 trace/request 反查 task | task 轨道所有写入改为显式 correlation；静态扫描不再发现日志层 `Task()` 查询 |
| `_ = s.log(...)` | 已迁移调用点使用 recorder；新增/修改行不再出现未处理的写日志失败 |
| 原始 `err.Error()` / provider 正文写入 payload | S2 脱敏合同接入；脱敏负例通过；历史数据不追溯重写 |
| `TraceID: run.ID` / `TraceID: task.ID` 冒充 trace | 所有 Agent 发射点使用原始 trace；缺失允许空，不回填 run/task ID |
| `Service.RecordObservability` 手工 fanout | 注入 `observability.Recorder`；`app` 仅保留 composition-root wiring；旧 bridge 有删除阶段 |
| 累计式 queue/worker snapshot | 按 key 的 gauge 测试通过；旧累计字段不再有读取方 |
| 无读取面的 `MetricLabels`/`ExportStats` | 管理员快照或后续 `/metrics` 有真实消费者；否则不得宣称告警可用 |

TaskLog schema 的历史列和索引删除只能由外部 task 轨道按迁移流程执行；S7 不能直接删列，也不能在代码中假设旧列已经消失。

## 7. 门禁与验证

本轮只写文档，以下命令是后续施工/汇总阶段的门禁清单，不是本轮已通过证据。

### 7.1 硬门禁

| 门禁 | 证据 |
| --- | --- |
| 7 类事件合同可验证 | `go test -count=1 ./internal/observability`，覆盖 7 kind、非法状态、时间和 token |
| 高基数不进入指标 | `MetricLabels` 不含 task/run/trace/user/request ID；对应测试通过 |
| queue/worker 是 gauge | 两个 queued、一个 claimed 后深度为 1；worker 过期后 online 递减 |
| task 终态只计一次 | 同一 task/run 重放 terminal 不重复计入成功率 |
| unknown cost 不当 0 | `CostMicrocredits=nil` 时 `Known=false`，不会计算虚假的 per-task 成本 |
| exporter 不阻塞业务 | 队列满/未配置/关闭时 `Emit` 可返回，丢弃和失败有计数 |
| TaskLog 写入前脱敏 | 敏感 Header/API Key/Cookie/URL/用户正文负例不进入 sink |
| TaskLog 写失败可观测 | fake sink 返回错误后 `Failed` 增加，S2 日志出现安全摘要 |
| 不存在 correlation 反查 | recorder 只接收 ID；fake repository 零查询或 recorder 不持有 repo |
| TaskLog schema 由外部轨道合并 | 字段/索引/迁移/文档有对应 task 轨道提交和验收记录 |
| 无新增 app 能力 | `git diff --name-only` 不出现新增 `backend/internal/app/**` 生产文件；已有 bridge 的行数增长仅作 advisory |
| 管理快照鉴权 | 管理路由复用 `RequireAdmin`；没有未鉴权 `/metrics` |

### 7.2 软门禁

- 39 处旧 TaskLog 调用点尚未全部迁移时，登记债务 ID、归属、退出阶段和数量；汇总阶段必须清零新增吞错。
- `agent.execute`、`context.compaction` 没有真实生产者时，合同可先合并，但不得在交付中宣称已有完整覆盖率。
- `/metrics` 未实现时，管理员快照是唯一读取面；不能把“无 `/metrics`”写成故障。
- 旧历史 TaskLog 没有结构化字段时，允许为空，不做自由文本反解析。

### 7.3 窄检查命令

后续施工在 `backend` 工作目录执行：

```powershell
Set-Location 'backend'
gofmt -w internal/observability/<changed-files>.go
go test -count=1 ./internal/observability
go test -count=1 -race ./internal/observability
go test -count=1 ./internal/architecture
```

接线管理路由后补：

```powershell
go test -count=1 ./internal/handler -run '^TestOpenAPIRouteContract$'
go test -count=1 ./internal/app -run 'TestAdminSystemPerformanceResponseContract'
```

静态审计（计数是审计信号，不作为通过数字）：

```powershell
rg -n 'TraceID:\s*(run\.ID|task\.ID)' backend/internal
rg -n '_ = .*\.log\(' backend/internal/app backend/internal/task
rg -n 'RecordObservability|recordObservability' backend/internal
rg -n 'TaskLog\{' backend/internal
```

本面不运行全量测试、全量构建或跨包 sweep；全量验证由汇总阶段统一执行。这样做的原因是 S7 的主要落点只包含 observability 合同，而 TaskLog schema 和调用点跨越外部 task 轨道。

## 8. 交接、冲突规避和汇总责任

| 对象 | S7 交付 | 对方交付 | 禁止事项 |
| --- | --- | --- | --- |
| S2 关联/审计/脱敏 | 事件 ID、TaskLog 字段、sanitizer 调用边界 | `correlation`、`redact`、`logging` 正式接口 | S7 不复制敏感键表，不新建日志出口 |
| S1 错误/重试 | `code`、三态 `retryable` 字段 | 稳定 reason/code、重试分类 | S7 不按 HTTP status 猜重试 |
| 外部 task 轨道 | 字段/长度/枚举/sink/验收用例 | model、migration、repository、TaskLog 写入器和调用点 | S7 不改 task 控制面 |
| Agent/S6 | Agent 事件构造器和去重规则 | 原始 trace、LLM/compaction 真实生产时点、run 身份 | S7 不在 `app` 新加 Agent 能力或状态 |
| 主编排/集成 | `ReadSnapshot`、验证清单 | 管理路由、OpenAPI、service 别名、composition-root 注入、全量回归 | S7 不把路由实现塞进 `observability` 之外的新 `app` 能力 |
| S9b/前端 | 合同字段和错误语义 | 任务中心、诊断包、Agent 展示 | S7 不改 `web/`，不要求前端猜 payload |

冲突规避：

- 不在本面修改 `logging`；日志字段只按 S2 合同调用。
- 外部 task 轨道的 `model`/migration/repository 文件只读；S7 只提交合同和测试，等待合并。
- 不在 `internal/app` 下建 `observability.go`、`observability/` 或新的 bridge；现有 `RecordObservability` 是待删除的旧桥。
- 不新增公开 `/metrics`，除非主编排完成鉴权、网络暴露和标签基数复核。
- 管理快照的 `recentFailures` 只返回脱敏摘要，不把用户 prompt、上游响应或 Header 带出。

汇总阶段责任：

- 主编排负责把所有人已落地的切片统一接线，运行 `bun scripts/verify-before-push.mjs` 的完整计划，并核对实际结果。
- 若外部 task 轨道未合并 TaskLog schema，S7 只能标记“合同完成、TaskLog 持久化未完成”，不能标记本面整体完成。
- 若 S2 未提供 correlation/redact 正式接口，S7 只能标记“合同完成、生产接入阻塞”，不能用临时正则冒充脱敏。

## 9. 待裁决

1. TaskLog `payload` 首版是否允许 JSON object，还是继续保持安全文本；建议允许 JSON object，但只通过白名单键。
2. worker heartbeat 的周期和过期阈值由 task 轨道提供；S7 只消费时间戳，不自行假设 worker 存活。
3. `agent.execute` 是否在本轮由 S6 接入，还是作为合同预留；若不接入，登记软债务。
4. LLM/provider 是否覆盖所有媒体 provider 调用，还是首版只覆盖 Agent 文本调用；建议按“每个 APICallLog 一次”覆盖所有可取得 usage 的调用。
5. `/metrics` 是否作为后续独立面；建议先只交付管理员 JSON 快照，等真实消费方和鉴权策略确定后再开。

## 10. 完成定义

本面完成必须同时满足：

- `backend/internal/observability` 合同测试、读取模型测试通过；
- 至少 task submit/claim/terminal、queue、worker、LLM/tool 各有真实生产发射点，且有一次专项验收；
- TaskLog 合同已由外部 task 轨道合并到 schema、repository 和写入器，旧的反查 task/静默吞错路径有删除记录；
- 管理员 `ReadSnapshot` 可读取 `Snapshot`、`MetricLabels`、`ExportStats` 和 TaskLog 失败计数；
- 没有新增 `internal/app` 能力实现，轮询/日志/指标中无敏感数据；
- 文档记录实际运行的窄检查和未覆盖项；全量回归由汇总阶段执行，不能以本面专项替代。
