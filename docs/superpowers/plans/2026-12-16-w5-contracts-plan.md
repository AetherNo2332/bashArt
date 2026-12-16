# Slice 1 W5 S1→S2 契约 — W5-0 可执行计划（2026-12-16）

> 只读设计产出。代码与预算一律按 PR17 worktree `F:\bashart-w1-pr\backend` @ `fff1a47`（无代码改动）。
> 基线：`go run ./scripts/arch` → `arch: OK (0 findings, no baseline, no exemptions)`（2026-12-16 实测）。
> 预算按 `scripts/arch/g1_export_surface.go` 的 G1 口径实测（非旧文档）：`billing/api 40/12`、`identity/api 40/12`、`assets/api 38/12`、`policysettings/api 19/2`、`audit/api 11/2`；`foundation/tx` 已存在（`tx.Tx{Exec,Query}` + `tx.Rows`，`foundation/tx/tx.go`）。
> 输入：PRD §D、roadmap §6–7、master W5/G1、`.s1-gap/s2-contracts.md`、W4 plan §1/§4/§9、当前代码与测试。

> **2026-12-16 更新（W5-X 已关闭）**：P0-5 已由 `feat/w5x-quote` `16273d4`（PR19）补齐——`billing.Quoter` 单入口 `Quote` 覆盖 token/fixed/per_second、image（`ImageCount` 0→1、1..20）、`fixed_request` 输入 alias → canonical `fixed`、`PriceCurrency`/`CurrencyRateMicrocredits` 快照回显；`Quote` 增 canonical `BillingMode/Quantity/UnitPriceMicrocredits` 等快照；真实 SQLite 证明 quote=hold=settle。下文 P0-5 / R3 / R-C 的“移出 W5”是 W5 当时的历史决策，现状以本更新和 `2026-12-16-w5-s2-contract-regression.md` 为准。

## 0. 一页结论

- **P0 现状（12 条，逐条实测）**：**已承载 6**（P0-1/2/3/4/7/9）、**部分 2**（P0-5 报价侧缺、P0-10 缺 S2 key）、**仍缺 4**（P0-6/8/11/12）。W5 必补 **P0-6/8/10/11/12**；P0-5 **明确移出 W5**（登记为 S2 接入前置缺口，理由见 §1/R3）。
- **W5 是“契约 + 证据”批，不是重做 W1–W4**：W5-1 无生产代码（读模型已够）；生产改动集中在 W5-2（identity control grant）、W5-3（billing `ReserveRequest.Then`）、W5-4（assets `Resource` + `PutBytes`）、W5-5（policysettings 4 个常量）。
- **预算零新增顶层符号 / 零新增 interface / 零改 guard**：billing 加 1 字段；identity 只给既有 DTO 加字段、给既有 `TargetAuthorizer` 加 3 方法、给既有 `KV` 加 1 方法（`Exists`）；assets 给既有 `ResourceManager` 加 2 方法；policysettings 加 4 常量（19→23，≤40）。详见 §2 预算表。
- **Control Grant 推荐形状**：复用 `Grant`/`Claims`/`AccessRequest` 扩字段 + `TargetAuthorizer.Issue/Verify/RevokeControlGrant`；HMAC `control_grant` kind（复用 `workergrant` key/轮换），**24h、校验可重复（不耗 nonce）**；撤销走既有 `KV` 的 `Exists` 标记；**不建 grant 表、不加 migration**；worker claim grant（5m、nonce 一次性）完全不动。
- **W5-3 真实结论**：当前 `Then` **不是 caller-owned**——是 W4 的“store 拥有事务 + 末尾回调”（`billing/store.commitNewThen` 在 `db.Atomic` 内调用）。缺的只是把 `Then` 暴露到 `ReserveRequest`（`order.Command.Then` 与 `CommitNewThen` 已就绪）。推荐 `ReserveRequest.Then func(tx.Tx) error`：billing store 开/提交事务，S2 的 task store 在回调里用 `tx.Tx` 写 `tasks/binding/idempotency`；api 不出现 `*sql.Tx`。**replay 时回调不执行**（`CommitNewThen` 已如此）：S2 用闭包本地 bool 判 replay 后按幂等键读原 Handle。
- **Lane**：2 条并行 code lane + lead（若 lead 想更快，可把 W5-4 拆成第 3 lane）：
  - `lane/w5-identity-grant`（W5-2）≈2h；
  - `lane/w5-billing-assets-settings`（W5-3 → W5-4 → W5-5）≈2h；
  - lead：W5-1 对账、assembly 接线（`identityKV.Exists`、`Deps.Keys`）、`assembly/contracttest` 假消费者、PG live、W5-6 文档/回归表、一次独立 review、一次 F3 ≈2h。wall ≈2.5h（含 F3）。

---

## 1. P0 对账矩阵（12 条，按当前代码判）

> “测试证据”只列已存在、能跑的测试名；“W5 处置”列 `已承载（只补 fake consumer）` / `W5-x 补` / `明确移出`。

