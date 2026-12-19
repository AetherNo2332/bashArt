# billing lane 报告（2026-12-19 admin-settings-wiring）

- Worktree：`F:\Trae projects\bashArt-greenfield-wt-wire-billing`
- 分支：`feat/admin-wire-billing`（基线 `439b85f17`）
- 基线日期：2026-12-19（Asia/Shanghai）
- 范围：P0 兑换码批次新建闭环、`credit-operations` 结算 / 退款 / 批量核对 / 手工调额闭环、写回执 revision 去硬编码；不含 CreditPolicy / auto-refund / referral 设置表单、商品目录 / 支付设置 CRUD、affiliate 写面、payment 导出改动与 E2E。

## 1. 状态（如实）

**P0 完成。** 后端既有写面（批次新建、单订单 / 批量核对、手工调额、批次 / 单码禁用）已可被浏览器消费；本轮仅在批次创建响应补 `Cache-Control: no-store` 头，**未改后端合同 / 方法签名 / 迁移**。前端能力包、admin 装配、注册表、控制器、四个业务弹窗与双语文案全部落地；窄测 / 全量测试 / typecheck / lint / i18n / build 全绿。

未闭环（详见第 6 节）：兑换码有效期（`expires_at`）迁移与领取路径校验为 P1 债务（预留 `00069_billing.sql`）；明文码 hash / 后缀分离为既有债务；CreditPolicy / auto-refund / referral 表单未做；PG 实库本机未验证。

### 1.1 后端核对结论

- 写面与路由（`backend/capability/billing/surface/http/handler.go`）：
  - `POST /billing/admin/redeem-batches`：body `{microcredits, count, note}` → `{batch}`，`batch.Codes` 一次性带出明文码清单。
  - `POST /billing/orders`：body `{action:"resolve", order_id, admin_action:"settle"|"refund", microcredits, note}` → 订单扁平快照。
  - `POST /billing/admin/orders/resolve-batch`：body `{items:[{order_id, action, amount_microcredits, note}]}` → `{Outcomes, Settled, Refunded, Failed, Skipped}`。
  - `POST /billing/admin/grant`：body `{user_id, microcredits, memo}` → `{account}`，`account.Version` 为 billing 域唯一真实 CAS 版本字段。
  - `POST /billing/admin/redeem-batches/{id}/disable`、`POST /billing/admin/redeem-codes/{id}/disable`：body `{note}`。
- 合同计数未动：`OrderManager` 15 方法、`Wallet` 5 方法、`AdminRead` 5 方法、`Quoter` 1；`api/contracttest` 形状断言沿用基线，本轮未新增 / 删除后端方法。
- 本轮后端改动：`handler.go` 批次新建成功分支在 `writeJSON` 前设置 `w.Header().Set("Cache-Control", "no-store")`，禁止中间层 / 浏览器缓存明文码；不落日志、不进列表回显。

### 1.2 前端落地

- **能力包**（`web/src/capabilities/billing/{contracts,ports,adapter}.ts`）：
  - 合同 DTO：`CreateRedeemBatchInput`、`ResolveOrderInput`、`GrantCreditsInput`。
  - 写轴 `BillingAdminWritePort`：`createRedeemBatch`、`resolveOrder`、`resolveOrdersBatch`（由既有 `resolveBatch` 更名对齐域命名）、`grantCredits`、`disableBatch`、`disableCode`。
  - 适配器：批次 / 调额解包 `{batch}` / `{account}` 信封；单订单 resolve 打 `/billing/orders`；批量打 `/billing/admin/orders/resolve-batch`；wire 字段 snake_case，前端域 camelCase。
- **admin 域与装配**：
  - `model/types.ts`：`BillingResolveDraft`、`BillingBulkResolveFailure`、`BillingBulkResolveResult`、`RedeemBatchDraft`、`RedeemBatchCreateResult`；意图联合补 `createRedeemBatch` / `resolveBillingOrder` / `resolveBillingOrdersBatch` / `grantCredits`。
  - `model/ports.ts`：`AdminPorts` 补上述四写方法；`unavailable-ports.ts` 回退对未接通轴返失败回执 / 空汇总，不造假成功。
  - `app/adapters/billing-admin-ports.ts`：能力 pick 扩到新写轴；分类化错误归一为 `{ok:false, kind, message}`；回执 revision 口径见第 3.5 节。
  - `hooks/use-admin-action.ts`：四个弹窗态（新建批次 / 单订单核对 / 批量核对 / 手工调额）、意图路由、提交与失败分类、在途请求随卸载 / 重复触发 abort。
  - `ui/config-list.tsx`：挂载四个弹窗；`registry.ts` 解除两处 disabled 并绑定 intent（见第 2 节）。
