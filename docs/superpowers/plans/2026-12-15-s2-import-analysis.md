# S2 代码带入工作区 · 初步分析（2026-12-15）

> 结论：**S2 的参考快照已带入 `F:\bashart\.s2-import\backend`，仅作只读分析；没有覆盖我们当前 W1–W3 的 WIP 工作树，也没有 merge。**
> 这不是正式合并方案；等 W1–W3 收口后，再决定 `feat/slice2-import` 的合入顺序与迁移号。

## 0. 来源 / 状态核实（重要）

- 对象：`D:\DevProjects\bashArt-greenfield` 的 **`feat/slice2-w1bc` @ `128e5eb`**（工作区干净）。
- 用户消息说 “main 分支最新提交 128e5eb”，实际核实：**`main` = `faeea51`（只有 Slice2 的文档，无 S2 代码）；`128e5eb` 在 `feat/slice2-w1bc`，`fix/slice2-audit-p0` worktree 也同 128e5eb。** 本文的 S2 快照按 `feat/slice2-w1bc@128e5eb` 取。
- 旧仓历史（S2 分支）：`e71a17a`（Slice 1）→ `6473aa9`（Slice 2 完成）→ `96aa580`（docs/map）→ `0742b4e` → `b9fce08` → `128e5eb`（后三笔是 PR14 的 audit-fix）。
- 我们工作区：`F:\bashart`，本地 git `main` 是 `ca6016f`（snapshot：W0 完成 + W1-A/W2-A/W3-A WIP）+ `1ded26d`（docs）。**两边的历史没有共同父节点**（F:\bashart 是新建 repo 快照，非 clone）。
- 已带入：`F:\bashart\.s2-import\backend`（`git -C D:\... archive 128e5eb backend | tar -x`），**385 个文件**，`go build ./...` exit 0（独立看能 build）。已把 `.s2-import/` 加进 `.gitignore`。
- 未做：没有碰 `D:\DevProjects\bashArt-greenfield`；没有覆盖 F:\bashart\backend；没有对当前 W1–W3 的未提交改动做任何修改。
- 备注：`.s2-import` 是 S2 自带的一套完整 Slice1（e71a17a + audit fixes），**不是当前 W1–W3 的切片**——不能直接丢进去替换我们的 slice1。

## 1. S2 带来什么（相对 e71a17a 的 178 个 backend 文件）

| 类别 | 文件数（diff 中） | 说明 |
|---|---:|---|
| `capability/logicalmodel` | 24 | S2 Batch 2A |
| `capability/provider` | 22 | S2 Batch 2A |
| `capability/channeladmin` | 21 | S2 Batch 2A |
| `capability/generation` | 21 | S2 Batch 2A |
| `capability/task` | 17 | S2 Batch 2B |
| `capability/protocol` | 13 | S2 Batch 2A |
| `capability/taskadapters` | 3 | S2 Batch 2B |
| `modules/workbench` | 19 | S2 Batch 2B |
| `assembly` | 10 | slice2a_wiring, workbench*.go, maintenance.go 等 |
| `migrations` | 5 新 SQL + 2 改 | `00006_channeladmin` / `00007_logicalmodel` / `00008_generation` / `00009_task` / `00010_workbench` + `ownership.txt` |
| 被 S2 audit-fix 改过的 Slice1 文件 | 16（与 W1–W3 重叠，见 §2） | 见下 |

S2 新增的顶层包 = `channeladmin`、`logicalmodel`、`protocol`、`provider`、`generation`、`task`、`taskadapters`、`modules/workbench`；
`assembly` 新文件包含 `slice2a_wiring_test.go` / `workbench.go` / `workbench_adapters.go` / `workbench_preflight.go` / `workbench_worker.go` / `maintenance.go` / `workbench_e2e_test.go` / `task_workbench_contract_test.go` / `workbench_outbound_test.go` / `maintenance_test.go`。

## 2. 真正会冲突的是 16 个文件（两边都改过）

以 e71a17a 为基线：D 改 178 个文件；我们目前（W0 + W1-A + W2-A/W3-A WIP）改/新增 54 个；**交集 16 个**：

