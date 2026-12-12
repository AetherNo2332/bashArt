# PR3 运维基础能力缺口侦察：错误、关联、日志、审计与可观测性

> **现状校正（2026-12-11）**：本文是 2026-12-06 的只读侦察快照。错误/关联/脱敏/审计/可观测性现落在 `backend/internal/apierr`、`backend/internal/correlation`、`backend/internal/redact`、`backend/internal/audit`、`backend/internal/observability`（含 `persistence`）、`backend/internal/logging`、`backend/internal/kernel`；文中 `app/*.go` 证据路径已随 `internal/app` 删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

- 日期：2026-12-06
- 工作树：`F:\Trae projects\open-ai-canvas-pr3`
- 分支：`codex/pr3-takeover`
- HEAD：`827416222ce323d81f3d33a60f33cc6d049719c3`
- 范围：错误 taxonomy 与 HTTP 投影、可重试性、request/trace 关联、结构化日志、管理员审计、脱敏、可观测性、TaskLog
- 性质：只读侦察；本文件之外未修改任何文件

## 结论先行

核心判断不是“缺少所有基础组件”，而是“已有零件，缺少共同合同和执行面”：

- 已有 `kernel.AppError`、统一 HTTP 错误信封、request correlation middleware、统一 slog Handler、append-only 管理员审计表、诊断包脱敏、`observability` 事件包。
- 缺口集中在跨域合同：错误与重试语义没有统一投影；request/trace 只到 handler；日志字段和脱敏各写一套；审计只覆盖部分管理员写路径；可观测性包基本只服务 4 个 Agent 事件点；TaskLog 仍是自由文本。
- 优先顺序应是：先统一错误/重试/关联 ID，再补审计事务和日志字段合同，最后把已有 `observability` 和 `TaskLog` 接到真实消费者。不要先新建一套宏观“运维平台”或“事件总线”。

按基础性和影响面排序，本报告保留 8 个候选：

1. 错误 taxonomy、HTTP 投影和跨语言 reason 契约。
2. 可重试性分类与 `Retry-After` 读取。
3. HTTP 到 task/provider/Agent 的 correlation 贯穿。
4. 结构化日志的字段、级别、关联和脱敏合同。
5. 管理员审计的覆盖、原子性和 schema。
6. 跨入口共享的脱敏基础包。
7. 已有 `observability` 的发射面和读取面。
8. TaskLog 的结构化任务事件合同。

## 候选表