| P0 | 当前状态 | 代码坐标（PR17） | 现有测试证据 | W5 处置 |
|---|---|---|---|---|
| **P0-1** 订单读模型 | **已承载（W1）** | `billing/api/contract.go:85-137` `OrderManager.Order(ctx,id)`；`:224-264` `Order`（Status/Reserved/Actual/Refunded/ChargeLimit*/UncertainReason/UsageAvailable/usage/snapshot）；`billing/module.go:216-232`；`billing/store/store.go:1200-1240` scan | `TestBillingHTTP_OrderByIDOwnerOrAdmin`；`TestQuoteSnapshot_RoundTrips`；`TestSettle_RealSQLiteMovesBalanceAndRefundsDifference` | 只补 fake consumer `TestFakeConsumer_TaskSnapshotBilling`；**不改实现** |
| **P0-2** Settle usage 分档 | **已承载（W1）** | `api/contract.go:304-311` `SettleRequest{Input/Output/Cached/CacheWriteTokens,ActualDurationMillis}`；`billing/module.go:235-245`；`billing/order/order.go:339-424`；`order/internal/logic.go:243-291,362+` `PlanSettle/tokenUsageCost` | `TestSettleUsage_ComputeTextTiers`、`TestSettleUsage_VideoUsesOutputOnly`、`TestSettleUsage_PerSecondAndFixed`、`TestSettle_RealSQLiteMovesBalanceAndRefundsDifference` | 只补 fake consumer（`Settle` 只传 usage，不传金额） |
| **P0-3** ChargeLimit 截断 + 差额退 + 状态 | **已承载（W1）** | `order/internal/logic.go:259-285` token 截断 / per_second 超限报错；`billing/order/order.go:392-421` 差额 `order_refund` + 保持 `settled`；`logic.go:62-75` 禁 `settled→refunded` | `TestSettle_CapsAtChargeLimitAndRefundsDifference`、`TestSettle_ActualBelowHoldReleasesDifference`、`TestSettle_AudioOverLimitRequiresReview`、`TestCanTransition_SettledToRefundedIsRefused` | 只补 fake consumer |
| **P0-4** 完整价格/配额快照 | **已承载（W1）** | `Order` `:241-257`（price tier/version、group、currency/rate、video 公式、参考视频、四档 token 价、unit price）；`ReserveRequest:275-298`；`store/store.go:375-430,470-510,1206-1236`；迁移 `00006/00007/00011_billing.sql` | `TestQuoteSnapshot_RoundTrips`、`TestBillingHTTP_ReserveForwardsPriceSnapshot`、`TestSettleUsage_*` | 只补 fake consumer |
| **P0-5** image/fixed_request/per_second/币种报价 | **部分 / 仍缺（报价侧）**：结算三模式 + 快照已承载；`Quoter` 仍只有 text/video | `billing/api/contract.go:174-204` `QuoteRequest` 无 `ImageCount`/`Quantity`/`DurationMillis`；`billing/module.go:167-176` 仅 `"text"|"video"`；`pricing/internal/logic.go` 只有 `QuoteText/QuoteVideo`；结算侧 `ReserveRequest.BillingMode`、`UnitPriceMicrocredits`、`SettleRequest`、`PlanSettle` 已支持 fixed/per_second | 结算：`TestSettleUsage_PerSecondAndFixed`；报价无 image 测试（`pricing_test.go` 仅 text/video） | **明确移出 W5-1..5**（R3）：W1 未做、roadmap W5-1 只要求读模型；补 image 报价需扩 `QuoteRequest` 且 `pricing` facade 方法已 3/3（需合并 `QuoteText/QuoteVideo` 或单入口），约 1.5–2h 独立小改，登记为 S2 接入前置 `W5-X`。W5-6 表按“明确移出 + 原因”记 |
| **P0-6** Reserve 加入 task 单事务 | **仍缺** | `api/contract.go:275-298` `ReserveRequest` 无 `Then`；`billing/module.go:179-205` 不设置 `order.Command.Then`；`order.Command.Then`（`order.go:116-119`）与 `CommitNewThen`（`order.go:278`、`store.go:522-550`）**已存在但只服务 admin 审计**；`store.go:527` `db.Atomic` 由 billing store 开 | W4 已有 `TestAdminGrant_WritesAuditInSameTx`（不是 Reserve）；无 Reserve+caller 回调测试 | **W5-3**：`ReserveRequest.Then` + Module 透传 + SQLite/PG 回滚测试 + fake consumer |
| **P0-7** Restore | **已承载（W1）** | `api/contract.go:113-124` `OrderManager.Restore`；`billing/module.go:266-293`；`order/order.go` restore + `PlanRestore`（`logic.go:321-340`）；`logic.go:86-90` | `TestRestore_RecomputesActualAndChargesAvailable`、`TestRestore_PerSecondNeedsDurationAndFixedUsesHold`、`TestRestore_ConcurrentTwiceChargesOnce`、`TestBillingHTTP_UsageSettleAndRestoreForwardUsageAndRequireAdmin` | 只补 fake consumer |
| **P0-8** 控制 Grant | **仍缺** | `identity/api/contract.go:33-35` `TargetAuthorizer.Authorize` 只返 error；`:121-125` `AccessRequest` 无 TargetID/OwnerUserID/Epoch；`:138-141` `Grant` 仅 `{Token,ExpiresAt}`；`:144-153` `Claims` 无 Owner/Target/Epoch/Capabilities/GrantID；`workergrant/internal/grant.go:22` TTL=5m、`:76-94` task_grant 需 TaskID；`workergrant.go:132-138` Verify 耗 nonce | `TestAuthorize_FailsClosed`、`TestAuthorize_AllowsTheLegalRequest`、`TestIssueVerify_RoundTripsAndBindsTheBody`（均为旧形状）；无 control grant | **W5-2**（§3-A） |
| **P0-9** 审计事务内 Writer | **已承载（W4）** | `audit/api/contract.go:19` `Recorder.AppendTx(ctx,tx.Tx,Entry)`；`audit/module.go:45`；`audit/journal/journal.go:61`；`foundation/audit/audit.go:33-35` `Sink`；billing `Then` 钩子（`billing/api/contract.go:364-366`、`order.go:116-119`） | `TestAdminGrant_WritesAuditInSameTx`、`TestAdminGrant_AuditFailureRollsBack`、`TestAuditStore_InsertTxCommitsAndRollsBackWithCaller`、`TestSlice1_GovernanceAuditWiredThroughRealGraph` | 只补 fake consumer `TestFakeConsumer_AuditJoinsBusinessTx`（S2 管理写用同一 `tx.Tx`） |
| **P0-10** 动态开关目录 | **部分**：W4 key 目录/CAS 已承载；S2 key 缺 | `policysettings/api/contract.go:61-76` `KeySpec`、`:81-93` 5 个常量（含 `workbench.enabled`）；`api/deps.go:42-44` `Deps.Keys []KeySpec`；`module.go:99-111` 内置 7 条、`:113-150` 合并校验、`:246-308` CAS + audit；`assembly/slice1.go:244-262` 构造未传 `Keys` | `TestSettings_CustomKeyDefinitionAccepted`、`TestSet_StaleRevisionConflicts`、`TestSet_AuditFailureIsClassifiedAndRollsBack`、`TestNew_BuiltinCatalogueIsTheDocumentedSevenEntries` | **W5-5**：新增 4 个 key 常量 + lead 在 assembly 传 `Deps.Keys`（不改内置 7 条，避免动 W4 计数测试） |
| **P0-11** assets 按 owner 读资源 | **仍缺**（`AssetCatalog.Get/AddVersion` 的 owner 读不等于 resource 读） | `assets/api/contract.go:33-63` `ResourceManager` 无 `Resource`；`assets/store/store.go` 与 `api.Store.Resource(ctx,userID,resourceID)`（`api/deps.go:59`）已有；`assets/module.go` 无 `Resource` 方法；S2 期望 `assets.Module.Resource(ctx,userID,resourceID)`（`.s2-import/.../workbench_adapters.go:305`） | 无 owner resource 读测试；相邻：`TestCatalog_OwnerScoped`、`TestDelete_RejectsForeignOwnerAsNotFound` | **W5-4**：`ResourceManager.Resource(ctx,userID,resourceID) (Resource,error)`；owner 不符/不存在统一 `ErrNotFound` |
| **P0-12** 服务端字节入库/登记/恢复 | **仍缺**（`RegisterStore` 只登记已存对象） | `assets/api/contract.go:56-57` `RegisterStore(UploadRequest)`；`assets/ingest/ingest.go:388-456` 不做 `objects.Put`；`Objects` 仅在 `api/deps.go:15-19`，S2 不能引用；`assembly/slice1.go:816`（头像）是唯一直接 Put；`assets/module.go:305-308` | `TestRegister_IsIdempotentOnUploadKey`、`TestIngest_RefusesOverQuota`、`TestCommitUsageAndResourceInsertAtomic`（均为登记语义） | **W5-4**：`ResourceManager.PutBytes(ctx, req UploadRequest, data []byte) (Resource,error)`；assets 内 `objects.Put` + 复用 quota/admit/`CommitResource`；**不做** provider 下载/512MiB/24h/7d 暂存预算（S2 task） |

**关键 P1 对账（5 条）**

