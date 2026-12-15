# Slice 1 回补计划 fresh-context 评审

- 评审对象：`docs/superpowers/plans/2026-12-15-slice1-business-backfill-master.md`（2026-12-15 当前版本）
- 评审方式：只读核对计划、`s1-greenfield-business-logic-gap-2026-12-15.md`、`docs/greenfield/01`、`docs/greenfield/00`、关键 `.s1-gap/*`、`backend` 源码与 `go run ./scripts/arch`；未修改计划或 backend。
- 结论口径：`ds-plan-loop` 第 4 步 + `writing-plans`。

## 结论

**需修改后，不能直接按现稿全量施工。**

- **W0** 方向正确（Provider、启动迁移、管理面鉴权、billing HTTP 鉴权），但存在 **2 个会让生产启动/测试直接卡住的缺口**：`migrations.Apply` 在默认的 PostgreSQL/pgx 路径上使用 `?` 占位符；W0 的“默认配置启动”没有可执行的 env/Redis 前提。修完必改 #1–#5 后，W0 可作为第一波开工。
- **W1–W5 目前不可直接施工**：它们只是路线图，缺少可执行的 Task/Files/Interfaces/逐步命令/验收；且 W1/W5 提议的 API 加法已经撞上 G1 的 40 符号/12 interface 预算，T1.6 的开关接线又撞上 G4 的 4 个函数字段上限。
- **测试改动清单严重不全**：按现稿改，W0 三个 surface handler 的旧测试、W1 的 billing contracttest/order/refund 旧测试、`migrations_test.go` 的 5 个硬编码迁移、W2 的 `Register` 调用点都会变红；计划只点名了其中一两个。

## 必改

### 1. G1 预算已经满了：W1/W5 的 API 加法按原文会直接变红

**原文（T1.1、T1.3、T5.2、T5.4）**

> T1.1：`api.Usage{...}`；`SettleRequest{OrderID string; Usage Usage; ActualMicrocredits big.Int? …}`
> T1.3：`OrderManager` 增 `Order(ctx,id) (Order,error)`（或独立 `OrderReader`）
> T5.2：`identity` 新增 `IssueControlGrant` ...；`ControlTarget{...}`
> T5.4：按 owner 读 resource 的 `ResourceReader`
> Global Constraints：所有修复必须同时过 G1–G7（零 baseline、零豁免）。

**核对**

- `billing/api` 当前是 **39/40 导出符号、12/12 interface**，并且全仓没有 `Usage`、`SettleRequest`、`OrderReader`（`rg` 0 命中；`billing/api/contract.go:52-65,138-157`）。按 T1.1 新增 `Usage` + `SettleRequest` 两个类型即 **41**；T1.3 若新增 `OrderReader` 即 **第 13 个 interface**。
- `identity/api` 当前 **40/40 符号、12/12 interface**（34 个类型 + 6 个错误变量，含 12 个 interface）。加 `ControlGrant`、`ControlTarget` 任意一个新类型都会超过 40。
- `assets/api` 当前 **37/40 符号、12/12 interface**；T5.4 新增 `ResourceReader` 是第 13 个 interface。
- `pricing` 子包是 **9/10 符号、3/3 导出方法**（`QuoteText`/`QuoteVideo`/`CombineMultiplier`，`pricing/pricing.go:43-56`）；`catalog` 子包已是 **3/3 方法**（`catalog/catalog.go:69,106,123`）。T1.2 新增 `TokenPrices` 会到 10/10，再加一个导出方法就超；T3.2 的 `AddVersion`/`AddRepresentation`/`CreateFolder` 会把 catalog 变成 6 个导出方法。
- 守卫实现见 `scripts/arch/g1_export_surface.go:9-12,88-101`；`backend/ARCHITECTURE.md:71` 已写明 interface 预算已满。

**建议改法**

先补一张“每 wave 的 G1 预算表”，再定接口：

- 优先扩展现有 interface/DTO，不新增 `OrderReader`、`ResourceReader` 这类名字；能放到已有 `OrderManager` / `AssetCatalog` / `Store` 上的能力，不再造第 13 个 interface。
- 若必须新增 `Usage` / `SettleRequest`，任务里必须同时合并/删除等量符号，或把它们设计成不新增导出符号的现有 DTO 字段；`TokenPrices` 放在现有 `pricing` 下时不新增导出方法，改用现有 `QuoteText`/`QuoteVideo`/`Quote` 路径（或在任务内明确拆分/合并 facade）。
- 每个 API 改动任务的验收加 `go run ./scripts/arch`，不能等 W5 收尾才发现超预算。

### 2. `billing/api.Deps` 的函数字段已 4/4：`auto_refund_enabled` 和 D8 的 key 注册没有注入位

**原文（D8、T1.6）**

> D8：policysettings 的 key 目录从“硬编码 4 key”改为可注册 key + validator，各域在 assembly 注册。
> T1.6：接 `auto_refund_enabled`（缺失/非法 fail-closed，或按产品决定默认关闭）。

**核对**

- `billing/api/deps.go:124-151` 明确是 **8 个窄口 + 4 个注入纯函数**：`Now`、`NewID`、`Thresholds`、`Facts`，正好占满 G4 的 4 个函数字段上限。
- `scripts/arch/g4_no_global_state.go:77-91`：同一 struct 第 5 个函数字段（含命名 func 类型）即报 `detailFuncBag`。再加一个新的 interface 字段又会成为 `billing/api` 第 13 个 interface（见 #1）。
- 当前 `wireBilling` 只接收 `Thresholds`，并不接收 policysettings 或任何开关读取端口（`assembly/slice1.go:368-396`）。

**建议改法**

在 W1 开工前把开关的注入形状写死，且不碰 5 函数字段/13 interface：