| 缺口/现象 | 源码证据 | 受影响消费者 | 为什么是基础能力而非业务规则 | 风险 | 置信度 | 与现有计划关系 | 建议的最小基础能力 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1. 错误模型至少四套：`AppError`、`ModelError`、`creationplatform.Error`、task `LifecycleError`；通用信封不输出 `retryable`；`ModelError.Details` 在 HTTP 投影时丢失；Go/TS reason 注册表已漂移 | `backend/internal/kernel/errors.go:5-13`；`backend/internal/app/errors.go:65-95`；`backend/internal/handler/response.go:44-83`；`backend/internal/creationplatform/errors.go:29-83`；`backend/internal/handler/creation_platform.go:171-179`；`web/src/services/api/request.ts:8-14,56-92`；`web/src/services/api/error-codes.ts:15-43` | 所有 HTTP API、创作平台 SDK、Agent SDK、Web `ApiError`、页面重试与错误展示 | 统一错误传输合同是所有业务域和客户端共享的协议，不属于某一个业务规则；领域错误码本身仍可保留在域内 | 错误详情丢失；可重试和不可重试判断漂移；客户端重试风暴或错误放弃；新增 reason 后前端类型和翻译静默缺失 | 高 | 扩展：`docs/design/task-control-plane-construction.md:320` 已要求稳定的 `code/reason/retryable`，但没有统一 HTTP 投影实现 | 增加一个内部 `apierr` 投影层，统一 `status/code/reason/retryable/details`；为 `ModelError` 提供显式投影；保留 creation platform 公共错误码适配；从 Go 生成或契约测试校验 TS reason 集合 |
| 2. 可重试性分类被各链路重复硬编码；同一 HTTP 状态在存储、轮询、协议创建、媒体恢复和任务诊断中可能得到不同结论；`Retry-After` 读取也分散 | `backend/internal/storage/errors.go:53-63`；`backend/internal/generation/polling/poll.go:204-251`；`backend/internal/app/task_diagnostic.go:61-76`；`backend/internal/protocol/result_rules.go:189-205`；`backend/internal/generation/protocol_runtime.go:312-326`；`backend/internal/app/task_media_recovery.go:254-266` | 任务重试、媒体恢复、渠道熔断/路由、客户端退避、计费核对 | 重试语义是传输和执行层的公共合同，不是某个 provider、存储 SDK 或任务类型的业务规则 | 同一错误在一条链路自动重试、另一条链路直接终止；可能重复下单、重复扣费或过早失败；客户端与 worker 对“未提交/结果不确定”判断不一致 | 高 | 新发现：没有统一的 retry policy 基础包，只有各域局部实现 | 增加 `internal/retrypolicy`，统一输出 `not_submitted / retryable / retryable_uncertain / terminal`，携带 `RetryAfter` 和来源；provider/SDK 分类留在域内，只消费统一结果 |
| 3. request/trace middleware 已生成并回写响应头，但应用层没有 context helper；普通任务路由会传 ID，创作平台只传 `TraceID`，画布拆镜使用 `context.Background()` 且提交端口没有 ID；cloud agent 又把 `run.ID` 当 `TraceID` | `backend/internal/handler/request-context.go:21-54`；`backend/internal/task/canvasbinding/contracts.go:12-58`；`backend/internal/app/canvas_task_submitter.go:57-63`；`backend/internal/app/canvas_storyboard_split.go:134-196`；`backend/internal/handler/user_data.go:649-670`；`backend/internal/app/cloud_agent_runtime.go:360,536`；`backend/internal/app/cloud_agent_tool_dispatch.go:451,544` | 诊断包、TaskLog、ApiCallLog、管理员审计、Agent 可观测性、任务中心 | 一次用户操作的请求、任务、上游调用和 Agent 运行必须可串成一条链，这是所有异步任务和日志系统的公共基础设施 | 用户一次提交无法从 HTTP 串到 task/provider/agent；诊断包中的 `traceId` 断链；审计和进程日志无法按原请求关联 | 中高：画布拆镜和 cloud agent 已确认；不声称所有画布入口都丢 ID | 扩展：`docs/design/user-diagnostic-bundle.mdx:90-112` 已定义关联 ID，但只覆盖诊断包消费者 | 增加 `internal/correlation` context helper 和窄端口，显式传 `TraceID/RequestID`；所有 handler 入口填充，后台任务继承原始 trace；cloud agent 使用原始 trace，不新建 `run.ID` trace；日志和审计统一读取 |
| 4. 日志出口已经统一，但调用点没有字段合同；存量 `log.Printf` 与 `slog` 混用，字段命名有 snake_case 和 camelCase 两套；handler 错误日志没有 request/trace；部分模型输出摘要直接进入进程日志 | `backend/internal/logging/logging.go:1-12,118-128`；`backend/internal/logging/http.go:47-60`；`backend/internal/handler/response.go:137-167`；`backend/internal/app/ecommerce_workbench_result.go:95-103`；`backend/internal/app/ecommerce_agent_provider.go:270,274`；`backend/internal/app/ecommerce_json.go:368-375` | 运维、日志查询、SIEM、错误定位、诊断包的服务端线索 | 字段命名、级别、关联 ID 和脱敏是日志基础设施，不是某个页面的业务规则 | 错误行无法按 request_id/trace_id 关联；查询字段漂移；模型输出、用户商品文案或提示词可能进入日志；桥接后的 `log.Printf` 只有单条消息，没有结构化字段 | 高：结构不一致已确认；敏感内容泄露是条件性风险 | 新发现：`user-diagnostic-bundle.mdx:225` 明确把进程日志留给独立管理员诊断能力，但没有服务端日志合同 | 扩展既有 `logging`，不新建日志出口：定义字段常量和 `WithRequestContext`，错误日志强制带 `request_id/trace_id`，提供 `SafeError/SafeExcerpt`，禁止直接记录模型原始正文 |
| 5. 管理员审计已有 append-only 表和 helper，但系统渠道创建/复制/更新/删除未写审计；5 处恢复操作用 `_ =` 丢弃审计错误；通用审计写入与业务写入分离，只有少数专用 repository 方法保证同事务；事件没有 request/trace，metadata 是无类型 JSON | `backend/internal/model/models.go:29-39`；`backend/internal/app/admin_audit.go:38-62`；`backend/internal/repository/admin_audit.go:28-30`；`backend/internal/app/admin_channels.go:89-119,122-196,221-271,302-321`；`backend/internal/app/provider_task_recovery.go:80,132,220,226`；`backend/internal/app/task_media_recovery.go:426` | 管理员操作审计、合规、安全调查、模型渠道密钥/Header 变更、恢复操作追责 | 审计写入、事务一致性和操作目录是安全基础能力，不是某个管理员页面的业务规则 | 修改系统渠道连接配置、凭证或请求头没有审计；恢复结果无法追责；审计失败静默丢失；配置已写而审计失败时响应与事实不一致；未来可能把支付密钥或渠道 Header 写入无约束 metadata | 高：覆盖与丢弃错误已确认；实际密钥入审计未发现，属于 schema 风险 | 新发现：文档已零散要求大量管理员写审计，但没有统一审计合同 | 类型化 `AuditEvent` 和 action 常量；要求 `actor/action/target/reason/request_id/trace_id`；提供 `WithAudit(tx, event)`；禁止调用点丢弃错误；metadata 走字段白名单和统一 redactor；补系统渠道 CRUD 与恢复审计 |
| 6. 脱敏实现至少 5-6 套：API 报文、上游地址、诊断包、handler 错误、自定义代理流、generation 错误各自维护键名、URL 规则和占位符；新增 Header 或 provider 错误格式容易只修一处 | `backend/internal/platform/api_call_payload.go:20-44,98-149`；`backend/internal/task/runtime/redaction.go:15-47`；`backend/internal/app/diagnostics.go:462-498`；`backend/internal/app/diagnostics_headers.go:17-70`；`backend/internal/handler/custom_proxy.go:261-295`；`backend/internal/generation/errors.go:24-26,199-209` | 进程日志、ApiCallLog、用户可见错误、SSE 中转、诊断包、管理员日志页面 | 敏感键、Header、URL、DSN 和流式替换的识别是跨域安全基础能力；具体业务白名单仍属于领域 | 新增 provider Header 或错误格式只修一个入口，其他入口泄露；占位符不统一使排障和搜索困难；流式密钥替换与普通文本脱敏分叉 | 高 | 扩展：`user-diagnostic-bundle.mdx:386-438` 已规划诊断包的单一脱敏服务，但不是通用基础包 | 增加 `internal/redact`，提供 Header/Query/Body/Text/URL/DSN 策略和统一占位符；诊断包白名单继续保留；流式 redactor 作为同一密钥集合的特殊适配器 |
| 7. `observability` 定义了 task/execute/queue/worker/LLM/tool/compaction 七类事件，生产代码只发 4 个点且全部在 cloud agent；`Snapshot`、`MetricLabels`、`ExportStats` 没有生产读取方；没有 `/metrics` 端点；管理员性能页只收集主机、DB、Redis | `backend/internal/observability/contract.go:7-56`；`backend/internal/app/service.go:262-274`；`backend/internal/app/cloud_agent_runtime.go:360,536`；`backend/internal/app/cloud_agent_tool_dispatch.go:451,544`；`backend/internal/observability/aggregator.go:36,139`；`backend/internal/observability/exporter.go:44-65`；`backend/internal/app/admin_system_performance.go:139-168` | 运维、容量规划、任务队列、Worker 健康、LLM 成本、工具失败告警 | 事件/指标发射点和读取面是通用可观测性，不是某个 Agent 业务规则 | 只能看到 Agent 局部，无法观察排队、任务成功率、Worker 领取、LLM 成本和工具失败；告警没有数据源；导出统计不可见 | 高 | 扩展/已规划后续阶段：`user-diagnostic-bundle.mdx:509-515` 已提出生产可观测性联动，但当前只到包和 4 个 Agent 发射点 | 扩展现有 `observability`，不新建事件总线：统一事件与指标 schema；在 task submit/claim/terminal、queue、worker、LLM/provider、tool 补发射；提供 `/metrics` 或管理员 snapshot 查询面 |
| 8. TaskLog 只有 `level/message/payload` 自由文本；`service.log` 为填 `TraceID/RequestID` 额外查一次 task；源码扫描到约 39 处 `_ = s.log(...)` 忽略写入失败；payload 常直接写 `err.Error()` | `backend/internal/model/models_task.go:96-106`；`backend/internal/app/service.go:412-421`；`backend/internal/app/task_worker.go:99,180,287,317`；`backend/internal/app/provider_task_recovery.go:392-436`；`backend/internal/app/task_media_recovery.go:501` | 任务中心、诊断包、计费/恢复流程、运维排障 | 任务执行事件是跨任务类型共享的持久化基础能力，不是某个 provider 的规则 | 日志丢失无告警；原始上游错误或用户内容入库；无法按事件类型、阶段、错误码稳定查询；关联字段依赖额外查询且画布任务可能为空 | 高 | 扩展：`user-diagnostic-bundle.mdx:220,244-251` 已把 TaskLog 作为诊断数据源，但没有改进 TaskLog 本身 | 结构化任务事件 API：`event/code/stage/retryable/request_id/trace_id`；统一脱敏和长度限制；写入失败计数与降级；调用方直接传关联 ID，避免为 correlation 额外读 task |

