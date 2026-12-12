# PR3 基础能力缺口侦察：codegraph + 源码复核

> **现状校正（2026-12-11）**：本文是 2026-12-06 的 codegraph 交叉扫描快照（索引基于当时 HEAD `827416222`）。索引文件数/节点数/边数与文中路径均不代表当前工作树；`internal/app` 已删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

- 工作树：`F:\Trae projects\open-ai-canvas-pr3`
- 分支：`codex/pr3-takeover`；HEAD：`827416222`
- 性质：只读侦察；除本文件外未改生产代码，未格式化，未 `git add` / `commit` / `push`。工作树里他人未提交的修改保持原样。
- 索引：codegraph 1.5.0，`4,910` 文件 / `84,437` 节点 / `301,032` 边，`pendingChanges` 为 0，`worktreeMismatch` 为 null。
- 结论：优先看第 1–5 项；第 6 项是媒体/存储既有计划的扩展；第 7 项只登记为低优先，不建议先动。

## 候选表

| 缺口/现象 | codegraph 证据（符号/边/文件数）+ 源码 file:line（2-4 个） | 受影响消费者 | 为什么是基础能力而非业务规则 | 风险 | 置信度 | 与现有计划关系（新发现/扩展/已覆盖） | 建议的最小基础能力 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 错误 `reason` 契约碎片化：后端常量、裸字符串、前端 union、页面裸比较各自维护，且 HTTP 信封、画布命令、Agent 事件三个 surface 混在一起看。 | **[codegraph 候选]** `ErrorReason` type_alias（`backend/internal/kernel/error_codes.go:28`）、`API_ERROR_REASONS` constant 与 `ApiErrorReason` alias（`web/src/services/api/error-codes.ts:8-13,43`）。**[源码复核]** 标准 reason 25 个（`kernel/error_codes.go:31-64`），Agent 扩展 8 个（`kernel/agent_errors.go:6-15`）；裸值仍在 `canvas/operations_apply.go:86`、`canvas/user_data.go:344,359`、`app/agent_shared_preferences.go:54`、`app/cloud_agent_tool_receipt.go:26,33`；上一轮按 `Reason:` / `.Reason =` 的窄口径约 93 个值、116 处，宽口径会更高，不能当门禁数字。 | `web/src/services/user-data-sync.ts:999,1011,1471`、`web/src/services/canvas-event-consumer.ts:1096`、`web/src/lib/agent/agent-error-presentation.ts:8`、`web/src/components/canvas/canvas-agent-workspace-settings.tsx:38`、`web/src/pages/settings/agent-shared-preferences-pane.tsx:15`、`web/src/pages/admin/settings/components/agent-skill-defaults-section.tsx:127`；OpenAPI 和 reason 相关测试。 | `reason` 是跨进程的稳定分支键，属于合同/协议基础能力；但“按 surface 建立注册表”不等于合并业务语义。 | 把 HTTP envelope reason、canvas command reason、Agent run event reason 合成一个全局枚举会制造跨域耦合；前端 union 不完整时分支会静默失效；直接改字符串还会破坏已有客户端和回放数据。 | 高 | 新发现；现有 A1–A10 / B1–B5 未覆盖 reason 注册表与前端 union 漂移。 | 先按 surface 建 typed registry：后端常量 + OpenAPI/文档校验，前端只生成或校验对应 union；先覆盖已实际分支的 reason，不做单一全局枚举。 |
| 本机 Runtime 的 depth、lineart、pose 三个 client 近乎整体复制，transport、session refresh、bounded response、图片/data URL/base64 和输入大小校验都各写一份。 | **[codegraph 候选]** `requestRuntimeResponse` 3 个节点，分别位于 `web/src/services/depth-runtime.ts:85`、`lineart-runtime.ts:85`、`pose-runtime.ts:87`；三个导出的 `runLocal*` 也只有 `media-conversion-node.tsx` 一个直接消费者。**[源码复核]** 三份 `sourceToDataUrl`、`ensureTransport`、`requestRuntimeResponse`、`bytesToBase64`、`isSessionRefreshError` 结构一致；`requestRuntimeResponse` 三份函数体 hash 为 `16e95aadefe60603`，`bytesToBase64` 为 `b94f7f8ba798ec18`（上一轮精确 hash 口径）。 | 当前直接消费者是 `web/src/components/canvas/nodes/media-conversion-node.tsx:20-22`，调用在 `:194-198`；后续新增本机 runtime 模块会复制同一套 client。 | transport、401/403 刷新、响应上限、图片 MIME/尺寸、base64 编码是通用客户端能力，不是 depth/lineart/pose 的业务规则。 | 三个模块的 payload、结果字段和错误映射并不相同；401/403 刷新条件若实际有差异，强抽会改变行为；不能把模块状态机一起塞进公共层。 | 高 | 新发现；现有文档覆盖 Agent 双 UI 和媒体 blob cache，未覆盖本机 runtime 三客户端。 | 抽 `local-runtime/image-client` 或 `local-runtime/transport`：统一 session 刷新、bounded response、data URL/base64、输入大小；模块的请求/结果字段继续留在各自文件。 |
| 后台任务重试/退避公式散落，attempt 的起算点、指数上限、jitter、Retry-After 和业务 base 各不相同。 | **[codegraph 候选]** `resourceDeletionRetryDelay`（`backend/internal/app/resource_deletion_worker.go:197-200`）、`piScheduleWorkerRecovery`（`cloud_agent_worker_recovery.go:228-247`）、`retryResourceOffload`（`resource_offload_worker.go:79-83`）等具名节点；源码扫描到 7 个后台/仓储调用点。**[源码复核]** `agent_message_dispatch.go:180` 用 `1<<min(attempts,6)` 秒；`cloud_agent_worker_recovery.go:229` 用 `1<<min(attempts-1,4)` 加 jitter、30 秒 cap；`payment_worker.go:70` 用 `2^min(attempts,8)*5s`；`resource_deletion_worker.go:197-199` 用 `2^min(attempts-1,8)*15s`；另有 `resource_offload_worker.go:27` 的固定延迟数组。 | Agent 消息派发、Cloud Agent Worker 恢复、支付通知、资源删除、资源补传、电商 provider、画布任务绑定。 | 延迟数学是纯基础能力；各队列的 base、cap、jitter 策略和重试资格仍是业务参数。 | 抽成“统一 worker 框架”会把队列生命周期、租约和业务重试资格绑在一起；attempt 是 0-based 还是 1-based、jitter 是否可复现、Retry-After 优先级都必须逐队列确认。 | 高 | 新发现；现有计划没有统一 backoff 纯函数。 | 只提供纯函数 `CappedExponentialDelay(attempt, base, cap, jitter)` 及语义测试；队列、租约、重试资格完全不抽。 |
| Go 字符串/集合/JSON 小工具同族重复，部分语义已经漂移：TrimSpace、是否加省略号、去重顺序、数字转字符串规则不一致。 | **[codegraph 候选]** `firstNonEmpty` 10 个节点（9 个小写版本 + `kernel.FirstNonEmpty`）；`uniqueStrings` 4 个 Go 节点；`truncateRunes` 7 个 Go 节点（含 `kernel.TruncateRunes` 与 `agentmemory.TruncateRunes`）。**[源码复核]** `kernel/util.go:21-28` 与 `hostupdate/manager_ops.go:591-598`、`production/prompts.go:339-346` 都 trim；`jianying/draft.go:318-325` 返回原值不 trim。`kernel.TruncateRunes` 加 `...`，`providercatalog/catalog.go:359` 等版本不加；`app/ark_portrait_admin.go:220`、`prompts/prompt_template.go:650`、`protocol/payment_rpc.go:67`、`repository/logical_models.go:219` 各有 `uniqueStrings`；`stringValue` / `stringSlice` 在 `agentreceipt/receipt.go:197,204`、`task/diagnostic.go:281`、`app/service.go:386,404`、`canvas/document/render.go:206` 重复。 | hostupdate、production、jianying、ecommerceagent、protocol、prompts、repository、auth、canvas commands、短剧和 Agent 回执等多个后端域。 | 这些是通用转换/归一化能力，但只有在语义明确时才能共享；不能把“同名”当作“同规则”。 | Trim 与保留空白会影响流式 token；加省略号与不加会影响长度校验；去重顺序和大小写策略可能影响展示/计费；一刀切替换会改变大量边界行为。 | 中高 | 新发现；A7 的 `operationSummary` 是另一类逐字重复，本项不是重复上报。 | 只补 kernel 少量明确语义函数并加测试；优先消灭 TrimSpace、省略号、`containsString`（Go 1.25 可用 `slices.Contains`）的差异；不建大而全 utils 包。 |
| Handler 已有 `parsePositiveQueryInt` / `parsePaginationQuery`，但仍有多个业务 handler 直接解析分页/游标；21 个 handler 文件命中原始 query/Atoi 扫描（含 helper 自身和部分使用 helper 的文件），明确绕过点的错误处理和默认值不一致。 | **[codegraph 候选]** `parsePaginationQuery` 1 个节点，`codegraph callers` 返回 23 个生产路由注册函数（另有测试调用）；`parsePositiveQueryInt` 也被分页 helper 和多个路由函数调用。**[源码复核]** helper 在 `backend/internal/handler/project.go:42-67`；绕过示例：`ecommerce_project_routes.go:39-40` 手写 `strconv.Atoi` 并限制特殊 pageSize 集合，`ecommerce_knowledge_routes.go:87-88` 手写 page/limit，`ecommerce_skill_catalog_routes.go:46-47` 用 `_` 忽略解析错误，`agent_memory_document.go:70,123` 直接 raw `Atoi`，`plugin.go:226-227` 解析 `limit/offset`，`agent.go:64,95` 和 `internal_agent.go:204,460` 各自解析游标。 | 管理后台、电商、通知、支付、技能、工具、用户数据、Agent 记忆/会话、插件等 handler。 | 正整数、默认值、上限、错误返回是 HTTP 请求解析基础能力；分页/游标的具体语义仍由路由声明。 | offset 与 cursor 不能强行统一；各接口默认值和上限不同；静默忽略 Atoi 错误会把协议问题掩盖成默认行为；改返回值可能改变现有错误码。 | 高 | 新发现；HTTP 合同文档只规定 envelope 和分页字段，没有规定解析入口。 | 在 handler 层补 `QueryInt` / `PageQuery` / `CursorQuery` 这类薄 helper，只负责解析、默认值、上限和错误；不改变各路由的默认值/游标语义。 |
| OSS/storage provider 枚举与删除分派重复：provider 字符串在两处维护，app 自己 switch 五家厂商，storage 只有各厂商 Delete 函数，没有统一 Delete/local。 | **[codegraph 候选]** `deleteStoredResourceObject` 1 个 app method（`backend/internal/app/resource_delete.go:292-342`）；storage 侧 `DeleteAliyunOSSObject`（`objects.go:721`）、`DeleteTencentCOSObject`（`:739`）、`DeleteQiniuObject`（`:758`）、`DeleteS3Object`（`s3.go:185`）4 个节点。**[源码复核]** provider 常量在 `app/settings.go:26-30` 与 `storage/settings.go:9-13` 重复；`resource_delete.go:303-338` 逐厂商读取 setting 并调用删除函数；storage 没有统一 `DeleteObject(setting, provider, key)`，local 删除仍在 app。 | 资源删除 service/worker、storage settings、媒体/OSS 管理和后续媒体门面；未来任何新增存储出口都要再改分派。 | provider 注册/删除分派是存储基础能力；资源是否可删、引用保护、配额和删除顺序仍属于 app 业务规则。 | app 与 storage 直接互相 import 可能形成回环；凭据读取和 setting 归属不应下沉；local 不在 storage 的 provider 枚举内；不能为此另造第二个媒体 service。 | 中高 | 扩展；`browser-first-media-delivery-design.md` §2.7.2 已明确“storage 无统一 Delete/local”，应并入媒体/存储计划，不单独立项。 | 先按 §2.7.2 在 app 组合根收口一个 `resourceObjectDeleter` 接口/registry，复用现有厂商函数；media 门面迁移时再考虑 storage 的统一 `DeleteObject`，local 继续留在 app。 |
| 轻量随机 ID/十六进制生成重复，crypto/rand 失败时的回退策略、前缀、长度和大小写各不相同。 | **[codegraph 候选]** `kernel.NewID`、`app.newID`、`canvas/commands.newID` 3 个节点；`randomMigrationEpochID`（`database/migrations_zzzzzzzz_canvas_field_source.go:196-202`）、`randomRepositorySuffix`（`repository/finance.go:294-300`）等独立 helper。**[源码复核]** `kernel/util.go:12-18` 失败时回退时间戳；`handler/request-context.go:64-70` 生成带前缀的 12 字节 hex；`repository/canvas_command_projection.go:16-22` 生成 16 字节 hex；`jianying/draft.go:120-125` 生成大写 hex；`database/migrations_zzzzzzzz_canvas_field_source.go:196-202` 与 projection 版本近似。 | 请求上下文、上传会话、画布命令投影、数据库迁移、财务后缀、剪映草稿等。 | 随机字节到 hex 是通用基础能力；业务 ID 前缀、长度、大小写和失败策略仍是各域合同。 | 统一所有 ID 会破坏可读前缀/大小写/长度约束；crypto/rand 失败回退时间戳可能降低唯一性；迁移代码依赖稳定性高，改动收益低。 | 中 | 新发现，低优先；尚未看到统一 ID 格式的现有计划。 | 只抽 `RandomHexID(bytes, prefix)` / `MustRandomHexID` 这类纯生成器，显式选择失败策略；不统一业务 ID 格式。 |