- **弹窗组件**（`web/src/features/admin/ui/dialogs/`）：
  - `redeem-batch-dialog.tsx`：表单态（额度 / 数量 / 备注 + 本地校验）→ 回执态（一次性明文码清单、复制全部、关闭后不可回显）；剪贴板经 `useDevice().clipboard`（foundation/device 唯一适配器）。
  - `resolve-dialog.tsx`：行内结算 / 退款二次确认；结算金额可改、预填实际金额；退款金额按订单行 `reserved − refunded` 推导只读。
  - `bulk-resolve-dialog.tsx`：勾选当前已加载订单、动作（结算 / 退款）、备注；提交后展示逐条成败汇总与失败原因。
  - `grant-dialog.tsx`：用户 ID / 金额（负数扣减、拒绝 0）/ 备注。

## 2. 改动文件清单

### 后端

| 文件 | 改动 |
| --- | --- |
| `backend/capability/billing/surface/http/handler.go` | 批次新建成功响应补 `Cache-Control: no-store`；无合同 / 路由 / 签名变更 |

### 前端能力包

| 文件 | 改动 |
| --- | --- |
| `web/src/capabilities/billing/contracts.ts` | 新增批次 / 单订单核对 / 调额输入 DTO |
| `web/src/capabilities/billing/ports.ts` | 写轴扩四方法；导入 `Order` 类型 |
| `web/src/capabilities/billing/adapter.ts` | 实现 `createRedeemBatch` / `resolveOrder` / `resolveOrdersBatch` / `grantCredits`；`resolveBatch` 更名 |
| `web/src/capabilities/billing/adapter.test.ts` | 新增四条适配器窄测（信封解包、wire body、真实版本）；批量条目更名 |

### 前端 admin 装配

| 文件 | 改动 |
| --- | --- |
| `web/src/features/admin/model/types.ts` | 域草稿 / 结果类型；意图联合补四写意图 |
| `web/src/features/admin/model/ports.ts` | `AdminPorts` 补四写方法 |
| `web/src/features/admin/model/configs/registry.ts` | `redemption-codes` 批次动作解除 disabled → intent `createRedeemBatch`；`credit-operations` 改指订单读轴 `listBillingOrders`，行内结算 / 退款动作 + 工具栏批量核对 / 手工调额动作 |
| `web/src/features/admin/hooks/use-admin-action.ts` | 四弹窗态、意图路由、提交 / 失败分类、回执注入 |
| `web/src/features/admin/ui/config-list.tsx` | 挂载四个业务弹窗 |
| `web/src/features/admin/api/unavailable-ports.ts` | 未接通回退：批次新建失败回执、批量空汇总、其余写轴 `UNAVAILABLE_WRITE` |
| `web/src/features/admin/index.ts` | 门面再导出新域类型 |
| `web/src/features/admin/ui/dialogs/redeem-batch-dialog.tsx` | 新建批次表单 + 一次性明文码回执（新） |
| `web/src/features/admin/ui/dialogs/resolve-dialog.tsx` | 单订单结算 / 退款确认（新） |
| `web/src/features/admin/ui/dialogs/bulk-resolve-dialog.tsx` | 批量勾选 + 逐条成败汇总（新） |
| `web/src/features/admin/ui/dialogs/grant-dialog.tsx` | 手工调额表单（新） |
| `web/src/features/admin/messages/{zh-CN,en-US}.ts` | 双语新文案（动作 / 弹窗 / 回执通知 / 校验） |
| `web/src/i18n/generated/registry.ts`、`boot-messages.json` | `i18n:gen` 产物（不手改） |
| `web/src/app/adapters/adapters.test.ts` | mock 能力包对齐新写方法；补批次 / 单订单 / 批量 / 调额映射断言与失败分类用例 |

## 3. 动作真实生效 / 回执证据

### 3.1 兑换码批次新建