## 关键证据复核

### 1. 错误 taxonomy、HTTP 投影和跨语言 reason

- `kernel.AppError` 已有 `Status/Code/Reason/Message/Retryable/Cause/Details` 七个字段，但 `handler.writeAppError` 只投影 `code/data/msg/reason/details`，没有输出 `retryable`。`writeFailure` 也只输出 `code/data/msg/reason`，因此普通业务错误、限流和内部分支都没有统一的 `retryable` 字段。
- `app.ModelError` 把 `AppError` 内嵌，并另有一个 `Details` 字段。`handler.failService` 先匹配 `*service.ModelError`，随后只把 `modelErr.AppError` 交给 `writeAppError`；`WithDetails` 只写外层 `ModelError.Details`，不会同步到内嵌 `AppError.Details`。`image_parameters.go:298`、`logical_model_quote.go:63`、`model_capability_argument.go:43` 都实际使用了 `WithDetails`，这些详情无法到达 HTTP 响应。
- 创作平台是另一套稳定合同：`creationplatform.Error` 自己定义 `Code/Reason/Message/Retryable`，`failPlatform` 把 `platformErr.Code` 写进信封 `reason`，把 `Retryable` 放进 `details.retryable`。`http-api.mdx:35` 也明确说明平台失败信封的 `reason` 是合同错误码、`details.retryable` 表示是否可重试；`http-api.mdx:988` 又说明模型错误会把字符串码放进 `reason`。这与通用 API 的 `reason` 语义并不完全同构，客户端需要不同的适配器。
- Web 普通 `http` 模块的 `BackendEnvelope` 没有 `retryable`；`request()` 根据 HTTP status/code 重新计算可重试性，没有读取后端 `details.retryable`。只有创作平台 SDK 在 `web/src/sdk/creation-platform/client.ts:225-237` 读取 `details.retryable`，Agent SDK 也另有自己的重算逻辑。
- reason 注册表已经漂移：后端 `kernel/agent_errors.go:5-16` 的 8 个 Agent reason 没有进入前端 `STANDARD_API_ERROR_REASONS`。其中 `agent_undo_conflict`、`agent_run_finished`、`agent_approval_not_permitted` 只在专用 `API_ERROR_REASONS` 中出现；`agent_lease_lost`、`agent_skill_budget_exceeded`、`agent_skill_defaults_revision_conflict`、`agent_skill_defaults_invalid`、`agent_workspace_revision_conflict` 连前端 `ApiErrorReason` union 都不包含，但部分组件仍以字面量比较这些字符串（例如 `agent-error-presentation.ts`、`agent-skill-defaults-section.tsx`、`canvas-agent-workspace-settings.tsx`）。这说明 reason 目前靠手写复制和字面量分支维持，不是单一跨端合同。

