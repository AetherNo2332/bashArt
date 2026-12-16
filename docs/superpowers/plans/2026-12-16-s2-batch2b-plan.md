# S2 Batch 2B 施工计划（2026-12-16）

> 基线：`main` `a34a36d`（PR19 W5-X + PR20 Batch 2A 已合并）。分支 `feat/s2b`，工作树 `F:\bashart-s2b`。
> 参考：`F:\bashart\.s2-import\backend`（pre-S1 快照，只读）；规范 `docs/greenfield/04-slice2-w1bc-spec.md` §2；
> W5 接入结论 `docs/superpowers/plans/2026-12-16-w5-s2-contract-regression.md`（P0-1..11 的 S2-ADAPTER 列）。

## 范围与写域

| 写域 | 内容 | Owner |
| --- | --- | --- |
| `backend/capability/task/**` | 移植并当前化 task 五子包 + store + contracttest；`00018_task.sql` | Lane A |
| `backend/modules/workbench/**` | 移植并当前化 workbench 七子包 + store + http + contracttest；`00019_workbench.sql` | Lane B |
| `backend/capability/billing/api` + `billing/module.go` | `ReserveRequest.OrderID` 可选预铸订单 id（不新增顶层符号） | lead |
| `backend/assembly/**` | `workbench.go`、adapters、preflight、worker、e2e、pg_live、`Slice1Deps.Billing.Facts` seam | lead |
| `backend/capability/taskadapters/**` | 控制 Grant 版 TargetAuthorizer + ResultSinkRouter | lead |
| `backend/migrations/ownership.txt`、文档 | 登记 8 表、记录 2B 证据 | lead |

不改 `scripts/arch` 守卫；不新增 baseline / t.Skip；不碰 `.s2-import`。

## 锁定的接入决策（来自当前 main 契约）

1. **Reserve 与任务行同事务**（W5 `ReserveRequest.Then`）：billing store 拥有事务。task 不再保留旧 `Store.Submit` 自开事务 + 旧 `ReserveTx(*sql.Tx)`。改为：
   - `task/api`: `ReserveSnapshot`（Microcredits/MultiplierBPS/BillingMode/PriceTier*/UserGroup/币种/视频公式/四档 token 价/UnitPrice）+ `ReserveRequest{UserID, OrderID, IdempotencyKey, ...snapshot}`；`Prepared.Reserve ReserveSnapshot`。
   - `Orders` 端口：`Reserve(ctx, request ReserveRequest, then func(tx.Tx) error) (orderID string, wrote bool, err error)`；`Order(ctx, id)`、`MarkRunning(ctx, id, providerReqID)`、`Settle(ctx, id, usage Usage)`。
   - task 预铸 `taskID` 与 `orderID`（NewID）；`billing.Reserve` 通过 `ReserveRequest.OrderID` 用预铸订单 id（lead 给 billing api 加字段）。
   - `Store` 端口：`CheckIdempotency`、`InsertSubmitted(ctx, tx.Tx, Draft) error`、其余读/claim/fence/finish/release/retry/fact 原样；store 用 `tx.DB`/`tx.Tx` + `sqltext.Rebind`，本地 `WrapSQL` 模板。
   - intake 顺序不变：validate principal → authorize/mint control grant → CheckIdempotency（replay 早退）→ Preflight → ProtectSecrets → Reserve+Then(InsertSubmitted) → Wake。Then 里设本地 `wrote=true`；Reserve 返回后若 `!wrote` 或 Then 唯一冲突导致失败，按 keyHash 回查 idempotency 并比 fingerprint：同指纹返原 Handle(Replayed)，异指纹 `ErrFingerprintMismatch`。不把 replay 当新写。