- 可把开关并入现有 `Thresholds` 结构/解析函数（`Thresholds` 本身已经是注入函数），让 assembly 的 resolver 从 policysettings 读取并填值；或
- 扩展现有 `Patrol`/`Backoff` 端口来承载它。不要新增 `Settings func(...)` 字段或第 13 个接口。
- D8 的“各域注册 key”同理：不要做运行期全局可变注册表（与 G4 的无全局状态/无后置注入冲突）；在 assembly 构造期把 key 定义交给 policysettings，并递增做 G1/G4 验证。

### 3. W0 Task 0.2 在默认 PostgreSQL 上建不了表；多实例同时启动还抢账本

**原文（T0.2 及验收）**

> OpenDatabase 成功后、BuildSlice1 前：`if err := migrations.Apply(ctx, db); err != nil { ... }`
> 测试：真实 SQLite 临时文件；断言 `schema_migrations` 有 `00001..00005`、五张表、再调第二次不报错。

**核对**

- `migrations/migrations.go:145-148` 直接执行 `INSERT INTO schema_migrations ... VALUES (?, ?, ?)`，没有像各 store 那样调用方言 `Rebind`；`Apply(ctx, db)` 也不接收 dialect。
- `config.go:67` 默认数据库驱动是 `postgres`；`database.go:71-77` 把它归一为 `pgx`；pgx stdlib 使用 `$n` 占位符。生产默认路径会因 `?` 在启动时失败，而 W0 只测 SQLite，看不到。
- `migrations_test.go` 只有 SQLite；当前 `Apply` 先在事务外读已应用版本（`:95-111`），再逐个文件开事务（`:134-155`），没有跨实例锁；两台实例同时启动可能同时插入 `schema_migrations` 同一 version，后写者撞唯一键。
- 这直接违背 `00-overall-construction-map.md` 的多实例基线，也让 W0 “生产默认配置成功”的结论不成立。

**建议改法**

- 给 migrations 加方言参数/placeholder rebind（或使用 PG/SQLite 都可执行的写法），并加 PostgreSQL 路径测试（无 PG 服务时至少对占位符/渲染做单测；有 CI PG 就加真实 Apply 测试）。
- 给 `Apply` 加多实例启动保护（advisory lock 或对唯一键冲突的幂等重试/复核），并加并发启动测试或至少写清约束。
- W0 acceptance 写成“SQLite 与 PostgreSQL 两种方言路径通过”，不要只写 SQLite。

### 4. W0 “默认配置 + SQLite 空库启动”不可复现；缺 Provider 的旧负例覆盖也不存在

**原文（T0.5、T0.1）**

> T0.5：SQLite 空库 + `LoadConfig` 默认配置的 `BuildSlice1` 成功；`/healthz` 200。
> T0.1：补一个 `assembly` 测试 `TestBuildSlice1_ProductionShapedDepsStarts`，证明缺 Provider 会在 `payment.New` 失败已由既有行为覆盖（可删/保留为负例）。

**核对**

- `config.go:55` 的签名是 `func LoadConfig(lookup func(string) string) (Config, error)`，不是 `mapLookup` 类型；默认驱动是 `postgres`，`BASHART_DB_DSN` 默认为空（`:67-68`），`Redis.Addr` 无默认（`:74-75`）。
- `NewRESPClientFromConfig` 在 `Addr == ""` 时直接报错（`resp.go:302-305`）；`run()` 必须先成功 `OpenDatabase`（会 ping）和构造 Redis（`main.go:43,53`）。因此“LoadConfig 默认值 + SQLite 空库”不能同时成立；不配 env 连 Redis 都过不去。
- `slice1_wiring_test.go:236-255` 的负例表只有 `no database/no kv/no objects/no local/no outbound/no providers`，**没有 no provider**；正例在 `:199` 手动传了 `"test-provider"`。所以“缺 Provider 已由既有行为覆盖”是错的。

**建议改法**

- 把 W0 的手测命令写成明确 env 列表（例如 `BASHART_DB_DRIVER=sqlite`、`BASHART_DB_DSN=<file>`、`BASHART_REDIS_ADDR=<addr>`，其余默认），或改为提供一个注入 fake KV 的启动集成测试；把“默认配置”改称“除 DB/Redis 连接参数外的默认值”。
- 在 0.1 的 `TestSlice1_WiringFailsClosedOnMissingPorts` 表里加 `{"no billing provider", func(d *assembly.Slice1Deps) { d.Billing.Provider = "" }}`，断言 error 来自 `payment.New` 的 `Deps.Provider is required`（`billing/payment/payment.go:90-92`）。
- `TestBuildSlice1_ProductionShapedDepsStarts` 不要用 `testDeps` 的 `zeroDB`/`memKV` 来证明“可启动”；至少一组真实 SQLite + 已 `migrations.Apply` 的正例。

### 5. W0 认证改造会让三个 surface handler 的旧测试全部变红，但只留了模糊的 0.5 收口，且漏掉 settings 旧断言

**原文（T0.3、T0.5）**

> T0.3：把原来 `slice1_wiring_test.go:271-277` 里“匿名 POST /admin/audit 期望 503”改为期望 403。
> T0.5：更新 `assembly/slice1_wiring_test.go` 中依赖匿名访问 admin / 零 Provider / `zeroDB` 的旧断言（不止 0.3 那一处）。

**核对**

- `slice1_wiring_test.go:271-273` 同时有 **audit POST 503**（271-272）和 **settings GET 503**（273）；`:276-277` 是 assets 的 401/404。只改 audit 不够。
- `audit/surface/http/handler_test.go:37-43` 的 `newHandler` 只传 `Recorder`，其下所有 `TestServeHTTP_*` 都用匿名请求；`New` 要求 `Authorize` 后全部要改。
- `policysettings/surface/http/handler_test.go:51-57` 的 `newHandler` 只传 `Store`；`:128-129` 的 `TestServeHTTP_WritesOneSetting` 还依赖 `X-Actor-Id` header；改为 `Authorize` 后必须改为注入 admin 并新增伪造 header 被忽略的用例。
- `billing/surface/http/handler_test.go:110-287` 的 `New(Deps{Wallet/Orders/Pay...})` 和全部请求都无鉴权；0.4 要求 `New` 对 nil `UserID`/`AdminActor` 报错，现有 helper 和每个正例都会受影响。
- “0.5 更新旧断言”如果只口头存在，0.3/0.4 结束时全量测试就是红的，违背“每 task 独立可验收”。