### 2. 可重试性分类

当前至少有以下不同判定，且没有统一的“未提交/可重试/结果不确定/终止”结果类型：

| 链路 | 当前判定 | 证据 |
| --- | --- | --- |
| 对象存储 | 408、429、5xx 可重试；再叠加 AWS/COS/Qiniu 等 SDK 错误码 | `backend/internal/storage/errors.go:53-63` |
| 任务轮询 | 404 视为尚未就绪；408、409、425、429、5xx 可继续查询；还包括 malformed、EOF、连接重置、`RetryableSignal` | `backend/internal/generation/polling/poll.go:204-251` |
| 幂等协议创建 | 只把 429、5xx 和 transient transport 当可重试；408 不在该分支 | `backend/internal/generation/protocol_runtime.go:312-326` |
| 提交诊断 | 408、425、429、5xx 不算“上游明确拒收”，因此不能按普通 4xx 处理 | `backend/internal/app/task_diagnostic.go:61-76` |
| 媒体恢复 | 408、429、5xx 和协议媒体下载的 transient 错误可重试 | `backend/internal/app/task_media_recovery.go:254-266` |

这些判定本身有各自的业务理由，但调用方拿不到统一的 `retryable_uncertain`、`not_submitted` 或 `RetryAfter` 结果，只能各自理解错误。尤其当“上游可能已接单”时，重复提交会带来重复扣费或重复生成风险。

