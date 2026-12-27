# payment 管理写面与扩展导出：子包 / 子模块落点设计（2026-12-18）

> 状态：**方案设计，只落文档，不改业务代码**（串行设计第 1 股）。
> 口径：设计意图以本文件 + `docs/design/gen2/payment-admin-wiring-2026-12-18.md` + `AGENTS.md` 为准；架构守卫口径以 `backend/ARCHITECTURE.md`、`web/ARCHITECTURE.md` 为准。
> 本文补齐 `payment-admin-wiring-2026-12-18.md §7` 债务台账四行：**订单 CSV / 对账批次 / 明细 CSV 导出、手工触发对账、订单查单 / 关单写面、对账明细第二轮 UI**。
> **2026-12-27 口径注（X13）**：本文为历史设计记录；文中「子包声明同形本地接口 / `checkout` 只声明同形本地接口 / 本地接口与 `api.Payments` 方法集保持同形」等做法**已废止**——端口签名引用提供方 `api` DTO，或用 `type X = 提供方api.X` 别名，不得另声明同形类型。现行判定见 `admin-rulings-2026-12-24.md` §1 X13。

---

## 0. 现状摘要（先对齐，避免重复造轮子）

**后端已落地（`backend/capability/payment/`）**

| 子包 / 文件 | 现有职责 | 与本次相关的缺口 |
| --- | --- | --- |
| `api/contract.go` | `Pay`（`CreateOrder` / `HandleNotify` / `Reconcile` / `ExportCSV`）、`AdminRead`（3 个分页读）、`Maintenance`、DTO、常量 `MaxExportRows=10000` / `DefaultPageSize=30` / `MaxPageSize=100` | 无 admin 写接口；无 admin 导出接口；`Gateway` 无查单 |
| `api/deps.go` | `Payments`（`Create`/`Find`/`Advance`/`PaidOn`/`Expired`/通知 inbox/3 个 List）、`Gateway`（`Open`/`Parse`/`Settlements`）、`Patrol`（`ActivePayments`/`RecordReconciliation`）、`Creditor`、`CommissionSink`、`Deps`（无 `Audit`） | 缺 `FindByID`、无事务内 `Then` 回调、无导出查询（无分页、带上限）、`Gateway.Query`、`Deps.Audit` |
| `checkout/` | 订单生命周期、回调证据门、唯一入账（`credit`）、关单（`close` / `CloseExpiredOrders`）、对账 `Reconcile(day)`、通知重试、`RenderCSV(report)` + `csvField` 净化 | 无 admin 变体（带 actor/审计）；CSV 渲染在写侧，admin 导出若另写会出第二份净化 |
| `records/` | 管理员读：`ListOrders` / `ListReconciliations` / `ListReconciliationItems`（校验 + 归一 + 转发，零 SQL） | 无导出渲染；无无分页导出查询 |
| `store/` | `store.go` / `queries.go` / `notifications.go`，持有 `WrapSQL` 与事务边界 | 缺 `FindByID`、`AdvanceThen`、`RecordReconciliationThen`、3 个导出查询 |
| `surface/http/handler.go` | `POST /payment/notify`；`GET /payment/admin/orders`、`/reconciliations`、`/reconciliations/{run_id}/items`、`/reconciliations/export?day=`；`requireAdmin` 解析 live actor（当前读路由丢弃 actor）、`writeClassified` | 无写路由；无 3 条扩展导出路由 |
| `module.go` / `facade.go` | `Module` 实现 `Pay`/`Maintenance`/`AdminRead`；`ExportCSV(day)` = `checkout.Reconcile` + `checkout.RenderCSV` | 未实现 admin 写；`New` 未接 `Audit` |
| 迁移 `00048_payment.sql` / `00049_payment.sql` | `payment_orders`（PK `id`）、`payment_reconciliation_runs`（`day` 唯一）、`payment_reconciliation_items`（`run_id`,`kind` 索引） | **本次无需新迁移**（所有字段已存在；`id` 主键可查、导出走既有列）。**2026-12-26 列口径修订**：施工当轮时点事实；后续可按 §11.3 在 owner 域前缀迁移补结构化列 / 索引并做双目标与 DTO / 生成物同步。 |

**前端已落地**

- `web/src/capabilities/payment/`：`contracts.ts`（wire DTO + `PaymentErrorCode`）、`ports.ts`（`PaymentReconciliationPort.exportCsv(day)` 与 `PaymentAdminReadPort` 3 个读，两轴分离）、`adapter.ts`（`createPaymentAdapter`，`credentials:'include'`、`AbortSignal` 透传、白名单 `classify`）。
- `web/src/app/adapters/payment-admin-ports.ts`：把 `exportCsv→exportPaymentReconciliationCsv`、`listOrders→listPayments`、`listReconciliations→listPaymentReconciliations` 映射成 `AdminPorts`；失败归一为 `null`；`payment-runtime.ts` 为 `createPaymentAdapter` 单例。
- `web/src/features/admin/`：`model/types.ts` 已有 `AdminActionIntent = 'exportPaymentReconciliation'`、`ConfigAction.intent`、`ConfigRowValue`；`model/action.ts` 纯函数（`validateExportDay` / `previousBusinessDay` / `exportReconciliationFilename` / `actionDisabled`）；`hooks/use-admin-action.ts`（单份 intent→策略表 + `AbortController` + 经 `useDevice().download` 下载）；`ui/config-list.tsx`（声明驱动列 + 顶层动作）；`ui/export-reconciliation-dialog.tsx`；`model/configs/registry.ts` 中 `payments`（只有导出动作）与 `payment-reconciliations`（无动作、无详情）；`hooks/use-admin-data.ts` 只在 `config/ports/query` 变化时取数，**无 reload**；`messages/zh-CN.ts` + `en-US.ts`。

---

## 1. 老项目 pr3 功能逐项语义对照（只读，不迁代码）