**建议改法**

- 把测试迁移写进 0.3/0.4 的 Steps：0.3 更新 audit/policysettings 全部旧 handler 测试；0.4 更新 billing handler 全部旧测试；`slice1_wiring_test.go:271-273` 两处都改。0.5 只保留全量 gate + 进度/证据记录。
- 0.3 的测试里明确加 `X-Actor-Id: admin` 的伪造请求，断言不会覆盖 session actor（Review Focus #4）。
- 0.4 例外列出 `POST /billing/pay/notify` 的公开测试（当前 `handler_test.go:180-209`），确保 auth 不会误伤公开回调。

### 6. W1 的 D2/D6 结算语义没有真正拍死，直接决定表结构、状态机和测试

**原文（D2、D6、T1.2、T1.3）**

> D2：按 §4.5：`Settle` 用实际 usage 算钱，超过 ChargeLimit 的部分按上限截断；`actual > reserved` 仍报错。差额 `reserved-actual` 在 Settle 内自动退，订单保持 `settled`。
> T1.2：`min(actual, ChargeLimit)`、`reserved-actual` 自动退、状态保持 settled。
> T1.3：Refund reference 用序号（`order:<id>:refund:<n>`），支持多次部分退款且 `refunded` 仅全额退完；`CanTransition` 禁 `settled→refunded`。

**核对**

- 规格自身有文字冲突：`01-slice-day0-and-w1a-spec.md:159` 明确“受 ChargeLimitMicrocredits 截断”，`:205` 又要求“超扣/超退请求报错阻断”。旧仓并非统一截断：token 路径 `finance_billing.go:192-195` 截断、`:198-199` 算差额/补扣；按秒媒体 `:269-271` 超上限直接报错。D2 的“统一截断”既不是旧行为，也会改变按秒/固定价路径的语义。
- 差额自动退款如果计入 `Order.RefundedMicrocredits`（旧仓 `finance_billing.go:219` 确实写 refund），那么 Settle 后 `Reserved-Actual-Refunded` 已为 0，`TestRefund_SecondPartialIsApplied` 只能发生在 Settle 前；如果差额不计入 `Refunded`，`CheckRefund` 的 `reserved-actual-refunded` 上限就会被绕过。计划没写“自动差额是否计入 Refunded”，也没写部分退款期间订单状态怎么变（当前 `CanTransition` 只允许 `refunded→refunded`，`order/internal/logic.go:50-64`）。
- `order:<id>:refund:<n>` 的 `n` 谁分配、是否在事务锁内递增、同一 HTTP 请求重试是否复用同一个 `n` 都没定义：靠读取已有退款数来编号会在并发下撞唯一键并静默 no-op（正是 P0-4 要修的 bug）；每次重试新取 `n` 又会重复退款。
- D2 还没说清 `min(actual, limit)` 若被截断后仍 `> reserved` 怎么办：先截断再报错，还是再截到 `reserved`。

**建议改法**

- 出一张按 `Capability/BillingMode` 的结算表：token 用量截断；per_second/fixed 超限是报错还是 uncertain；先 `min(actual, limit)` 再检查 `<= reserved`，并把结果分类写死。若沿用 §6 的“超扣报错”，明确它指请求金额直传高于预留/上限，不是 usage 封顶。
- 写清自动差额是否计入 `RefundedMicrocredits`、写不写单独 `order_refund` 流水、Settle 后还能不能 `Refund`、部分退款保持什么状态；若 `settled` 后不允许退款，把 `TestRefund_SecondPartialIsApplied` 的场景限定为“settle 前”。若差额计入 Refunded，就不要再承诺 settle 后还能二次部分退款。
- 退款序号与请求幂等键二选一并写进接口：序号在同一事务锁内分配，或 API 收 caller 提供的 `IdempotencyKey`；测试要同时覆盖“同一请求重试只退一次”“两个不同的并发部分退款都生效”“同值/不同值 settle 重放”。
- 如采用旧仓“差额 + 补扣”语义，要明确是否保留 `actual > reserved` 的补扣；目前 D2 已否决它，不能再以“按旧仓”为理由引用旧代码。

### 7. T1.1 的 legacy `NULL→0` 与 Review Focus #6 直接冲突，且没有对应验收

**原文（T1.1、Review Focus #6）**

> T1.1：新迁移加列并回填 `NULL→0`；store 的 insert/select 读写这些列。
> Review Focus #6：legacy DB 上跑新迁移：旧行 usage 为 NULL/0 时的默认必须 fail-closed 或按旧价格快照可解释，不能当免费成功。

**核对**

- `00005_billing.sql:38-50` 已有价格/视频快照列（`price_tier_id/version`、`token_price_rules_json` 等），但没有 usage 列；`api.Order`（`billing/api/contract.go:138-157`）也没有 usage 或 `usage_available/source`；`Settle` 目前只收一个 `actualMicrocredits`（`:58`）。
- 如果所有历史行的新 usage 列一律回填 0，又没有 `usage_available/source` 或旧价格快照的显式分支，旧 `reserved` 订单走新 `Settle` 会被算成 usage=0、扣 0 元并标记 settled——“旧行不能当免费成功”这条 Review Focus 没有任务承接。

**建议改法**

