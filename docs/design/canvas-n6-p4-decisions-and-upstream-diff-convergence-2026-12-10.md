# Canvas N6 / P4 裁决定稿与上行 diff 收敛施工单（2026-12-10）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中对 `internal/app` 的引用与 W1–W3 的当日完成口径；`internal/app` 已删除。
> 仍有效：P4「无生产消费者」裁决与 N6 双键结论。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：裁决定稿，进入施工。裁决基于代码与 git 溯源，不用历史印象替代现状。
> 关联：`canvas-field-native-write-design-2026-12-09.md`（§5/§8/§11）、`canvas-unified-action-behavior-module-design-2026-12-09.md`（P1–P6）、`canvas-unified-crud-facade-plan.md`（A1，12-03 定稿）、`canvas-write-receipt-canvas-event-chain-design-2026-12-10.md`（D3/D5）。

## 1. 裁决摘要（四条）

| 编号 | 裁决 | 一句话依据 |
| --- | --- | --- |
| D-P4 | **P4 归档为「不做」**：统一入口走 A1 的复用内核，Action 层定位为审计日志（N7 已冻结），不建 coordinator 门面、不删三门槛 | P4 编号 12-09 才诞生且从未接线；其"统一入口"血统 A1（12-03）本就主张复用 `commands.Service.Execute`、不新造内核 |
| D-N6 | **N6 不退役双键**，改名为「本地确认游标」并纳入正式命名与单一口径；不做服务端 confirm-checkpoint | 竞态是字段级 CAS（拒绝 stale + 重放），"看到哪了"是后端没有的本地状态，字段行替代不了 |
| D-RACE | **竞态维持「编辑权租约 + 字段级 CAS」，不上 CRDT** | 产品是短剧协作而非实时协同编辑；精确 grep 确认无 CRDT/Lamport/OT，引入成本无收益 |
| D-DIFF | **上行 diff 收敛到单一事实源**：删 `user-data-sync.ts` 的 `diffCanvasObject` 本地实现，调用方改 import `canvas-field-patch.ts` 的 `diffCanvasFields` | 两实现逐字等价、测试已证明 canonical 相等判定一致，是唯一真重复面 |

## 2. P4 溯源（何时创建、原始诉求）

| 时点 | 事件 | 证据 |
| --- | --- | --- |
| 12-03 裁决 / 12-04 落档 | **"统一入口"目标首次定稿 = A1**：`commands.Service.Execute` 已是能力完整的 CRUD 内核，三面各写薄 adapter 复用它，**明确不新造内核** | `canvas-unified-crud-facade-plan.md` §0（git `fdd24ca30`）："不需要新造内核……把内核升格为唯一 Mutate，三面各写一个薄 adapter" |
| 12-09 23:07 | **P4 编号诞生**：Action 行为模块设计定稿，P4 = coordinator + 门面、删 ack/rebase 三门槛，硬依赖 `P3 + D2 PASS` | `canvas-unified-action-behavior-module-design-2026-12-09.md:155,159`；git 首次 `8ec83533a` |
| 12-10 | 字段行写核补齐（N1–N4）、N7 冻结 Action 后端层、W1–W3 完成 receipt/水位/轮询接线 | 本仓库 commits |

**裁决理由**：P4 承载的"统一入口"不是新目标——它 12-03 就以 A1 定稿，且 A1 结论是复用内核而非新建门面。P4 的 coordinator 门面属于 Action 行为模块施工计划，从未有生产消费者（P3 `lib/canvas/canvas-actions/` 至今零消费，`canvas-action-coordinator.ts` 不存在），且与 N7 冻结裁决正面冲突。故归档为"不做"：Action 层只做 append-only 审计日志（U1/U5），统一写入口 = A1 复用内核 + 字段行写核 `document_commit`。

**副作用澄清**：删三门槛（ack/rebase/基线）不能随 P4 归档一起做——那是 D2 草稿保护/CAS/ACK 次序的载体（见 D-N6）。P4 归档 ≠ 三门槛退役。

## 3. N6 裁决：双键不是历史副本，是本地确认游标

关键事实：`grep -rn 'confirm.checkpoint\|ConfirmCheckpoint' backend/internal --include='*.go' | grep -v _test` → **空**。N6 设计前置"若 N2 补了服务端 checkpoint"**不成立**（N2 定稿把它列为可选并跳过）。

竞态语义决定了双键不能删：数据层是字段级 CAS（`operations.go:391`、`field_merge.go:147` 的 `entity_version_conflict`），写前必须能回答"这个字段我看到的是哪一版"——这正是 `acknowledgedProjects` / LEGACY `yingce:canvas-confirmed-baselines` 保存的本地消费进度与纯远端基线。字段行只存当前态，不存"某设备的确认位点"。删了它，409 冲突后无法重放、草稿保护谓词（`user-data-sync.ts:534`）失去参照。

故：不退役，重新定性为**本地确认游标**，纳入正式命名/单一口径，等真有"多设备确认进度"需求且服务端 checkpoint 落地后再议。旧链符号 grep 归零不作为本批完成标准。

## 4. 竞态分层（D-RACE 的证据）