| # | 功能 | pr3 真实行为语义（参数 / 边界 / 错误） | pr3 位置 | 处置 | 理由 |
| --- | --- | --- | --- | --- | --- |
| 1 | 手工触发对账 | `POST /admin/payments/reconciliations`，body `{providerId, billDate}`（`YYYY-MM-DD`）；`billDate` 限"昨天及更早、最近三个月"；先 `BeginPaymentReconciliation`（unique 锁：同日 running 时返回已有 run、`started=false`，前端提示"正在执行"）；`startedBy=actor.ID`；成功写审计 `payment_reconciliation.run`（target `payment_provider`，metadata `{billDate, runId}`），审计失败 `FailPaymentReconciliation` 并报错；失败返回 502 并记 `failed` + `error` | `backend/internal/handler/payment.go` `registerAdminPaymentReconciliationRoutes`；`backend/internal/payment/app_reconciliation.go` `RunPaymentReconciliation` / `runPaymentReconciliation`；`backend/internal/payment/reconciliation.go` `ParseBillDate` | **采纳（裁剪）** | 采纳"管理员触发 + actor 审计 + 同日不重复并行"。裁剪：新架构单 provider（`Deps.Provider` 注入）、无 bill 时区/三个月窗口规则、无 running/failed 状态（`RecordReconciliation` 一次事务 upsert 当日批次）；相同日重跑 = 覆盖该日批次（与现有 `RecordReconciliation` 语义一致）。前端日期对话框复用 `previousBusinessDay` |
| 2 | 订单查单（admin） | `POST /admin/payments/orders/:id/query`；admin 鉴权；订单已 `credited/closed` 直接返回原单（不查渠道）；否则 `QueryAndApply`：渠道 `QueryOrder` → `ErrOrderNotFound` 记为 NOT_FOUND **不是错误**、保持 pending；网络/上游错误 502；证据 `merchantOrderNo` 不一致 → `ErrEvidenceMismatch`；`Paid` → `ApplyResult`（金额/币种必须与订单快照一致，重复 paid 幂等重放 hooks）；`Closed` → 关单；`pending` → 原样返回。**不写审计** | `backend/internal/handler/payment.go` L370；`backend/internal/payment/app_orders.go` `AdminQueryPaymentOrder`；`backend/internal/payment/app_result.go`；`backend/internal/payment/service.go` `QueryAndApply` / `ApplyResult` | **采纳（需扩 `Gateway`）** | 核心规则完全复用现有 `checkout.credit` / `checkout.close`（证据校验、`payment:<orderID>` 幂等入账、commission）；新增点：`Gateway.Query` 端口、`FindByID`、admin 变体带 actor + 审计。终态直接返回（幂等 no-op） |
| 3 | 订单关单（admin） | `POST /admin/payments/orders/:id/close`；已 `credited/closed` 直接返回；否则 `CloseOrder`：**先查单** → 若 `Paid` 立即入账、若 `Closed` 完成、否则调渠道 `CloseOrder` 再确认；渠道关单失败时**再查一次**（防止中间已支付）；"查单不存在 + 关单不存在"才本地关闭；其余模糊失败 502 保持原状。**不写审计**。前端二次确认："系统会先向支付渠道查单；若渠道已支付则立即入账，否则执行关单" | `backend/internal/handler/payment.go` L383；`backend/internal/payment/app_orders.go` `AdminClosePaymentOrder`；`backend/internal/payment/service.go` `CloseOrder` / `closeQueryStage` / `closeRecheckStage`；`web/src/pages/admin/payments/payments-page.tsx` `closeOrder` | **采纳（裁剪上游关单调用）** | 保留安全不变量"**关单前必先查单，有支付证据就入账，查单失败/不可用拒绝关单（fail-closed）**"。裁剪：不新增 `Gateway.CloseOrder` 上游调用（渠道侧订单按既有超时自然过期；记债务 D-2），查单明确"未支付/不存在"即本地关闭并释放库存（与现有 `CloseExpiredOrders` 语义一致）；二次确认保留 |
| 4 | 订单 CSV 导出 | `GET /admin/payments/orders/export.csv`；query `status/keyword/providerId/timeField/from/to`（无分页）；`ExportLimit=10000`，store 查 `limit+1` 探测超限 → 400"单次最多导出 10000 行"；UTF-8 BOM + CRLF；列 22 列（含用户姓名/邮箱、商品名、渠道名、元金额、汇率、渠道状态、关闭时间等）；`CSVText` 公式注入净化 + `CSVIdentifier` 数字识别保持文本；`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`Content-Disposition` 带时间戳；导出失败（含超限）返回 JSON 错误而非 CSV | `backend/internal/handler/payment_export.go`；`backend/internal/payment/export.go` `OrderCSVRows`/`EncodeCSV`/`CSVText`/`CheckExportSize`；`backend/internal/payment/app_export.go` `AdminPaymentOrdersCSV`；`web/src/services/api/payments.ts` `exportAdminPaymentOrders`；`web/test/payment-export.test.ts` | **采纳（裁剪列集）** | 采纳：无分页、10000 上限（复用 `api.MaxExportRows`）、净化 + 编码、错误不进 CSV、`no-store`/`nosniff`、前端 Blob 错误解析（适配器已按 code 分类）。裁剪：新架构 `PaymentOrder` 无用户身份/商品名/汇率/渠道状态/关闭时间，**只导出自身 DTO 字段**；不做后端中文标签映射（见 §11 决策 5） |
| 5 | 对账批次 CSV 导出 | `GET /admin/payments/reconciliations/export.csv`；query `providerId/status/from/to`；同上限/编码/净化；13 列（含 running/completed/failed、一致/补发/异常计数、失败原因、发起人、开始/完成时间） | 同上 `ReconciliationCSVRows` / `AdminPaymentReconciliationsCSV` | **采纳（裁剪列集）** | 同上；新模型只有 `ID/Day/Status/Checked/Mismatched/CreatedAt` |
| 6 | 对账明细 CSV 导出 | `GET /admin/payments/reconciliations/:id/items/export.csv?result=`；`result` 白名单校验；`ErrReconciliationRunning` → 409"正在执行"；`run.Status != completed` → 409"本次对账未完成"；上限/编码/净化同上 | 同上 `ReconciliationItemCSVRows` / `AdminPaymentReconciliationItemsCSV` / `ValidateResult` | **采纳（裁剪状态门）** | 新模型无 running/failed 持久态（`RecordReconciliation` 直接写 `done`），保留"run 不存在 → 404；run 状态非 done → 409"的防御分支；`result` 精确 kind 透传（不新增第二份词表，见 D-4） |
| 7 | 写入/导出的二次确认 | 关单 `modal.confirm`（标题/正文/确定文案如 §3 所述）；手工对账无确认框（点"执行对账"即执行）；导出按钮无确认（点击即下载） | `payments-page.tsx` L395-413 / L843-846 / L890-893 | **采纳（收紧）** | 新前端统一走声明驱动 `confirm`：**关单必须二次确认；手工对账在日期对话框内确认（对话框即确认）；三条导出均在确认对话框内确认**（统一"写/大量导出先确认"，不造第二套分支） |
| 8 | 写后刷新 / 行内动作可见性 | 查单/关单成功后 `loadOrders()` 重拉列表；行内动作按状态裁剪：`查单` 仅非 `credited/closed`，`关闭` 仅 `created/pending/create_failed/closing`；执行中按钮统一 `disabled` | `payments-page.tsx` `queryOrder` / `closeOrder` / `orderColumns` L648-660 | **采纳（状态集按新模型）** | 新状态集：`pending | paid | closed | failed`。`queryPaymentOrder`：`when.status notIn ["paid","closed"]`；`closePaymentOrder`：`when.status in ["pending"]`（`failed` 已是终态）。成功后显式 `reload()`（非轮询） |
| 9 | 对账明细二级视图 | 抽屉 `AdminDrawer`：标题 `${provider}·${billDate} 对账明细`；顶部失败原因 Callout；结果筛选（全部/仅异常/各结果枚举，切换即重查 + Abort 前一次）；刷新按钮；当前筛选下导出明细 CSV（running / 未完成 / 空 → 禁用）；分页 50；每行含对账记录/账单日/渠道/订单/商户号/交易号/金额/来源/币种/结果/已解决/说明/时间 | `payments-page.tsx` L436-456 / L1196-1245 | **采纳（裁剪为抽屉面板 + 声明 detail）** | 列按新 `ReconciliationItem` DTO（`item/order/kind/detail/time`）；保留筛选 + 分页 + 导出；不建嵌套路由（见 §11 决策 4） |
| 10 | 支付设置 / 商品 / 渠道配置写面 | `PUT /admin/payments/settings`、`POST/PUT /admin/payments/products`、`PUT /admin/payments/providers/:id/config`（各自带审计 `payment_settings.update` / `topup_product.*` / `payment_provider.config.update`） | `handler/payment.go` L217-350；`app_products.go` / `app_providers.go` / `app_settings.go` | **不迁（本设计）** | 属于商品目录/渠道配置/系统设置写面，不在本次四项债务范围；新架构商品只读 `topup_products` 无管理写端口，另立设计 |
| 11 | 用户侧查单/关单收银台刷新 | `POST /payments/orders/:id/query|close`（带 30/min、10/min 限流）与 `POST /payments/orders/:id/checkout/refresh`（重建收银台） | `handler/payment.go` L107-160；`app_orders.go` `QueryPaymentOrder` / `ClosePaymentOrder` / `RefreshPaymentCheckout` | **不迁（本设计）** | 属用户收银台写面，不是管理员写面；新项目当前无用户侧收银台路由（且限流基础设施不在能力包），如需另立债务 |
| 12 | 对账自动补发（recovered） | 对账中发现"已支付未入账"自动补发积分并计 `recovered` | `reconciliation.go` `CompareReconciliation` / `QueryAndConfirm` | **不迁** | 新架构对账是只读比对分类（`Classify` 出 `missing_credit` 等 mismatch），补发靠幂等的 `credit`/查单路径人工触发；能力包不新增自动补发规则（属业务策略，不在本设计扩权） |

---

## 2. 能力包内部分包设计

### 2.1 结论：不加新不变量子包，两条既有轴各扩各的

| 新能力 | 归属 | 为什么不是别的落点 |
| --- | --- | --- |
| 手工触发对账 / 订单查单 / 订单关单 | **`checkout`（写侧不变量子包）扩 admin 变体方法** | 这三件事的规则体（证据校验、只入账一次、状态机 `pending→paid/closed`、库存释放、对账分类与持久化）**已经全部在 `checkout`**。新开 `adminwrite` 子包要么复制规则（违反"归属唯一 / 第二份实现"），要么反向 import `checkout`（新增同域边与第二个构造函数，且 `adminwrite` 不再等于一条不变量）。带 actor + 审计的 admin 变体在 `billing/module.go` 已有先例（`Reserve` vs `AdminReserve`、`auditThen`）。**不新建子包。** |
| 订单 / 批次 / 明细 CSV 导出 + 现有按日对账 CSV 渲染 | **`records`（管理员读不变量子包）扩导出；把 `checkout.RenderCSV` + `csvField` 迁入 `records/internal`** | 导出 = "同一 admin 查询的不过页形态 + 行数上限 + 统一 CSV 编码/净化"，与 `records` 的查询归一/校验共用同一 `api.*Query` 与同一批 store 读端口，属同一条"管理员读"能力轴。放到独立 `export` 子包会因 G1 被当作不变量子包（须有自己的 `New`/门面），却只转发 `records` 的查询归一 → 第二层搬运层；且需新增 sibling 边。**统一用单一 CSV 编码/净化实现**（留在 `records/internal/csv.go`），`checkout` 不再碰 CSV，`module.ExportCSV(day)` 由域根组合 `checkout.Reconcile` → `records.RenderReportCSV`（域根 `module.go` 已是唯一同时认识两个子包的地方）。 |
| 对账明细读 | **复用 `records.ListReconciliationItems`（已在）与 `surface/http` 既有路由 `GET /payment/admin/reconciliations/{run_id}/items`** | 零后端改动；只补前端端口与 UI。 |
| 审计 | **扩 `api.Deps.Audit auditmodel.Sink`（`foundation/audit`）→ 注入 `checkout.Deps`** | 与 `billing` 完全同形（`billing/api/deps.go` 已 import `foundation/audit`）；`capability/audit.Module` 直接满足 `foundation/audit.Sink`，**assembly 零适配器**。 |

### 2.2 子包职责与新/改文件清单（后端）

**`checkout/`（写侧，规则与 admin 变体）**

| 文件 | 改动 | 职责 / 不变量 |
| --- | --- | --- |
| `checkout/checkout.go` | **删** `RenderCSV` / `csvField` 及 `encoding/csv`/`unicode` import；`payments` 本地端口加 `FindByID`、`AdvanceThen`；`patrol` 本地端口加 `RecordReconciliationThen`；`gateway` 本地端口加 `Query`；`Deps` 加 `Audit auditmodel.Sink`；`New` 校验 `Audit != nil` | 门面文件：只装配 deps + 转发（S4 无分支业务；`New` 校验仍是 deps 校验，与现有写法一致） |
| `checkout/checkout.go`（追加 3 个方法） | `AdminRunReconciliation(ctx, actorUserID, day) (api.ReconcileReport, error)`；`AdminQueryOrder(ctx, actorUserID, orderID) (api.PaymentOrder, error)`；`AdminCloseOrder(ctx, actorUserID, orderID) (api.PaymentOrder, error)` | 每个方法：`adminActor` 校验非空 → 调 `internal` 规则 → 把"写后事实"交给 `recordAudit`。**不复制** `Reconcile`/`credit`/`close` 规则，只组合它们；内部拆出 `reconcileWithAudit` / `creditThen` / `closeThen` 等未导出小函数 |
| `checkout/internal/actor.go`（新） | `ValidateActor(actorUserID string) (string, error)`（trim 后为空 → `ErrInvalidRequest`）；`AuditEntry(actor, action, targetType, targetID, summary string, md map[string]string, now time.Time, newID func() (string,error))` | 纯函数；审计 entry 形状与 billing 对齐（`ActorUserID/Action/TargetType/TargetID/Summary/RequestID/TraceID/Metadata/CreatedAt`） |
| `checkout/internal/*` 既有逻辑 | 仅做"可组合"小重构：把 `Reconcile` 的校验+比对与 `RecordReconciliationThen` 拆开；`credit`/`close` 接受可选 `then func(tx.Tx) error` 透传到 `AdvanceThen` | 规则仍只有一份 |

`checkout.T` 导出方法变为：`CreateOrder`、`HandleNotify`、`Reconcile`、`RetryPaymentNotifications`、`CloseExpiredOrders`、`AdminRunReconciliation`、`AdminQueryOrder`、`AdminCloseOrder`（8 个；删除 `RenderCSV`）。G1 方法是**观测阈值**（超线只报告不判红），评审解释："checkout 守一条不变量：充值订单状态机与一次性入账；6 个信任入口 + 3 个带 actor 审计的 admin 入口是同一规则的两类调用方，不是第二条轴"。

**`records/`（管理员读 + 导出）**

| 文件 | 改动 | 职责 |
| --- | --- | --- |
| `records/records.go` | `queries` 本地端口加 3 个导出读；新增 `ExportOrdersCSV` / `ExportReconciliationsCSV` / `ExportReconciliationItemsCSV` / `RenderReportCSV`（纯渲染，不 IO） | 门面：归一 → 调 `queries.Export*(..., api.MaxExportRows+1)` → `len > api.MaxExportRows` 返回 `ErrLimitExceeded` → `internal` 渲染；store 错误经 `internal.StoreError` |
| `records/internal/validate.go` | 加 `NormalizeOrderExport` / `NormalizeReconciliationExport` / `NormalizeItemExport`（复用现有筛选校验；**忽略** `Page`/`PageSize`，不要求分页参数；`RunID` 必填；`Result` 精确透传） | 校验规则仍单份（复用 `NormalizeOrderQuery` 的字段校验函数，不复制） |
| `records/internal/csv.go`（新） | `csvField`（原样迁移自 `checkout`）、`WriteCSV(headers []string, rows [][]string) []byte`（UTF-8 BOM + CRLF + 全字段净化）、`OrderCSVHeaders/OrderCSVRow`、`ReconciliationCSVHeaders/Row`、`ItemCSVHeaders/Row`、`ReportCSV(report)` | 唯一 CSV 编码/净化实现；纯函数、无业务分支、无中文标签表（原始枚举值直出） |

**`store/`（持久适配 6 个新方法，同守固定模板）**

| 文件 | 改动 |
| --- | --- |
| `store/store.go` | 新增：`FindByID(ctx, orderID)`（`SELECT ... FROM payment_orders WHERE id = ?`，缺失返回零值，与 `Find` 同约）；`AdvanceThen(ctx, order, expectedStatus, then func(tx.Tx) error)`（把 `Advance` 的 `Atomic` 体抽成私有 `advanceTx`，`Advance` = `advanceTx(..., nil)`，`AdvanceThen` = `Atomic` 内先更新再 `then(tx)`，`then` 失败整体回滚，`Then` 中仍用同一 `sqlTx` 写审计）；`RecordReconciliationThen(ctx, report, then func(tx.Tx) error)`（把 `RecordReconciliation` 的 `Atomic` 体抽成 `recordReconciliationTx`） |
| `store/queries.go` | 3 个导出查询：`ExportOrders(ctx, query, limit)` / `ExportReconciliations(ctx, query, limit)` / `ExportReconciliationItems(ctx, query, limit)`，与现有 `List*` **共用同一 SQL 条件构造**（`store/internal/query`），只是无 `OFFSET`、`LIMIT = limit`；排序与列表一致（订单 `created_at DESC, id DESC`；批次 `day DESC, id DESC`；明细沿用现有顺序） |
| 测试 `store/sqlite_test.go` | 补 `FindByID`、`AdvanceThen`/`RecordReconciliationThen` 回滚与提交、导出查询上限/筛选/排序 |

**`surface/http/`**

- `handler.go` 的 `Deps` 加 `AdminWrite api.AdminWrite`（`New` 拒 nil）；`Handler` 持 `adminWrite`。
- 路由（见 §3.2）：`POST /payment/admin/reconciliations`、`POST /payment/admin/orders/{id}/query`、`POST /payment/admin/orders/{id}/close`、`GET /payment/admin/orders/export.csv`、`GET /payment/admin/reconciliations/export.csv`、`GET /payment/admin/reconciliations/{run_id}/items/export.csv`。写路由统一 `requireAdmin` 取 actor → 传给 `AdminWrite`；不经过 legacy/未声明的方式。
- `handler.go` 文件头 canonical routes 注释同步补齐；`writeClassified` 增 `ErrGatewayUnavailable → 502`（见 §3.1）。

**`module.go` / `api/`**：`Module` 实现 `api.AdminWrite`（编译期断言 `_ api.AdminWrite = (*Module)(nil)`）；`New` 把 `deps.Audit` 传 `checkout.Deps`；`Module.ExportCSV(day)` 改为 `checkout.Reconcile` → `records.RenderReportCSV`；`api/contract.go` 加 `AdminWrite`、`Gateway.Query` 注释、`api/deps.go` 加方法 + `Audit`；`api/errors.go` 加 `ErrGatewayUnavailable`；`api/contracttest/contracttest.go` 的 `Memory` 补齐新端口方法 + 假 `Audit` sink + 新合同用例（见 §9）。

**不建的东西（显式拒绝）**

- **不建** `payment/adminwrite/`、`payment/export/`、`payment/internal/csv`、`payment/csv/` 等新子包：前者复制规则，后者不是不变量（且 G1 会把域根任意新目录当不变量子包）。
- **不建** 第二份 CSV 净化（`checkout` 的 `csvField` 删除，唯一实现在 `records/internal/csv.go`）。
- **不建** 第二份查单/关单状态机：admin 变体只调用既有 `credit`/`close`/`Reconcile` 组合。
- **不建** 新迁移：schema 已足。**2026-12-26 列口径修订**：施工当轮时点事实；后续可按 §11.3 在 owner 域前缀迁移补结构化列 / 索引并做双目标与 DTO / 生成物同步。
- **不建** 通用 `foundation/csv`：当前唯一消费者是 payment，按 AGENTS §3.1 通用层准入"拒绝预留式抽象"。

### 2.3 门面边 / 端口边与 DAG

- **门面文件零兄弟 import**：`checkout.go`、`records.go`、`module.go`（域根组装允许 import 子包）维持现状；新增 `records/internal/csv.go` 只 import 标准库 + `api`（如需）。
- **门面边**：`records` 导出渲染不需要 fake（纯函数），`records.T` 内部直接调 `internal`（既有模式，S2 编译器隔离）；`module.go` 调两个子包门面（既有）。
- **端口边**：所有 IO 仍走 `Deps` 的窄接口；新增 `Audit`（IO 生命周期）作为端口边由 assembly 注入；`Gateway.Query` 属既有 `Gateway` 端口轴的扩展（同一能力轴：provider ABI）。
- **DAG 白名单**：**不新增任何 sibling 边**，`backend/scripts/arch/dag.txt` 不变；`checkout/internal` 与 `records/internal` 互不 import。
- **`T` 字段**：不持有兄弟实例；`checkout.T` 新增只读 `audit auditmodel.Sink` 字段在 `New` 内冻结；`records.T` 不新增状态。

### 2.4 后端数据流（写面）

```text
POST /payment/admin/reconciliations {day}
  surface.http: requireAdmin → actor
  → api.AdminWrite.RunReconciliation(ctx, actor, day)
  → Module → checkout.AdminRunReconciliation
      internal.ValidateActor(actor) → internal.ValidateDay(day)
      gateway.Settlements(day) → Classify(...)  [现有规则，MaxExportRows 上限复用]
      patrol.RecordReconciliationThen(ctx, report, then = audit.AppendTx(entry{Actor, Action: payment.admin_reconciliation_run, TargetType: payment_reconciliation_run, TargetID: runID, Metadata{day,checked,mismatched}}))
      同一 store 事务：批次头 + 明细 + 审计 一起提交 / 一起回滚
  → 200 api.ReconcileReport

POST /payment/admin/orders/{id}/query
  requireAdmin → actor → checkout.AdminQueryOrder
      ValidateActor → payments.FindByID(id)（缺失 → ErrNotFound）
      状态 paid/closed → 原单返回（no-op，不记审计，不查渠道）
      否则 gateway.Query(order)（不可用/上游错误 → ErrGatewayUnavailable，fail-closed）
      paid 证据 → 现有 credit 规则（证据校验 → Creditor.CreditTopup(payment:<id>) → AdvanceThen(paid, then=audit AppendTx{presence?}) → commission）
      closed/failed 证据 → 现有 close 规则（AdvanceThen(closed, then=audit AppendTx)）
      pending / 渠道无此单 → 原单返回（no-op，不记审计）
  → 200 api.PaymentOrder

POST /payment/admin/orders/{id}/close
  requireAdmin → actor → checkout.AdminCloseOrder
      ValidateActor → FindByID（缺失 ErrNotFound）
      已 paid/closed/failed → 原单返回（幂等 no-op，不记审计）
      pending:
        ① gateway.Query(order)
           - 不可用/上游错误 → ErrGatewayUnavailable（拒绝关单，不本地关）
           - paid 证据 → 现有 credit（同上；审计写在 AdvanceThen 同事务）
           - closed/failed 证据 → 本地 close（AdvanceThen closed + audit 同事务）
        ② 明确未支付 / 渠道无此单 → 本地 close（AdvanceThen closed + audit 同事务，释放库存）
  → 200 api.PaymentOrder
```

> **审计事务边界说明**：对账与"关单落入 closed"阶段是 payment 单库写，审计用 `AppendTx` 与写**同事务**（对齐 `billing` 的 `admMarkRunning` / `adminGrant`）。查单/关单若最终走"入账 paid"，写跨越 `billing` 账本事务（`Creditor.CreditTopup` 独立 tx）+ payment `Advance`，无法单事务串起审计；该分支在 `AdvanceThen` 内写 `payment.admin_order_query` / `payment.admin_order_close` 审计（与 paid 状态同事务），账本入账本身已有 billing 侧账本条目 `payment:<orderID>` 可追溯。复核不通过时整体重试安全（creditor 幂等、Advance 条件更新、commission 幂等）。

---

## 3. api 合同（后端）

### 3.1 新增 / 修改接口与 DTO

**`api/contract.go`**

```go
// AdminWrite is the administrator write axis of capability/payment: manually
// run a reconciliation of one day, query the provider for one order, and close
// one unpaid order. Every method requires a non-empty live administrator actor
// resolved by the surface and records a governance audit entry for every state
// change; a no-op replay writes nothing.
type AdminWrite interface {
    // RunReconciliation compares one day of provider settlements against the
    // stored orders and replaces the day's stored run (idempotent by day).
    // Same rules and MaxExportRows bound as Pay.Reconcile; the actor is audited
    // in the same transaction as the run.
    RunReconciliation(ctx context.Context, actorUserID, day string) (ReconcileReport, error)
    // QueryOrder asks the provider for the current state of one order and
    // applies the same evidence/credit/close rules as the callback. A terminal
    // order is returned unchanged. A provider without a wired Query (or a
    // transport failure) fails closed with ErrGatewayUnavailable.
    QueryOrder(ctx context.Context, actorUserID, orderID string) (PaymentOrder, error)
    // CloseOrder queries the provider first: paid evidence credits the order,
    // closed evidence closes it; explicit "not paid / unknown to provider"
    // closes it locally and releases stock; an unavailable provider refuses
    // the close (fail-closed). A terminal order is returned unchanged.
    CloseOrder(ctx context.Context, actorUserID, orderID string) (PaymentOrder, error)
}

// ExportOrdersCSV renders the administrator orders matching query (page fields
// ignored) as CSV. More than MaxExportRows matching rows is ErrLimitExceeded.
ExportOrdersCSV(ctx context.Context, query OrderQuery) ([]byte, error)
ExportReconciliationsCSV(ctx context.Context, query ReconciliationQuery) ([]byte, error)
ExportReconciliationItemsCSV(ctx context.Context, query ReconciliationItemQuery) ([]byte, error)
```

> 归属建议：三条 `Export*CSV` 放在**新的 `AdminExport` 接口**（与 `AdminRead` 并列，或作为 `AdminRead` 的 3 个方法）。**推荐新接口 `AdminExport`**：读是分页控制面、导出是"无分页 + 上限 + CSV 渲染"另一失败语义（`ErrLimitExceeded` / 字节流），分开后 `surface` 的只读与导出依赖清晰；`Module` 同时实现三者，无新增适配器。`Pay.ExportCSV(day)` 保持不动（现有按日导出流程）。

**`api/contract.go` 常量**：复用 `MaxExportRows = 10000`；**不新增**导出常量（如确需命名别名，仅在注释说明 `MaxExportRows` 同时服务对账与三条导出，不造第二常量）。不改 `DefaultPageSize` / `MaxPageSize`。

**`api/deps.go` 端口扩展**（均遵循"契约只由 assembly/module.go/api 引用"，子包声明同形本地接口）：

```go
// Payments 追加
FindByID(ctx context.Context, orderID string) (PaymentOrder, error)
// AdvanceThen is Advance plus a callback run inside the same transaction after
// the conditional update and stock release; a non-nil error rolls both back.
AdvanceThen(ctx context.Context, order PaymentOrder, expectedStatus string, then func(tx.Tx) error) (PaymentOrder, error)
ExportOrders(ctx context.Context, query OrderQuery, limit int) ([]PaymentOrder, error)
ExportReconciliations(ctx context.Context, query ReconciliationQuery, limit int) ([]ReconciliationRun, error)
ExportReconciliationItems(ctx context.Context, query ReconciliationItemQuery, limit int) ([]ReconciliationItem, error)

// Patrol 追加
// RecordReconciliationThen runs then inside the same transaction as the run
// header and item rows; a non-nil error rolls the whole run back.
RecordReconciliationThen(ctx context.Context, report ReconcileReport, then func(tx.Tx) error) error

// Gateway 追加
// Query asks the provider for one checkout order's current state, normalized
// onto PaymentOrder provider fields (Status paid/closed/failed/pending, TradeNo,
// PaidCents, Currency). "Provider has no such order" is a zero PaymentOrder and
// nil error. A transport/upstream failure returns an error the caller maps to
// ErrGatewayUnavailable; the implementation must never invent "paid".
Query(ctx context.Context, order PaymentOrder) (PaymentOrder, error)

// Deps 追加
// Audit receives one governance entry for every administrator write that
// changes state (same sink shape billing uses; capability/audit.Module
// satisfies it directly). Required, never nil.
Audit auditmodel.Sink // import "bashart/backend/foundation/audit"
```

**`api/errors.go`**：加 `ErrGatewayUnavailable = errors.New("payment: provider unavailable")`。`surface/http` 的 `writeClassified` 加分支：`ErrGatewayUnavailable → 502 Bad Gateway`（code `payment.provider_unavailable`，与 `writeError(w, status, errclass.Code(err), ...)` 一致；`errclass.Code` 对无分类 error 的兜底需按现有 `errclass` 用法包一层，实施时以 `errclass.ClassOf` 行为为准单测固定）。

**错误分类总表**（wire 与前端 `contracts.ts` 同步）：

| 场景 | sentinel | HTTP | wire code | 前端 `PaymentErrorCode` |
| --- | --- | --- | --- | --- |
| 缺/非法 day、缺 actor、非法 order id | `ErrInvalidRequest` | 400 | `payment.invalid_request` | `invalid` |
| 未知 order / 未知 run | `ErrNotFound` | 404 | `payment.not_found` | `not_found` |
| run 非 done（防御分支） / 状态非法 | `ErrIllegalTransition` | 409 | `payment.illegal_transition` | `conflict` |
| 导出行数 > 10000、对账 settlements > 10000 | `ErrLimitExceeded` | 429 | `payment.limit_exceeded` | `too_many_requests` |
| 网关未接入 / 查单上游失败 / 关单查单失败 | `ErrGatewayUnavailable` | 502 | `payment.provider_unavailable` | `unavailable`（新增 code 映射到既有 kind） |
| store 故障 | `ErrStoreUnavailable` | 503 | `payment.unavailable` | `unavailable` |
| 非 admin / actor 空 | `requireAdmin` 直接写 | 403 | `payment.forbidden` | `forbidden` |

**幂等与 actor 要求**

- **actor 唯一来源**：`surface.http` 的 `AdminActor(req)`（live session）→ `requireAdmin` 返回并 trim；`AdminWrite` 三方法在 `checkout` 侧再次 `internal.ValidateActor`（空 → `ErrInvalidRequest`）。**任何 body / header 字段不得命名 actor**。
- **幂等键来源**：**不引入客户端幂等键**。理由：三动作天然幂等——对账按 `day` upsert（同日重跑覆盖，不产生两条批次）；查单对终态 no-op、对 pending 的证据应用由 `payment:<orderID>` 账本引用键 + `Advance(expectedStatus)` 条件更新保证只入账一次；关单对终态 no-op、对 pending 的 `Advance(expectedStatus=pending)` 条件更新保证并发下最多一次状态变更。前端用"二次确认 + 请求中禁用按钮 + Abort"防重复点击，不需要服务端 op-key 表。
- **审计条目**（`action` 命名沿用 `billing.*` 风格）：

| 动作 | action | target_type | target_id | metadata | 事务 |
| --- | --- | --- | --- | --- | --- |
| 手工对账 | `payment.admin_reconciliation_run` | `payment_reconciliation_run` | `report.RunID` | `day, checked, mismatched, provider` | 与批次写同事务 `AppendTx` |
| 查单（仅当状态改变） | `payment.admin_order_query` | `payment_order` | `order.ID` | `from_status, to_status, provider, trade_no`（有则） | 与 `AdvanceThen` 同事务 |
| 关单（仅当状态改变） | `payment.admin_order_close` | `payment_order` | `order.ID` | `from_status, to_status, provider` | 与 `AdvanceThen` 同事务 |
| 终态 no-op / 渠道 pending no-op | 不记 | — | — | — | — |

### 3.2 HTTP 路由（`surface/http`）

| method | path | query / body | 成功响应 | 说明 |
| --- | --- | --- | --- | --- |
| `POST` | `/payment/admin/reconciliations` | body JSON `{"day":"YYYY-MM-DD"}`（body 上限 1 KiB；未知字段/非法 JSON → 400 `payment.body`） | `200 application/json` `api.ReconcileReport`（`Day/RunID/Checked/Mismatched/Items`） | `requireAdmin` → `AdminWrite.RunReconciliation(ctx, actor, day)`；非 POST → 405 `Allow: POST` |
| `POST` | `/payment/admin/orders/{id}/query` | 无 body；`{id}` 非空且不含 `/` | `200` `api.PaymentOrder` | `requireAdmin` → `AdminWrite.QueryOrder` |
| `POST` | `/payment/admin/orders/{id}/close` | 无 body | `200` `api.PaymentOrder` | `requireAdmin` → `AdminWrite.CloseOrder` |
| `GET` | `/payment/admin/orders/export.csv` | 同 `GET /payment/admin/orders` 的筛选参数（`status/keyword/provider/time_field/from/to`）；**忽略 `page`/`page_size`** | `200 text/csv; charset=utf-8`（BOM+CRLF） | `requireAdmin`；`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`、`Content-Disposition: attachment; filename="payment-orders.csv"`；超 10000 → 429 JSON |
| `GET` | `/payment/admin/reconciliations/export.csv` | `status/from/to` | 同上 | 文件名 `payment-reconciliations.csv`；**与既有 `/reconciliations/export?day=` 路径不同**（前者带 `.csv`，后者无后缀），`ServeHTTP` 精确匹配两条 |
| `GET` | `/payment/admin/reconciliations/{run_id}/items/export.csv` | `result`（精确 kind，空=全量） | 同上 | 文件名 `payment-reconciliation-items-<run_id>.csv`；run 不存在 404；run 状态非 `done` 409 |
| 既有 | `POST /payment/notify`、5 条既有 GET | 不变 | 不变 | 兼容性零改动 |

`ServeHTTP` 路径分派补充顺序：精确匹配 `/payment/admin/orders/export.csv`、`/payment/admin/reconciliations/export.csv` 先于 `/reconciliations/{run_id}/items`、`/reconciliations/{run_id}/items/export.csv`（当前 `reconciliationItemsPath` 仅匹配 `/items` 后缀，`/items/export.csv` 需新增 `reconciliationItemsExportPath`；`/orders/{id}/query|close` 用 `orderActionPath` 提取 `{id}` + 动作段，空段或含 `/` 不接受 → 404）。

### 3.3 assembly 注入（`backend/assembly/slice1.go`）

- `wirePayment(...)` 增参 `auditModule *audit.Module`（调用点在 `auditModule` 构建之后，当前 `wirePayment` 调用位于 `wireAudit`/`wireBilling` 之后，直接加参即可）；
- `paymentapi.Deps{ ..., Audit: auditModule }`；`payment.New` 内 `checkout.New(checkout.Deps{ ..., Audit: deps.Audit })`；
- `wirePayment` 构造 `paymentsurface.New(paymentsurface.Deps{ Pay: module, Admin: module, AdminWrite: module, AdminActor: authorizeAdmin, UserID: ... })`（`module` 同时满足 `Pay`/`AdminRead`/`AdminWrite`/`AdminExport`；**零跨域适配器**）；
- 编译期断言（`assembly` 或 `module.go` 已有风格）：`var _ paymentapi.AdminWrite = (*payment.Module)(nil)`、`var _ paymentapi.AdminExport = (*payment.Module)(nil)`、`var _ auditmodel.Sink = (*audit.Module)(nil)`（若尚无）。
- `paymentGateway` 适配器：实现新增 `Query`；当前 `deps.Billing.Provider` 没有真实渠道实现 → **fail-closed 返回 `paymentapi.ErrGatewayUnavailable`**（不在 adapter 伪造 paid/pending）；既有 `Open`/`Settlements` 同策略。写入注释与债务 D-1。注意 `paymentGateway` 是 `assembly` 里的 adapter（实现边允许落点），不得放进 `capability/payment`。
- 前端/HTTP 网关/路由挂载不变（仍 `out.Routes.Handle("/payment/", paymentHandler)`）。

---

## 4. 前端接线设计

### 4.1 `web/src/capabilities/payment`（按能力轴扩端口）

**`contracts.ts` 追加（wire 形状与后端逐字一致，PascalCase 响应 / snake_case query）**

```ts
/** 手工对账结果（后端 api.ReconcileReport）。 */
export interface ReconcileReport {
  Day: string
  RunID: string
  Checked: number
  Mismatched: number
  Items: string[] | null
}