- 新列保留 NULL（或用默认 `usage_available=false` 的独立标记），不要把旧行抹成与“真实零用量”相同；`Settle` 对 `usage_available=false` 的 legacy 订单 fail-closed，除非调用方提供按旧价格快照解释的显式金额/路径。
- 加 `TestSettle_LegacyUsageMissingFailsClosed`（真实 SQLite + 手写旧行），并在 Review Focus #6 映射到 T1.1/T1.2 的验收；仅回填 0 不算通过。

### 8. D3/T1.6 的退款口径表述不完整，`Incident` 也装不下旧仓必须排除的证据

**原文（D3、T1.6）**

> D3：按旧仓 `repository/finance_billing_queries.go`：`reserved`/`uncertain` 不作 40m 门槛（需有 failed/cancel 与无恢复证据），仅 `running` 满 40m 才可退。
> T1.6：40m 仅 running（D3）；……`Facts` 保留 port（S1 仍 noEvidence，测试用 fake incident 走完整路径）。

**核对**

- 旧查询 `finance_billing_queries.go:73-76` 是：
  `WHERE status IN (uncertain, reserved) OR (status = running AND updated_at < now-40m)`
  **并且** `tasks.status IN (failed, cancelled)` **并且** 无 `media_recovery_json` **并且** `execution_diagnostic_json NOT LIKE '%result_persistence_failed%'`。
  所以 40m 不是“仅 running 才可退”，而是“**只有 running 还要额外等 40m**”；reserved/uncertain 在有失败/取消证据且无恢复证据时可立即退。D3 最后一句和 T1.6 的“40m 仅 running”很容易被实现成只扫 running。
- 当前 `api.Incident` 只有 `OrderID/TaskStatus/MediaRestored`（`billing/api/contract.go:223-227`）；`refund/internal/logic.go:36-42` 只检查 failed/canceled 且 `!MediaRestored`。它无法表达旧仓排除的 `result_persistence_failed`；`uncertain` + task failed + 上游已成功/结果保存失败时，现规则会误判为可自动退款。
- 旧查询 40m 判断用的是 `updated_at`，游标分页用的是 `(created_at,id)`；计划 T1.6 要同时写清两者，否则 `TestScan_OnlyRunningWaits40m` 与游标测试会不一致。

**建议改法**

- 把 D3 改成精确矩阵并保留 `TestScan_OnlyRunningWaits40m`，另加：reserved/uncertain + failed/cancelled 无 40m 即入候选；running 39:59 不入、40:00 入；media restored 不入；`result_persistence_failed`/provider 成功不入；`updated_at` 与 `created_at` 游标分别断言。
- 扩展 `Incident`（至少 `ResultPersistenceFailed`/`ProviderSucceeded` 或统一 `RefundSafe` 字段）；这属于 W1 必须落地的契约，不能留到“S2 以后再说”。即使 S1 走 fake incident，也要证明这些排除条件真的生效。

### 9. W1 漏改的旧测试很多；T1.5 还把已有字段/表当缺失，对账/导出旧缺陷没有进入验收

**原文（T1.2、W1 退出、T1.5、D5）**

> T1.2：同步改掉旧测试 `AboveTheChargeLimitIsRefused` 的期望（或改成“非法直传超额才拒”）。
> W1 退出：以上测试名全部存在且 PASS。
> T1.5：`Notification`/`PaymentOrder` 加 `TradeNo`、`PaidCents`、`Currency`（缺列则新迁移）；通知重试 15s×20/过期关单/收件箱/双向对账。
> D5：T+1 对账 / 双向对账 → 做。

**核对**

- 旧测试并非只有一个：
  - `billing/order/order_test.go`：`TestSettle_AboveTheHoldIsRefusedAndWritesNothing`（:306）、`TestSettle_AboveTheChargeLimitIsRefused`（:323，计划少了 `TestSettle_` 前缀）、`TestRefund_AboveTheRemainingHoldIsRefused`（:341）、`TestTransitions_AllowTheDocumentedPath`（:378-397，当前断言 `settled→refunded` 合法）、以及 `internal/logic_test.go` 的 `CheckSettle`/`CheckRefund` 地表。
  - `billing/api/contracttest/contracttest.go`：`reserve_and_settle_move_the_balance_once`（:549-579）期望结算 250 后 `available=600/reserved=150`；按新“差额自动退”应为 `available=750/reserved=0`。`settle_above_the_hold_is_refused`（:641-657）、`refund_above_the_remainder_is_refused`（:659-677）也假设旧的“不退差额、settled 后还能退 100”语义。
  - `billing/refund/refund_test.go` 与 `order/internal/logic_test.go` 的 15m/40m、`InFlightStatuses` 测试随 D3 改变。
- `migrations_test.go` 硬编码：`len(all)==5`（:48-59）、最后一个 version 为 `00005`（:86-92）、`COUNT(*)==5`（:104-110）。W1 任何新 `00006_billing*.sql` 都会让它红；W0 T0.2 新写的“00001..00005”断言同样会在 W1 立刻过期。应改为从 `migrations.All()` 推导。
- 字段/表事实：`PaymentOrder.Currency` 已在 `api/contract.go:237`；`Notification.PaidCents`、`Notification.Currency` 已在 `:266-267`；`payment_notifications` 表已在 `00005_billing.sql:149-160`；真正缺的是 `TradeNo`、`PaymentOrder.PaidCents`、`pay_url` 等。不要把已有列重复“新增”。
- D5 要“做”，但以下旧缺陷没有任务/验收：
  - `payment_reconciliation_runs(day)` 唯一索引（`00005:171-172`）让同日第二次 `Reconcile` 失败；`ExportCSV` 每次先调 `Reconcile`（`billing/module.go:266-270`），所以当天先对账再导出或第二次导出必败。
  - `payment.go:205-207` 对超过 `MaxExportRows`（10000）的渠道流水静默截断，旧仓是拒绝并要求缩小范围。
  - `module.go:300-309` 的 CSV 防公式注入只看原始首字节，前导空白/BOM/换行可绕过（旧仓会去空白/控制符/BOM 再判断）。
  - D5 的“双向对账/补发”没有列出任何测试名或范围；`s1-gap/billing.md:199` 本身也是待拍板，不是规格明文。