```
assembly/slice1.go                           ← 两边都大改（D: S2 装配+audit auth；我们：W0 admin/billing auth 等）
assembly/slice1_wiring_test.go
cmd/server/main.go
cmd/server/infra/config.go
migrations/migrations.go                     ← D: Rebind + dialectOf(db)；我们：ApplyDialect + 并发/锁/ApplyDialect
migrations/migrations_test.go
capability/audit/surface/http/handler.go
capability/audit/surface/http/handler_test.go
capability/policysettings/surface/http/handler.go
capability/policysettings/surface/http/handler_test.go
capability/billing/api/contract.go           ← D: ImageCount/QuoteImage 相关；我们：SettleRequest 等 W1-A
capability/billing/module.go                 ← D: Order / Quote image 等；我们：W1-A 的 Settle 新签名
capability/billing/pricing/internal/logic.go ← D: QuoteImage；我们：token 四档价
capability/billing/store/store.go            ← D: WrapTx；我们：W1-A 新列；W1-C 原子写待做
capability/billing/surface/http/handler.go   ← D: admin auth/更多路由；我们：W0 鉴权 + W1-A settle 适配
capability/billing/surface/http/handler_test.go
```

**D 侧这些改动里对 S2 需要的扩展（不能用“重写 slice1”盖掉）**：
- `billing/api.QuoteRequest.ImageCount` 字段 + `pricing/internal.QuoteImage`（D 的 `Module.Quote` 对 `"image"` 走 QuoteVideo 的旧写法；我们需要接上我们 W1-A 的四档价）。
- `billing.Module.Order(ctx, orderID) (api.Order,error)` —— S2 的 `task/view` 与 `task/retry` 依赖它（D 用 `ordersStore.Get` 实现）；**我们 W1-B 计划也要加这个读模型**，最终应当统一。
- `billing/store.WrapTx(tx *sql.Tx, _ Dialect) DB` —— D 的 S2 task 提交流程用它在同一 `*sql.Tx` 里做 billing.Reserve + task/binding/idempotency；这就是 W5 的 “事务 seam”。**我们 W1-C 的原子写设计必须和这个接口对齐，不能冲突**。
- `assets.Module.Resource(ctx,userID,resourceID)`（D 改 `capability/assets/module.go` +16 行）——S2 的 workbench/task 需要 owner 读资源；我们 W3 改 assets module 时要保留这一方法（或等价 `ResourceReader`）。
- `policysettings` 新 `KeyWorkbenchEnabled = "workbench.enabled"` 并加进 `isKnownKey`；**我们 W4 的 key 目录/CAS 改造要容纳它**。
- D 的 slice1 audit-fix 对 auth surface / provider / migration 也有自己的做法（和我们的 W0 实现**并行地做了类似东西但不相同**）；不能把 D 的版本整文件覆盖回来。

## 3. 现在不能直接 merge 的硬理由

1. **迁移号撞车**：我们已有 `00006_billing.sql`（W1-A）、`00008_assets.sql`（W3 正在写，W2 预留 00007_identity）；S2 需要 `00006_channeladmin`…`00010_workbench`。**必须等 W1–W3 的编号定稿后把 S2 五个 SQL 一并改号**（并改 ownership.txt/相关测试），不能同时存在两个 00006 或两个 00008。
2. **Slice1 API 漂移**：D 的 S2 是按 `e71a17a` 的 Slice1 API 写的（尤其 `billing.OrderManager.Settle(ctx,orderID,amount)`、无 W1-A 的 `SettleRequest`/usage 字段/W1-B 的 Order read/idem/restore、W1-C 的原子写）。把我们 W1-A/W1-B 的签名改完后，D 的 `capability/task/execution`、`view`、`retry` 等要按新接口适配（不能反过来删 W1 的语义）。
3. **同一文件多处重叠**：`assembly/slice1.go`、`cmd/server/main.go`、`migrations/migrations.go` 等两边各改了很多行；直接覆盖会丢 W0 修复/丢 S2 装配。需手工 merge 或 pick-by-section。
4. **两边历史无共同父节点**：不是 git merge 能自动 rebase 的；要按文件/语义裁剪。
5. **W2/W3 还没收口**：identity 与 assets 的 API 可能再变；S2 虽然不太依赖 identity，但也依赖 assets.Module.Resource 与 policysettings key。等 W1–W3 完成 review 再导入才稳。