2. **Settle 发送 usage 不发送金额**（W5 P0-2）：`task/api` 增 `Usage{InputTokens, OutputTokens, CachedTokens, CacheWriteTokens, ActualDurationMillis}`；`Completion` 去掉 `ActualChargeMicrocredits` 改为 `Usage`。assembly 的 `Orders` 适配器把 `Usage` 映射 `billingapi.SettleRequest`；差额退款由 billing Settle 内部完成，task 不调 Refund。金额帽由 Reserve 的 ChargeLimit 保证（`ChargeLimitSet=true, ChargeLimitMicrocredits=授权额`）。
3. **控制 Grant**：`taskadapters.TargetAuthorizer` 不再铸 worker grant。对每个 target kind 由 assembly 提供 owner/epoch 解析（`workbench`：owner=principal.UserID，epoch=1，TargetID=task 的 target.ID）。先调 identity `Authorize`，再 `IssueControlGrant(AccessRequest{Kind, Capability:"write", Owners:[owner], TargetID, OwnerUserID, Epoch, Capabilities:["write"]})`；返回 `taskapi.Grant{ID: grant.ID, ExpiresAt: grant.ExpiresAt}`（token 不入库）。`identityapi.Deps.Scopes` 启动配置加 `workbench`（cmd/server 默认 scopes 与测试 deps）。
4. **资产**：worker 结果登记走 `assets.PutBytes(ctx, UploadRequest{UserID, UploadKey, TotalSize, Kind, ObjectKey}, data)`，不再 `objects.Put` + `RegisterStore`；引用解析走 `assets.ResolveURL`/`Resource`；引用所有者校验走 `assets.Resource` 后比 Kind。
5. **政策开关**：workbench Submit 必须 fail-closed 检查 `workbench.enabled` 与 `workbench.image.enabled`/`workbench.video.enabled`（`policysettingsapi` 常量）；管理写沿用 `workbench.enabled`。`task.execution_timeout_seconds` 缺失/非法 fail-closed（不得悄悄用 0）。
6. **审计**：S2 管理写经 `auditapi.Recorder`。能同事务的走 `AppendTx`；现有 2A channeladmin/logicalmodel 的 `Record` sink 保持不回归。
7. **迁移**：旧 `00009_task.sql` → `00018_task.sql`（5 表）；旧 `00010_workbench.sql` → `00019_workbench.sql`（3 表）；`ownership.txt` 登记。迁移 SQL 需同时过 SQLite 与真实 PG17（`pg_live`）。
8. **命名**：backend 内不得出现 W0–W5 波次标签于文件名/测试名/标识符；注释可引用计划文档。modules 允许 api 导出纯函数、子包允许兄弟依赖。

## 任务拆分

### Task A（Lane A）：capability/task 当前化移植
- 从 `.s2-import/backend/capability/task/**` 复制五子包 + api/contracttest，按上述 1/2 改 api/deps/store/intake/execution/module。
- store 模板：`Deps{DB tx.DB, Dialect sqltext.Dialect, Now, NewID}`（去掉 Reserve port；旧 `ReserveTx` 删除）；`WrapSQL(*sql.DB) tx.DB` 本地 canonical 模板；所有 `?` 经 `sqltext.Rebind`；事务用 `s.db.Atomic(ctx, func(tx tx.Tx) error {...})`；`InsertSubmitted(ctx, tx.Tx, draft)` 由 billing 的 `Then` 回调调用（只执行 rebind 后的 tx.Exec，不开事务）。
- `InsertSubmitted` 写入 tasks / task_control_bindings / task_idempotency 三行（order id 来自 draft.OrderID）；顺序保持。唯一冲突返回错误让 billing 回滚，intake 回查幂等。
- API/子包导出门面符合能力包预算；子包单测（含 `_test.go`）；contracttest 适配新接口（fake Orders 的 Reserve 调 Then 模拟 wrote/replay）。
- `00018_task.sql` 从旧 00009 复制（内容一致，可加注释）；本 lane 不改 ownership.txt。
- 验收：`go test ./capability/task/... -count=1`、`-race` 通过；`go run ./scripts/arch --scope capability/task` 0 findings。