**建议改法**

- 在每个 W1 task 的 Files 里列出“必须同步改/删的旧测试名”；W1 退出条件加“全量 `go test -race -count=1 ./...` 通过”，不能只看新测试名存在。
- 迁移测试改成：`all := migrations.All()`，断言每个 version 都已应用、重复 `Apply` 不新增；再加 `Apply` 的方言/并发测试。
- T1.5 按真实 schema 校正字段清单（新增 `trade_no`、`payment_orders.paid_cents`、`pay_url` 等，并明确 partial unique index）；要么把同日多轮对账/导出、>10000 拒绝、CSV 注入、币种/tradeNo 对账、补发/local-only 全部纳入 T1.5 的测试，要么在 D5 明确把“双向对账”移出 S1 范围，不要留一个没有验收的“做”。

### 10. W2 的 `Register` 接口变化、OIDC nonce 存储、W3 的 user storage history 均没有落到写域/迁移，且会破一批旧测试

**原文（T2.1、T2.4、T3.4 及 Wave 写域）**

> T2.1：`Register`/`surface register` 加 `emailCode`,`acceptedTerms`（或等价 Ticket 流程）。
> T2.4：OIDC state Cookie……nonce 校验。
> T3.4：补三级存储回退（`storage.setting.<id>` 与 `userStorageSetting` 真查询）。
> Wave 写域：W2 只写 `capability/identity/**` + `cmd/server/infra`(mail)；W3 只写 `capability/assets/**`。

**核对**

- `identity/api/contract.go:53` 的 `Register` 是 `Register(ctx, username, email, password, displayName string)`；`contracttest/contracttest.go:45,72,88,117,120,173` 共 6 处、`identity_test.go` 多处、`surface/http/handler_test.go` 的 `fakeAuth.Register` 都按旧签名实现；W0 新写的 `assembly/admin_surface_test.go` 也直接调用 `Register`。T2.1 没有安排更新这些，也没有说明首管理员验证码如何测试（仍要保留并发首管理员测试）。
- `migrations/00003_identity.sql:61-73` 的 `oauth_states` 没有 nonce 列；`api.Provider`（`contract.go:246-255`）没有 issuer/JWKS 字段。T2.4 要绑定 nonce/iss/aud/JWKS，至少需要新列（或新表）及配置字段，但 W2 写域没有 `migrations/`，也没有 assembly 的写者安排。
- 全 schema 没有 user storage setting id/history 字段；assets 只有 `user_storage_grants`/`user_storage_states`（`00004_assets.sql:89-101`）。`assembly.userStorageLookup` 目前恒返回 false（`slice1.go:728-732`）。W3 只写 `capability/assets/**` 无法建立第二级数据源，也无法改 assembly 的注入。

**建议改法**

- W2 要么保留旧 `Register` 方法并新增带 ticket 的注册入口（兼容旧测试），要么一次性列出所有调用点/旧测试/首管理员夹具的改法；不要只在 T2.1 写“加字段”。
- 给 W2 补 `migrations/` 写者和 OIDC nonce 列、Provider 配置字段的明确设计；给 W3 补 user history 的表/字段 owner（identity 或 assets）与 assembly 写者；若决定删掉第二级，就写明“S1 只有 System 回退”，删除“真查询”要求。
- `T2.6 "其余 P2"` 必须逐条列任务/验收，否则建议移出本轮，不要作为 catch-all。

### 11. “W1/W2/W3 并行”与写域/运行时调度矛盾；维护循环漏了支付和 probe

**原文（并行纪律、T1.6、T2.2、T3.4、T3.5、T4.4）**

> 并行纪律：`assembly/**` 与 `cmd/server/**` 的所有修改集中由 W0/W4 一个写者串行收口；W1/W2/W3 文件不重叠可并行。
> T2.2：`main.go` 传给 `IdentityDeps.MailSender`。
> T3.4/T3.5：userStorageSetting 真查询；assembly 挂 `/assets/...`。
> T4.4：RunOnce/Run（identity Sweep 1h、deletion 15s、offload 30s）；billing Patrol 15m 与 ScanRefunds 接。

**核对**

- W1 T1.6 的 `auto_refund_enabled` 需要给 `wireBilling` 加 policysettings/开关参数（`slice1.go:368-396` 没有）；W2 T2.2 要改 `main.go:85-101` 传 `MailSender`（`IdentityDeps.MailSender` 已在 `slice1.go:89`）；W3 T3.4/T3.5 要改 `userStorageLookup`（`slice1.go:728-732`）与 assets 路由（`slice1.go:192`）。这些都不在 W1/W2/W3 的写域里，与“assembly 只由 W0/W4 写”的并行纪律直接冲突。
- T4.4 的 job 清单没有 T1.5 的支付通知重试（15s×20）、过期关单、T+1 对账/导出；也没有 T3.4 的 `BackfillProbe` 调度。T1.5 的表/循环即使实现，也无人调度，属于“缺了会卡住业务闭环的步骤”。
- T4.1/T4.5 给 `audit.Entry` 加 `Reason/RequestID/TraceID`、给审计表加列需要新迁移，但 W4 写域没有 `migrations/`，也没安排 `ownership.txt`；D7 的同事务 Writer 需要跨 store 的 tx 类型，计划中的 `Writer（带 tx 的窄端口）或 Recorder.AppendTx(ctx, tx, Entry)` 没有定义 `tx` 是什么、谁能构造，按 G3/G5 不能把 `*sql.Tx` 裸露进 api/。

**建议改法**