/** 导出查询：与列表同筛选，不含分页（适配器会剔除 page/page_size）。 */
export type OrderExportQuery = Omit<OrderQuery, 'page' | 'page_size'>
export type ReconciliationExportQuery = Omit<ReconciliationQuery, 'page' | 'page_size'>
export interface ReconciliationItemExportQuery { result?: string }
```

**`ports.ts` 追加两条轴（不与读轴/按日导出轴混装）**

```ts
/** 管理员写轴：触发对账 / 查单 / 关单（执行逻辑、幂等与审计在后端）。 */
export interface PaymentAdminWritePort {
  runReconciliation(day: string, signal?: AbortSignal): Promise<ReconcileReport>
  queryOrder(orderId: string, signal?: AbortSignal): Promise<PaymentOrder>
  closeOrder(orderId: string, signal?: AbortSignal): Promise<PaymentOrder>
}

/** 管理员导出轴：订单 / 对账批次 / 批次明细 CSV（无分页，超 10000 行后端拒绝）。 */
export interface PaymentAdminExportPort {
  exportOrdersCsv(query?: OrderExportQuery, signal?: AbortSignal): Promise<Blob>
  exportReconciliationsCsv(query?: ReconciliationExportQuery, signal?: AbortSignal): Promise<Blob>
  exportReconciliationItemsCsv(
    runId: string,
    query?: ReconciliationItemExportQuery,
    signal?: AbortSignal,
  ): Promise<Blob>
}
```

- 既有 `PaymentReconciliationPort.exportCsv(day)` 保留不动（按日导出流程既有，见 §11 决策 6）。
- `adapter.ts`：`PaymentAdapter extends PaymentReconciliationPort, PaymentAdminReadPort, PaymentAdminWritePort, PaymentAdminExportPort`；新增：
  - `POST /payment/admin/reconciliations` body `{day}`（`Content-Type: application/json`，`credentials:'include'`，`signal`）；
  - `POST /payment/admin/orders/{encodeURIComponent(id)}/query|close`（无 body）；
  - 三条 `GET .../export.csv` 走同 `buildParams`（导出查询类型本身不含分页字段；`exportOrdersCsv` 复用 `OrderExportQuery` 键名 `time_field` 等）；响应按 `arrayBuffer()` 包 `Blob(['text/csv; charset=utf-8'])`，非 2xx 走既有 `readErrorBody` + `classify`（需在 `classify` 增 `case 'payment.provider_unavailable': kind = 'unavailable'`；`payment.body` 等既有）；
  - 所有方法经 `run()` 归一为 `PaymentError`。
- `index.ts`：再导出新端口类型 + `ReconcileReport` 等类型。
- 能力包仍纯 `.ts`（G30），不 import React/features/app（G29）。

### 4.2 `web/src/app/adapters/payment-admin-ports.ts`（装配层薄映射）

- `PaymentAdminCapability` 扩为 `Pick<PaymentReconciliationPort,'exportCsv'> & Pick<PaymentAdminReadPort,...> & Pick<PaymentAdminWritePort,'runReconciliation'|'queryOrder'|'closeOrder'> & Pick<PaymentAdminExportPort, ...>`。
- 映射到 `AdminPorts` 新方法（域端口自己的类型见 §4.3）：
  - `listPaymentOrders()` 之外保持既有 `listPayments`；
  - `listPaymentReconciliationItems(runId, query?, signal?)` ← `payment.listReconciliationItems`：行投影 `{ item: item.ID, order: item.PaymentOrderID, kind: item.Kind, detail: item.Detail, time: item.CreatedAt }`；失败（`PaymentError`）归一为 `null`；
  - 写动作：`try { await payment.runReconciliation(day, signal); return {ok:true} } catch (e) { return toAdminWriteOutcome(e) }`（`toAdminWriteOutcome` 把 `PaymentError.kind` 直映为 `AdminWriteFailureKind`；**不用 boolean/null 表达失败**，符合 §7.12 与 O-24）；
  - 导出动作：`try { return await payment.exportOrdersCsv(query, signal) } catch { return null }`（与既有 `exportPaymentReconciliationCsv` 同约定：`null` = 不可用/失败，不落假文件）。
- `app/adapters/payment-runtime.ts` 无需改（`createPaymentAdapter` 返回扩后的 adapter）。
- `app/routes/route-modules.ts` 的 `createPaymentAdminPorts(paymentRuntime.appPaymentAdapter, billingPorts)` 无需改调用形状（同一对象已实现新接口）。

### 4.3 `web/src/features/admin`（声明驱动扩展，不造第二份 key→控件映射）

**`model/ports.ts` 追加**

```ts
export type AdminWriteFailureKind =
  | 'invalid' | 'forbidden' | 'unauthenticated' | 'not_found' | 'conflict'
  | 'too_many_requests' | 'unavailable' | 'aborted' | 'network' | 'unknown'