## 逐项判断要点

1. **错误 reason 是当前最值得先收口的基础能力。** 它同时影响 HTTP handler、画布同步、Agent 事件 UI、管理后台和 OpenAPI 文档；但风险不在“值太多”，而在“不同 surface 被误当成一个命名空间”。最小落地应先冻结 namespace 和现有分支键，再做生成/校验，不要先大改业务错误文案。
2. **本机 runtime 三项复制的收益/风险比最好。** 只有三个文件和当前一个消费者，边界清晰；但必须保留 depth/lineart/pose 各自的结果字段与模块状态，只抽 transport 和图片输入封装。
3. **退避函数适合“纯函数化”，不适合“框架化”。** 各队列的租约、终态和重试资格不同，统一 delay 数学即可，统一 worker 生命周期会放大风险。
4. **Go helper 只做语义明确的收口。** `firstNonEmpty`、`uniqueStrings`、`truncateRunes` 同名不等于同语义；先补语义测试，再决定是否替换。`containsString` 这类 1–3 行函数优先改用 `slices.Contains`，不值得造包。
5. **分页 helper 是低争议的协议基础能力。** 已有 23 个路由函数使用 `parsePaginationQuery`，说明入口已经被接受；剩下的是把绕过点迁移到同一解析面，而不是重写分页 service。
6. **storage 删除分派不要单独立项。** 它与浏览器优先媒体方案的同一条能力边界重合，应作为 §2.7.2 的扩展处理。
7. **随机 ID 的优先级低。** 重复确实存在，但改动迁移/命令投影的收益小，且不同前缀/大小写可能是有意合同；最多做纯生成器。