- 前端 `createRedeemBatch(draft)` → 适配器 `POST /billing/admin/redeem-batches`，body `{microcredits, count, note: note ?? ''}`。
- 后端 `Wallet.CreateRedeemBatch` 生成唯一码，成功响应 `{batch}` 携带 `Codes: codes`；响应头 `no-store`（本轮补）。
- 前端回执 `RedeemBatchCreateResult`：成功分支 `{ok:true, key:batch.ID, revision:null, codes:batch.Codes ?? []}`。明文码只在回执态弹窗展示一次；关闭（`dismissCreateBatchResult`）后弹窗态清空，不进批次列表 / 单码抽屉回显；提交成功后重读批次列表。
- 失败（403 / 404 / 5xx / 网络 / 信封缺 batch）：归一为 `{ok:false, kind, message}`，Notice 展示后端 message，不造假成功与码清单。

### 3.2 单订单结算（settle）

- 前端 `resolveBillingOrder({orderId, action:'settle', amountMicrocredits, note})` → 适配器 `POST /billing/orders`，body `{action:"resolve", order_id, admin_action:"settle", microcredits, note}`。
- 金额为操作员声明金额；后端 `AdminResolve` 校验仍落在 hold 与 charge-limit 上限内，**不补扣可用余额**。弹窗预填订单实际金额、可改；本地校验金额 > 0。
- 成功回执 `{ok:true, key:order.ID, revision:null}`；成功后重读订单列表。

### 3.3 单订单退款（refund）

- 语义：**整单剩余预授权一次性退回**，金额 = 预留 `ReservedMicrocredits` − 已退 `RefundedMicrocredits`（remainder = R − A − F 口径）；后端要求退款金额等于 remainder，不等被拒。
- 弹窗金额由订单行推导只读，不提供部分退款输入；备注可选。成功后重读订单列表。

### 3.4 批量核对（resolve-batch）

- 前端勾选当前已加载订单 → 逐条 `BillingResolveDraft`；适配器 `POST /billing/admin/orders/resolve-batch`，body `{items:[{order_id, action, amount_microcredits, note}]}`。
- 结果投影：`resolved = Settled + Refunded`；`failedCount = Failed`；`skipped = Skipped`；`failed = Outcomes.filter(Status==='failed').map({orderId, message})`。逐条失败原因在弹窗内如实列出，不掩盖部分失败。
- 整批请求失败（网络 / 503 / 403）：空汇总 `resolved=0, settled=0, refunded=0, skipped=0, failedCount=items.length`，每条挂空 message，不逐条伪造成功。

### 3.5 回执 revision 口径（去硬编码）

- 基线 `billing-admin-ports.ts` 写成功回执把 `revision` 硬编码 `0`；本轮改为：
  - **手工调额（grant）**：回执 `revision = account.Version`，取自后端 `Account` 快照（billing 域唯一真实 CAS 版本字段）。
  - **订单 / 批次 / 单码**：实体均无 CAS 版本列，回执显式 `revision: null`，不用 0 冒充；`disableRedemptionBatch` / `disableRedemptionCode` 旧硬编码 `0` 一并改为 `null`。
- 成功以服务端返回为准；失败 / 部分失败按后端分类 `kind` + `message` 如实返回。

### 3.6 读轴落点说明

- `credit-operations` 配置由原 `listCreditOperations`（跨用户账本流水）改指 `listBillingOrders`（账单订单列表），与旧仓 `credit-operations-panel` 订单表 + 行内结算 / 退款 + 批量勾选 + 调额抽屉的结构对齐。
- `listCreditOperations` 读轴端口在 `AdminPorts` / 能力包中**保留未删**；如需独立流水面板，后续可单独注册表条目。

## 4. 保守选择与理由（待裁决项）

### 4.1 兑换码有效期（expires_at）——P1 债务，本轮不迁移

- 旧仓模型为批次 + 单码两级 `expires_at`，领取时校验；greenfield 当前 `redeem_codes` / `redeem_batches` 表无 expiry 列。
- 本轮**不新增迁移、不改 `ClaimCode` 领取路径**、批次新建表单不暴露有效期字段。理由：有效期是跨 schema + 领取条件 + 方言读写的独立切片，P0 验收口径只要求批次新建闭环与一次性明文码；混入 claim 路径会放大回归面。
- 预留迁移号 `00069_billing.sql`（简报 §4 分配）；旧仓两级校验口径（批次过期整批拒兑、单码过期逐条拒兑）在债务台账中登记，退出条件：迁移 + 领取校验 + SQLite 实库测试齐备后落地。