/** 写动作可分类结果（机器可读；成功不带布尔假值）。 */
export type AdminWriteOutcome =
  | { ok: true }
  | { ok: false; kind: AdminWriteFailureKind; message: string }
```

`AdminPorts` 追加（C 组支付段）：

```ts
runPaymentReconciliation(day: string, signal?: AbortSignal): Promise<AdminWriteOutcome>
queryPaymentOrder(orderId: string, signal?: AbortSignal): Promise<AdminWriteOutcome>
closePaymentOrder(orderId: string, signal?: AbortSignal): Promise<AdminWriteOutcome>
exportPaymentOrdersCsv(query?: AdminPaymentExportQuery, signal?: AbortSignal): Promise<Blob | null>
exportPaymentReconciliationsCsv(query?: AdminPaymentExportQuery, signal?: AbortSignal): Promise<Blob | null>
exportPaymentReconciliationItemsCsv(runId: string, result?: string, signal?: AbortSignal): Promise<Blob | null>
listPaymentReconciliationItems(runId: string, result?: string, page?: number, pageSize?: number, signal?: AbortSignal): Promise<AdminListPage<AdminRow> | null>
```

（`AdminPaymentExportQuery` 可先用 `AdminRow` 或简单 `{ status?: string; from?: string; to?: string }`；域端口不引用 `@/capabilities/payment` 类型——G31/G21。）

**`model/types.ts` 声明扩展**

```ts
export type AdminActionIntent =
  | 'exportPaymentReconciliation'
  | 'runPaymentReconciliation'
  | 'exportPaymentOrders'
  | 'exportPaymentReconciliations'
  | 'exportPaymentReconciliationItems'
  | 'queryPaymentOrder'
  | 'closePaymentOrder'

/** 行内动作声明：可见性/确认/目标字段全是数据，不在 UI 写 key 分支。 */
export interface ConfigRowAction {
  key: string
  labelKey: string
  intent: AdminActionIntent
  variant?: ConfigAction['variant']
  /** 声明式行门控：row[column] 命中 in / notIn 才渲染；缺省 = 每行可见。 */
  when?: { column: string; in?: readonly AdminRowValue[]; notIn?: readonly AdminRowValue[] }
  /** 目标 id 所在的行字段名（如 'order' / 'id'）。 */
  target?: string
  /** 二次确认声明（缺省 = 无确认直接执行）。 */
  confirm?: { titleKey: string; bodyKey: string; confirmKey: string }
}

/** 行级二级明细声明（对账批次 → 明细抽屉面板）。 */
export interface ConfigDetail {
  kind: 'reconciliationItems'
  /** 目标 run id 所在的行字段名（如 'id'）。 */
  target: string
  titleKey: string
}

