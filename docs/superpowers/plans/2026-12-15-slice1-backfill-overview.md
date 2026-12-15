# Slice 1 回补施工总览（确认用，2026-12-15）

> 这页是给主控确认的一页：**你确认前我没有让任何子代理开工。**
> 详细计划：`2026-12-15-slice1-business-backfill-master.md`；评审：`2026-12-15-slice1-backfill-critique.md`；D6：`2026-12-15-slice1-d6-refund-restore.md`。

## 已经锁定的口径（2026-12-15 你确认）

| # | 已确认 |
|---|---|
| D2 | 按旧仓分模式：`token` 的 ChargeLimit **截断**（`actual=min(usage算的钱, ChargeLimit)`、差额退、`supplement` 从 available 补扣）；`per_second` 超限**报错→uncertain**；`fixed` 按订单金额。截断后差价写 `order_refund` 流水、计入 `RefundedMicrocredits`，订单保持 `settled` |
| D3 | 自动退款按旧仓候选条件：`reserved`/`uncertain` 免 40m 但要有 failed/cancelled 证据；`running` 需 `updated_at` 满 40m；且无 media recovery、无 `result_persistence_failed` |
| D5 | 支付运行面归 S1：通知重试 15s×20、过期关单、同日多次对账/导出、>10000 拒、CSV 注入、金额/币种/tradeNo 核对、双向对账；真实 `yingce.payment/v1` 插件仍延后 |
| D6 | 方案 A **整笔退**（不做部分退款）；`Refund` 带 **caller 幂等键**；`Restore` **admin-only**（按 usage 重算、从 available 扣并须足额）；`settled` 后不得再 `Refund`；差额退款计入 Refunded 并写流水 |
| 其余 | D1/D4/D7–D12 按计划里的建议默认（S1.1 允许加法式修改 S1；Seedance 15000ms/1024×1024；审计同事务优先；构造期 key 目录；控制 Grant 24h；商品权益保留 storage；资产入库归 assets；user storage history 待定） |

## 这一轮的目标（In Scope）

`F:\bashart\backend` 的 Slice 1：**从"测试绿但进程起不来/主链不闭环"变成能跑、能鉴权、账实一致、identity/assets 主链可用、给 Slice 2 有契约可用。**
不改 Slice 2 的 task/generation/logicalmodel/channeladmin/provider/workbench 代码；不复活已退役目录；不动 web。

## 波次与顺序

| Wave | 内容 | 出口 |
|---|---|---|
| **W0（先做）** | ①`Billing.Provider` 注入 ②migration runner 方言(`$n`/PG)+并发幂等+启动调用 ③`/admin/audit`、`/admin/settings` 管理员鉴权 ④billing HTTP 挂载 + caller/admin 鉴权 ⑤总门禁 | 空 SQLite 库启动成功；匿名 admin 403；全量 race PASS |
| **W1** | billing 账实一致：usage 分档、截断/差额/补扣、订单读模型、Restore、原子写、支付回调/对账、自动退款、返佣 | 真实 SQLite 测试 + 全量 gate |
| **W2** | identity：注册验证闭环、MailSender/SMTP、reauth、OIDC ID Token＋state Cookie、会话快照 CAS、频控 | 同上 |
| **W3** | assets：配额账（Reserve/消费/释放、used 回收、grant、7 天门）、目录写侧、chunk 完整性、probe/转码、HTTP 入口 | 同上 |
| **W4** | 治理+运行时：审计业务接入/同事务、policysettings 校验/CAS/key 目录、配置生效、maintenance（身份 Sweep、删除/offload/probe、billing patrol/scan、支付重试/对账） | 同上 |
| **W5** | S1→S2 契约：订单读模型、控制 Grant、事务 seam、assets 读模型/字节入库、settings key；每条配 fake consumer 测试 | 同上 |

**W1–W5 现在只是 roadmap**：每波开工前必须先按 `writing-plans` 展开 task 级详细计划（文件、签名、失败测试、命令、期望、旧测试同步改）。**W0 已展开到 task 级，可直接开工**。

## 确认后怎么发子代理

1. **第一棒只发 W0**。Task 0.1→0.2→0.3→0.4 串行（它们都要改 `assembly/slice1.go` / `assembly/slice1_wiring_test.go`，并行写会冲突）；每个 Task 一个 fresh 子代理，做完有独立 reviewer 检查；0.4 后跑 0.5 总门禁。
2. W0 绿后，才开 W1/W2/W3 的 **能力包内部**并行（写域分别为 `capability/billing/**`、`identity/**`、`assets/**`）。每个 wave 的 `assembly integration task` 与 `cmd/server`、`migrations` 由同一写者串行收口。
3. 每个 wave 收尾（不是每个 task）做一次总 review + 全量 `go test -race -count=1 ./...` + `go run ./scripts/arch` = 0 findings；发现计划有误就停下来改计划，不擅自降级。

## 验收的底线（不看"单测原来还绿"）

- `cd F:\bashart\backend; go test -race -count=1 ./...` 全 PASS；`go run ./scripts/arch` → `arch: OK (0 findings, no baseline, no exemptions)`。
- 关键新行为必须用**真实 SQLite 文件**测（不是 zeroDB/memKV/fake）：
  - `TestReserve_RollbackLeavesNoOrderAndNoHold`（order insert 后 ledger 失败必须整笔回滚）
  - `TestSettle_CapsAtChargeLimitAndRefundsDifference` + `TestSettle_ActualBelowHoldReleasesDifference`
  - `TestHandleNotify_RejectsAmountMismatch` / `TestHandleNotify_TradeNoReplayCreditsOnce`
  - `TestSettle_LegacyUsageMissingFailsClosed`（legacy NULL usage 不能当 0 免费成功）
  - `TestIngest_RefusesOverQuota` / `TestDeleteReclaimsUsedBytes` / `TestCommitUsageAndResourceInsertAtomic`
- W0 的新负例：无 session 打 `/admin/*`、`/billing/*` → 401/403；伪造 `X-Actor-Id`/body actor 不生效；`Billing.Provider` 缺失有专属负例。
- 每个 Task 结束在计划文件里勾选并写：命令 + 关键输出 + 断言名。

## 不做的（这一轮）

- 不写任何 Slice 2 域代码（task / generation / logicalmodel / channeladmin / provider / workbench / taskadapters）。
- 不复活 `creationplatform` / `ecommerce` / `shortplay` / `/api/creation-runs` / `/platform/v1`。
- 不做 web、前端、Slice 3-5、`yingce.payment/v1` 真实插件、`/api/ai/custom`、ModelProbe。
- **本轮不改 `docs/legacy-s1-2` 的既有正文**（它仍是旧包业务底账；新施工计划放 `docs/superpowers/plans/`）。

## 你确认这一句即可

> **「总览确认，按 W0 开工。」**

之后我就派 W0 的子代理；每完成一个 Task 回报实际命令与结果。若你要改哪个决策，直接说编号即可（D1–D12）。