### 3. request/trace 贯穿

- `RequestCorrelationMiddleware` 为每个请求生成服务端 `requestId`，读取或生成 `traceId`，写回 `X-Request-ID` 和 `X-Canvas-Trace-ID`。但 helper 是 `handler` 包的 Gin 函数，应用层没有 context 读写入口。
- 普通任务路由 `handler/routes.go:35-36` 会把 `TraceID` 和 `RequestID` 放进 `CreateTaskRequest`，这是正例。创作平台 handler 只在请求没有 `TraceID` 时补 `TraceID(c)`，没有把 `RequestID` 写进平台请求或任务。
- 画布拆镜的 HTTP 入口 `handler/user_data.go:649-670` 只把 `userID/canvasID/req` 传给 `SplitCanvasStoryboard`；应用层签名没有 `context.Context` 或 correlation 参数。`canvas_storyboard_split.go:134-151` 构造 `tasks.SubmitRequest` 时没有 ID，并用 `context.Background()` 调 `Prepare`；`:193-196` 又用 `context.Background()` 提交。`CreateTaskRequest` 虽然有 `TraceID/RequestID` 字段，但 `canvas_task_submitter.go:57-63` 没有赋值。
- cloud agent 事件在 `cloud_agent_runtime.go:360,536` 和 `cloud_agent_tool_dispatch.go:451,544` 把 `TraceID` 直接设为 `run.ID` 或 `task.ID`，不是原始用户请求的 trace。这样 Agent 的事件只能按 run 聚合，不能回连到触发它的 HTTP 操作。
- `service.log` 会为每条 TaskLog 再查一次 task 来取 `TraceID/RequestID`。如果任务本身来自未传 ID 的画布路径，TaskLog 也只能保存空值。这同时说明 correlation 应作为显式参数或 context 值，而不是在日志层反查。