- 把“assembly 集成”设为每个 wave 的显式 task（同一写者串行，或依赖前置集成 task），不要宣称 W1/W2/W3 文件完全不重叠、可任意并行。
- T4.4 补全 job 表（payment notify retry/expiry/reconcile、BackfillProbe、deletion/offload、Sweep），每个 job 写频率、lease key、超时、失败退避和测试；不做的明确标“S2 延后”。
- W4 写域加 `migrations/**` 和 `migrations/ownership.txt`（若新增表则登记）；T4.1 先定义 neutral Tx/Writer 契约及其允许的实现包，再写 `AppendTx` 签名。

### 12. “假端口/伪造 granted” 的漏洞没有被验收堵死；`guard_test` 也不是实际挂 `granted` 的地方

**原文（验收与证据、W3 T3.1、T1.4）**

> 任何测试若需要“超容/已超限/过期”这类状态，必须用真实 store 行构造，不能用 `granted:1<<40` 之类的假值绕过；`guard_test` / `contracttest` 里手填豁免值的旧用例要随 W3 改掉。
> W3 退出：至少 `TestIngest_RefusesOverQuota`、`TestDeleteReclaimsUsedBytes`、`TestProbe_BackfillUpdatesRows` 全绿。

**核对**

- `granted:1<<40` 实际在：`assets/api/contracttest/contracttest.go:573,615`、`assets/module_test.go:65`、`assets/quota/quota_test.go:172,187,207,251`、`assets/quota/internal/logic_test.go:35`（`no_grant_means_unlimited`）、`assets/store/store_sqlite_test.go:862`。`assets/surface/http/guard_test.go:15-25` 只有 `fakeQuota{status:...}`，没有 granted 字面量；计划点错了文件。
- W3 T3.1 只给测试名，没有要求这些测试跑在真实 SQLite/store 上：一个总是拒绝或总是放行的 fake `QuotaChecker` 就能让 `TestIngest_RefusesOverQuota` 通过；`TestCommitUsageAndResourceInsertAtomic` 也可以用内存 fake 通过，无法证明 `resources`/`user_storage_grants`/`upload_reservations` 真正原子。W1 T1.4 的“可失败 port/trigger”若不落到 `billing/store/sqlite_test.go`，同样只能证明纯函数。
- 计划没有明说 `granted=0` 的新语义与 `Grant` 写入路径（`Grant 端口 / admin API` 是二选一）；如果继续把 0 当无限，或没有默认 seed/注册时 grant，真实用户上传会全拒或继续无限，两个方向都没有验收。

**建议改法**

- 至少每个域指定一个真实 SQLite 文件级测试，断言数据库行（无 orphan order/ledger；`used_bytes`、`over_limit_since`、`user_storage_grants`、resource 行；支付入账只一行）；不能用 `testDeps` 的 `zeroDB`/`memKV` 冒充正向验收。
- 把上述 `1<<40`/`no_grant_means_unlimited` 用例逐条列为 W3 待改；用有限 grant（如 1000 字节）经 `Grant` 写路径创建，或明确默认额度数值及写入时机（注册/种子/admin grant）。
- 让 `TestIngest_RefusesOverQuota` 同时断言“拒绝后没有新增 resource、没有移动字节、used 不增”；`TestCommitUsageAndResourceInsertAtomic` 用真实事务/故障注入验证任一步失败后无半行账。

### 13. W1–W5 尚未达到 `writing-plans`/`ds-plan-loop` 的可直接施工标准

**原文（头部声明与 W1–W5 写法）**

> 本文件是总图 + 可立即开工的 W0 施工单。W1–W5 给出文件、接口、行为验收点；每个 wave 开工前，由执行人……再展开成带 checkbox 的独立计划。
> T1.4：一处列出 `ReserveAtomic`、`SettleAtomic`、`RefundAtomic`、`CreditPaymentAtomic`、`RedeemAtomic`、`ReferralAtomic` 六个组合方法。
> T1.5：一行包含回调校验/商品与 storage 权益/通知重试/过期关单/收件箱/对账。
> T2.6：“其余 P2”；T3.4：“按 S1 范围”；T4.1：“Writer ... 或 Recorder.AppendTx”；W5：“S2 可按 api 实现”。

**核对与缺口**

- `writing-plans` 要求每个 task 有精确 Files/Interfaces、每个 step 一个动作、有可运行命令和可验证输出；当前 W1–W5 没有 checkbox、没有逐步命令/期望；多处“或/等价/按范围/其余”把实现决定推给执行人。W5 的退出条件“消费点无 blocker / S2 可按 api 实现”是主观判断，不能作为验收。
- `ds-plan-loop` 要求约 3–10 个 step、每步有 check；当前 W0 的 0.5 把多个门禁/手测/记录塞在一个 Step 列表里，0.1 的“可删/保留为负例”也不是唯一可判定动作。
- 计划有 `## Global Constraints`、`## Review Focus`、W0 可勾选 checkbox、Header/Goal/Architecture/Tech Stack/Spec，这些符合；缺少的是 W1–W5 的 step checkbox、Interfaces 精确度、每步 acceptance、测试文件/命令，以及 Review Focus 每条的 owning test（尤其 #6 无任务）。
- 粒度：T1.4（六个原子写）、T1.5（支付运行面整片）、T3.4（probe/转码/存储/offload）、T3.6（引用仲裁+清理）都过粗；0.5 是把已知红测试拖到收口，属于过细且错误的拆分。

**建议改法**

- 在总图里把 W1–W5 明确标为 roadmap，而不是“可立即施工”；每个 wave 开始前按 `writing-plans` 展开独立计划，至少把 T1.4/T1.5/T3.4/T3.6/T2.6 拆成单一职责 task；每个 task 给出失败测试名/断言、实现接口、运行命令、PASS 期望、旧测试改动。
- Review Focus 六条逐条映射到 task/test 名；新增 legacy usage、result_persistence_failed、`X-Actor-Id` 伪造、真实 SQLite 原子性四类测试。
- W5 每条契约配一个可编译的 fake consumer 测试（放在 assembly 或 api/contracttest），并把 `docs/legacy-s1-2` 的消费点检查表做成可勾选清单；否则 W5 不能验收“无 blocker”。
- 0.1/0.2 可保持两个独立启动任务；0.3/0.4 共享 auth helper 但各自把旧测试改到绿；0.5 只保留总门禁/证据记录，不承接功能修复。