### Task B（Lane B）：modules/workbench 移植
- 从 `.s2-import/backend/modules/workbench/**` 复制七子包 + api/contracttest；路径 `modules/workbench`。
- store 改 canonical：`Deps{DB tx.DB, Dialect sqltext.Dialect, Now, NewID}`，本地 `WrapSQL`，`sqltext.Rebind`，布尔字面量按 dialect；`DeleteTool` 用 `Atomic`；`ON CONFLICT DO NOTHING` + 回查保持；`SaveSubmission` 等价。
- 保留旧模块的 api/deps 端口（Store/Tasks/Access/Resources/Features/Audit）；Submit fail-closed 检查 `workbench.enabled` + 对应 `workbench.image.enabled`/`workbench.video.enabled`（用 policysettingsapi 常量）；管理写检查 `workbench.enabled`。旧测试 fake Features 需要适配。
- 不改 business contract 语义（batch 8..64、count 1..20、同批同序幂等/冲突；工具/预设目录、views、governance）。
- `00019_workbench.sql` 从旧 00010 复制；不改 ownership.txt。
- 验收：`go test ./modules/workbench/... -count=1`、`-race`；`go run ./scripts/arch --scope modules/workbench` 0 findings。
- 注意：`go test ./...` 在全仓适配完成前会因其它包未改而红，只跑本域窄测。

### Task C（lead）：billing Reserve 预铸 OrderID seam
- `billing/api.ReserveRequest` 加 `OrderID string`（文档化：非空时 Reserve 使用该 id；replay 仍返回原 order）；`module.reserveCommand` 映射 `cmd.OrderID = req.OrderID`（AdminReserve 仍覆盖自己预铸 id）。
- 新 SQLite 实库测试：预铸 id 生效、同 key replay 不改 id、无 Then 正常；PG live 由既有 `TestPG_Live_ReserveThenTransaction` 风格覆盖。
- `assembly.Slice1Deps.Billing.Facts` 可选覆盖硬编码 noEvidence（供 workbench 的 taskFactSource）。

### Task D（lead）：taskadapters + assembly/workbench + cmd/server
- taskadapters：控制 Grant TargetAuthorizer（assembly 传 owner/epoch resolver），ResultSinkRouter 保留。
- assembly：`workbench.go`（BuildWorkbench）、`workbench_adapters.go`（task/资产/政策/audit sink、principal 映射）、`workbench_preflight.go`（按当前 billing Quote/Reserve 快照、generation Freeze）、`workbench_worker.go`（claim/fence/provider/资产 PutBytes/usage settle/自动退款）、`workbench_e2e_test.go`（真实 SQLite 迁移 + httptest mock 上游全链路、失败自动退款负例）。
- `Slice1Deps.Billing.Facts` / real s2 settings scopes；`cmd/server` 启动 BuildWorkbench 并起 worker（保留 maintenance；默认 scopes 加 workbench）。
- `assembly/pg_live_s2b_test.go`：迁移 00018/00019 幂等、8 表、task store 往返/唯一/条件领取/释放、workbench 批次唯一/事务回滚、Reserve+Then 同事务及回滚。
- 证据日志 `.superpowers/sdd/s2b/`；VM full/race + PG live。

## Review Focus
- 并发同幂等键提交：只允许一个 task/order；败者返原 Handle（含原 orderID/taskID/status），异 fingerprint 拒绝且不泄漏价格（授权先于 preflight）。
- Reserve 回滚：Then 写 task 中途失败（唯一冲突/触发器）时 billing order + ledger + 部分 task 行必须全回滚；随后重试同 key 行为。
- 重放不重复发 Wake/不重复扣费/不伪造 changes；worker 领取后 fence 失败必须释放租约并返错。
- 越权 target（owner 不匹配 / epoch<=0 / kind 未注册 / 账户停用）在路由与报价前拒绝。
- 验证 `workbench.enabled`、image/video 开关缺失/非法/关闭均 fail-closed；`task.execution_timeout_seconds` 缺失/非法 fail-closed。
- SQLite 与 PG17 双跑；不把 SQLite 绿色当 PG 证据。