## 已覆盖 / 不重复立项

- A4 `storyboardAssetRole`、A5 `officialPluginPackageDir`、A6 `videoImageRole`、A7 `operationSummary`：已在 `partial-consolidation-bypass-audit.md` 登记，不重复。
- A9 旧画布聊天整链与新公共面板并存、A10 test-only 薄壳、B5 generation 兼容旧名空壳：已覆盖。
- `app` ↔ `canvas/commands` 的 previs 校验、approval labels 等精确重复：属于既有「app↔commands 3 组重复」基准/画布计划，不重复报。
- `app/provider_*` ↔ `generation/protocol_auth.go` 的 provider auth/path/pixel/dataURL 重复：归 generation 门面计划，不重复。
- Agent 双聊天 UI、旧 `lib/canvas` 与 `lib/agent` 成对 util：A9 已覆盖。
- D2 SessionScope、SSE 游标、事件总线：既有文档已覆盖；本报告不把它们重新立项。
- 零消费者导出：本轮没有发现比 A10/B5 更强的新高置信空壳。codegraph 的“无包外引用”大量来自 DTO、接口实现、JSON/DI、handler 注册和同包调用，不能直接判定死代码。

## 误报反例

1. **通用方法名造成的高 fan-in 误报。** `Add`、`Open`、`Done`、`Select`、`Where`、`Bounds` 等名字在不同类型上出现，codegraph 的调用/同名聚合会把它们堆成高 fan-in；它们没有共享语义，不能据此抽公共接口。
2. **相同状态字符串不等于同一状态机。** `failed`、`running`、`succeeded` 等字符串在 task、cloud-agent、canvas 等多个包出现，但状态迁移、所有权、终态和持久化边界不同；只能共享“字符串常量/展示映射”这类薄能力，不能硬合并状态机。
3. **“零包外引用”不等于死代码。** DTO、接口实现、JSON/DI 注入、handler 注册和测试辅助都可能是“包外无直接调用但有框架/组合根消费”；`agentreceipt.NewReceipt*` 被 `DefaultRegistry` 间接使用就是反例。空壳判断必须回到组合根和测试。