| P1 | 状态 | 证据 / 结论 | W5 处置 |
|---|---|---|---|
| **P1-1** `ApplyRetryCap` / `CheckRetryEligibility` | **读模型已承载；S1 无此方法** | 全仓 `grep ApplyRetryCap|RetryCap|CheckRetryEligibility` = **0**；`billing` 只有 `Order(ctx,id)` 与 `Order` 字段。S2 `task/retry.ApplyRetryCap` 读 `Order{ID,UserID,Status,Reserved,ChargeLimitSet,ChargeLimit}` 做 fail-closed（`refunded` 仅 mediaRecovery 可续、`Reserved>0`、`requested<=maxCharge`、`requested<=ChargeLimit`）；当前大整数是 `big.Int`，S2 需适配（`s2-import-analysis` 已记）。**不要假称 billing 已有 ApplyRetryCap** | W5-1 只做 fake consumer `TestFakeConsumer_ApplyRetryCapFromOrderSnapshot`（含无订单/无上限/refunded/超限负例）；不新增 billing 方法 |
| **P1-2** `Incident` 证据 | **已承载（W1）** | `billing/api/contract.go:388-394` 已有 `ResultPersistenceFailed` / `ProviderSucceeded`；`refund` 用它排除 | `TestScan_IncidentExclusions`；无需 W5 |
| **P1-3** worker claim grant 形状 | **仍缺 / 明确移出 W5** | `workergrant` 仍只有 run_lease（RunID，5m）与 task_grant（要求 TaskID，5m，nonce 一次性）；`Claims` 无 WorkerID/Consumers。W5-2 只新增 `control_grant` kind（24h、无 nonce），不动 worker grant 行为与 TTL | 移出（S2 worker 接入另行设计）；R2 |
| **P1-4** assets 完成事务 + 素材目录写 | **部分已承载** | `AssetCatalog.AddVersion/AddRepresentation` 已实现且 owner-scoped（`assets/api/contract.go:93-105`、`module.go:427-513`、`catalog/*`）；资源/配额原子 `CommitResource`（`api/deps.go:69-73`）；`TestPin_AfterAddVersion`、`TestCatalog_OwnerScoped`。未做：task 完成与 asset/resource 的跨域单事务（S2 编排） | 移出 W5 必做（S2 用 W5-3 `Then` + `PutBytes` + `AddVersion` 编排；跨域一步失败靠 S2 重试/补偿） |
| **P1-5** 媒体恢复/离线转存形状 | **部分已承载 / 移出** | `Resource.StorageLocation`、`SwitchResourceToObjectStorage`、offload 清理已落（`TestOffload_SwitchesResourceLocation`、`TestOffloadFix_*`）；staging TTL 512MiB/24h/7d、媒体恢复状态机不在 assets | W5-4 `PutBytes` 提供登记缝；其余移出（S2 task/后续） |

> 补充：**不存在** `OrderReader`、`ControlGrant`、`ControlTarget`、`ResourceReader`；W5 也不新增。`OrderManager.Settle` 已换 `SettleRequest`，S2 旧 `Settle(orderID, amount)` 必须适配（不改回 W1）。

---

## 2. 预算量测与变更清单（实测 · 零新增顶层符号/interface）

| 包 | 现状（符号/接口） | W5 新增 | 变更后 | 等量删除? |
|---|---|---|---|---|
| `capability/billing/api` | 40 / 12（满） | 字段 `ReserveRequest.Then func(tx.Tx) error`（1 字段，0 符号）；**无新方法/类型/接口** | 40 / 12 | 不需要 |
| `capability/identity/api` | 40 / 12（满） | `AccessRequest`/`Grant`/`Claims`/`GrantRequest` 加字段；`TargetAuthorizer` +3 方法（Issue/Verify/RevokeControlGrant）；`KV` +1 方法 `Exists`；**0 新顶层符号、0 新接口** | 40 / 12 | 不需要 |
| `capability/identity/workergrant` 子包 | 7/10 符号、2/3 方法、1/1 接口 | 复用 `Issue`；`Verify` 保持只验 worker；新增 `T.VerifyControl`（第 3 个方法）；`Replay` +`Exists`（仍 1 接口）；内部 const（不导出：`controlGrantKind`、`ControlTTL=24h`） | 7/10、3/3、1/1 | 不需要（**不能再给 T 加第 4 个方法**；撤销标记写入放 identity Module） |
| `capability/assets/api` | 38 / 12（接口满） | `ResourceManager` +2 方法（`Resource`、`PutBytes`）；**0 新符号**（`PutBytes` 的 data 用独立参数，不给 `UploadRequest` 加字段） | 38 / 12 | 不需要 |
| `capability/policysettings/api` | 19 / 2 | +4 常量（`KeyWorkbenchImageEnabled`、`KeyWorkbenchVideoEnabled`、`KeyTaskExecutionTimeoutSeconds`、`KeyTaskMaxConcurrency`） | 23 / 2 | 不需要 |
| `capability/audit/api`、`foundation/tx` | 11/2；neutral | 不改 | — | — |
| `scripts/arch/**`、baseline、旧测试 | — | **不改**；仅新增测试与合同变更所需的既有 fake 方法补齐 | — | — |

**改动预算补充**
- `billing/api.Deps` 函数字段 4/4（Now/NewID/Thresholds/Facts）→ **不加**（`Then` 在 DTO 上，不是 Deps）。
- `identity/api.Deps` 函数字段 4/4（Now/NewID/Fetch/RegistrationGate）→ **不加**（resolver 不进 identity Deps，见 §3-A）。
- `api.KV` 加 `Exists` 会波及实现者：`assembly.identityKV`、`identity/api/contracttest` fixture、`identity` 及 `retention`/`surface/http`/`oauth` 测试的 KV fake（`grep TryAcquire` 可枚举）→ 由 lane A 改 capability 内 fake，lead 改 assembly。
- 不改 `policysettings` 内置目录（7 条）→ `TestNew_BuiltinCatalogueIsTheDocumentedSevenEntries` 不动；S2 key 走 `Deps.Keys`（W4 设计要求）。

---

## 3. W5 任务拆解（子任务 / lane / 依赖 / 写域 / 验收）

> 原则：一次 W5 review、F3 一次 full；每条产物可独立编译/窄测。**W5 不建任何 S2 域包/表**。

### Lane A — `lane/w5-identity-grant`（W5-2，≈2h；写域 `capability/identity/**`）

#### A1 — Control Grant 契约与实现（W5-2）
- **Files**：`capability/identity/api/contract.go`、`api/deps.go`、`module.go`、`workergrant/workergrant.go`、`workergrant/internal/grant.go`、`workergrant/*_test.go`、`identity` 相关 fake/contracttest。
- **接口（全部加在既有类型上）**：
  ```go
  // AccessRequest 追加
  TargetID string; OwnerUserID string; Epoch int64; Capabilities []Capability
  // Grant 追加（Token/ExpiresAt 保留）
  ID string; Subject string; OwnerUserID string; TargetKind string; TargetID string; Epoch int64; Capabilities []Capability; IssuedAt time.Time
  // Claims 追加（旧字段全部保留；新字段 omitempty）
  GrantID string; OwnerUserID string; TargetKind string; TargetID string; Epoch int64; Capabilities []Capability
  // GrantRequest 追加
  TargetKind string; TargetID string; OwnerUserID string; Epoch int64; Capabilities []Capability
  // TargetAuthorizer 追加（不改原 Authorize 签名）
  IssueControlGrant(ctx context.Context, principal Principal, request AccessRequest) (Grant, error)
  VerifyControlGrant(ctx context.Context, raw string, expected AccessRequest) (Claims, error)
  RevokeControlGrant(ctx context.Context, actor Principal, expected AccessRequest, raw string) error
  // KV（既有接口）追加
  Exists(ctx context.Context, key string) (bool, error)
  ```