## 4. 建议的合入顺序（W1–W3 结束后）

1. 从 main（W1–W3 收口后）开 `feat/slice2-import` 分支。
2. **先只搬 S2 新增目录**：`capability/{channeladmin,logicalmodel,protocol,provider,generation,task,taskadapters}` + `modules/workbench`（相对安全，目录当前不存在）；先把它们加入编译→处理与本仓 Slice1 新 API 的编译错误（这是显式的适配清单）。
3. **再合 16 个重叠文件**：
   - `migrations/*`：以我们 W0/W1 的 `ApplyDialect`/账本并发实现为主体，合并 D 的 `Rebind`/`dialectOf` 需不需要（我们 W1 已经有自己的 rebind）；把 D 的五个 SQL 改号 + ownership.txt 合并。
   - `assembly/slice1.go` + `cmd/server/main.go` + `infra/config.go` + wiring tests：人工按块合并（保留我们 W0 的 Provider/migrations/admin-auth；加上 D 的 slice2 wiring/maintenance）。
   - `capability/billing/*` 重叠：以我们 W1-A/W1-B/W1-C 的语义为主体，补 D 的 `ImageCount/QuoteImage`、`Module.Order`、`WrapTx`（与 W1-C 对齐）。
   - `audit`/`policysettings` 的 handler：确认我们的 W0 鉴权版本与 D 的 audit-fix 版本等价；保留我们的即可；`KeyWorkbenchEnabled` 加进 key catalog。
   - `assets/module.go`：在 W3 结果上补 `Resource()` owner-read。
4. 全量 `go test -race ./...` + arch guard（我们的 `scripts/arch` 版本会包含 W0 的 G2 cmd→migrations 允许；D 的 guard 可能不同，勿覆盖 guard）。
5. 让 S2 的 task 代码适配 `SettleRequest`、`Refund` 新签名（caller idem）、Order read 的统一接口；**不要为了省事把 W1 语义降级回旧 `Settle(amount)`**。
6. 最后再决定是否保留 D 的 audit-fix 文件版本（目前看起来我们已在 W0 做了等价/更严格修复）。

## 5. 建议现在做的只读检查

- 看 D 的 `capability/task` 里直接用 billing 的 2 处：`execution/execution.go:156,176`（`MarkRunning`、旧 `Settle(ctx,orderID,amount)`）以及 `view/view.go:64`、`retry/retry.go:66`（`Order` 读模型）——已在 §2 提到。
- `assembly/workbench_preflight.go` 的报价/ImageCount 依赖（在我们 W1-A 的 QuoteRequest 字段上要保留 ImageCount）。
- 等 W1-B 完成后，D 的 `task` 里的 `billing Order` 接口自然可以接到 `Module.Order`；`task/api/deps.go:21-23` 的 `Orders` 接口与它同形状。
- 让 D 的 `task` 中所有 `Settle` 调用向 `SettleRequest` 迁移：需要来自 task execution 的 usage（`completion.ActualChargeMicrocredits` 会变成 usage/duration 来源），这是一项 S2 适配工作（不是把旧签名保留）。

## 6. 附：本次核对命令（可复算）

```powershell
git -C D:\DevProjects\bashArt-greenfield rev-parse HEAD          # 128e5eb (feat/slice2-w1bc)
git -C D:\DevProjects\bashArt-greenfield rev-parse main          # faeea51 (docs only)
git -C D:\DevProjects\bashArt-greenfield diff --name-only e71a17a 128e5eb -- backend   # 178 files
# overlap: 对比 e71a17a 与当前 F:\bashart\backend 的 hash，求交集 => 16
# snapshot: git -C D:\... archive 128e5eb backend | tar -x -C F:\bashart\.s2-import
# build: cd F:\bashart\.s2-import\backend; go build ./...   # exit 0
```