## 建议

1. **D4 的出处要改准**：规格 `01` 仅明文写“未知参考时长默认 15_000ms”（:158）；`1024×1024` 来自当前代码 `pricing/internal/logic.go:22-24,59` 与 `api.QuoteRequest` 注释（`:107-109`），不是 §4.5 明文。旧参考视频文件位于 `internal/billing/video/reference.go`（不是 `billing/video/reference.go`）。D4 结论本身可用，文字要改准。
2. **D9 的 24h 可核对**：旧 `taskadapters/canvas/authorizer.go:61`、`drama/authorizer.go:63` 确实是 `24 * time.Hour`；保留 D9 时注意 identity API 预算（#1），控制 Grant 类型必须复用现有 `Grant`/`Claims` 或先腾预算。
3. **D5 的建议二选一**：把“T+1 对账 + 通知重试/关单 + 同日常规幂等 + 导出上限/注入”作为 S1 必做并补测试；或把整个支付运行面（含双向对账/补发）标为 S2 依赖。当前“做”但没有对应验收和 worker 调度，不建议。
4. **D7 不要把 `tx` 留成 `any`/未定义接口**：先定谁拥有事务、跨域 tx 如何表示（G3/G5 下 `api/deps.go` 的端口不能被别的域引用）；否则“同事务审计”会做成后置或绕过守卫。
5. **D8 的 key 注册**：优先做成构造期不可变目录；运行期 `RegisterKey` 会产生共享可变状态/并发竞态，也会让 G4/G1 更难过。至少要写并发读写测试和默认值/validator 表。
6. **T1.6 的退避表述**：`assembly.billingBackoff.Load` 在过期时返回 `(zero,false,nil)`（`slice1.go:405-418`），而 `refund/internal/logic.go:85-97` 已把 `!found` 当作起始间隔返回 `backoffBase`。这不是单独的 bug；旧仓用进程内 map 保留 attempt 次数（`billing/order/refund.go:115-133`），所以过期后再次失败会从上次 delay 继续翻倍。若要做到旧语义，需要持久化 attempt/delay 或更长 TTL，不能只改 `Load` 的返回值；若只要求回退起始间隔，当前 `!found` 路径已经如此，需在计划里二选一并改测试。
7. **W0 T0.2 的测试别重复造 5 表清单**：直接复用 `migrations_test.go` 的 `All()` 遍历 + `Apply` 幂等测试；否则 W1 加迁移时两处一起坏。
8. **0.4 的 `ledger` 缺 `user_id`**：当前 handler 要求 query `user_id`（`handler.go:68-72`），计划改成默认自己；把这一行为变更列进旧测试改动（`TestServeHTTP_LedgerRejectsBadPagination` 第一条无 `user_id` 请求当前期望 400）。
9. **提交步骤**：计划正确指出当前目录不是 git checkout；W0 的 5 个 Commit step 在没有 git 前不可执行，应先明确“每个 Task 一个 diff/哈希基线”替代命令，不要把 `git commit` 写成可勾选验收。
10. **时间/环境**：W0 没定义启动时 `BASHART_GRANT_KEYS`/`BASHART_DESCRIPTOR_KEY` 的默认策略（W4 才处理），若 W4 选择“生产缺失即失败”，会再次改变 W0 的启动验收；两处要在同一表中写清。

## 核对过的事实