## 验收命令
```text
cd F:\bashart-s2b\backend
go test ./capability/task/... ./modules/workbench/... -count=1
go run ./scripts/arch
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
# VM PG17:
BASHART_TEST_PG_DSN=... go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live' -count=1 -v
```

## 6. 最终验收结果（2026-12-16）

工作树 `F:\bashart-s2b`，分支 `feat/s2b`（基线 `a34a36d`）。证据日志：`F:\bashart\.superpowers\sdd\s2b\`。

| 检查 | 结果 |
| --- | --- |
| 本地 `go test ./... -count=1` | **PASS**：168 行输出，124 个 `ok` 包，0 `FAIL`（`local-full.log`） |
| 本地 `go test -race ./... -count=1` | **PASS**：124 个 `ok` 包，0 `FAIL`（`local-race.log`） |
| 本地 `go vet ./...` / `go vet -tags pg_live ./assembly` | **PASS**：exit 0 |
| 本地 `scripts/arch/check.ps1`（含 G1–G6、守卫自测、G7 23 targets isolated build+race） | **PASS**：`arch: OK (0 findings, no baseline, no exemptions)`（`arch-check.log`） |
| VM `go test ./... -count=1` | **PASS**：124 `ok`，0 `FAIL`（`vm-full.log`） |
| VM `go test -race ./... -count=1` | **PASS**：exit 0，124 `ok`，0 `FAIL`（`vm-race.log`） |
| VM PostgreSQL 17 live：`go test -tags pg_live -p 1 ./assembly -run '^TestPG_Live' -count=1 -v` | **PASS 17/17**，含 `TestPG_Live_S2BStores`（00018/00019 二次幂等、8 表、task 三行同事务/唯一/claim/finish、InsertSubmitted 触发器回滚、workbench 工具/预设/批次槽位 partial unique、DeleteTool 回滚）、`TestPG_Live_ReserveThenTransaction`（`vm-pg-live.log`） |
| 进程内 HTTP E2E（SQLite 真迁移 + httptest mock 上游） | `TestWorkbench_RealHTTP_SQLite_EndToEnd` **PASS**：注册登录 → 管理端工具/模型/渠道 → 充值兑换 → image/批 image/video/失败 video → worker claim+fence → provider create/poll → `assets.PutBytes` → billing usage Settle → Snapshot 一致；失败任务 40m 前不退款、41m 退款一次、二次扫描不重复退款；`ApplyRetryCap` 缺记录拒绝；`FenceClaimed` 失败释放租约并返回错误 |
| 双数据库差异中发现并修正 | 1) 当前 billing `ScanRefunds` 对 `reserved` 无 40m 等待，只有 `running` 走 cutoff → E2E 失败视频改为“先 accepted 进 running，再 poll failed”以覆盖 40m 规则；2) 当前 HTTP redeem-batches/redeem 返回 200 且无 `client_ip` 字段，E2E 按当前契约调整；3) 身份 cookie `MaxAge` 用真实时钟 → E2E 用真实时间起点，避免 `-race` 变慢后 cookie 过期导致 401；4) intake `ProtectJSON` 会把 `*tokens` 键当密钥脱敏 → plan 内存的结算提示使用无敏感词的短键；5) E2E 需开启 `auto_refund_enabled` 与 `task.execution_timeout_seconds` 政策键。 |

### 已知边界（未冒称完成）

- `P1-3` 5 分钟 task-scoped worker claim grant（nonce）仍按交接延后；当前 worker 以任务的 control binding + epoch + lease 做 fence。
- workbench 管理写的审计走现有 `AuditSink.Record → audit.Recorder.Append`（与 2A channeladmin/logicalmodel 同口径），尚未做成与目录写的同一事务；`AppendTx` 仅用于本次接线中有 tx 的业务路径（billing Reserve Then 等）。
- `task.max_concurrency` 目前作为 worker 领取前必须存在且 ≥1 的 fail-closed 配置校验；单进程 worker 每次顺序执行一个任务，未实现多 worker 并发调度。
