# Canvas 冲突策略声明化与逻辑时钟收敛施工单（2026-12-10）

> 状态：施工定稿，可派发。基线 HEAD `eb6abdd55`（M1/M2/M3 已落地）。
> 前提：纯新项目 fresh cut，无历史画布数据兼容负担（沿用 `canvas-three-facade-field-contract-completion-2026-12-10.md` 已确认前提）。
> 本文只定义"还能派什么"，已完成项如实登记、不重复派工。

## 0. 结论先行：三点主张的现状核对

| 原始主张 | 核对结论 | 处置 |
| --- | --- | --- |
| ① 字段冲突策略声明化（LWW/累加/并集/拒绝挂到 Field，删硬编码特判） | **UI 三面（可见/可编辑/枚举）已由 M1/M3 完成；写核字段白名单已由 M2 完成。但"冲突策略"本身仍是硬编码，未声明化** | 本单派 **P1**（真正剩余部分） |
| ② 三套版本号收敛为单一逻辑时钟 | revision / eventSeq / documentEpoch 仍在三个结构各管一摊，无收敛文档 | 本单派 **P2** |
| ③ 写核字段白名单门 | **已完成**：M2 `eb6abdd55`，`operations.go:203-278` 按 `Fields.Writable` + Element 前缀门控，保留 id/updatedAt/task 三类系统例外 | **不派**，仅登记引用 |

一句校准：外部调研（Loro LWW Map / Lamport clock / Event Sourcing）证明当前模型方向同构，但"换库"吞不掉强一致 + 审批门 + 非实时协同三条硬约束，故本单走**声明化收敛**而非算法替换。

### 0.1 派前口径收紧（2026-12-10 本轮复核）

- ③ 的"字段白名单门"只覆盖 node 字段：`operations.go:281-287` 按 descriptor 放行；**顶层 `set_field` 白名单仍由 `operations.go:17-18` 的 `canvasOperationFields` / `canvasOptionalOperationFields` 硬编码**。后续 F1 必须把这点列入旁路扫描，P1/P3 是否把顶层字段纳入 capability 由 F1 结论裁决。
- P1 的硬编码面不止 `operations.go:344-398,616-620`，还包括 `operations_field_fence.go:10-27`（`applyCanvasSetField` 的 idCounters 分支）与 `:59-99`（`taskResultPatchIsNewer` / `isTaskResultPath`）。`operations.go:291-299` 的 `mergeTaskTimestamp bool` 也是策略入口，P1 应从 descriptor/MergePolicy 解析，不再由调用方布尔参数决定。
- task-result 规则目前前后端双声明：后端 `operations_field_fence.go:84-99` 与前端 `web/src/lib/canvas/canvas-sync-rebase.ts:76-86` 镜像 `task*` + `status/content/storageKey/assetId/richText`。若宣称"冲突策略单一声明源"，该镜像必须纳入 P1；否则只能按已知镜像冻结并在 F3 加 parity 测试。
- `canvasPatchAlreadyApplied`（`operations.go:363-372`）是通用幂等/安全不变量，不属于 `MergePolicy` 枚举；不要为其新增策略值。
- `MergePolicy` 若进入 `capability.Field`，建议同步进 `ManifestField` / `hashDeclaredFieldOf` 并更新 golden、schemaVersion 升 v7；否则 capability 又分裂成"导出面"和"写核内部面"。F4 本批只补当前 golden/三面访问器守卫，不实现该字段；由 P1 统一落地。
- P2 的水位结构按四要素定义：`CanvasWatermark{CanvasID, DocumentEpoch, Revision, EventSeq}`；保持 JSON 扁平，不改 consumer/lifecycle。`eventSeq` 与 `revision` 数值域不同，不实施"从 revision 派生 eventSeq"，并补 no-op/restore/跨 epoch 不变量测试。

### 0.2 F1 终审后的口径修正（2026-12-10）