| 文件 / 位置 | 实际 | 与计划的关系 |
|---|---|---|
| `cmd/server/infra/config.go:16-25,55-68,74-75` | `Config` 无 `BillingProvider`；`LoadConfig(func(string) string)`；默认 `Driver="postgres"`、DSN 空、`Redis.Addr` 空 | T0.1 需新增字段；T0.5“默认配置 + SQLite”不成立；测试需自备 lookup 函数 |
| `cmd/server/main.go:85-101,53,106-134` | `BuildSlice1` 无 `Billing`；`migrations` 未调用；必须先过 Redis、DB；只起 HTTP server | 计划 W0 的起点正确，但启动前提需与环境/依赖一致 |
| `assembly/slice1.go:164,171-172,192,368-396,405-418,449,728-732` | audit/policysettings 路由裸挂；assets 只有 guard；`wireBilling` 无 policy；`billingBackoff.Load` 过期 false；`noEvidence` 恒 nil；`userStorageLookup` 恒 false | 证实 W0 缺口；也证实 W1/W3 还需改 assembly |
| `assembly/slice1_wiring_test.go:199,236-255,271-277` | 正例 `Provider:"test-provider"`；负例无 Provider；271-273 是 audit+settings 两个 503；276-277 是 assets | “缺 Provider 已覆盖”错误；W0 需改两处旧断言，不是一处 |
| `billing/surface/http/handler.go:24-58,68-72,87-99,129,133` | Deps 仅 Wallet/Orders/Pay；四个路由无鉴权；ledger 必填 `user_id`；refund/resolve 用 body actor | T0.4 的改造必要；旧测试和默认 self 行为要更新 |
| `audit/surface/http/handler.go:20-48,82-98` | Deps 仅 Recorder；POST 直接解码 `api.Entry`；`journal.Prepare` 在 `CreatedAt.IsZero()` 时取 now，并覆盖 ID（`journal/internal/logic.go:55-59`） | 0.3 的 `ActorUserID=actor`/`CreatedAt=time.Time{}` 可行 |
| `policysettings/surface/http/handler.go:23-26,60-99` | GET 匿名可读；PUT 从 `X-Actor-Id` 取 actor | 0.3 删除 header/加 Authorize 可行；旧测试依赖 header |
| `migrations/migrations.go:84-112,145-148`；`migrations_test.go:48-59,86-92,104-110` | `Apply` 无 dialect、账本 INSERT 用 `?`；测试硬编码 5 个迁移/00005/计数 5 | 默认 pgx 路径会失败；W1 新迁移会破旧测试；W0 新硬编码也会过期 |
| G1：`scripts/arch/g1_export_surface.go:9-12,88-101`；`ARCHITECTURE.md:71` | 现 `go run ./scripts/arch` = `arch: OK (0 findings, no baseline, no exemptions)`；billing 39/40、12/12；identity 40/40、12/12；assets 37/40、12/12；pricing 9/10、3 方法；catalog 3 方法 | W1/W5 的 API 新名字按原文超预算，必须重设 |
| G4：`scripts/arch/g4_no_global_state.go:77-91`；`billing/api/deps.go:124-151` | billing `Deps` 恰有 4 个 func：Now/NewID/Thresholds/Facts；`>=5` 报 G4 | T1.6 开关无法直接作为一个新 func 字段注入 |
| `billing/api/contract.go:52-65,138-157,230-271` | `Settle` 只收 `(orderID, actual big.Int)`；无 `Usage`/`SettleRequest`/`OrderReader`；`Order` 无 usage/usage_available；`PaymentOrder` 有 Currency/PayURL；`Notification` 有 PaidCents/Currency | T1.1/T1.3 是新增设计不是既有契约；T1.5 字段清单不准确 |
| `billing/order/internal/logic.go:50-64,111-124,146-173` | `settled→refunded` 允许；`CheckSettle` 两种上限都报错；`SettleDeltas` 只减 reserved；`Reference` 固定 `order:<id>:refund` | 证实 D2/D6/P0 缺口，也说明 T1.3 需要重写矩阵/引用 |
| `billing/refund/internal/logic.go:15-18,28-31,36-42,85-97`；`refund/refund.go:110-161` | InFlight 包含 reserved/running/uncertain；Recoverable 只看 failed/cancel+!MediaRestored；base 30s/ceil 30m；40m 对三者统一，age 用 UpdatedAt | D3 要按状态拆分，Incident 需补证据；退避不是只改 Load 即可 |
| `.ref-snapshot/.../repository/finance_billing_queries.go:70-77` | `reserved/uncertain OR (running AND updated_at < now-40m)` + failed/cancelled + 无 media recovery + 排除 result_persistence_failed | D3 前半句对；最后“仅 running 才可退”误读；旧查询还排除 result_persistence_failed |
| `.ref-snapshot/.../repository/finance_billing.go:192-199,219,269-271,407-530` | token 路径截断+差额+补扣；per_second 超限报错；settle 写 `refunded_amount_microcredits`；Restore 从 available 扣款、重算、清除 refunded_at | D2“统一截断”不准确；D6 Restore/差额的口径需细化 |
| `billing/payment/payment.go:168-235`；`00005_billing.sql:149-172`；`billing/module.go:266-270,300-309` | 回调无金额/币种/tradeNo 校验；`payment_notifications` 表已存在; 同日 run 唯一；>10000 静默截断；CSV 防注入只看首字节 | T1.5 的 schema/对账/导出旧缺陷需补任务与测试 |
| `identity/api/contract.go:53,86-96,219-232,246-255`；`00003_identity.sql:61-73`；`identity/module.go:214,243` | Register 旧 5 参数；`oauth_states` 无 nonce；Provider 无 JWKS/issuer；首管理员 role=admin | W2 接口/迁移/旧测试清单缺失 |
| `assets/api/contract.go:24-67`；`00004_assets.sql:89-101`；`assembly/slice1.go:728-732` | 12 interfaces；QuotaChecker 2 方法；AssetCatalog 3 方法；无 user storage setting 数据源 | W3/W5 interface 预算与 user history 数据源缺失 |
| `assets/api/contracttest/contracttest.go:573,615`；`assets/module_test.go:65`；`quota/quota_test.go:172,187,207,251`；`quota/internal/logic_test.go:35`；`store_sqlite_test.go:862`；`surface/http/guard_test.go:15-25` | 大额 `1<<40`/granted=0 无限的实际位置；`guard_test` 只有 fakeQuota status | 计划的旧值清理位置不准确，且验收未堵 fake 测试 |
| `.ref-snapshot/.../taskadapters/canvas/authorizer.go:61`、`drama/authorizer.go:63` | 控制 Grant 旧 TTL = `24 * time.Hour` | D9 的 24h 语义有旧代码依据（但 API 预算仍见 #1） |
| `pricing/internal/logic.go:22-24,59`、`pricing/pricing.go:20-56`；`billing/api/contract.go:104-109` | 15000ms / 1024×1024 是当前调用与代码口径；pricing facade 已有 3 个导出方法 | D4 数值可保留，但文献出处应写准；pricing 预算满 |

## 没时间查的点

- 没有启动 PostgreSQL/Redis 做端到端实测；PostgreSQL `?` 占位符问题依据 `migrations.go` 的代码与 pgx stdlib 约定判断，建议执行方用真实 PG 实例再确认一次。没有运行全量 `go test -race ./...`；只运行了 `go run ./scripts/arch`，当前为 0 findings。
- 没有逐条核对所有 W1–W5 拟新增测试名在旧仓/`docs/legacy-s1-2` 中的全部出处，也未逐条复核 D1–D11 的每个产品决策（D10 商品 storage/限购旧字段、D11 暂存/媒体恢复细节只抽查了缺口底稿）。
- 没有逐行审计 `docs/legacy-s1-2` 的 414 个文件或全部 `contracttest` 断言；W2–W5 的测试名/接口可行性以计划文本和关键源码为准，仍建议各自展开 wave 计划时再做一次逐任务核对。