- **语义（必须全绑定、fail-closed）**：
  - `IssueControlGrant`：先走既有 `Authorize`（principal active/user、kind 已注册、capability 封顶）；再要求 `OwnerUserID == principal.UserID`、`Owners` 为空或仅 `[principal.UserID]`、`TargetID != ""`、`Epoch > 0`、`Capabilities` 非空且 ⊆ `{read,write}`（为空可由 `Capability` 派生），principal 上限覆盖每个能力；**TTL 固定 24h**（`now+24h`，不接受更长；过期/悬空 epoch 由调用方 resolver 负责，identity 拒绝 `Epoch<=0`，不静默钳 1）；生成随机 `GrantID`（16B）；HMAC kind=`control_grant`；返回带全部绑定字段的 `Grant`。
  - `VerifyControlGrant`：校验签名/轮换 key/过期/未来签发偏差/kind=control_grant；`Claims` 的 `UserID/OwnerUserID` 必须等于 `expected.OwnerUserID`（且 expected 给出 target/epoch）；`TargetKind=expected.Kind`、`TargetID`、`Epoch` 全部相等；`expected.Capability` 与 `expected.Capabilities` 均 ⊆ claims.Capabilities；`KV.Exists("bashart:identity:control-grant:revoked:"+GrantID)` 为 true 或读失败 → 拒绝；重读 `Directory.UserByID` 要求 active；**不耗 nonce → 可重复校验**。
  - `RevokeControlGrant`：先 `VerifyControl`（`expected` 由调用方给，可复用绑定字段）；已过期 → idempotent nil；actor 必须是该 grant 的 subject/owner，或 `Role=="admin"`/capabilities 含 `admin`；写 `KV.Remember(revokedKey, ttl=ExpiresAt-now)`；写失败 → 返回错误（fail-closed）。
  - worker grant：`Issue/Verify`（run_lease/task_grant）保持 5m + nonce 一次性；`Issue` 对 `control_grant` 选 24h TTL；`Verify` 对 control kind 拒绝（防止误耗 nonce）。`workergrant.T` 方法数 2→3（到上限，撤销不放这里）。
  - **实体归属 resolver 不注入 identity**（`identity/api.Deps` 4 个函数字段已满；不加接口）：由调用方（S2 taskadapters / assembly 适配器，消费域 api 提供）解析 target owner+epoch 后放进 `AccessRequest`；resolver 失败/非本人 → 不调用 identity，直接 Denied。identity 仅对“已认证 principal + 绑定字段一致性”背书。**这是 lead 需确认的信任边界（R1）**。
- **验收**：
  - 真实实现（identity 包，fake KV + 真实 clock）：`TestControlGrant_IssueVerifyRoundTrip`、`TestControlGrant_RejectsCrossTargetEpochCapabilityOwner`、`TestControlGrant_ExpiresAt24h`、`TestControlGrant_RevocationFailsClosed`、`TestControlGrant_VerifyIsRepeatable`、`TestControlGrant_WorkerGrantsStay5mAndOneShot`、`TestControlGrant_RevokeRequiresOwnerOrAdmin`。
  - 无新 SQL/migration → 不需要 PG live（若 lead 选 DB grant 表，见 R1，则需加 migration + PG）。
  - `go test ./capability/identity/... -count=1 -race`、`go run ./scripts/arch`（层内）。assembly 需 lead 补 `identityKV.Exists` 后才全绿。
- **Timebox**：2h（含 contracttest/fakes 修补）。

#### A2 — fake consumer（lead，在 `assembly/contracttest`）
- `TestFakeConsumer_ControlGrantBoundToTargetEpoch`：只用 `identity/api`；fake `TargetAuthorizer`（或仅编译）走 issue → verify（target/epoch/capability/owner/过期/撤销负例）→ consumer 绑定字段映射到 S2 binding；断言错 target/错 epoch/错 owner/错 capability 均拒。真实语义证据以 A1 测试为准。

### Lane B — `lane/w5-billing-assets-settings`（≈2h；写域 `capability/billing/**` → `capability/assets/**` → `capability/policysettings/**`，同 lane 串行）

#### B1 — W5-3 Reserve 单事务 seam（billing，≈30–45min）
- **Files**：`capability/billing/api/contract.go`（`ReserveRequest` 加 `Then func(tx.Tx) error`，注释写 replay/rollback 语义）、`capability/billing/module.go:179-205`（`cmd.Then = req.Then`）、`capability/billing/order/order_test.go` 或 `store/atomic_sqlite_test.go`（新测试）、如需要 `api/contracttest`/fakes 补字段（字段有零值，无需）。
- **不新增方法/类型**；`order.Command.Then`、`CommitNewThen`、（`store.go:522-550`）已具备。**这是 W4 “store 拥有 tx + 末尾回调”的延伸，不是 caller 开事务**：billing store 的 `db.Atomic` 开/提交；S2 的 task store 在回调中拿到 `tx.Tx`，用自己的 SQL（自己 rebind 方言）写 `tasks/binding/idempotency`。`*sql.Tx` 不进任何 `api`。**回放语义**：`CommitNewThen` 在 `(user_id,idempotency_key)` 命中时 `created=false`、**不执行回调**（`store.go:532-535`）；consumer 用闭包 bool `wrote` 判 replay，再按幂等键读原 task Handle，比对 fingerprint（同体回放/异体冲突由 S2 判）。
- **验收（billing 实库）**：
  - `TestReserveThen_CallbackRunsAfterOrderAndHoldInSameTx`（callback 内 `tx.Exec` 写临时表 `w5_fake_tasks`；成功提交后 order/hold/task 三行都在）；
  - `TestReserveThen_CallbackFailureRollsBackOrderAndHold`（callback 写一行后返回错 → 无 order、无 ledger、无 task）；
  - `TestReserveThen_ReplaySkipsCallback`（同 user+key 第二次 → 返回原 order，callback 计数 0）；
  - `TestReserveThen_ReserveFailureNeverRunsCallback`（余额不足 → callback 计数 0，无 task）；
  - `TestReserveThen_ReplayThenSameKeyNewRequestStillSingle`（可选）。
  - SQLite 真实文件（`t.TempDir()`+`migrations.ApplyDialect`）；表 `w5_fake_tasks` 只在测试内建/删（不进 migrations）。
- **Timebox**：45min。