| 层 | 机制 | 证据 | 是否锁 / CRDT |
| --- | --- | --- | --- |
| ① 编辑权 | EditLease 租约 + Web Lock 浏览器级互斥 | `web/src/services/canvas-edit-leases.ts`、`withRemoteUserDataSyncExclusive`（consumer/写队列） | 软互斥，非数据层锁 |
| ② 数据竞态 | 字段级 CAS：`op.Before` 逐 path 比对 + 409 `canvas_field_conflict` + 前端重放 | `operations.go:382-391`、`field_merge.go:138-147`、`user-data-sync.ts:1446,1526-1527` | 乐观并发，非 CRDT |
| ③ 用户可感知 | 同字段后到终态胜出 ≈ LWW | 重放把本地字段终态覆盖到新基线 | 呈现近似覆盖，底层是 CAS 拒绝 stale |

精确 grep `\bCRDT\b|\bLamport\b|operational.?transform` 在 `backend/internal` + `web/src` → 空。产品是短剧协作、非实时协同编辑，CRDT 无收益。维持现状，不改竞态模型。

## 5. 链统一化盘点：只剩一处真重复

| 链 | 现状 | 判定 |
| --- | --- | --- |
| 上行字段 diff | `user-data-sync.ts:1263 diffCanvasObject` 与 `canvas-field-patch.ts:28 diffCanvasFields` 逐字等价、两套并存 | **本批收敛（D-DIFF）** |
| install 谓词 | 已走 `applyCanvasChangeSet`，delta 增量安装 + 全量 fallback（首次/reset） | 已统一，不动 |
| 内容哈希/相等 | `sameCanvasContent` / `canvasContentHash` 收于 `lib/canvas/canvas-content.ts`，6 文件消费 | 已统一，不动 |
| 事件消费链 | consumer → listener → lifecycle → install changes 贯通（S3/S4） | 已统一，不动 |
| 能力表 | 前端读 `canvas-capability.generated.json`（B3） | 已统一，不动 |

## 6. 施工单：上行 diff 收敛（D-DIFF）

**目标**：删除 `user-data-sync.ts` 本地 `diffCanvasObject`，两处调用改 import 共享 `diffCanvasFields`，单一事实源落到 `lib/canvas/canvas-field-patch.ts`。

**允许写集**（只允许改/新增这些文件）：
- `web/src/services/user-data-sync.ts`
- `web/test/` 下新增或改一个专测文件（如 `canvas-field-patch-convergence.test.ts`）

**改动要求**：
1. `user-data-sync.ts:1` 增 `import { diffCanvasFields } from "@/lib/canvas/canvas-field-patch";`，把 `:179`、`:1337` 两处 `diffCanvasObject(...)` 调用改为 `diffCanvasFields(...)`。
2. 删除本地 `diffCanvasObject`（`:1263-1287`）与文件顶部 `import { canonicalize }` 若仅 diff 使用——**注意**：`canonicalize` 在 `:1660,:1663` 仍用于内容比较，**必须保留**；`canvasOperationValueEqual`（`:1259`）在 `:192-228,:1355,:1372-1374` 仍被复用、`canvasOperationValue`（`:1289`）在 `:192-193,:225-227,:1372-1374` 仍被复用，**两者必须保留**。只删 `diffCanvasObject` 一个函数。
3. 语义零变化：`diffCanvasFields` 与 `diffCanvasObject` 逐字等价（递归对象、数组当标量、key 排序、undefined→null、canonical 相等跳过），不做任何"顺手优化"。
4. 测试：新增专测断言两实现在典型输入（嵌套对象、数组、undefined→null、key 乱序、删除字段）上等价；`diffCanvasFields` 的既有测试（如 `canvas-field-patch.test.ts`）与 upsert 链路既有测试不退化。

**禁止**：不改 `canvas-field-patch.ts`（上批单一事实源，只读）；不碰事件链文件（consumer / install / lifecycle / mutation-batches / authority-probe）/ `lib/canvas` 其他文件 / `api/*`；不碰 `main.tsx`、`i18n/*`、`project.tsx`、`agent-canvas-realtime.test.tsx`（并发写集）；不碰 `docs/design/pr9-step18-final-composition.md`（并发 session 文档）；不改后端；不做无关重构或格式统一。

**验收**：`bun run typecheck` 0 error；相关测试套件全绿；本批写集 `git diff --check` 干净。

**Commit 要求**：专项开发，验收后自行 commit 并报告 hash；只暂存本批写集（显式列路径，不用 `git add -A`），中文 message，默认不 push。

## 7. 证据附录（可复核）

```
# P4 溯源
git log --follow --format='%h %ad %s' --date=iso --reverse -- docs/design/canvas-unified-action-behavior-module-design-2026-12-09.md
git show --stat fdd24ca30   # A1 定稿 12-04

# N6 前置：服务端 checkpoint 不存在
grep -rn 'confirm.checkpoint\|ConfirmCheckpoint' backend/internal --include='*.go' | grep -v _test

# 竞态：CAS + 409
grep -n 'canvasOperationConflict' backend/internal/canvas/operations.go
grep -n 'entity_version_conflict' backend/internal/canvas/commands/field_merge.go

# 无 CRDT
grep -rniE '\bCRDT\b|\bLamport\b|operational.?transform' backend/internal web/src

# 上行 diff 两套并存
grep -n 'diffCanvasObject' web/src/services/user-data-sync.ts
grep -n 'diffCanvasFields' web/src/lib/canvas/canvas-field-patch.ts
```
