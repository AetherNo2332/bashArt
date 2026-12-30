> **归档头**：原路径 `docs/design/gen2/opt-ledger-2026-12-25/triage-03-data-and-contract.md`；归档日期 2026-12-28；历史分诊过程稿（只读参照）。
> **现行入口**：[`../README.md`](../README.md)（Archive 现行入口索引）；本台账现行结论入口见 [`../../opt-ledger-2026-12-25/README.md`](../../opt-ledger-2026-12-25/README.md)。
> **说明**：正文原样迁移，判断与证据保留当时口径，不作为现行判据。

# 分诊 03 · 数据与契约（2026-12-25）

> 输入：03-data-and-contract.md（OPT-D-01…04）。结论四选一：真问题 / 部分成立 / 不成立 / 需裁定；证据为只读实读。

## OPT-D-01 · 列级数据约束与 store 写语句一致性
- 结论：部分成立
- 依据：G6（迁移归属 / 跨域 FK）与 G6-sql-owner（表归属）确实只核对表级归属与外键，不解析 DDL 列约束（UNIQUE / NOT NULL / CHECK / version 乐观锁 / 软删除标记）与 store 写语句的列名、谓词一致性，静态核对盲区属实。但既有机制在运行时部分兜底：store 窄测经 `migrations.Apply` 建全量 schema（sqlite），缺列或 NOT NULL 违约会在被测试路径上失败，部分表另有 pg_live harness 跑真实 Postgres；本轮未发现已坐实的列级不一致。限定条件：未被窄测 / pg_live 覆盖的写路径上，列约束、软删除谓词与乐观锁条件没有机械核对手段。
- 证据：`backend/scripts/arch/rule.go:85`（G6 migration-ownership）、`:86`（G6-sql-owner sql-owner）；`backend/scripts/arch/g6_migration_ownership.go:34-104`（仅前缀归属 + REFERENCES/FOREIGN KEY 正则 + 表归属比对，无列约束解析）；`backend/scripts/arch/g6_migration_ownership.go:213`（g6SQLOwner 仅查表归属）；`backend/capability/task/store/store_sqlite_test.go:29`（`migrations.Apply` 全量建表后再跑 store 测）；`backend/migrations/00046_canvas.sql:21-39`（NOT NULL / version / deleted 列样例）；只读复核命令：`Select-String -Path backend/scripts/arch/*.go -Pattern 'NOT NULL|CHECK|UNIQUE'` 仅命中守卫测试夹具，无列约束核对实现。
- 影响面：全部 capability / modules 的 `store/` 写语句与 `migrations/` DDL；风险集中在未被窄测 / pg_live 覆盖的写路径。
- 建议归属：arch 守卫脚本候选新增列级约束 ↔ 写语句核对；各域 store 测试补路径覆盖。
- 优先级：P2

## OPT-D-02 · 契约漂移与生成物（跨端清单登记与手写枚举）
- 结论：部分成立
- 依据：G5-DECL-STALE 只对登记册内的清单跑陈旧检查（`declarationStaleChecks` 共 8 条），node 字段链与 drama 限额链另有前端禁手写守卫；两条活跃跨端链的三件套已落地。已知欠账均已入台账：D-CANVAS-09（前端节点类型联合未生成）、DEBT-EVENTBUS-01（无背板 / 无 contracttest）、DEBT-R02B-01（缺 manifest codegen）、DEBT-ADMIN-DECL-01 系列（审计词表 / 公告枚举 / 存储驱动枚举 / 策略三段 / 营销策略键无双端生成链）；DEBT-DECL-01 记的是陈旧检查执行者缺位（无在仓 CI，靠手工窄跑），不是清单本身缺守卫。残留缺口：① 没有机械探测去发现“新出现且未登记的跨端镜像”；② 两条链守卫之外的前端手写枚举（admin 域）目前靠台账登记 + 集合绑定测试，待中期补生成链。
- 证据：`backend/scripts/arch/declaration_stale.go:61-70`（陈旧检查登记册 8 条：node / drama / protocol / payment / provider / agent tool schema / i18n / 前端守卫自测）；`backend/scripts/arch/rule.go:84`（G5-DECL-STALE 注册描述）；`web/scripts/guard.mjs:232-233`（declaration-mirror / handwritten-limit-mirror 两条硬规则）；`docs/design/gen2/declaration-ledger.md:34`（D-CANVAS-09）、`:38`（DEBT-EVENTBUS-01）、`:39`（DEBT-R02B-01）、`:45-49`（DEBT-ADMIN-DECL-01 五组）、`:136-147`（DEBT-DECL-01 执行者缺位）。
- 影响面：跨端清单（canvas 节点声明、drama 限额、protocol / payment manifest、provider 契约镜像、agent tool schema、i18n、admin 各枚举 / 长度常量）。
- 建议归属：守卫与声明面（集成者）；admin 五组枚举归专项集成 agent；清单准入口径见 declaration-ledger §3。
- 优先级：P2