#### B2 — W5-4 assets owner 读 + 服务端字节入库（≈1h–1h15）
- **Files**：`capability/assets/api/contract.go`（`ResourceManager` 加两方法）、`assets/api/contracttest/contracttest.go`（`Fake`/`Domain` 补方法）、`assets/ingest/ingest.go`（新 `PutBytes`）、`assets/module.go`（`Resource`、`PutBytes` 转发）、相关 fakes/tests。
- **接口**：
  ```go
  // ResourceManager 追加
  Resource(ctx context.Context, userID, resourceID string) (Resource, error)
  PutBytes(ctx context.Context, req UploadRequest, data []byte) (Resource, error)
  ```
  - `Resource`：`store.Resource(ctx,userID,resourceID)`；不存在/他人资源统一 `ErrNotFound`；返回 `Resource`（含 Kind、Probe 字段、StorageLocation）；**ready = resource 行已存在**（行只在字节/元数据原子提交后出现）；kind 由调用方比对（S2 workbench），不新增 `CheckReference` 方法。
  - `PutBytes`：owner=req.UserID，必须 `UploadKey` 非空（幂等键；task 结果建议 `result:<taskID>:<index>`）、`data` 非空、`TotalSize` 为 0 或 `==len(data)`、Kind 默认 `"file"`；先按 `(user_id,upload_key)` 查已有 → 有则直接返回（不重写对象、不再计费）；再复用 `ingest.admit`（quota/日额/reservation 语义）→ 通过后才 `objects.Put(ctx, objectKey, data)`（objectKey = req.ObjectKey 或 `internal.ObjectKey(user,uploadKey)`）→ `CommitResource`（资源行+used_bytes+消费 reservation 同一事务）；`Put` 失败无行；`CommitResource` 失败：若并发 winner 行出现 → 返回 winner；否则 best-effort 删刚写对象（仅在无行可见时）并返回 store error。**assets 自己调 `Objects.Put`**，S2 不再持有 `Objects`。
  - 不做：`RegisterFromURL`/provider 下载（网络归 S2/provider；SSRF/预算不宜塞 W5）、512MiB/24h/7d 暂存预算、媒体恢复状态机、HTTP 路由（W5 无 S2 HTTP consumer）。
- **验收（assets 真实 SQLite，复用现有 test harness）**：
  - `TestResource_OwnerScopedRead`（本人可读含 Kind；他人/不存在 → `ErrNotFound`）；
  - `TestPutBytes_StoresObjectAndRegistersResource`（对象存储收到 Put，资源行/used_bytes/used 可见，owner 读回）；
  - `TestPutBytes_RefusesOverQuotaWithoutStoringBytes`（quota 拒 → 无对象、无行、used 不变）；
  - `TestPutBytes_IsIdempotentOnUploadKey`（重复调用只一份对象/一行/一次 used）；
  - `TestPutBytes_RejectsEmptyOrMismatchedSize`；
  - 旧 `TestRegister_*`、`TestIngest_*`、`TestCatalog_*`、`TestDelete_*` 全绿；`assets/api/contracttest` 同步。
  - 无新 SQL → PG live 归 lead 的 W5 契约测试（`TestPG_Live_AssetsOwnerReadAndPutBytes`）；如引入新 SQL 必跑 PG。
- **Timebox**：1h15。

#### B3 — W5-5 S2 settings key 常量（policysettings，≈15–20min）
- **Files**：`capability/policysettings/api/contract.go`（+4 常量，不改 `Store` 接口、不改 `KeySpec`、不改内置目录）、`capability/policysettings/module_test.go`（用 `Deps.Keys` 显式传 S2 定义的自定义 key 测试）。
- **推荐 key / 类型 / default**（**产品值不编**；名字可即改，R4）：
  | 常量 | key | Kind | Default | 校验 |
  |---|---|---|---|---|
  | `KeyWorkbenchImageEnabled` | `workbench.image.enabled` | bool | `false`（seed） | JSON bool；缺/非法 → 消费方 fail-closed |
  | `KeyWorkbenchVideoEnabled` | `workbench.video.enabled` | bool | `false`（seed） | 同上 |
  | `KeyTaskExecutionTimeoutSeconds` | `task.execution_timeout_seconds` | int | **无 default（不 seed）** | 设置时 >0；无依据的产品值留给 S2 定义（per-capability 超时）；缺失时 S2 用自己的默认或 fail-closed |
  | `KeyTaskMaxConcurrency` | `task.max_concurrency` | int | `8`（seed；旧文档全局默认 8） | 1..999（旧渠道并发边界） |
- **装配（lead）**：`assembly/slice1.go:244-262` 的 `wirePolicysettings` 调 `policysettings.New(api.Deps{..., Keys: s2SettingSpecs()})`；`s2SettingSpecs()` 以 `[]policysettingsapi.KeySpec` 一处声明（含上面 Kind/Default/Validate；放 `assembly`；不新增 capability 子包、不新增导出函数到 api）。`SeedDefaults` 会覆盖 `Deps.Keys` 中带 Default 的项（W4 既有）；自定义 key 不覆盖内置、不可前缀。
- **验收**：`TestSettings_S2CustomKeyDefinitionsAccepted`（capability 门面单测：4 个定义能构造、错类型/越界拒绝、不覆盖内置）；lead：`TestSlice1_S2SettingsCatalogue`（真实 SQLite：构造→seed→admin 改值→读回；`workbench.image.enabled=false` 默认关闭；缺 `task.execution_timeout_seconds` 读回 absent）。fake consumer：`TestFakeConsumer_WorkbenchSwitchAccepted`（只 import api：读 `Get(key)`→bool 解码；missing/错类型/false 均 fail-closed）。
- **Timebox**：20min。

### Lead — W5-1 对账 + 装配 + W5-6（≈2h，见 §4/§5）
- W5-1：无生产代码；确认 §1 字段；补 `TestFakeConsumer_TaskSnapshotBilling`、`TestFakeConsumer_ApplyRetryCapFromOrderSnapshot`。
- 装配：`assembly/slice1.go` 的 `identityKV.Exists`、`wirePolicysettings` 的 `Keys: s2SettingSpecs()`；assembly/各测试 fake 补齐 `api.KV.Exists`。
- W5-6：`assembly/contracttest/` 假消费者包、`docs/API.md`、回归表、PG live（`assembly/pg_live_w5_test.go`）、review、F3。
- PG live 最小集合：`TestPG_Live_ReserveThenRollback`（真实 PG：callback 写失败/trigger 注入 → order+ledger+callback 行全回滚；成功三行同现）、`TestPG_Live_ControlGrantRoundTrip`（若 KV 用内存 fake 则非 SQL；用 assembly 真实 KV 可省）、`TestPG_Live_AssetsOwnerReadAndPutBytes`。任何新 SQL 才强制 PG；ReserveThen 复用现有 SQL，仍按 PRD 跑 PG 证明事务。

---

## 4. W5-6 回归表草案（`s2-contracts` 12 条 P0）

> 列 = 状态（W5 后）→ api 坐标 → fake consumer 测试名 → 属性。`属性`：`S2-ADAPTER` = S2 接入改 adapter/适配语义；`DECISION` = 已拍板/移出；`W5` = W5 交付。
> 假消费者位于 `backend/assembly/contracttest/`（package `contracttest`，新目录，只含 `_test.go` 亦可；运行 `go test ./assembly/contracttest -run 'TestFakeConsumer' -v`）。