## 方法与证据边界

- **codegraph 用法**：只读执行 `codegraph status --json`、`codegraph query`、`codegraph callers`，并用源码 `rg` / `Get-Content` 复核。表中 `[codegraph 候选]` 表示首先由索引发现，`[源码复核]` 表示已回到源码确认；没有只凭 codegraph 就下结论的候选。
- **索引新鲜度**：`4,910` 文件 / `84,437` 节点 / `301,032` 边；`pendingChanges` 为 0，`worktreeMismatch` 为 null，`lastIndexed` 为 `2026-12-06T09:41:42.675Z`。本轮没有重新 `init` / `sync` / `index`。
- **codegraph 漏边**：AST 调用图对 receiver、接口注入、字段转发和回调有漏边。例：`NormalizeStatus` 的 `codegraph callers` 漏掉 `backend/internal/app/analytics_enrich.go:136`，由 `rg` 补上；因此候选均需源码复核。
- **reason 计数口径**：上一轮窄口径只统计 `Reason:` / `.Reason =` 的字面量，得到约 93 个值、116 处；宽口径会把 `Reason` 字段比较、中文消息和状态值混入，数字会更高，故本报告不把计数当门禁。
- **handler 文件数口径**：`21` 是原始 `query` / `Atoi` 模式命中的文件数，不等于 21 个已确认旁路；其中包含 helper 自身和使用 helper 的文件。表中只把逐点复核到的绕过示例作为证据。
- **namespace 边界**：HTTP envelope 的 `reason`、画布命令的 `Error.Reason`、Agent run event 的 `reason` 是三个不同合同面；它们可以共享生成/校验工具，但不能合并成一个业务枚举。
- **未运行验证**：本轮未运行测试、构建、类型检查、lint 或浏览器验收；所有结论是静态索引和源码侦察，不是运行时通过证明。
- **工作树边界**：只新增本文件；未修改他人未提交改动，未 `git add` / `commit` / `push`。

## 已读文档

- `docs/design/task-control-plane-construction.md`
- `docs/design/partial-consolidation-bypass-audit.md`
- `docs/design/universal-event-bus-module-proposal.md`
- `docs/design/browser-first-media-delivery-design.md`
- `docs/design/architecture-overview-facade-narrow-testing-roadmap.md`
- `docs/design/generation-capability-consolidation-analysis.md`
- `docs/content/docs/backend/http-api.mdx`（信封、错误码、分页、Agent/SSE 相关段落）
- 同机主工作区的只读基线（pr3 工作树中缺少，已从 `F:\Trae projects\open-ai-canvas` 读取）：
  - `docs/design/module-extraction-opportunities-codegraph-survey.md`
  - `docs/design/assets-access-facade-and-migration.md`