### 4. 结构化日志

- `logging` 已经是后端唯一日志出口：slog、标准库 `log`、GORM 和 Gin 访问日志都进入同一个 Handler；存量 `log.Printf` 由 `slog.SetLogLoggerLevel(slog.LevelWarn)` 桥接成 WARN。结构上统一不等于调用点有合同。
- 源码扫描（排除测试和 testdata）得到 `backend/internal` 约 110 处 `log.Printf/Println/Print`，分布在 51 个文件；同时约 103 处 `slog` 调用，分布在 35 个文件。存量桥接后只有 message，不再有原始字段。
- 访问日志 `logging/http.go:47-60` 使用 `request_id`、`latency_ms` 等 snake_case 字段，但没有 `trace_id`；`handler.logHandlerError` 只有 method、route、status、error type，没有 request/trace。业务日志又出现 `taskId`、`latencyMs`、`model` 等 camelCase 字段。
- `ecommerce_workbench_result.go:95-103` 在模型输出无法解析或被拒绝时记录 `head`/`tail`，`ecommerce_json.go:368-375` 的 `ecommerceLogExcerpt` 只做 UTF-8 截断，不做敏感字段过滤。这里不一定已经泄露密钥，但会把用户商品信息和模型正文写进进程日志，缺少可审计的“允许记录哪些模型文本”合同。

### 5. 管理员审计

- `model.AdminAuditEvent` 是 append-only 表，字段包括 `ActorUserID/Action/TargetType/TargetID/Summary/MetadataJSON/CreatedAt`；`app.appendAdminAudit` 统一编码 JSON。这是可复用的基础，但合同很薄。
- 系统渠道的 `CreateSystemChannel`、`DuplicateSystemChannel`、`UpdateSystemChannel`、`DeleteSystemChannel` 都没有 `appendAdminAudit` 调用。复制路径还会复制加密凭证、请求头、模型和价格档（`admin_channels.go:122-196`），修改路径可以替换 API Key/SecretKey 和连接配置，属于高价值安全审计对象。
- `provider_task_recovery.go:80,132,220,226` 和 `task_media_recovery.go:426` 共 5 处用 `_ = s.appendAdminAudit(...)` 明确丢弃错误，审计失败不会阻止操作，也不会告警。
- 通用 `Repository.AppendAdminAudit` 只是单独 `Create`；大多数调用点在业务写入之后调用它，只有 `BulkDisableUsers`、`DeleteAdminResources`、`SaveAgentSchedulerSetting`、`ArchiveLogicalModel` 等少数专用方法把审计纳入事务。普通 helper 无法保证“业务写入和审计同时成功或同时回滚”。
- `AdminAuditEvent` 没有 `RequestID/TraceID`，`MetadataJSON` 是任意 JSON，`action/targetType` 没有常量目录；查询方法只按 `targetType/targetID` 过滤，且当前只被用户详情调用。没有全局的 actor/action/time 查询面。未发现实际密钥进入审计，但 schema 没有阻止未来调用点写入密钥或用户隐私。

### 6. 脱敏

- API 调用报文：`platform/api_call_payload.go:20-44,98-149` 处理 JSON、multipart、内嵌媒体、URL query，使用 `[REDACTED]`。
- 上游地址和 IP：`task/runtime/redaction.go:15-47` 使用 `[链接已隐藏]`、`[地址已隐藏]`。
- 诊断包：`app/diagnostics.go:462-498` 和 `app/diagnostics_headers.go:17-70` 处理 Header、URL、API Key 标记和长度，使用 `[REDACTED]`。
- handler 错误：`handler/response.go:170-181` 只替换 PostgreSQL DSN；handler 日志本身只记错误类型。
- 自定义代理流：`handler/custom_proxy.go:261-295` 对流式 body 做密钥替换，使用 `[REDACTED]`，并处理跨 chunk 前缀。
- generation 错误：`generation/errors.go:24-26,199-209` 用敏感词正则决定是否丢弃上游错误原文，并隐藏 URL。
- 还有 auth 邮箱日志、Web search、referral 名称等局部掩码。占位符至少出现 `[REDACTED]`、`[链接已隐藏]`、`[地址已隐藏]`、`[任务标识已隐藏]`、`******`、`[redacted]` 多种。每套实现都有合理局部理由，但没有共享的键集合、Header 规则和占位符合同。