- "changes 不直接安装"的历史表述**已不成立**，后续不要沿用。`canvas-event-consumer.ts:949-971` 逐事件 `applyChanges(projected, event.changes)`；`:983-1000` 聚合本页 delta 并经 `acceptProjection` 传入；`user-data-sync.ts:526-545` 转交 listener；`install-canvas-projection-event.ts:132-211` 以 `applyCanvasChangeSet` 做字段级增量安装并保护本地脏字段。正确口径是：**P 仍由 consumer 规范化投影产出，changes 走字段级增量安装，不是仅诊断/核对；WS 仍只作水位信号**。
- F1 未发现新增旁路：没有新写路径绕过 `CommitDocument` / `UpsertCanvasProject` / `DeleteCanvasProject`，N7 历史重放仍未接生产写核。
- 施工单 §2.1 中 `operations.go:616-620` 的 idCounters 行号已漂移，实际落点是 `operations_field_fence.go:13-27`；复核时以 §0.1 与本节为准。

## 1. 背景与目标

当前 canvas 写核是"手写 LWW-register map + 服务端裁决"。字段冲突的处理策略分散在两处硬编码，三套版本号各自独立。目标是：

1. 把每类字段的冲突/合并策略变成 `capability.Field` 上的显式声明，写核从声明读策略，删掉按字段名硬编码的分支；
2. 让 `eventSeq` 由 `revision` 单调派生（单一逻辑时钟），减少 W1/W2 水位早退逻辑里"三个数对齐"的心智负担；
3. 不触碰已完成的三门面消费、字段门、事件链安全缝、N7 冻结。

## 2. 现状证据（只读侦察，file:line）

### 2.1 冲突策略硬编码点（P1 的对象）

| 策略 | 硬编码位置 | 现状 |
| --- | --- | --- |
| 时间戳单调合并（LWW-变体） | `operations.go:344-360` `taskTimestampPatchIsMergeable`、`:374-398` `mergeTaskUpdatedAtMonotonically` | 按字面路径 `metadata.taskUpdatedAt` 特判，RFC3339Nano 解析后取 after 胜出 |
| 高水位合并（计数器/集合变体） | `operations.go:616-620` `applyCanvasSetField` 内 `idCounters` 分支 | 按字面字段名 `idCounters` 特判，per-prefix max merge |
| 整值 CAS（默认 LWW） | `field_merge.go:94-153` `validateFieldBaselines`、`:228-263` `fieldMergeTargets` | 逐 path before 比对，不一致 409；structural patch 走 strict 全实体前置条件 |
| 幂等收敛 | `operations.go:365-372` `canvasPatchAlreadyApplied` | 目标值已等于当前值则视为已应用 |
| 声明层现状 | `capability/field_contract.go:28-66` `Field` 结构 | 有 `Writable/Editable/...` 与 `Normalize/Read/Store`，**无冲突策略字段** |

过滤性结论：`field_merge.go` 的 strict/eligible 分流是安全载体（D2/D3 三门槛），**不是**可声明化的业务策略，不动。可声明化的只有上面前三行的"按字段名/路径硬编码合并规则"。

### 2.2 三套版本号现状（P2 的对象）

| 版本 | 定义/用途 | 证据 |
| --- | --- | --- |
| `revision` | 文档版本，CAS 基线、幂等键 | `commands/contracts.go:18,36,135`；`canvas_revision_test.go` |
| `eventSeq` | 事件水位，事件页游标、ACK 早退 | `commands/contracts.go:20,42`；`events_public.go:59,68,186-220`；W2 `isWatermarkCovered` |
| `documentEpoch` | 文档代次，reset/代次切换围栏 | `commands/contracts.go:18,36`；`events_public.go:57,69,149,218,236,250` |

三者当前从同一次 commit 的 `now` 取值但语义独立；`events_public.go:149-151,218-220` 已把三者并列输出为水位四要素。

## 3. 批次与写集

### P1 冲突策略声明化（后端，可独立派）