| P0 | W5 后状态 | api 坐标 | fake consumer 测试 / 可执行检查 | 属性 |
|---|---|---|---|---|
| P0-1 | 已承载 | `billingapi.OrderManager.Order`；`Order` 全字段 | `TestFakeConsumer_TaskSnapshotBilling`（charged/refunded/uncertain 三个子例） | S2-ADAPTER（big.Int→S2 数字、`Billing{Status,Amount,Charged,Refunded}` 映射：Amount=Reserved、Charged=Actual、Refunded=Refunded） |
| P0-2 | 已承载 | `billingapi.SettleRequest`、`OrderManager.Settle`、`Order.Input/Output/Cached/CacheWriteTokens` | `TestFakeConsumer_TaskSettleSendsUsage`：fake `OrderManager.Settle` 捕获 usage（不是金额） | S2-ADAPTER（S2 调 `SettleRequest`，不是旧 `Settle(order,amount)`） |
| P0-3 | 已承载 | `Order.Status/Actual/Refunded`；`PlanSettle`；`RefundedMicrocredits` 差额 | `TestFakeConsumer_BillingChargeLimitAndDifference`：settled 且 Refunded>0 时仍读成功结算 | S2-ADAPTER（不用 `Refund` 退差额；读 `RefundedMicrocredits`） |
| P0-4 | 已承载 | `Order` price snapshot 字段（`:241-257`） | `TestFakeConsumer_OrderPriceSnapshotComplete`：逐字段非零/currency 断言 | S2-ADAPTER（Reserve 前从 logicalmodel/quote 填 `ReserveRequest`） |
| P0-5 | **明确移出**（S2 前置缺口 `W5-X`） | 缺：`Quoter`/`QuoteRequest` 无 image/fixed_request/per_second 报价；结算侧已支持三模式 | —（检查：`grep -n '"image"' capability/billing/module.go` = 无；回归表记决策 R3） | DECISION（移出原因：W1 未做、W5-1 仅读模型、pricing facade 3/3 方法预算） |
| P0-6 | **W5 交付（W5-3）** | `billingapi.ReserveRequest.Then func(tx.Tx) error`；`CommitNewThen`；`foundation/tx` | `TestFakeConsumer_ReserveJoinsCallerTransaction`（fake OrderManager 在成功路径调用 `Then(fakeTx)`；consumer 在同 tx 写 task/binding/idempotency；callback 错→整体失败；replay→按幂等键读原 Handle）→ 真实证据 `TestReserveThen_*` + PG live | W5 + S2-ADAPTER（task store 必须提供 `Insert...Tx(ctx, tx.Tx)` 并用自身 SQL；replay 判法见 §3-B1） |
| P0-7 | 已承载 | `OrderManager.Restore(ctx, actor, SettleRequest)`；`Order.Status=settled` | `TestFakeConsumer_RestoreRefundedOrder`：admin 显式 charge 才恢复；不自动二次扣 | S2-ADAPTER（S2 media recovery 只在 admin `charge` 调 Restore；`waive` 不调） |
| P0-8 | **W5 交付（W5-2）** | `TargetAuthorizer.Issue/Verify/RevokeControlGrant`；`Grant`/`Claims`/`AccessRequest` 扩展；`workergrant` kind `control_grant`（24h） | `TestFakeConsumer_ControlGrantBoundToTargetEpoch`（正例 + 跨 target/错 epoch/错 capability/错 owner/过期/撤销）→ 真实 `TestControlGrant_*` | W5 + S2-ADAPTER（taskadapters 用 issue 结果填 binding；claim 时 verify 仍需绑定期望；resolver 由消费域适配注入） |
| P0-9 | 已承载（W4） | `auditapi.Recorder.AppendTx(ctx, tx.Tx, Entry)`；`foundation/audit.Sink` | `TestFakeConsumer_AuditJoinsBusinessTx`：consumer 在 `ReserveRequest.Then` 中调 `AppendTx`；返回错 → 同事务回滚 | S2-ADAPTER（S2 管理写在同 tx 回调内 `AppendTx`；surface 无例外） |
| P0-10 | **W5 交付（W5-5）** | `policysettingsapi.Store.Get/Snapshot`；`Deps.Keys`；4 个新常量 | `TestFakeConsumer_WorkbenchSwitchAccepted`（false/true/missing/错类型；missing+错类型 fail-closed） | W5 + S2-ADAPTER（S2 workbench/task 在 assembly 构造期传入 specs；消费方自己解码 bool/int 并 fail-closed） |
| P0-11 | **W5 交付（W5-4）** | `assetsapi.ResourceManager.Resource(ctx,userID,resourceID)` | `TestFakeConsumer_OwnerReadsResource`：owner 读→kind 匹配；foreign/缺失 → 视为不可用（`ErrNotFound`）→ 拒绝引用 | W5 + S2-ADAPTER（workbench/task reference gate 比对 `Resource.Kind`；ready=行存在） |
| P0-12 | **W5 交付（W5-4）** | `assetsapi.ResourceManager.PutBytes(ctx, UploadRequest, data)`；`UploadRequest` 既有字段 | `TestFakeConsumer_TaskRegistersResultThroughAssets`：worker 结果只经 `PutBytes`（不碰 `Objects`）；错 owner/超配额拒绝；成功后 `Resource` 可读、owner/kind/配额可见；数据幂等键重放返回同资源 | W5 + S2-ADAPTER（S2 worker 结果登记改调 `PutBytes`，移除 `r.objects.Put` 直写；媒体恢复复用同入口） |

**W5-6 人工核对清单（每条可执行）**：① 表内每行或有 fake consumer 测试名+真实证据，或写“明确移出+原因+负责人”；② `go test ./assembly/contracttest -run 'TestFakeConsumer' -v` 全 PASS；③ 导入守卫测试 PASS（§5）；④ `grep -R "objects.Put" assembly` 只应命中头像与 assets 内部/测试（S2 假消费者无）；⑤ `git diff --stat` 不含新的 `capability/task|workbench|taskadapters|generation|...` 目录或 S2 表 migration；⑥ 12 行逐条勾选。

---

## 5. Fake consumer 验收策略（只 import api 能表达）

1. **位置**：`backend/assembly/contracttest/`（新建；只放测试文件或 `package contracttest` 的 `_test.go`；不建产品包，不进 `BuildSlice1`）。运行：`go test ./assembly/contracttest -run 'TestFakeConsumer' -v`。
2. **导入边界（机械强制）**：该包只允许 import：`bashart/backend/capability/*/api`（含 `api/contracttest` 如确需）、`bashart/backend/foundation/tx`、标准库/`testing`。**不得** import 任何 capability 的 `module.go`/`store`/`internal`、`assembly`、`api/deps.go` 端口（除 `tx.Tx`）。新增 `TestFakeConsumer_ImportsOnlyCapabilityAPI`：用 `go/parser` 扫本包全部 `.go` 的 import；capability 路径必须含 `/api`，foundation 只允许 `/foundation/tx`；否则 `t.Fatalf`。这样“只 import api”不是口头约定，而是测试失败条件（不改 `scripts/arch`）。
3. **假实现放哪**：`assembly/contracttest` 包内自带最小 fake（实现 `billingapi.OrderManager`/`identityapi.TargetAuthorizer`/`assetsapi.ResourceManager`/`policysettingsapi.Store`/`auditapi.Recorder`），只使用 api 类型 + `foundation/tx`（`fakeTx` 记录/执行）。`tx.Tx` 回调型 fake 可记录 `Exec` 以断言“task/binding/idempotency 都写在同一 txn 上、失败即回滚”。
4. **两层证据，不混淆**：
   - **Fake consumer 层（api-only）**：证明 S2 消费者只 import api 就能编译并表达顺序/映射/负例（快照映射、retry cap 判定、grant 绑定比对、`Then` 回调里写 task 并调 audit、`PutBytes` 调用、switch 解码）。
   - **真实行为层（实现包，SQLite/PG）**：`capability/billing/*`、`capability/identity/*`、`capability/assets/*`、`capability/policysettings/*` 的 `Test*`；`assembly` 真实接线测试；`pg_live` 的 `TestPG_Live_*`。**不把 fake consumer 当真实持久化/事务证据**；报告里分开写。