### 7. 可观测性

- `observability/contract.go:7-14` 定义 7 类事件：task、execute、queue、worker、LLM、tool、compaction；`Event` 已包含 `TraceID/SessionID/AgentVersion/PromptVersion/Model/Pool/Role/Tokens/Cost/RetryOf` 等字段。
- 生产代码只有 4 个发射点：`cloud_agent_runtime.go:360,536` 的 task running/failed，`cloud_agent_tool_dispatch.go:451,544` 的 tool 和 task completed。`KindExecute/KindQueue/KindWorker/KindLLM/KindCompaction` 只出现在定义或聚合 switch 中，没有生产发射。
- `Aggregator.Snapshot` 和 `MetricLabels` 没有生产读取方；`Exporter.Stats` 也没有展示面。`NewConfiguredExporter` 在 Service 构造时创建，但未配置 `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` 时 `Emit` 直接返回，因此不能说包“完全死掉”，但可以说“有接线、低使用”。
- 没有 `/metrics` 路由；`AdminSystemPerformance` 只返回主机、内存、磁盘、DB、Redis 和缓存组，不读取 observability snapshot。告警、队列深度、任务成功率、Worker 领取和 LLM 成本没有可查询数据源。

### 8. TaskLog

- `model.TaskLog` 只有 `ID/UserID/TaskID/TraceID/RequestID/Level/Message/Payload/CreatedAt`。`TraceID/RequestID` 已经是结构化字段，但 `Level/Message/Payload` 仍是自由文本，没有事件类型、阶段、错误码、重试分类和结构化详情。
- `Service.log` 为了填 `TraceID/RequestID`，每条日志都调用 `repo.Task(taskID)`；这既增加查询，也把关联正确性依赖到 task 行是否已写入。
- 源码扫描到约 39 处 `_ = s.log(...)`，即调用方明确忽略 TaskLog 写入失败。任务日志是 best-effort，但没有失败计数、降级标记或告警。
- 多个调用点把 `err.Error()`、上游 provider 状态或路径直接放进 payload，例如 `provider_task_recovery.go:392-436`、`task_media_recovery.go:501`。诊断包在导出时会二次脱敏，但数据库中的原始 TaskLog 仍保留未清洗文本，前端任务详情也会通过 `GET /tasks/:id/logs` 读取它。

## 反例

- **登录日志账号掩码**：`auth/login_logs.go:31-44` 的邮箱、手机号掩码和登录事件语义属于 auth 域，不应强行塞进通用 redactor。通用 redactor 只能提供基础替换能力，登录日志仍应保留自己的展示规则。
- **对象存储 SDK 错误分类**：`storage/errors.go:41-124` 对 AWS/COS/Qiniu 的 SDK 错误码、网络原因和 transient 判定是 provider 特定知识，应留在 storage。统一 retry policy 只消费它输出的 `Transient/Code/StatusCode`。
- **创作平台公共错误码**：`creationplatform/errors.go:5-83` 是对外 SDK 合同，不能直接合并进 `kernel`。需要的是 HTTP/TS 投影适配和 reason 契约测试，不是删除平台自己的稳定错误码。
- **task `LifecycleError`**：`task/retry.go:15-25` 是 task 域写命令拒绝类型，保留领域类型合理。问题在 app 适配层没有覆盖所有原始错误、没有统一 HTTP 投影，不是必须把 task 规则搬进 kernel。
- **诊断包脱敏白名单**：`user-diagnostic-bundle.mdx:386-438` 明确要求后端对诊断包做白名单过滤和截断，这个白名单不能因为引入通用 redactor 而删除。通用包负责共享敏感键和占位符，诊断包仍负责“哪些字段允许进入用户诊断数据”。
- **`mask` 业务字段**：canvas/model capability 里的 `mask` 是遮罩图片或输入角色，不是敏感数据脱敏，不能因为名字相同纳入 redactor。