> 状态：**已完成（2026-12-10）**。落地结果：`capability/conflict_policy.go` 单一声明顶层 document fields（含 idCounters high-water、optional 语义）与 task contract（fence/timestamp/prefix/result keys/progress）；`MergePolicy` 枚举含 exact-cas(默认)/lww-timestamp/high-water/task-fence，`Field` 携带策略与 fence/timestamp 元数据；manifest 与 registry hash 同步升 v7 并导出声明；写核按声明执行，前端从同一 manifest 读取；F4/F3 守卫与 F2 业务等价测试同步改声明驱动。P2 已完成，见 §3 P2。

写集：`backend/internal/canvas/capability/field_contract.go`、`backend/internal/canvas/capability/` 下新增策略枚举/helper、`backend/internal/canvas/operations.go`、`backend/internal/canvas/operations_field_fence.go`、`backend/internal/canvas/capability/manifest.go` / `registry.go`（若按 §0.1 导出 MergePolicy）、`backend/cmd/export-canvas-capability-schema` 与 `web/src/lib/canvas/canvas-capability.generated.json`（schemaVersion v7 + hash 同步）、`backend/internal/canvas/commands/` 下相关测试；**不改** `field_merge.go` 的 strict/eligible 分流逻辑。

施工内容：
1. 在 `Field` 增一个可选字段 `MergePolicy`（默认空 = 整值 CAS，等价现状）。候选枚举先定三类：`lww-timestamp`（时间戳后到胜）、`high-water`（per-key max）、`exact-cas`（默认）。枚举值与中文/英文命名由施工方定，但必须是**单一声明源**，不得写第二个平行表。
2. 给 `metadata.taskUpdatedAt` 声明 `lww-timestamp`、`idCounters` 声明 `high-water`（挂在对应 descriptor 的 `Fields` 上；`idCounters` 若为顶层字段而非 node 字段，则在 capability 顶层字段表声明，需施工方先核实它归属哪张表再落点）。
3. `operations.go` 的 `taskTimestampPatchIsMergeable` / `mergeTaskUpdatedAtMonotonically` / `idCounters` 分支改为查策略执行；删掉按字面路径/字段名的硬编码判断。**行为必须逐字节等价现状**，包括 RFC3339Nano 解析失败返回错误、空串拒绝、同值幂等。
4. 未声明策略的字段继续走 `exact-cas`，行为不变。

不变量（改动前后必须保持）：
- 三门槛（D2 安全载体）、字段 CAS 409 语义、receipt/事件链、N7 冻结、字段门（M2）全部不动；
- `Field.MergePolicy` 按 §0.1 进入 manifest/hash/golden，schemaVersion 升 v7，B1/B2 artifact 比对链同批更新；不得只加后端声明而不导出，避免形成第二事实源；
- 不碰 handler、`document_commit.go`、WS 协议、`internal/app`（已归零）。

验收：`cd backend && go test ./internal/canvas/... ./internal/architecture/... -count=1`（已知 previs golden 缺 testdata 单独说明）；新增测试逐字段断言三种策略行为与旧硬编码一致；`git diff --check -- <写集>`。

### P2 版本号收敛（后端 + 前端类型，依赖 P1 完成，串行派）

> 状态：**已完成（2026-12-10）**。落地结果：`commands/contracts.go` 落 `EventWatermark`/`CanvasWatermark` 与唯一构造函数 `NewEventWatermark`/`NewCanvasWatermark`；`Snapshot`/`Receipt`/`CanvasEvent`/`CanvasEventReset`/`CanvasEventPage` 全部从水位结构读写，`events_public.go` 两处并列拼装合并为 `NewCanvasWatermark`，`Receipt.MarshalJSON` 锁定历史扁平键顺序；`operations_apply.go` 走 `NewCanvasEvent` 公共白名单构造；前端 `canvas-events.ts` 定义单一 DTO 水位类型并由三种 DTO 复用，consumer 仅做类型别名调整，`CanvasTargetWatermark` 保持独立；补扁平 JSON/单一构造路径/no-op/restore 换代与跨 epoch 不归零守卫测试，W2 15 例矩阵不退化。epoch 作为 reset 围栏不可被逻辑时钟吸收，eventSeq 不从 revision 派生。