5. **不新建 S2 域**：不建 `capability/task`、`modules/workbench`、`taskadapters`、SQL 表/迁移；`w5_fake_tasks` 仅在测试内建/删（真实 SQLite/PG 测试用）；mock 的消费者逻辑只住在测试包。
6. **全量映射**：每条 P0 至少一个 `TestFakeConsumer_*` 或明确移出；W5-6 表给出名字；F3 `go test ./assembly/contracttest -run TestFakeConsumer -v` 全 PASS + 导入守卫 PASS。

---

## 6. 风险 / 需 lead 拍板（少量，均有推荐默认）

| # | 选择 | 推荐默认 | 备选/代价 |
|---|---|---|---|
| **R1** | Control Grant 形状与撤销 | **按 §3-A1**：复用 `Grant/Claims/AccessRequest` 字段 + `TargetAuthorizer` 3 方法 + `workergrant` 新 kind `control_grant`（HMAC、24h、可重复验）+ KV `Exists` 撤销标记；**不建表/不加 migration**；`RevokeControlGrant(actor, expected, raw)` 接受 raw token（owner 或 admin）；resolver 在消费域适配（identity 不注入） | ① DB grant 表：需新 store 端口（`identity/api` 12/12 接口满，只能删/并一个现有端口）+ 新 migration + PG 测试，≈+1h 且改面大，不推荐；② 只做 HMAC 不做撤销 → 不满足 PRD“撤销”，不推荐 |
| **R2** | Worker claim grant（P1-3） | **W5 不动 worker grant（5m、task-scoped、nonce 一次性）**；只做 control grant 分离；worker 级 claim token（WorkerID/Consumers）归 S2 worker 接入设计/后续，不阻塞 W5 exit | 若 W5 必须补：需新 kind + 新 Validate/TTL/字段，≈+1h，且属 P1 非 P0 |
| **R3** | P0-5 image/fixed/per_second 报价 | **移出 W5**，登记 `W5-X`（S2 接入前补）；W5 回归表按“明确移出+原因”验收；W5 不碰 `pricing` facade 3/3 方法与 `QuoteRequest`/`Quote` 契约 | 若 W5 内补：约 1.5–2h，需合并 `pricing` 导出方法或加 `Quote` 单入口 + 新测试，风险是把 W5 拉长到 4h+ |
| **R4** | S2 key 名/默认（W5-5） | **§3-B3 四个常量**：`workbench.image.enabled=false`、`workbench.video.enabled=false`、`task.max_concurrency=8 (1..999)`、`task.execution_timeout_seconds` 无 default；经 `Deps.Keys` 自定义目录（不改内置 7 条/W4 计数测试） | 若 lead 已有 S2 命名/超时产品值：现在改常量名/默认最便宜（S2 未落码）；若要求进内置目录：须同步改 `TestNew_BuiltinCatalogueIsTheDocumentedSevenEntries`（合法扩充但会改 W4 测试） |
| **R5** | W5-3 事务归属 | **`ReserveRequest.Then`（billing store 开 tx，S2 回调写 task 行）**；文档明确“不是 caller 开事务”；replay 不跑回调，consumer 以本地 bool 判重放 | 若 lead 坚持 caller-opened：加 `OrderManager.ReserveInTx(ctx, txn tx.Tx, req) (Order, bool, error)` + `api.Orders` 新方法 + store 适配 + fake 更新（≈+1h；`Tx` 由 S2 task store 的 `*sql.Tx` 包装，各域自己 rebind）；`Then` 仍可保留供 audit |
| **R6** | assets `ready`/kind 校验归属 | `Resource` 行存在=ready；`Kind` 由 S2 消费方比对；assets 不加 `CheckReference`；`PutBytes` 同时是结果登记与媒体恢复登记入口 | 若要 assets 内建 `CheckReference(kind)`：再加 1 方法/测试，非必需（S2 workbench 原本就是读后比 Kind） |

**风险**
- **R-A（identity KV 接口波及）**：`api.KV.Exists` 需同步所有 fake（见 §2）。缓解：lane A 只改 capability 内 fake；lead 在 assembly 补 `identityKV.Exists` + `memKV`/oauth fake 前 assembly 测试会红 → 合并顺序：lane A 完成 → lead 接线 → 再跑全量。
- **R-B（workergrant 方法到顶）**：`workergrant.T` 加 `VerifyControl` 后 3/3 方法，不能再加 Revoke；撤销写入在 Module + KV。若实现中需要第 4 方法，必须等量合并（如把 `Issue` 拆/合），需 lead 先批。
- **R-C（P0-5 仍缺）**：W5 完成后 S2 workbench 生图仍无法经 `billing.Quoter` 报价；S2 接入前必须补 `W5-X`，否则只能自算价（违反唯一计价）。W5 报告需明示“W5 exit 不等于 S2 E2E 可跑”。
- **R-D（replay 语义）**：`CommitNewThen` replay 不调回调；S2 若只读返回值会误判“task 已写”。测试必须锁定 `TestReserveThen_ReplaySkipsCallback` 并在 API 注释写清；S2 适配时用 `wrote` bool + 按幂等键回查 + fingerprint 比对。
- **R-E（assembly 单写者）**：`assembly/slice1.go`、`assembly/contracttest/**`、`assembly/pg_live_w5_test.go`、docs 全部 lead 写；两条 lane 不碰 assembly；lane 完成后 lead 一次接线。
- **R-F（旧测试）**：新增 `api` 字段/方法会要求现有 fake 补方法（`assets/api/contracttest.Fake`、billing/identity KV fakes）；属合同变更同步，不改断言/不放宽；报告列出 touched fakes。

---

## 7. 预算 / 时间与收尾

- **Lane 与时间盒（建议 2 并行 code lane + lead）**：
  - Lane A `lane/w5-identity-grant`：W5-2，**2h**（A1 2h；A2 归 lead）。
  - Lane B `lane/w5-billing-assets-settings`：W5-3 45min → W5-4 1h15 → W5-5 20min，**≈2h20**（同 lane 串行，文件域不重叠）。
  - Lead：W5-1 对账 20min；assembly 接线（`identityKV.Exists` + `Deps.Keys` + fakes）30min；`assembly/contracttest` 6 个 `TestFakeConsumer_*` + 导入守卫 45min；PG live 30min；W5-6 回归表/API.md/README 30min；一次独立 review 30min；F3 0.5h。**≈2h–2.5h**。
  - 可选第 3 lane：把 W5-4 从 Lane B 拆出 `lane/w5-assets`（1h15），Lane B 只留 W5-3+W5-5（≈1h），wall 可降到 ~2h；但 assembly 仍需 lead 串行。