## 读过的文档

- `docs/design/task-control-plane-construction.md`
- `docs/design/partial-consolidation-bypass-audit.md`
- `docs/design/universal-event-bus-module-proposal.md`
- `docs/design/pr189-d2-independent-review.md`
- `docs/design/user-diagnostic-bundle.mdx`
- `docs/content/docs/backend/http-api.mdx`

长文按标题、关键词和关键段落读取，未逐页通读全部设计文档。`partial-consolidation-bypass-audit.md`、`universal-event-bus-module-proposal.md` 和 `pr189-d2-independent-review.md` 与本次候选没有直接重叠，未把它们作为实现证据。

## 方法与证据边界

### 方法

1. 在目标工作树先确认 `git status --short`、`git rev-parse --show-toplevel`、`git branch --show-current` 和完整 HEAD，确认分支、未提交改动和其他任务文件。
2. 以 `rg` 搜索触点、调用方、字段名和计数器，再用 PowerShell `Get-Content` 直接读取关键文件的具体行段。
3. 本次续接上一轮侦察摘要；对摘要中的关键结论逐项重新抽读源码，没有只转述摘要，也没有把 codegraph 结果当作最终证据。
4. 对高风险结论做二次核对：系统渠道是否真的没有审计；`ModelError.Details` 是否真的无法到 HTTP；画布拆镜是否真的使用 `context.Background()`；observability 的 `Snapshot/MetricLabels` 是否有生产读取方；审计错误是否真的被 `_ =` 丢弃。
5. 只做静态阅读和搜索，不启动服务、不连接数据库、不查询生产日志、不运行测试、构建、lint 或类型检查。

### 证据边界

- 行号对应当前工作树 HEAD `827416222ce323d81f3d33a60f33cc6d049719c3`；后续文件变化可能使行号漂移，应以路径和符号名为主。
- 计数是 `rg` 粗扫结果，用于判断触点密度和排序，不是门禁数字，也可能把注释或字符串中的匹配算入。本报告不把计数当作测试通过或覆盖率证据。
- 工作树存在他人未提交修改和未跟踪文件；本报告只针对当前可见源码，不评价其他任务正在修改的 canvas/event、D2 或身份授权线。本次没有触碰这些内容。
- 未运行测试、构建、lint、类型检查或浏览器验收，因此“错误/日志/审计/可观测性”结论都是静态代码事实和调用链推断，不是运行时验收。
- “风险”描述的是可复现的代码路径和未来扩展风险；除非明确写明，不声称已经发生线上数据泄露、密钥入审计或所有画布入口都丢 trace。
- 未发现系统渠道审计调用，是在 `app/handler/repository` 当前源码中按 `appendAdminAudit`、`AppendAdminAudit`、`CreateSystemChannel`、`DuplicateSystemChannel`、`UpdateSystemChannel`、`DeleteSystemChannel` 交叉搜索的结果；不排除运行时外部系统另有审计。
- 未发现实际密钥进入 `AdminAuditEvent`；审计 schema 的风险是“没有约束，未来调用点容易写入敏感字段”，不是已发生泄露。
- 未发现 `observability.Snapshot/MetricLabels/ExportStats` 的生产读取方；这是静态搜索结论，不排除反射、外部监控抓取或未纳入本仓库的部署侧消费。

## 验证状态

- 未运行测试、构建、lint、类型检查、dev server 或数据库迁移。
- 未执行 `git add`、`git commit`、`git push`。
- 本报告是本次唯一新增文件；没有修改、删除、格式化或暂存其他文件。