写集：`backend/internal/canvas/commands/contracts.go`、`backend/internal/canvas/commands/events_public.go`、`backend/internal/canvas/operations_apply.go`、`backend/internal/canvas/user_data.go`、`web/src/services/api/canvas-events.ts`；**不改** consumer/lifecycle/install 的行为代码（见下）。

施工内容（**收敛优先、不消灭**）：
1. 事实前提：`eventSeq` 是数据库事件表的自增 sequence（`canvas_command_events.sequence`），`revision` 是文档版本。二者数值域不同，**无法无条件相等**。收敛目标是"单一权威 + 明确派生关系"，不是把三个字段删成一个。
2. 在 `commands` 增一个 `Watermark` 单一结构（若已有则扩展），让 `eventSeq`/`revision`/`documentEpoch` 只在**一处**构造（当前 `events_public.go:149-151,218-220` 已两处并列构造，合并为一次 helper）；所有出口从该结构读，禁止各处自行拼三元组。
3. `documentEpoch` 保留为 reset 围栏（代次切换时 eventSeq 可归零，epoch 不可省）——在文档与代码注释里显式写清"为什么 epoch 不能被逻辑时钟吸收"，避免后续再被提"收敛成一套"。
4. 前端 `CanvasEventDto`/水位类型复用同一结构定义（若 TS 无对应则新增一个接口，禁止四处复制三字段）。
5. 可选深化（**本批不做，另立**）：若确需让 `eventSeq` 从 `revision` 派生，需先证明事件表 sequence 与 revision 在 reset/幂等重放下仍单调一致——当前无此证据，禁止实施。

验收：`cd backend && go test ./internal/canvas/commands/... ./internal/canvas/... -count=1`；`cd web && bun run typecheck`；新增测试断言水位四要素在所有出口来自同一 helper；W2 水位早退套件（15 例矩阵）不退化；`git diff --check -- <写集>`。

## 4. 不可派 / 不碰清单

| 项 | 原因 |
| --- | --- |
| ③ 写核字段门 | 已完成 `eb6abdd55`，重复派会破坏现有字段门测试 |
| ① 的 UI 三面（可见/可编辑/枚举） | 已完成 `ccf93d7d5`/`8df9fcf87` |
| 换 Loro/Yjs/Automerge CRDT | 强一致 + 审批门 + 非实时协同三条硬约束不适配；WASM 约 970KB gzip；D-RACE 已定不上 CRDT |
| 整份 OT / 删字段 CAS | 当前是字段/节点 CRUD 非字符流；OT 需中心定序且 n² 变换 |
| `field_merge.go` strict/eligible 分流 | D2 安全载体，非业务策略 |
| 事件链：consumer / authority-probe / lifecycle / mutation-batches / install / api | D2 收口后安全缝，本单不动 |
| `user-data-sync.ts` | 并发热区 + N5 已判定无可派安全面 |
| `docs/design/pr9-step18-final-composition.md` | 并发 session 写集，禁止触碰 |

## 5. 派发纪律

- 每批（P1、P2）由接单 agent 独立完成，**完成本批验收后自行 `git add` 限定写集（显式列路径，不用 `git add -A`）+ `git commit`（中文 message），报告 commit hash**；默认不 push。
- P2 依赖 P1 落地后再派；两批写集不重叠但语义有依赖，不可并行。
- 若任一批发现新事实与本文证据矛盾（如 `idCounters` 归属、版本号数值域），**停下记录 + 报告**，不自行扩大写集或改裁决。

## 6. 外部参考（仅佐证方向，不作为迁库依据）

- Loro Map：LWW + Lamport 逻辑时间戳裁决 → 佐证当前"字段 CAS + 近似 LWW"同族。
- Loro 官方"requires strong consistency → consider alternatives"、WASM ≈970KB gzip → 佐证不迁库。
- Event Sourcing append-only log → 当前 `canvas_command_events` 已采用，N7 冻结重放已落地。
- 市面共识：覆盖型字段→LWW、计数→原子增、集合→OR-Set、互斥→拒绝重试 → 佐证 P1 的策略枚举方向。