- **不要做的事**：不做 P0-5 报价扩展（除非 lead 拍板 R3 的 W5-X）；不做 DB grant 表/migration；不碰 S2 域包/表；不新增顶层 api 类型/接口；不改 `scripts/arch/**`、baseline、旧断言；不把 fake consumer 当真实 DB 证据；不每 task 跑全量。
- **窄验证命令（各 lane 收尾）**：
  - identity：`go test ./capability/identity/... -count=1 -race`；`go run ./scripts/arch`
  - billing：`go test ./capability/billing/... -count=1 -race`；`go run ./scripts/arch`
  - assets+policysettings：`go test ./capability/assets/... ./capability/policysettings/... -count=1 -race`；`go run ./scripts/arch`
  - lead：`go test ./assembly/... ./assembly/contracttest/... -count=1`；`go test ./capability/... -count=1`（按需）；`go run ./scripts/arch`
- **F3（只一次 full）**：本地 `go test ./... -count=1` + `go test -race ./...` + `go vet ./...` + `arch` 0；VM `go test ./...`、`-race`、全部 `pg_live`（含 W5 新增）；`go test ./assembly/contracttest -run 'TestFakeConsumer' -v` 全 PASS；W5-6 12 行表逐条有证据或移出决策；README/API.md/dashboard 更新；之后 PR17 ready。
- **W5 review 一次**：只审 diff + PRD §D + 本计划 + W5-6 表；阻塞项只修阻塞；不重开 W1–W4 语义。

---

## 8. 待办勾选（执行时填）

- [x] W5-2 A1 identity control grant（lane A）— Done: 2026-12-16, commit `5e9b1ce` (lane `lane/w5-identity-grant`); `go test ./capability/identity -run '^TestControlGrant_'` PASS; report `.superpowers/sdd/slice1-w5/identity-grant-report.md`.
- [x] W5-3 B1 billing `ReserveRequest.Then`（lane B）— Done: 2026-12-16, commit `6a559dc`; `TestReserveThen_*` 4 个真实 SQLite 测试 PASS; report `billing-tx-report.md`.
- [x] W5-4 B2 assets `Resource` + `PutBytes`（lane B）— Done: 2026-12-16, commit `42ca014`; `TestResource_OwnerScopedRead`、`TestPutBytes_*`（7 个）真实 SQLite PASS; `ingest.Register(ctx,req,data)` 扩展（ingest.T 仍 3/3），assets/api 38/12; report `assets-settings-report.md`.
- [x] W5-5 B3 policysettings 4 key 常量（lane B）— Done: 同 `42ca014`; `TestSettings_S2CustomKeyDefinitionsAccepted` PASS; policysettings/api 23/2.
- [x] lead 接线：`identityKV.Exists`、`Deps.Keys`、fake 补齐 — Done: `d610c08`（s2SettingSpecs + wirePolicysettings Keys + identityKV.Exists + oauthTestKV.Exists）；`TestSlice1_S2SettingsCatalogue` 真 SQLite PASS。
- [x] `assembly/contracttest` 假消费者 + `TestFakeConsumer_ImportsOnlyCapabilityAPI` — Done: `ee8d566`、`05f90fd`、`e231845`、`d610c08`；13 个 `TestFakeConsumer_*` PASS（只 import capability api / foundation/tx / stdlib）。
- [x] PG live W5（ReserveThen / Assets owner read+PutBytes）— Done: `d610c08` 文件 + `3c68e16` 修复；VM F3 assembly pg_live **12/12 PASS**（`PG_LIVE_RESERVE_THEN_OK`、`PG_LIVE_ASSETS_OWNER_PUTBYTES_OK used=0->47`），日志 `.superpowers/sdd/slice1-w5/f3-vm-pg-assembly-retry.log`。
- [x] W5-6 回归表 + API.md + README — Done: `25327a0`（`2026-12-16-w5-s2-contract-regression.md`、`docs/API.md` §8、README W5）。
- [x] W5 review + F3 — Done: F3 local full+race+arch+vet PASS（`.superpowers/sdd/slice1-w5/f3-local.log`）；VM full+race PASS（`f3-vm-final-full-race.log`）；VM pg_live assembly 12/12 + policysettings 3/3 + assets 1/1 PASS；W5 review PASS（`.superpowers/sdd/slice1-w5/w5-review.md`，I-1/I-2/I-3 关闭于 `3c68e16`）。

---

## 9. Lead decisions（2026-12-16，W5-0 后）

- **R1 控制 Grant 形状：接受 §3-A1 推荐**。复用 `Grant/Claims/AccessRequest/GrantRequest` 扩字段；`TargetAuthorizer` 加 `IssueControlGrant`/`VerifyControlGrant`/`RevokeControlGrant`；`workergrant` 新 kind `control_grant`，TTL 固定 24h、校验可重复不耗 nonce；撤销用既有 `KV.Exists` 标记（`api.KV` 加 `Exists`）；**不建 grant 表、不加 migration**。实体归属 resolver 留给消费域适配（identity 只认证/绑定、拒 `Epoch<=0`）。
- **R2 worker claim grant：W5 不动**，5m/task-scoped/nonce 语义保持；worker 级 claim token（WorkerID/Consumers）留 S2 worker 接入另行设计（P1-3 移出）。
- **R3 P0-5 报价：明确移出 W5**，登记 `W5-X`（S2 接入前补 image/fixed_request/per_second/币种报价；W5 只认结算三模式/快照已承载）。W5 报告/回归表写“移出+原因+负责人”，W5 exit ≠ S2 E2E 可跑。
- **R4 S2 key 名/默认：接受 §3-B3**（`workbench.image.enabled=false`、`workbench.video.enabled=false`、`task.max_concurrency=8 (1..999)`、`task.execution_timeout_seconds` 无 default）；经 `Deps.Keys` 构造期注入，不改内置 7 条、不改 W4 计数测试。
- **R5 事务归属：接受 `ReserveRequest.Then func(tx.Tx) error`**（billing store 开/提交，S2 task store 在回调里写 task+binding+idempotency/audit）；文档明确“不是 caller-owned”，replay 不执行回调，consumer 以本地 bool 判重放后按幂等键回查；不新增 `ReserveInTx`。
- **R6 assets 语义：接受** `Resource` 行存在=ready、`Kind` 由 S2 消费方比对；`PutBytes` 同时是结果登记/媒体恢复登记入口；不新增 `CheckReference`。
- **Lane 切分（加速）**：`lane/w5-identity-grant`（W5-2）；`lane/w5-billing-tx`（W5-3）；`lane/w5-assets-settings`（W5-4 + W5-5，同 lane 串行）。三条均从 PR17 head 切出、写域不重叠；lead 做 W5-1、assembly 接线、`assembly/contracttest` 假消费者、PG live、W5-6、review、F3。每 lane timebox 2h。
- **W5-1**：不新增生产代码（Order 读模型/字段已够）；只补 fake consumer 的 snapshot 映射与 ApplyRetryCap fail-closed 判定（`Order` 字段）。
- **不新增顶层 api 符号/interface/迁移**；旧 fake 只按新方法/字段补齐；发现预算或守卫问题先停汇报，不改 `scripts/arch/**`/baseline。