export interface AdminConfig {
  // ...既有字段
  rowActions?: readonly ConfigRowAction[]
  rowActionsLabelKey?: string
  detail?: ConfigDetail
}
```

> **为什么这不是第二份清单**：`ConfigRowAction` 是**声明**（每配置对象的唯一真源，注册表即来源）；可见性判定函数 `rowActionVisible(action, row)`、目标抽取 `rowActionTarget(action, row)` 都在 `model/action.ts`（纯函数、数据驱动，**不出现 `key === 'close'` 或字段名特判**）。`ui/config-list.tsx` 只按声明渲染；intent→对话框/执行/提示的映射只有 `hooks/use-admin-action.ts` 内**一张策略表**（AGENTS §2.1 允许"消费方自己的单份策略表"）。i18n 文案与控件（日期输入 / 确认框）由 dialog 的通用 `promptKind`（`'day' | 'confirm' | 'none'`）决定，不按 `key` 分支。

**`model/action.ts` 追加（纯函数）**

```ts
export type ActionPromptKind = 'day' | 'confirm' | 'none'
export interface AdminIntentSpec {
  prompt: ActionPromptKind
  write: boolean            // 成功后是否刷新列表
  /** 成功提示码，ui 侧单表映射 MessageKey */
  notice: 'exported' | 'reconciled' | 'queried' | 'closed'
  filename?: (nowMs: number, id?: string) => string
}
export function actionIntentSpec(intent: AdminActionIntent): AdminIntentSpec
export function rowActionVisible(action: ConfigRowAction, row: AdminRow): boolean
export function rowActionTarget(action: ConfigRowAction, row: AdminRow): string | null
export function exportOrdersFilename(nowMs: number): string   // payment-orders-YYYYMMDD-HHmmss.csv
export function exportReconciliationsFilename(nowMs: number): string
export function exportReconciliationItemsFilename(nowMs: number, runId: string): string
```

intent 策略表（单源）：

| intent | prompt | 端口 | 成功刷新 | 成功 notice | 失败/不可用 |
| --- | --- | --- | --- | --- | --- |
| `exportPaymentReconciliation`（既有） | day（默认昨天） | `exportPaymentReconciliationCsv(day)` | 否 | `admin.exportReconciliation.notice.done` | `null`→既有 unavailable Notice；抛错→failed Notice（沿用既有 key） |
| `runPaymentReconciliation` | day（默认昨天，文案说明"重跑并覆盖该日已有批次"） | `runPaymentReconciliation(day)` | **是**（`reload()`） | `admin.paymentWrite.notice.reconciled` | `{ok:false,kind}` → 按 `AdminWriteFailureKind` 单表取 key（`forbidden`/`unavailable`/`conflict`/`too_many_requests`/默认 failed） |
| `exportPaymentOrders` | confirm | `exportPaymentOrdersCsv()` | 否 | `admin.paymentExport.orders.notice.done` | `null` → unavailable Notice；抛错 → failed |
| `exportPaymentReconciliations` | confirm | `exportPaymentReconciliationsCsv()` | 否 | `admin.paymentExport.reconciliations.notice.done` | 同上 |
| `exportPaymentReconciliationItems` | confirm | `exportPaymentReconciliationItemsCsv(runId, result)` | 否 | `admin.paymentExport.items.notice.done` | 同上 |
| `queryPaymentOrder` | **none**（直接执行，按钮执行期间禁用；pr3 同步状态无确认） | `queryPaymentOrder(row.order)` | **是** | `admin.paymentWrite.notice.queried` | outcome 分类 |
| `closePaymentOrder` | confirm（标题/正文/确认按钮来自 `ConfigRowAction.confirm`） | `closePaymentOrder(row.order)` | **是** | `admin.paymentWrite.notice.closed` | outcome 分类 |

**`hooks/use-admin-action.ts` 扩展（仍是唯一策略表 + 全部 IO 在此）**

- `dialog` 状态改为判别联合/通用形状：`{ intent; prompt: 'day' | 'confirm'; targetId?: string; day: string; dayError: ExportDayError | null; submitting: boolean; confirm?: { titleKey; bodyKey; confirmKey } }`，另加 `notice`（既有）。
- `triggerAction(action: ConfigAction)`（顶层）与新增 `triggerRowAction(action: ConfigRowAction, row: AdminRow)`：读 `actionIntentSpec(intent)`；`prompt === 'none'` 直接执行；否则开对话框（`day` 默认 `previousBusinessDay(now())`；`confirm` 来自声明）。
- `confirmDialog()` 按当前 `dialog.intent` 查策略表执行：`day` 走既有 `validateExportDay`（对账也复用同一日期校验，不造第二套）；`confirm` 直接执行；每次执行前 `abortRef.current?.abort()`（防重复确认），完成后 `controller.signal.aborted` 检查；写成功且 `spec.write` → 调 `options.onRefresh?.()`；成功/失败落 `notice`（`messageKey` 在 ui 渲染期 `t()`，模块级不 `t()`）。
- 下载仍只经 `useDevice().download`（`createObjectUrl` → `triggerDownload` → `finally revokeObjectUrl`），**不新增任何浏览器 API**（G32）。
- `AdminActionOptions` 增 `onRefresh?: () => void`。

**`hooks/use-admin-data.ts` 扩展（显式刷新，非轮询）**

- 返回结构改为 `AdminConfigData & { reload: () => void }`：内部加 `const [tick, setTick] = useState(0)`，`useEffect` 依赖加 `tick`，`reload = useCallback(() => setTick((n) => n + 1), [])`。仅在用户动作后由 `useAdminAction` 显式调用（**无 `setInterval` / 递归 `setTimeout` / `refetchInterval`**，G37 绿）。
- `AdminShell` 把 `data.reload` 透传给 `ConfigBody` → `ConfigList`（新 prop `onRefresh`）。

**`hooks/use-reconciliation-items.ts`（新，闸门内唯一的明细 IO hook）**

- 入参 `ports` + `runId` + `result`（+ 分页）；`useEffect` 内 `AbortController` 调 `ports.listPaymentReconciliationItems(runId, result, page, pageSize, signal)`；切换筛选/重开/卸载 abort 前一次；返回 `{ status, rows, total, page, pageSize }`；错误 → `unavailable` 状态（不抛、不造假数据）。数据形状仅本 feature 自有类型。

**`ui/` 改动（纯展示，无 IO、无全局监听）**

- `ui/config-list.tsx`：
  - 新增 props `onRefresh?: () => void`；`useAdminAction(ports, { now, onRefresh })`。
  - `config.rowActions?.length` 时在表尾追加一列（表头 `t(config.rowActionsLabelKey)`；缺省用 `admin.column.actions`），每行按 `rowActionVisible` 过滤后渲染 `Button`（`variant`、`disabled = unavailable || action.disabled === true`），点击 `actionApi.triggerRowAction(action, row)`。
  - `config.detail` 存在时为每行提供"详情/明细"按钮（或点主字段链接），`setDetailRow(row)` → 渲染 `<ReconciliationItemsPanel ...>`（见下）；打开/关闭不改变路由。
  - `actionApi.dialog` 渲染改为 `ActionDialog`（见下）；既有导出对账对话框由同一 `ActionDialog` 的 `prompt:'day'` 分支覆盖（保留 `ui/export-reconciliation-dialog.tsx` 作为 `day` 形态，或并入 `ui/action-dialog.tsx`——**推荐单一 `ui/action-dialog.tsx`**，以 `prompt` 判形态，避免两份确认框壳；删除旧文件同批更新测试）。
  - `ui/action-dialog.tsx`（新）：`ConfirmDialog` 壳；`prompt='day'` 渲染日期输入 + 校验文案（沿用 `admin.exportReconciliation.error.*` key）；`prompt='confirm'` 渲染声明给的 `titleKey/bodyKey/confirmKey`；`submitting` 禁用确认 + 显示 `admin.common.submitting`（如无则新增）；文案映射只在 ui 一张表。
- `ui/reconciliation-items-panel.tsx`（新）：`ConfirmDialog`/Sheet 风格（`shared/ui/dialog`，无新路由）；标题 `t(config.detail.titleKey)` + run 行信息（day/status/checked/mismatched，来自行数据）；结果筛选 `<select>`（选项来自**声明**：config 静态声明? 选项值在 `model/configs/registry.ts` 或 `model/action.ts` 的单份 UI 选项表 + messages 文案；见 D-4）；表格列 `item/order/kind/detail/time`；分页按钮（上一页/下一页 + 总数）；"导出明细 CSV"按钮：`disabled = status!=='ready' || unavailable || row.status !== 'done' || rows.length === 0`，点击 → 通过 `useAdminAction` 的导出策略或复用同一下载 helper（`useDevice().download`）下载；loading/unavailable/empty 状态。
- `model/configs/registry.ts`：
  - `payments` 配置新增：`actions`: 保留 `exportReconciliation`（day）；加 `{ key:'exportOrders', labelKey:'admin.action.exportOrders', intent:'exportPaymentOrders' }`。`rowActions`：
    - `{ key:'query', labelKey:'admin.action.queryOrder', intent:'queryPaymentOrder', target:'order', when:{ column:'status', notIn:['paid','closed'] } }`
    - `{ key:'close', labelKey:'admin.action.closeOrder', intent:'closePaymentOrder', variant:'danger', target:'order', when:{ column:'status', in:['pending'] }, confirm:{ titleKey:'admin.paymentWrite.closeConfirm.title', bodyKey:'admin.paymentWrite.closeConfirm.body', confirmKey:'admin.paymentWrite.closeConfirm.ok' } }`
    - `rowActionsLabelKey:'admin.column.actions'`。
  - `payment-reconciliations` 配置新增：`actions`：
    - `{ key:'runReconciliation', labelKey:'admin.action.runReconciliation', intent:'runPaymentReconciliation', variant:'default' }`
    - `{ key:'exportReconciliations', labelKey:'admin.action.exportReconciliations', intent:'exportPaymentReconciliations' }`
    - `rowActions`: `{ key:'exportItems', labelKey:'admin.action.exportReconciliationItems', intent:'exportPaymentReconciliationItems', target:'id', confirm:{...} }`；以及查看明细走 `detail` 入口（不占 intent）。
    - `detail: { kind:'reconciliationItems', target:'id', titleKey:'admin.reconciliationItems.title' }`；`columns` 不变。
  - 注意：`payments` 的 `gap` 可从 `B-06` 保持（商品/渠道未接），`payment-reconciliations` 的 `gap` 仍 `capability`。

### 4.4 i18n key 规划（`zh-CN.ts` + `en-US.ts` 同批，跑 `bun run i18n:gen`）

| key | zh-CN 文案（示例） |
| --- | --- |
| `admin.action.exportOrders` | 导出订单 CSV |
| `admin.action.runReconciliation` | 执行对账 |
| `admin.action.exportReconciliations` | 导出汇总 CSV |
| `admin.action.exportReconciliationItems` | 导出明细 CSV |
| `admin.action.queryOrder` | 同步状态 |
| `admin.action.closeOrder` | 关闭订单 |
| `admin.column.actions` | 操作 |
| `admin.paymentWrite.runReconciliation.title` | 手工触发对账 |
| `admin.paymentWrite.runReconciliation.description` | 选择业务日（YYYY-MM-DD），默认昨天；同日重跑会覆盖该日已有批次。 |
| `admin.paymentWrite.runReconciliation.confirm` | 执行对账 |
| `admin.paymentWrite.closeConfirm.title` | 关闭未支付订单？ |
| `admin.paymentWrite.closeConfirm.body` | 系统会先向支付渠道查单；若渠道已支付则立即入账，否则关单并释放库存。 |
| `admin.paymentWrite.closeConfirm.ok` | 查单并关单 |
| `admin.paymentWrite.notice.reconciled` | 对账已完成。 |
| `admin.paymentWrite.notice.queried` | 已向支付渠道查单。 |
| `admin.paymentWrite.notice.closed` | 订单状态已更新。 |
| `admin.paymentWrite.error.invalid` | 请求参数无效。 |
| `admin.paymentWrite.error.forbidden` | 需要管理员权限。 |
| `admin.paymentWrite.error.conflict` | 订单状态已变化，请刷新后重试。 |
| `admin.paymentWrite.error.not_found` | 订单不存在。 |
| `admin.paymentWrite.error.too_many_requests` | 单次导出超过 10000 行，请缩小筛选范围。 |
| `admin.paymentWrite.error.unavailable` | 支付渠道或服务暂不可用，请稍后重试。 |
| `admin.paymentWrite.error.failed` | 操作失败，请稍后重试。 |
| `admin.paymentExport.orders.confirm.title` / `.body` / `.notice.done` / `.notice.unavailable` / `.notice.failed` | 导出订单 CSV / 将导出当前筛选下的全部订单（最多 10000 行）。/ 订单 CSV 已开始下载。/ 订单导出暂不可用。/ 订单导出失败，请稍后重试。 |
| `admin.paymentExport.reconciliations.*` | 同上（对账汇总） |
| `admin.paymentExport.items.*` | 同上（对账明细） |
| `admin.reconciliationItems.title` | 对账明细 |
| `admin.reconciliationItems.filter.label` | 对账结果 |
| `admin.reconciliationItems.filter.all` | 全部结果 |
| `admin.reconciliationItems.column.item` / `.order` / `.kind` / `.detail` / `.time` | 明细 ID / 订单 / 结果 / 说明 / 时间 |
| `admin.reconciliationItems.empty` | 该批次没有对账明细。 |
| `admin.reconciliationItems.unavailable` | 对账明细暂不可用。 |
| `admin.reconciliationItems.loading` | 加载中… |
| `admin.reconciliationItems.prev` / `.next` / `.total` | 上一页 / 下一页 / 共 {total} 条 |
| `admin.reconciliationItems.export.disabled` | 批次未完成或没有可导出的明细。 |
| `admin.paymentReconciliationKind.matched` 等 8 个 kind 标签 | 一致 / 本地订单缺失 / 本地已付但渠道无记录 / 未入账 / 金额不一致 / 币种不一致 / 交易号不一致 / 状态不一致（kind 词表见 D-4） |

（具体 key 命名实施时可微调，但必须 zh/en 同步、`i18n:gen` 生成注册表、模块级不 `t()`。）

### 4.5 错误处理与不可用回退

- **写动作**：`AdminWriteOutcome` 分类 → Notice `tone`: `forbidden/unauthenticated/conflict/not_found/invalid/too_many_requests → warning|danger`（按单表），`unavailable/network/timeout → danger`；不用 `message` 做分支；对话框关闭 + Notice 展示；失败不 `reload`，成功才 `reload`。
- **导出**：`Blob|null` 既有约定；`null` → `unavailable` Notice；抛错 → `failed` Notice；abort 不落 Notice。后端 429 已在 adapter `classify` 成 `too_many_requests`，装配层归一为 `null`（或后续把导出也改成 `AdminWriteOutcome` 风格——本轮保持与既有 `exportPaymentReconciliationCsv` 一致）。
- **不可用回退**：`createUnavailableAdminPorts()` 新方法返回 `{ ok:false, kind:'unavailable', message:'' }` / `null`；列表 `data.status === 'unavailable'` 时所有动作按钮维持禁用（`actionDisabled` 现有行为）；`ConfigList` 明细面板拿不到端口时显示 unavailable 空态。
- **防重复提交**：执行中按钮禁用 + `dialog.submitting` + 每次 `confirm` 前 `AbortController.abort` 旧请求 + 卸载 abort（沿用现有）。
- **日期校验**：`runPaymentReconciliation` 复用 `validateExportDay`（`empty` / `invalid` → `admin.exportReconciliation.error.*`），后端 `ValidateDay` 仍是唯一权威。

---

## 5. 守卫影响评估

### 5.1 后端 `backend/scripts/arch`（G1–G8 + advisory）

| 守卫 | 影响 | 说明 / 需要的动作 |
| --- | --- | --- |
| **G1 api 导出形态** | `api/` 新增导出：`AdminWrite`、`AdminExport` 接口、`ErrGatewayUnavailable` 变量（分类哨兵，既有 `errors.go` 同类）、`ReconcileReport` 既有。`api/` 无可导出函数、无 ORM。**种类白名单通过**；数量只出 `arch: observe` | 无需白名单改动；若 `arch: observe` 报方法/接口计数，解释为"AdminWrite/AdminExport 是同一 payment 能力的 admin 面" |
| **G1 门面 / 符号计数** | `checkout.T` 导出方法 8 个（-1 +3）；`records.T` 导出方法 7 个（+4） | 方法数是观测阈值，不判红；评审解释：一条不变量、多入口；`records` 导出与读共用同一查询归一 |
| **G2 跨域 import** | 新增 import：`checkout` → `foundation/audit`、`foundation/tx`；`api` → `foundation/audit`、`foundation/tx`；`store` → `foundation/tx`（已有？按 template 已用 `tx.DB`，确认即可）。**无 capability 间 import**（不 import audit 实现，只 import foundation 纯形状） | 同 `billing` 先例；`foundation` 不是域，G2 允许 |
| **G3 `api/deps.go` 引用面** | `api.Payments`/`Patrol`/`Gateway`/`Deps` 新增方法与字段；实现仍在 `store`（assembly 注入）；`checkout` 只声明同形本地接口，不 import `api.Payments` | 注意 `contracttest.Memory` 在 `api/contracttest`（属于 `api/**` 允许）；`surface/http/handler_test.go` 的 fake 需实现 `AdminWrite`、`AdminExport`（测试包 `surface/http` 只针对 `api` 接口） |
| **G4 无全局状态** | 无新增包级可变变量；审计 `action` 名用字符串常量放 `checkout/internal`（只读常量） | 通过 |
| **G5 子包纪律 / DAG** | **不新增子包、不新增 sibling 边**，`dag.txt` 不变；门面文件零兄弟 import 保持；`internal/` 编译器隔离 | 通过；`checkout/internal/csv` 不建 |
| **G6 迁移归属** | 无新迁移（schema 已足）。**2026-12-26 列口径修订**：施工当轮时点事实；后续可按 §11.3 在 owner 域前缀迁移补结构化列 / 索引并做双目标与 DTO / 生成物同步。 | 通过 |
| **G7 单包构建** | `go build ./capability/payment/...`、逐域 isolated 构建 | `module.go`/`api` 签名变更同批更新 `assembly/slice1.go` 与全部 fake（contracttest、surface 测试） |
| **G8 禁轮询（后端）** | 新方法不引入 `time.NewTicker/Tick/After/NewTimer/AfterFunc` | 通过 |
| **IO 能力名册** | `Gateway` 新增 `Query` 仍走既有 gateway 适配器（`assembly.paymentGateway`）；`Audit` 注入是 `foundation/audit.Sink`（能力包 `audit.Module` 直接满足），非新增 IO 门面实现 | 检查名册中 payment gateway 条目已登记；若无则同时登记，不新增实现类 |
| **能力对齐 advisory** | `checkout` 的 `payments`/`patrol` 本地接口与 `api.Payments`/`api.Patrol` 方法集保持同形（新增方法后名字/签名逐字一致）；`AdminRead`/`AdminExport`/`AdminWrite` 与 `records`/`checkout` 非 Module 方法集 | 仅提示；`Module` 直接实现接口（编译期断言） |

**需要的后端夹具 / 测试**：因无新子包/新边，G1–G8 的守卫自测无需新增规则夹具；但需在 `backend/scripts/arch/arch_test.go` 范围外补业务测试（§9）：`store/sqlite_test.go` 新方法、`checkout/checkout_test.go`（admin 三方法 + 审计 + 回滚）、`records/records_test.go`（导出 + 上限）、`surface/http/handler_test.go`（新路由 + 403/405/400/409/429/502）、`api/contracttest/contracttest.go`（新合同 + 新 Memory 方法 + 假 Sink）、`assembly/slice1_wiring_test.go`（新路由 403 匿名 + 管理员接线冒烟）。

### 5.2 前端 `web/scripts/guard.mjs`

| 守卫 | 影响 | 说明 |
| --- | --- | --- |
| **G1/G19/G31（features 不直连 capabilities）** | 新端口只加在 `features/admin/model/ports.ts`（自有类型）；`app/adapters/payment-admin-ports.ts` 做映射；`features/admin/**` 不 import `@/capabilities/payment` | 通过；适配器是唯一 import 能力包的地方（`app/` 允许） |
| **G3/G25（层依赖）** | `model/types.ts`/`model/action.ts` 纯；`hooks/use-admin-action.ts` 不 import `ui/`；`ui/config-list.tsx` 不 import `services`；`hooks/use-reconciliation-items.ts` 只调端口 | 通过 |
| **G4 IO 名册** | `features/admin/**` 不出现 `fetch`/`EventSource`/`localStorage`；下载经 `useDevice().download`（既有模式） | 通过 |
| **G6 硬编码中文** | 全部新文案进 `features/admin/messages/{zh-CN,en-US}.ts`；UI 只 `t(key)` | 通过 |
| **G9 i18n key** | 新增 key 跑 `bun run i18n:gen` 生成注册表；`t()` 传字面量 key，不传模板串 | 通过；`messages` 两份同步避免对齐失败 |
| **G16 单一职责** | 新文件：`ui/action-dialog.tsx`（JSX+props，无 IO）、`ui/reconciliation-items-panel.tsx`（JSX，无 IO——数据由 `use-reconciliation-items` hook 注入）、`hooks/use-reconciliation-items.ts`（无 JSX，调端口）、`model/action.ts`（纯函数）；`config-list.tsx` 仍只 JSX/声明渲染；`use-admin-action.ts` 仍只 hook 无 JSX。**不把端口调用写进 panel**、**不把 JSX 写进 hook** | 建议补 `web/scripts/guard.test.ts` 夹具：① `ui/*.tsx` 内出现 `ports.` 调用 → 红（若 G16 已有"JSX+IO"对）② `hooks/use-admin-action.ts` 出现 `setInterval` → G37 红 ③ `features/admin/ui/*` 值 import `@/capabilities/payment` → G31 红 ④ 新 i18n key 缺 en-US → G9/i18n 红 |
| **G20/G21 端口落点/纯净** | 新端口类型写在 `features/admin/model/ports.ts`；不 import capabilities/features | 通过 |
| **G22a/G22b** | 不用整域 `available`；写端口按轴（`runPaymentReconciliation`/`queryPaymentOrder`/`closePaymentOrder` 同轴 admin-write，不混导航/存储） | 通过 |
| **G24 写操作含蓄返回** | 写动作返回 `AdminWriteOutcome`（判别联合，不是 `boolean`/`null`）→ 通过；导出沿用既有 `Blob|null`（既有 `exportPaymentReconciliationCsv` 同样形状，G24 是否将其列入以现守卫为准，若列入需把三条导出也统一或豁免说明） | 实施时先跑 `bun run guard` 看清单；若把导出判为写动词遗漏，把导出改为 `AdminExportOutcome = {ok:true; blob:Blob} | {ok:false; kind}` 一并收紧（推荐备选，见 §11 决策 3 附注） |
| **G24b 读方法返回 null** | 新增 `listPaymentReconciliationItems` 返回 `AdminListPage<AdminRow> | null` → 进 G24b 观测清单（与既有 `listPayments`/`listPaymentReconciliations` 同模式） | 仅清单，不判红 |
| **G26/G32 浏览器/设备 API** | 无新浏览器 API；下载走 `foundation/device` 的 `DownloadPort` via `useDevice()` | 通过 |
| **G29/G30/G33（capabilities 边界）** | `capabilities/payment` 仍 `.ts` only、无 React；真实 HTTP 留在 `capabilities/payment/adapter.ts`；`app/adapters` 只做映射 | 通过 |
| **G37 禁轮询** | `reload` 由用户动作显式触发（`setTick`），无 `setInterval`/`refetchInterval`/递归 `setTimeout`；明细面板按打开/筛选变化触发一次 | 通过；补夹具见上 |
| **size/bundle** | 新 UI 在 admin 路由懒加载 chunk；无新依赖（复用 `shared/ui`、Radix Dialog 已有） | 跑 `bun run size` 对比 |

---

## 6. 分期实施顺序（每期可独立验收）

> 只列文件与验收命令；各期之间禁止把旧实现留成死代码/兼容层（未上线 cutover，直接改真实实现并同批改调用方与测试）。

### 第 1 期｜后端写面（对账 / 查单 / 关单 + 审计）

**文件**
- `backend/capability/payment/api/contract.go`（`AdminWrite`）、`api/errors.go`（`ErrGatewayUnavailable`）、`api/deps.go`（`FindByID`/`AdvanceThen`/`RecordReconciliationThen`/`Gateway.Query`/`Deps.Audit`）
- `backend/capability/payment/checkout/checkout.go`（本地端口 + `Deps.Audit` + `AdminRunReconciliation`/`AdminQueryOrder`/`AdminCloseOrder`；`New` 校验）
- `backend/capability/payment/checkout/internal/actor.go`（新）+ 既有逻辑可组合小重构
- `backend/capability/payment/store/store.go`（`FindByID`/`AdvanceThen`/`RecordReconciliationThen`）
- `backend/capability/payment/module.go`（实现 `AdminWrite`；`New` 接 `Audit`）
- `backend/capability/payment/surface/http/handler.go`（`Deps.AdminWrite` + 3 条 POST 路由 + `writeClassified` 502）
- `backend/assembly/slice1.go`（`wirePayment` 传 `auditModule`/`AdminWrite`；`paymentGateway.Query` fail-closed）
- 测试：`store/sqlite_test.go`、`checkout/checkout_test.go`、`surface/http/handler_test.go`、`api/contracttest/contracttest.go`、`assembly/slice1_wiring_test.go`

**验收命令**

```powershell
cd backend
go build ./capability/payment/... ./assembly/...
go test -count=1 ./capability/payment/... ./assembly/...
sh scripts/arch/check.sh capability/payment   # 或 go run ./scripts/arch --scope capability/payment
```

### 第 2 期｜后端扩展导出（records 接管 CSV + 3 条 GET）

**文件**
- `backend/capability/payment/records/records.go`（`queries` 本地端口 + `AdminExport` 方法）、`records/internal/validate.go`（导出归一）、`records/internal/csv.go`（新，唯一 CSV 实现）
- `backend/capability/payment/store/queries.go`（3 个导出查询）
- `backend/capability/payment/checkout/checkout.go`（删除 `RenderCSV`/`csvField`）、`module.go`（`ExportCSV(day)` 改走 `checkout.Reconcile` + `records.RenderReportCSV`；实现 `AdminExport`）
- `backend/capability/payment/surface/http/handler.go`（`Deps.AdminExport` + 3 条 GET export.csv + 路径分派）
- `backend/assembly/slice1.go`（注入 `AdminExport`）
- 测试：`records/records_test.go`、`store/sqlite_test.go`、`surface/http/handler_test.go`、`api/contracttest/contracttest.go`

**验收命令**：同第 1 期（再加 `go test -count=1 ./capability/payment/records/... ./capability/payment/store/...`）。

### 第 3 期｜前端能力包 + 装配映射

**文件**
- `web/src/capabilities/payment/contracts.ts`、`ports.ts`、`adapter.ts`、`index.ts`（+ 单测：`web/src/capabilities/payment/adapter.test.ts` 若已有则扩，否则新）
- `web/src/app/adapters/payment-admin-ports.ts`（映射 + outcome 归一）
- `web/src/features/admin/model/ports.ts`（新端口方法类型）、`web/src/features/admin/api/unavailable-ports.ts`（unavailable 回退）

**验收命令**

```powershell
cd web
bun run typecheck
bun test --isolate src/capabilities/payment src/app/adapters
```

### 第 4 期｜前端 admin 声明、hook、UI、i18n

**文件**
- `web/src/features/admin/model/types.ts`（intent 联合、`ConfigRowAction`、`ConfigDetail`、`AdminConfig` 字段）
- `web/src/features/admin/model/action.ts`（`actionIntentSpec`、`rowActionVisible`、`rowActionTarget`、文件名函数、`AdminWriteOutcome` 映射）
- `web/src/features/admin/model/configs/registry.ts`（`payments` / `payment-reconciliations` 声明）
- `web/src/features/admin/hooks/use-admin-action.ts`（策略表扩展、`triggerRowAction`、`onRefresh`、confirm/day/direct）
- `web/src/features/admin/hooks/use-admin-data.ts`（`reload`）、`ui/admin-shell.tsx`（透传 `onRefresh`）
- `web/src/features/admin/hooks/use-reconciliation-items.ts`（新）
- `web/src/features/admin/ui/config-list.tsx`（行动作列、detail 触发、`ActionDialog`、`ReconciliationItemsPanel`）
- `web/src/features/admin/ui/action-dialog.tsx`（新，替代 `export-reconciliation-dialog.tsx`）、`ui/reconciliation-items-panel.tsx`（新）
- `web/src/features/admin/messages/zh-CN.ts`、`messages/en-US.ts`（+ 生成注册表 `bun run i18n:gen`）
- `web/src/features/admin/index.ts`（再导出新类型）
- 测试：`hooks/use-admin-action.test.tsx`、`hooks/use-reconciliation-items.test.tsx`（新）、`ui/config-list.mount.test.tsx`、`model/configs/registry.test.ts`、`model/action.test.ts`（若有）

**验收命令**

```powershell
cd web
bun run i18n:gen
bun run verify   # i18n:check + typecheck + test + build + guard + size
```

### 第 5 期｜守卫夹具 + 文档/债务台账收口

- 补 `web/scripts/guard.test.ts` 夹具（§5.2 四条）；确认 `backend/scripts/arch` 守卫自测无需改（无新子包/边/迁移）。
- 更新 `docs/design/gen2/payment-admin-wiring-2026-12-18.md §7` 四行债务状态为"已落设计（本文）→ 按第 1–4 期实施"；登记本文新增债务（§8）。
- 验收：`sh scripts/arch/check.sh capability/payment`、`bun run verify`。

---

## 7. 测试清单

**后端**

| 层 | 用例（窄测试，逐条可断言） |
| --- | --- |
| `store`（sqlite） | `FindByID` 命中/缺失零值；`AdvanceThen`：成功同事务写审计行（查询 `audit_entries` 或测试 sink 调用）、`then` 返回错 → 状态未变 + 库存未释放、条件不匹配 → `ErrIllegalTransition` 且 `then` 不执行；`RecordReconciliationThen`：同事务、失败回滚不留下 run/items/审计；`RecordReconciliation` 既有行为不变；`ExportOrders`/`ExportReconciliations`/`ExportReconciliationItems`：筛选、排序与列表一致、`limit` 截断（传入 `MaxExportRows+1` 时返回 10001 行触发上层拒绝） |
| `checkout`（fake 端口） | `Admin*` 空 actor → `ErrInvalidRequest` 且不触 store/gateway；`AdminRunReconciliation` 成功走 `RecordReconciliationThen` 且审计 entry 字段（action/target/metadata）；`QueryOrder` 未知订单 → `ErrNotFound`；终态 no-op 不调 `gateway.Query`、不记审计；`Gateway.Query` 返回错 → `ErrGatewayUnavailable` 且订单保持 pending；paid 证据 → 走既有 `credit`（证据不符拒绝、`payment:<id>` 幂等、`paid_at`/`credited_at` 设置）；`CloseOrder`：paid 证据 → 入账；closed 证据 → close；pending/零值 → 本地 close 且释放库存；`gateway.Query` 错 → 拒绝关单且订单 pending；终态 no-op；`RenderCSV` 移除后 `ExportCSV(day)` 改由 `records` 渲染（在本包以外测） |
| `records`（fake queries） | 三个 `Export*CSV`：表头、BOM（若采纳统一编码）、CRLF、字段净化（`= + - @`、前导空格/BOM、含 `\n`/`\t`）、`len(rows)==MaxExportRows+1` → `ErrLimitExceeded`（且不调渲染）；导出忽略 `Page/PageSize`（不传给 store 查询的 query 归一结果）；非法 `from/to/status/time_field` → `ErrInvalidRequest`；`RenderReportCSV` 与旧 `RenderCSV` 行为一致（用既有测试断言迁移）；`StoreError` 分类 |
| `surface/http`（fake `AdminWrite`/`AdminExport`） | 6 条新路由匿名/非 admin → 403 且端口不被调用（写路由注入 actor 断言来自 `AdminActor`，body 不能覆盖）；method 不符 → 405 + `Allow`；`POST /reconciliations` 缺/错 JSON body → 400；`POST /orders/{id}/query|close` 路径含 `/` → 404；`ErrNotFound`→404、`ErrIllegalTransition`→409、`ErrLimitExceeded`→429、`ErrGatewayUnavailable`→502；三条导出 `Content-Type`/`Content-Disposition`/`Cache-Control: no-store`/`X-Content-Type-Options: nosniff` 与字节透传；既有 5 条路由行为不变 |
| `api/contracttest` | `Memory` 实现全部新方法（`FindByID`/`AdvanceThen`/`RecordReconciliationThen`/3 Export/`Gateway.Query`）+ 记录型 fake `Audit` sink；新增合同用例：admin 写三动作（成功/幂等重放不重复审计/空 actor 拒绝/fail-closed）；导出三条（上限、净化、run 不存在/非 done 冲突）；既有 9 个用例保持绿 |
| `assembly` | 匿名请求 6 条新路由 → 403；admin 会话下 `GET /payment/admin/orders/export.csv` 走真实 store 返回 CSV（空库表头）；`POST /reconciliations` 无网关（fail-closed 的 `Settlements`）→ 502/已分类错误；`payment.New` 缺 `Audit` 失败；`var _ api.AdminWrite/AdminExport` 断言编译通过 |

**前端**

| 层 | 用例 |
| --- | --- |
| `capabilities/payment/adapter` | 新写方法：URL/method/body `{day}`、`credentials:'include'`、`signal` 透传；非 2xx `{code,message}` → `PaymentError`（`payment.provider_unavailable`→`unavailable`、`payment.limit_exceeded`→`too_many_requests`、`payment.illegal_transition`→`conflict`）；导出：URL + query 无 `page/page_size`、返回 `text/csv` Blob、错误 Blob（JSON 错误体）解析为分类错误不吞成文件、abort 保留 `aborted` |
| `app/adapters/payment-admin-ports` | 每个新映射：成功形状/行字段投影；`PaymentError` → `{ok:false, kind}`（写）/ `null`（导出、列表）；unavailable fallback 端口返回 `{ok:false,kind:'unavailable'}` / `null` |
| `model/action` | `actionIntentSpec` 七条 intent 的 prompt/write/notice；`rowActionVisible` 的 `in`/`notIn`/缺省/字段缺失→不可见；`rowActionTarget` 非字符串→null；文件名格式；`validateExportDay` 既有用例保持 |
| `hooks/use-admin-action` | 既有 5 组（未声明 intent 不打开、日期校验、成功下载+Notice、null→unavailable、重复确认/卸载 abort）全部保持；新增：`triggerRowAction` 无确认直接调端口 + 成功后 `onRefresh` 调用一次；带 `confirm` 声明先弹确认框，取消不调端口；`day` intent 非法日期不调端口；`{ok:false,kind}` → 对应 Notice 且不 `onRefresh`；失败/异常不落假成功；`reload` 触发的重渲染不重复发请求 |
| `hooks/use-reconciliation-items` | 打开即拉一页、切 `result` 重拉并 abort 上一次、卸载 abort、端口 `null` → unavailable、无轮询（不发第二次请求除非显式触发） |
| `ui/config-list.mount`（happy-dom） | 既有 5 个用例更新后保持：`payments` 渲染行动作仅对匹配状态可见（pending 有 query+close；paid/closed 无 query；failed 无 close）；点击 close 弹确认框 → 取消不调端口 → 确认调 `closePaymentOrder` 并 `reload`（列表端口被再次调用）；点击 query 直接调端口不弹框；`payment-reconciliations` 顶层两个按钮 + 行导出按钮 + "查看明细" 打开面板并调 `listPaymentReconciliationItems`；明细面板空/不可用/有数据渲染、导出按钮禁用条件、确认后经 `device.downloads` 下载并 revoke、Notice 展示；顶层导出 confirm 流程（订单/汇总）；无动作因缺 intent 被禁用（除声明 disabled） |
| `model/configs/registry.test` | 新 intent 均被注册表引用且合法；`payment-reconciliations` 仍唯一 route；无重复 key |

---

## 8. 债务台账与 pr3 路径映射

### 8.1 pr3 → 新落点映射

| pr3 文件 / 符号 | 新落点 |
| --- | --- |
| `backend/internal/handler/payment.go` `registerAdminPaymentOrderRoutes`（query/close） | `backend/capability/payment/surface/http/handler.go` + `checkout.AdminQueryOrder/AdminCloseOrder` |
| `backend/internal/handler/payment.go` `registerAdminPaymentReconciliationRoutes`（POST runs/items） | `surface/http/handler.go`（POST `/payment/admin/reconciliations`；GET items 已在） |
| `backend/internal/handler/payment_export.go` `registerPaymentExportRoutes` | `surface/http/handler.go` 三条 `/export.csv` |
| `backend/internal/payment/export.go` `ExportLimit` / `CheckExportSize` | `api.MaxExportRows` + `records` 上限判定 |
| `backend/internal/payment/export.go` `EncodeCSV` / `CSVText` / `CSVIdentifier` / `Decimal` / `CSVTime` | `records/internal/csv.go`（保留净化与编码；`CSVIdentifier` 仅用于 ID 列按需；时间用 `time.Time` RFC3339 / `2006-01-02 15:04:05` 按决策 5 定——推荐 UTC `RFC3339` 机器可读） |
| `backend/internal/payment/export.go` `OrderCSVRows` / `ReconciliationCSVRows` / `ReconciliationItemCSVRows` | `records/internal/csv.go`（列集按新 DTO 裁剪） |
| `backend/internal/payment/app_export.go` `AdminPaymentOrdersCSV` 等 | `records.ExportOrdersCSV` 等 |
| `backend/internal/payment/app_orders.go` `AdminQueryPaymentOrder` / `AdminClosePaymentOrder` | `checkout.AdminQueryOrder` / `AdminCloseOrder` |
| `backend/internal/payment/service.go` `QueryAndApply` / `ApplyResult` / `CloseOrder` | 既有 `checkout.credit` / `checkout.close`（不复制；`Gateway.Query` 补上游） |
| `backend/internal/payment/app_reconciliation.go` `RunPaymentReconciliation` | `checkout.AdminRunReconciliation`（复用 `Reconcile` 规则 + 同事务审计） |
| `backend/internal/payment/reconciliation.go` `ParseBillDate`（3 个月窗口） | 裁剪；保留 `internal.ValidateDay`；前端默认昨天 |
| `web/src/services/api/payments.ts` 五个 admin 方法 | `web/src/capabilities/payment/{contracts,ports,adapter}.ts` |
| `web/src/pages/admin/payments/payments-page.tsx` 动作/导出/明细抽屉 | `web/src/features/admin/`（`model/types.ts`、`model/action.ts`、`model/configs/registry.ts`、`hooks/use-admin-action.ts`、`hooks/use-reconciliation-items.ts`、`ui/config-list.tsx`、`ui/action-dialog.tsx`、`ui/reconciliation-items-panel.tsx`、`messages/*`） |
| `web/src/pages/admin/payments/payments-page.tsx` `AdminExportButton` | `useDevice().download` + `download` 流程（既有 `use-admin-action`） |
| `web/test/payment-export.test.ts` | `capabilities/payment/adapter.test.ts` + `features/admin/hooks/use-admin-action.test.tsx` + `ui/config-list.mount.test.tsx` |

### 8.2 本设计新增债务（实施时登记到 `payment-admin-wiring-2026-12-18.md §7` 或总台账）

| ID | 债务 | 说明 / 退出条件 |
| --- | --- | --- |
| **D-1** | `Gateway.Query` 无真实渠道适配器（assembly fail-closed 返回 `ErrGatewayUnavailable`） | 查单 / 关单查单阶段在生产不可用直到真实 provider adapter 落地；UI 显示 unavailable Notice，不伪造结果。退出：接入具体渠道实现 + 合同测试 |
| **D-2** | 关单不调上游渠道关单（`Gateway.Close` 未建） | 关单仅本地关闭 + 释放库存；渠道侧订单靠既有超时。退出：新增 `Gateway.Close` 并在 `checkout.AdminCloseOrder` 的"明确未支付"分支先调上游再确认 |
| **D-3** | 现有 `GET /payment/admin/reconciliations/export?day=` 有写副作用（触发 `Reconcile` 并落库）且未审计 actor | 本轮保留不改（现有前端流程/合同测试依赖）；退出：拆为 `POST /reconciliations`（带审计）+ 读已存 run 明细的导出，删除旧按日重算导出 |
| **D-4** | 对账结果 kind 词表（`matched/missing_order/missing_local/missing_credit/amount_mismatch/currency_mismatch/trade_no_mismatch/status_mismatch`）只在 `checkout/internal`，`api` 未导出机器可读词表；前端筛选选项为单份 UI 声明 | `result` 过滤保持精确值透传（不新增校验白名单）；退出：`api` 导出词表后前端选项与校验由声明派生 |
| **D-5** | 手工对账无"同日 running 互斥 / 失败态"（新模型一次事务 upsert，同日重跑覆盖） | 与现有 `RecordReconciliation` 一致；如运营需要保留历史多次运行需改 schema（新迁移）并另立设计 |
| **D-6** | admin `payments` 列表暂无筛选 UI（导出动作只能全量导出，受 10000 上限约束） | 与现有 `AdminPorts.listPayments()` 无参一致；退出：列表筛选模型（page/filter）扩展后再把筛选带入查询/导出 |
| **D-7** | 写动作审计在"查单/关单→入账 paid"跨 billing 账本事务分支只能与 payment `Advance` 同事务 + 账本条目 `payment:<orderID>` 追溯，无法与 billing 账本写入原子 | 重试安全（creditor/commission/Advance 幂等）；退出：若 billing 提供跨能力同事务接缝再收口 |
| **D-8** | 对账自动补发（pr3 `recovered`）不迁 | 见 §1 第 12 行；需要业务拍板是否以后在 `checkout` 内新增"对账修复动作"（带 actor/审计），不在本轮 |

---

## 9. 待拍板决策点（推荐选项 + 理由）

> **裁决（2026-12-18，用户已拍板）**：下表 **8 项全部采纳「推荐」列**——
> 1C 开放查单/关单并扩 `Gateway.Query`、2A 三条 CSV 且保留既有按日导出、3A actor 仅来自 `AdminActor` 且不引幂等键（写结果用 `AdminWriteOutcome` / `AdminExportOutcome`）、4A 对账明细用页内抽屉 `ConfigDetail`、5A snake_case 表头 + 原始枚举值、6A 保留按日导出并记 D-3、7 沿用精确 kind 透传、8 复用 `MaxExportRows=10000` 不引三个月窗口。以下施工按此口径执行，不再逐项确认。

| # | 决策点 | 选项 | 推荐 | 理由 |
| --- | --- | --- | --- | --- |
| **1** | **查单 / 关单是否本轮开放？如何实现？** | A) 本轮只做手工对账 + 导出，查单/关单延后；B) 开放，关单=本地关闭（不查渠道）；C) 开放，扩 `Gateway.Query`，查单复用 credit/close，关单先查单、明确未支付才本地关、网关不可用 fail-closed | **C** | 与 pr3 安全不变量一致（绝不在渠道状态不明时本地关单/丢支付）；复用既有 `credit`/`close` 规则零复制；`Gateway.Query` 只是 ABI 扩一个方法，失败路径明确（502/`unavailable` Notice）。B 风险高（已支付订单被本地关掉）；A 不解决债务行"订单查单/关单写面"。注意 D-1：未接真实渠道前两动作由 UI 显示不可用 |
| **2** | **CSV 是否分三条 + 是否保留既有按日导出** | A) 三条独立 endpoint（orders/runs/items）+ 保留既有按日导出；B) 合并成一条带 `type` 参数的导出；C) 用三条替换既有按日导出 | **A** | 与 pr3 三条端点一一对应、各有筛选与错误语义；保留既有 `/reconciliations/export?day=` 不破坏已落地前端与合同测试（其写副作用记 D-3，下一轮再拆）；B 把三套查询 DTO/校验/列映射塞一个入口，违背"一个用例一个形状" |
| **3** | **写面审计、actor 与幂等键来源** | A) actor 只从 `AdminActor`（`requireAdmin`），`checkout` 二次校验；不引入幂等键；对账/关单（closed 分支）用 `*Then` 同事务 `AppendTx`，入账分支与 `Advance` 同事务，no-op 不记审计；B) 全量弱一致 `Append`（写后追加）；C) 客户端传 `Idempotency-Key` 并建 op 表 | **A** | 与 `billing` 的 `AppendTx` + `*Then` 先例逐字对齐；三个动作天然幂等，C 是第二份 task/幂等规则越界（AGENTS §3.1 禁止）；B 在 store 失败时可能留无审计的已变更状态，只保留给无法单事务的跨账本场景（实际已用 `AdvanceThen` 收敛）。**附注**：前端写结果坚持 `AdminWriteOutcome`，导出若被守卫 G24 判为写动作，推荐一并改为 `AdminExportOutcome`（`{ok:true,blob}|{ok:false,kind}`），不要用 `boolean|null` |
| **4** | **对账明细第二轮 UI 形态** | A) 页内抽屉/面板（`ConfigDetail` 声明 + `reconciliation-items-panel`，不改路由）；B) 行内展开；C) 新增嵌套路由页面 `/admin/payment-reconciliations/:runId` | **A** | 现状 `AdminShell` 按静态路由表解析、无嵌套路由；抽屉保留 pr3 的"筛选 + 分页 + 导出 + 失败 Callout"体验，不改路由装配与权限守卫；B 放不下筛选/分页/导出且会拉宽表格；C 需改 `app/router` 与路由声明（较大面）且用户价值相同 |
| **5** | **导出列头与状态文案** | A) 机器可读 snake_case 表头 + 原始枚举值（`pending/paid/closed/failed`、kind 原值），时间用 UTC RFC3339；B) 中文表头 + 中文状态标签（pr3 风格，后端内嵌中文映射） | **A** | 后端不持有第二份展示文案表（避免与 web i18n 两份并行）；原始值便于对账/脚本消费；运维中文标签由前端列表/筛选负责。如运营硬性要求中文表头，再在后端走单一 `ExportLabel` 表并在文档登记为显式例外 |
| **6** | **现有按日导出 `GET .../reconciliations/export?day=` 的写副作用怎么处理** | A) 本轮保留 + 记 D-3，下一轮与手工对账合并为"POST 触发 + GET 读存储明细导出"；B) 本轮即拆（改前端为两步：先触发对账再导出存储 run） | **A** | 不把"新增写面"和"改造既有导出合同"捆在同一期，降低回滚面；B 是正确终态但会牵动已落地前端与合同测试，放第 2 轮单独做 |
| **7** | **`result` 过滤是否做白名单校验** | A) 精确 kind 透传（与现有 `ListReconciliationItems` 一致，不新增第二份词表）；B) 在 `api` 导出 kind 常量并在 records/surface 校验 | **A（本轮）** | 现有 `AdminRead` 就是透传；前端筛选选项来自单份 UI 声明；新增校验表 = 第二份清单（与 `checkout/internal` 常量重复）。B 作为 D-4 的退出项，后续 `api` 导出词表后一起派生 |
| **8** | **导出上限与日期窗口** | A) 上限复用 `MaxExportRows=10000`（超限 429），不引入 pr3 三个月窗口；B) 额外加 bill 日期窗口/管理员限定 | **A** | 新模型无渠道账单时区/配置模型；上限已是单一常量；日期合法性由 `ValidateDay` 统一；窗口限制若需要属于产品规则，另立需求 |

---

## 10. 一页结论

1. **后端不加新子包**：写面三动作（手工对账 / 查单 / 关单）落 `checkout` 的 admin 变体（复用 `Reconcile`/`credit`/`close`），`Gateway` 扩 `Query`、`Payments`/`Patrol` 扩 `FindByID`/`AdvanceThen`/`RecordReconciliationThen`、`Deps` 接 `Audit`（`foundation/audit.Sink`，assembly 直注 `audit.Module`）；CSV 唯一实现迁到 `records/internal/csv.go`，导出三方法落 `records`/`api.AdminExport`；明细读复用既有 `AdminRead`；**零新迁移、零新 sibling 边**。
2. **HTTP**：`POST /payment/admin/reconciliations`、`POST /payment/admin/orders/{id}/query|close`、`GET /payment/admin/{orders,reconciliations}.csv 与 /reconciliations/{run_id}/items/export.csv`；全部 `requireAdmin`，actor 只来自 live session；错误统一 `writeClassified`（新增 `ErrGatewayUnavailable→502`）。
3. **前端**：`capabilities/payment` 按轴加 `PaymentAdminWritePort` + `PaymentAdminExportPort`；`app/adapters/payment-admin-ports` 映射成 `AdminPorts` 新方法（写返回判别 `AdminWriteOutcome`，导出 `Blob|null`）；`features/admin` 用 `ConfigRowAction`（声明式 `when`/`target`/`confirm`）+ `ConfigDetail` 表达行内动作、二次确认、刷新（`useAdminData.reload`）与明细抽屉，intent→执行只有 `use-admin-action` 一张策略表，下载只经 `useDevice().download`，全程无轮询；文案 zh/en 同步 + `i18n:gen`。
4. **分期**：①后端写面+审计 → ②后端导出+CSV 迁 records → ③前端能力包/映射 → ④前端声明/UI/i18n → ⑤守卫夹具与债务台账；每期有独立验收命令。
5. **需要拍板**：§9 的 8 条，其中影响面最大的是 **#1 查单/关单是否按 C 方案开放（需扩 `Gateway.Query`，未接渠道前 fail-closed）**、**#2 导出三条 + 保留既有按日导出**、**#3 审计采用 billing 同款 `*Then` 同事务**、**#4 对账明细用页内抽屉**。