### 4.2 明文码存储模型——既有债务，本轮不重构

- 当前 `redeem_codes.code` 列按既有模型存明文（旧仓为 `CodeHash` + `CodeSuffix` 分离存储，明细不回显全码）。
- 本轮不做 hash / 后缀分离列重构；该债务归属 billing store，退出条件：存储模型评审 + 迁移 + 领取 / 禁用 / 单码读取路径对齐。

### 4.3 退款 vs 结算语义核对（与后端合同一致）

- `settle`：操作员声明金额（`microcredits`），受 hold 与 charge-limit 上限约束，不补扣可用；`refund`：整单剩余 hold（R − A − F）一次性退回，金额不等 remainder 被拒。
- 前端未实现部分退款；批量退款逐条按订单行推导 remainder，与后端 `Refund` 合同口径一致。

### 4.4 未占用 / 未改动

- 未新增后端表，未占用其他 lane 迁移号；`migrations/ownership.txt` 既有 `redeem_batches` / `redeem_codes`（billing）登记沿用。
- 未改 payment 导出逻辑；未碰 affiliate 写面（主工作区有未提交批次，按简报红线隔离）；未做 E2E。

## 5. 实测命令与结果（本机实跑）

### 后端（`backend/`）

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 通过，无编译错误 |
| `go test -race -count=1 ./capability/billing/...` | 全部通过（api / order / pricing / records / refund / store / store/internal/query / surface/http / wallet / wallet/internal；store 包含 SQLite 实库测试，193.7s） |
| `go test -count=1 ./assembly/ -run 'Billing\|Slice1\|Refund\|Wallet'` | 通过（assembly 15.3s） |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`；其余 observe 为子包导出计数 / 能力对齐建议，非准入失败 |

- 迁移测试：本轮无 SQL 变更，未跑 `./migrations/...`（简报口径“如涉及”）。

### 前端（`web/`）

| 命令 | 结果 |
| --- | --- |
| `bun run typecheck` | 通过（`tsc --noEmit --pretty false` 无报错） |
| 窄测 `bun test --isolate src/capabilities/billing/adapter.test.ts src/app/adapters/adapters.test.ts` | 40 pass / 0 fail，145 expect() |
| 全量 `bun test --isolate` | 1081 pass / 0 fail，10580 expect()（182 文件） |
| `bun run lint`（`node scripts/guard.mjs`） | 通过（876 文件）；剩余 G22a / G24 / G26 提示为基线既有债务，非本 lane 引入 |
| `bun run i18n:gen` + `bun run i18n:check` | 注册表一致（2550 keys × 2 locales） |
| `bun run build` | 通过，`dist/.vite/manifest.json` 生成；bundle 归属守卫随构建产物通过 |

### 5.1 前端窄测覆盖点

- billing 适配器：`createRedeemBatch` 解包一次性明文码清单并校验 wire body；`resolveOrder` 打 `/billing/orders` 并携带 `admin_action` / 声明金额 / 备注；`resolveOrdersBatch` 批量条目汇总；`grantCredits` 解包账户快照并保留 `Version` 真实版本。
- admin 装配：批次新建成功回执携带 `codes` 且 `revision:null`；单订单结算回执 `revision:null`；批量核对逐条失败原因投影与分类计数；调额回执 `revision=account.Version`；四类写动作失败分类归一为失败回执 / 空汇总，不伪造成功。

### 5.2 未验证环境（如实登记）

- **PostgreSQL 实库 DSN 本机未设置**：本轮后端无 SQL 变更；既有 billing 路径仅以 SQLite 实库窄测覆盖，PG 方言 / 索引 / big.Int 列读写未在本机复核。
- 并发 / 幂等 / 回滚适用项沿用基线既有测试；新增 HTTP 头与前端写轴未引入新的事务边界。

## 6. 仍 disabled / 未接 与遗留债务

### 6.1 本轮明确不做 / 后置

| 项 | 级别 | 根因 / 说明 | 退出条件 |
| --- | --- | --- | --- |
| CreditPolicy 设置表单（`GET/PATCH /admin/settings/credits`） | P1 | 后端策略合同与前台表单未固化；本轮不接 | 策略合同裁决 + 表单 + 校验 + 窄测落地 |
| auto-refund 设置表单（`auto_refund_enabled`） | P1 | 后端消费已接，但无后台表单开关 | 表单 + 策略读写闭环；与 credit policy 合并评审 |
| referral / affiliate 写面 | 后置 | 主工作区有未提交批次，按简报红线不碰 | 主工作区落定后由 affiliate lane 接线 |
| 商品目录 / 支付设置 CRUD | P2 | 不在本 lane 写面范围 | 后续独立切片 |
| payment 导出逻辑 | 不改 | 基线三条 CSV 导出已闭环，本轮不动 | — |
| E2E | 不做 | 本轮以窄测 / 装配测试覆盖 | 集成阶段统一安排 |

### 6.2 承接自上一轮 gap 报告

- **4.1 钱包流水分页**：`WalletPane` 仅首屏 20 条，未接 offset 累加 / 总条数 / 加载更多；本 lane 未处理，保留债务。
- **4.3 兑换码批次新建**：本轮已回销（前端表单 + 一次性明文码 + 重读列表闭环；后端写面基线已存在）。
- **4.4 合同口径**：批量核对上限条数、部分成功回执形态已按后端 `ResolveBatchResult` 真实投影；affiliate 枚举映射仍归 affiliate lane。
- **4.5 二次确认 / 互斥 / 审计**：结算 / 退款 / 调额弹窗已落地；弹窗互斥锁（在途禁止重复提交）与后端互斥条件 / 同事务审计的逐条对齐仍为债务，前端当前以分类化 Notice 回执呈现。

### 6.3 本 lane 新登记债务

- **D-BILL-01 有效期迁移**：`00069_billing.sql` 预留；批次 / 单码 `expires_at` 列 + 领取校验 + SQLite 实库测试（见 4.1）。
- **D-BILL-02 明文码 hash / 后缀分离**：存储模型评审与迁移，明细不回显全码（见 4.2）。
- **D-BILL-03 批量选择 UX**：当前批量核对弹窗内勾选已加载订单；主表通用复选框 / 选择状态属 generic admin 能力，本轮未下沉到 ConfigList，留待集成或后续切片。

## 7. 共享文件改动清单与冲突风险（集成合并协调）

后端：
- `backend/capability/billing/surface/http/handler.go`：仅批次新建响应头；其他 lane 若改同文件路由需按方法分支合并。
- 未改 `assembly/slice1.go`、`api/contracttest`、迁移与 ownership。

前端（共享文件，多 lane 并行，集成时按语义合并）：
- `web/src/features/admin/model/configs/registry.ts`：`redemption-codes` / `credit-operations` 两条配置的动作、intent、端口名、行内动作；冲突点为动作数组与行内动作数组的并集保留。
- `web/src/features/admin/model/ports.ts`：`AdminPorts` 四写方法；与其他 lane 新增端口按方法名并集。
- `web/src/features/admin/model/types.ts`：域草稿 / 结果类型 + 意图联合；意图联合为字符串并集，勿删他人意图。
- `web/src/features/admin/hooks/use-admin-action.ts`：弹窗态、意图路由、提交处理器；冲突点为 `openIntent` switch 分支与返回对象字段并集。
- `web/src/app/adapters/billing-admin-ports.ts`：能力 pick 与四写映射；`unavailable-ports.ts` 回退对齐。
- `web/src/features/admin/messages/{zh-CN,en-US}.ts`：新文案 key；`web/src/i18n/generated/registry.ts`、`boot-messages.json` 为 `i18n:gen` 产物，集成时以重新生成为准，不手改。
- 未改 `web/src/app/routes/route-modules.ts`（admin 装配链既有 billing → payment → fallback 透传，新端口经既有装配链流入，无需改链）。

## 8. 提交哈希

- 基线：`439b85f17`。
- 提交：
  - `57f8dfad1` fix(billing): mark redeem-batch creation response no-store for one-time codes
  - `3eec8c9f3` feat(web/capabilities): add billing write axis for batch create, order resolve and grant
  - `76187ce8a` feat(web/admin): wire billing batch create, order resolve and grant write actions
- 未合并、未推送；`web/dist/` 为构建产物，未纳入提交。