## OPT-D-03 · 契约测试覆盖率（api 接口方法 vs contracttest 断言）
- 结论：部分成立
- 依据：仓库确实没有“api 导出接口方法集合 vs contracttest 实际断言方法集”的差集统计，注册表中无此类规则；但 R5 对契约测试的定位是固定位置 + 导出 `Run(t, New)` + 由消费方调用，并不要求 contracttest 断言全部方法，方法级语义覆盖主要由各包单测 / store 窄测承担，不能把“contracttest 未断言某方法”直接等同于“该方法无测试”。实测：20 个 capability 中 19 个挂了 `api/contracttest` 并由 `module_test` 调 `contracttest.Run`；eventbus 未建 contracttest 已记 DEBT-EVENTBUS-01，其 `Publish` / `Subscribe` 由 `bus_test` 绑定；feedback 无 contracttest，6 个接口方法由 intake / resourceref / store / handler / triage 测试绑定。本轮未发现完全无测试绑定的导出契约方法。限定条件：新增 api 方法时，不会被机械提示补契约断言或测试绑定。
- 证据：`backend/scripts/arch/rule.go:65`（G3 仅约束 deps 端口引用面，无覆盖率规则）；`backend/capability/task/module_test.go:10`（`contracttest.Run(t, New)` 调用样例）；`backend/capability/eventbus/bus/bus_test.go`（`TestPublishDeliversToMatchingTopicOnly` / `TestCancelClosesChannelAndCleansUp` 绑定 Publish/Subscribe）；`backend/capability/feedback/api/contract.go:159-186`（SubmitFeedback / MyFeedbacks / PageFeedbacks / HandleFeedback / DeleteFeedback / ResourceReferenced 接口集）；`backend/capability/feedback/` 下 5 个 `*_test.go`（intake / resourceref / store / surface http / triage）。
- 影响面：全部 capability `api/` 契约面与 modules 契约包。
- 建议归属：arch 守卫候选（导出契约方法“有无测试绑定”存在性观测，非 contracttest 方法覆盖率硬门）；各能力包自测。
- 优先级：P2

## OPT-D-04 · 运行时语义不变量（并发 / 幂等 / 重试 / 取消 / 超时 / 补偿顺序）
- 结论：部分成立
- 依据：并发安全、幂等键、重试退避、取消传播、超时边界、补偿顺序属语义层，静态守卫不可判——现有 G1–G8 注册表均为结构检查，这是固有边界而非守卫盲区。主流语义轴已有窄测绑定：task 幂等唯一冲突 / 并发一胜 / 租约 epoch fence / 取消 epoch 失效 / 投递退避上限与重试恰好一次；billing 退款 / 结算 / 恢复并发各一次、失败回滚不留账、预留回滚无订单无挂起；generation 轮询超时；affiliate 记录幂等。已坐实的语义缺陷 DEBT-CANVAS-AX-01（outputs 非原子 LWW 整体覆盖）已在技术债务台账，状态待裁定 + 待修。残留：缺一份按用例梳理的语义不变量清单，个别失败路径（超时边界向上传播、退避抖动、补偿失败后的重试）未逐一绑定；覆盖面需人工分诊，不以静态扫描判定语义正确性。
- 证据：`backend/capability/task/store/store_sqlite_test.go`（`TestSQLite_UniqueConflictIsResolvedByCheckIdempotency` / `TestSQLite_ConcurrentInsertResolvesToOneWinner` / `TestSQLite_RenewLeaseFencedByOriginalEpochAndLiveWindow` / `TestSQLite_CancelQueuedInvalidatesEpochAndBlocksClaim`）；`backend/capability/task/.../delivery_test.go:112`（`TestDeliverPending_SinkFailureRecordsBackoffThenCeiling`）、`:237`（`TestDeliveryRouterRetryAfterFailureDeliversExactlyOnce`）；`backend/capability/billing/store/atomic_sqlite_test.go:244`（`TestRefund_ConcurrentTwiceAppliesOnce`）、`:384`（`TestSettle_OrderWriteFailureLeavesLedgerUntouched`）；`backend/capability/generation/store/polling_test.go:68,82`（`TestObserve_MalformedLimitTimeoutAndDone` 断言 `ErrPollTimeout`）；`docs/design/gen2/technical-debt-ledger.md:17-63`（DEBT-CANVAS-AX-01）；`backend/scripts/arch/rule.go:61-89`（注册表无语义不变量 / 失败路径规则）。
- 影响面：task / generation / billing / affiliate / eventbus / canvas writeback 等带并发、幂等、补偿语义的链路。
- 建议归属：各能力包窄测 + 域评审；语义不变量清单待人工梳理后逐条绑定失败路径；已坐实缺陷走 DEBT-CANVAS-AX-01 退出条件。
- 优先级：P2
