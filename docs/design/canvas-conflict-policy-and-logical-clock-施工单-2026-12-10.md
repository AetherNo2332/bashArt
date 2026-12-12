# Canvas 冲突策略、逻辑时钟与 Agent 撤销收敛施工单（2026-12-10）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中 `internal/app` 与 `cloud_agent_*` 引用（正文已自注「已归零」）；目录已删除，冲突策略与撤销收敛现在 `backend/internal/agent/**` 与 `canvas/commands`。
> 仍有效：`EventWatermark`/`CanvasWatermark` 四要素与「changes 不直接安装」口径。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：§0–§7 已收口（基线 HEAD `eb6abdd55`，终审 `5532b75d5`）；§8 为 2026-12-10 深夜新开批次，待派发。
> 前提：纯新项目 fresh cut，无历史画布数据兼容负担（沿用 `canvas-three-facade-field-contract-completion-2026-12-10.md` 已确认前提）。
> 本文只定义"还能派什么"，已完成项如实登记、不重复派工。
> 论证纪律：结论只从本仓库代码、测试、既有裁决推出，不引入外部产品对标。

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
- F1 未发现新增旁路：没有新写路径绕过 `CommitDocument` / `UpsertCanvasDocument`（原文写作 `UpsertCanvasProject`，该符号不存在）/ `DeleteCanvasProject`，N7 历史重放仍未接生产写核。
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

## 7. 最终收口登记（2026-12-10）

> 终审性质：只读核验 + 本施工单收口。未改代码、测试、golden，未触碰 `docs/design/pr9-step18-final-composition.md`。终审基线 HEAD `5532b75d5`，7 个相关提交均在 `codex/local-changes-bundle-pr9`，未 push。状态由"施工定稿，可派发"改为"已收口"。

### 7.1 提交登记

| 批次/用途 | commit | 登记 |
| --- | --- | --- |
| F3 前端测试 | `21178c7a4` | task-result/mirror、事件链、字段草稿测试；只加测试不改生产链 |
| F2 后端测试 | `125a2273a` | 冲突策略 characterization 回归，钉住 LWW/high-water/CAS 旧行为 |
| F4 manifest 守卫 | `56cec9f2a` | exporter/golden/front accessor 一致性守卫 |
| 派前口径修订 | `31768bac2` | §0.1/§0.2 收紧 top-level set_field 与水位口径 |
| P1 冲突策略声明化 | `7bd3288cf` | capability v7 + documentFields/taskContract/mergePolicy 单一声明源与写核/前端同源 |
| P2 watermark 收敛 | `d9fba977e` | 水位单一结构/构造函数、扁平 JSON、白名单事件构造与 no-op/restore/跨 epoch 守卫 |
| P2 勘误 | `5532b75d5` | 修正施工单中 P2 未动的过期表述 |

### 7.2 关键落地与终审结论

- **P1 PASS**：`capability/conflict_policy.go:41-90` 声明 `TaskContract`/document fields；`capability/merge_policy.go:10-24` 定义策略枚举；`capability/field_contract.go:53-62` 让 `Field` 携带 `MergePolicy/FencePath/TimestampPath`；`capability/manifest.go:19-40,84-112` 与 `capability/registry.go:251-293,443-457` 把声明进导出面与 hash。写核 `operations.go:83-87,287-304,596-665` 与 `operations_field_fence.go:12-96` 均从 capability 读取策略，旧的 `task/idCounters` 字面判断和 `mergeTaskTimestamp bool` 调用参数已删除；前端 `capability-manifest.ts:86-144` 与 `canvas-sync-rebase.ts:12-15,82-103` 从同一 manifest task contract 推导 rebase。`canvas-capability.generated.json:2-3,23-227` 为 `canvas-capabilities/v7`，hash/字段/taskContract 同源。
- **P2 PASS**：`commands/contracts.go:13-96` 定义 `EventWatermark`/`CanvasWatermark` 与唯一构造函数；`commands/events_public.go:65-79,148-158,214-244` 与 `operations_apply.go:39-46` 通过 `NewCanvasWatermark`/`NewEventWatermark`/`NewCanvasEvent` 出口，AST 守卫 `commands/watermark_test.go:57-107` 禁止散拼水位字段。扁平 JSON 字节、`CanvasEvent` 白名单、no-op/restore/跨 epoch 不变量分别由 `commands/watermark_test.go:17-55,109-165` 与 `web/test/canvas-event-watermark-dto.test.ts:12-37` 锁定。口径以 §0.1/§3 P2 与本登记为准：`eventSeq` 不从 `revision` 派生，§1 的早期目标表述作废。
- **事件链/changes PASS**：`canvas-event-consumer.ts:949-1000` 逐事件 `applyChanges(projected, event.changes)` 并仅按本页聚合 delta；`user-data-sync.ts:526-555` 转交 `acceptProjection`，由 `install-canvas-projection-event.ts:127-211` 用 `applyCanvasChangeSet` 做字段级增量安装并保护本地脏字段。WS/receipt 只作水位与 ACK 等值信号，不直接安装；`F3-1` 测试用毒药 `receipt.changes` 验证不落 store。
- **BYPASS 未发现**：顶层 `set_field` 白名单、node 字段门、task 结果范围均从 capability manifest 读取；未发现三面写绕过 `CommitDocument` / `UpsertCanvasDocument`（原文 `UpsertCanvasProject` 不存在）/ `DeleteCanvasProject`，N7 后端历史重放仍冻结、未接生产写核。

### 7.3 验收结果

| 验收 | 结果 |
| --- | --- |
| `git status --short --branch`（终审前） | 仅 `docs/design/pr9-step18-final-composition.md` 被并发 session 修改；无未提交代码，7 个提交均存在 |
| `cd backend && go test ./internal/canvas/... ./internal/architecture/... -count=1` | canvas/capability/commands/architecture 等包全绿；唯一 FAIL 见 §7.4 |
| `cd web && bun run typecheck` | PASS，0 error |
| `bun test test/canvas-capability-accessors-guard.test.ts ... test/canvas-field-draft-undo.test.ts` | 6 文件 30 pass / 0 fail |
| `bun test test/canvas-projection-event-install.test.ts ... test/canvas-event-authority-probe.test.ts` | 5 文件 105 pass / 0 fail（含 W2 早退例外、changes 安装链、本地脏字段保护、W3 心率解耦） |

### 7.4 已知非本批失败 / 未决风险（不自行修代码）

- **非本批 FAIL**：`TestCloudAgentPrevisCameraRecipesMatchFrontendGolden` 读取 `app/testdata/previs_camera_recipes.json` 失败（系统找不到路径）。该测试与 testdata 均不在本批写集，本批未改、不作为 P1/P2 验收阻塞。
- **证据缺口**：事件套件注明 `P2-D2-09/D2-15' browser-UI evidence gap harness`——真实 `useCanvasProjectLifecycle` 未挂载，真实 Web Locks + 双标签 UI 未由该 harness 证明；现有替代证据为 install-chain test 与 real-wiring script。登记为既有证据边界，不宣称浏览器 UI 双标签验收。
- **代码 GAP**：本批未发现；不因上述非本批失败扩大写集。

---

## 8. R1 砍掉 Agent 撤销（2026-12-10 深夜新开，待派发）

> 产品裁决：只有**前端动作**需要撤销（`commands/history.go` 的 clientID/operationID CAS 栈，保留不动）；**Agent/后端运行造成的画布修改不再支持撤销**——新值直接覆盖即可。据此删除整条 Agent 撤销链，但**保留 mutation 记录的审计/新鲜度用途**（见 §8.3 不可碰）。
> 证据口径：全部来自当前 HEAD `590db4f91` 只读侦察（file:line）。

### 8.1 裁决依据

- Agent 撤销是严格 CAS 语义：`runops/undo.go:34,105` fold 快照链 + 冲突检测，"被后续编辑过"即 `AgentUndoConflict` 拒绝（`:117`）——不是覆盖式，语义重、成功率低。
- 它与"新值覆盖即可"的产品定位冲突：保留它就要为每个写工具维护 8MB 上限的 Before/AfterJSON 双快照（`canvas_mutation_record.go:45-66`）和 6 个版本状态位，成本高。
- 前端撤销（`commands/history.go:65-68` `Undo`/`Redo`）走独立路径，不依赖 Agent 撤销链，删除后者不影响前者。

### 8.2 R1 写集（删除/收窄，精确路径）

| # | 路径 | 动作 |
|---|---|---|
| 1 | `backend/internal/canvas/agentadapter/runops/undo.go`、`undo_operation.go` | **整文件删除**（撤销算法 + UndoOperation/UndoTransaction 接口） |
| 2 | `backend/internal/canvas/agentadapter/canvasruntime/history_tools.go` | **整文件删除**（`canvas_undo`/`canvas_redo` 工具实现） |
| 3 | `backend/cmd/server/bootstrap/step17_canvas_undo.go` | **整文件删除**（`step17CanvasUndo` 撤销事务适配） |
| 4 | `backend/cmd/server/bootstrap/cloud_agent_run_control.go` | 删 `UndoCloudAgentRun`(`:443-447`)、`RecordAgentCanvasUndo`(`:449-461`)、`CloudAgentUndoResult` 别名（在 `cloud_agent_preflight.go:230`） |
| 5 | `backend/cmd/server/bootstrap/host_0.go` | 删 `AgentCanvasUndo` 字段（`:339`） |
| 6 | `backend/cmd/server/bootstrap/step17_bootstrap.go` | 删 `svc.AgentCanvasUndo = newStep17CanvasUndo(...)` 装配（`:180`） |
| 7 | `backend/cmd/server/agent_execution_adapter.go` | 删 `UndoCloudAgentRun` 适配（`:91-92`） |
| 8 | `backend/internal/handler/agent_execution_ports.go` | 删 `UndoCloudAgentRun` 接口方法（`:51`） |
| 9 | `backend/internal/handler/agent.go` | 删 `POST /agent/runs/:id/undo` 路由（`:335-369`）；核对 `storage_guard.go` 是否需同步移除登记 |
| 10 | `backend/internal/canvas/agentadapter/canvasruntime/canvas_mutation_record.go` | **收窄**：保留 mutation 元信息记录，停写 `BeforeJSON`/`AfterJSON`/`BeforeSnapshotHash`/`AfterSnapshotHash`/`HasSubmittedTask`、去掉 `not_undoable` 状态分支（`:45-66`） |
| 11 | `backend/internal/model/cloud_agent.go` | `CloudAgentCanvasMutation`(`:91-105`)：删 4 个快照字段 + `HasSubmittedTask` + `UndoneAt`；`Status` 去掉 undone 语义（保留 applied/已提交等审计值，按实际枚举收窄） |
| 12 | `backend/internal/repository/cloud_agent.go` | 删 undo/redo 专用查询与状态变更：`CloudAgentCanvasMutationForUndo`(`:627`)、`ForRedo`(`:636`)、`MarkCloudAgentCanvasMutationUndone`(`:643`) 及其 reapply 对应方法；保留 `CloudAgentCanvasMutationChain`/`Latest...ForCanvas`（审计日志用） |
| 13 | Agent 工具注册链：`backend/internal/agent/registry/definitions.go:89`、`registry/catalog.go:43`、`agent/receipt/receipt.go:34-35`、`canvasruntime/session_dispatch.go:13-14,71`、`tool_categories.go:22`、`tool_compile.go:329`、`tool_receipt.go:115-116`、`tool_support.go:80,113`、`write_preview.go:44` | 从各处枚举/分支中移除 `canvas_undo`/`canvas_redo`；**重新导出工具 schema**：`cd backend && go run ./cmd/export-agent-tool-schema`，同步 `agent/harness` 制品（CI 会比对） |
| 14 | 前端：`web/src/services/api/agent.ts:210-212` `undoAgentRun`、`web/src/services/agent/panel-adapters.ts:53-54` `undoRun?`、`web/src/components/canvas/agent/canvas-agent-adapter.tsx:105-107`、`web/src/components/agent/agent-panel.tsx:751-755,973` | 删撤销 API、适配器方法、UI 入口（`AgentRunUndoAction`/`undoOffer`） |
| 15 | 前端独立模块：`web/src/lib/agent/agent-run-undo.ts`、`web/src/lib/canvas/agent-run-undo.ts` | 若仅为 Agent run 撤销服务则**整文件删除**；先核实是否有其他引用 |
| 16 | 测试：`backend/cmd/server/bootstrap/legacy_cloud_agent_undo_test.go`、`backend/internal/handler/agent_undo_test.go`、`agent_undo_conflict_test.go`、`web/src/lib/canvas/agent-run-undo.test.ts` | 随实现删除/收窄 |

#### 8.2.1 首派复核新增的写集（2026-12-10 深夜，穷尽 grep 补全）

首派子 agent 按纪律停下，报告 §8.2 遗漏以下真实消费者。逐项复核属实，**全部纳入 R1 写集**：

| # | 路径 | 动作 |
|---|---|---|
| 17 | `backend/internal/service/aliases_types.go:71` | 删 `CloudAgentUndoResult = runops.UndoResult` 别名（删 `undo.go` 后此行编译失败，必须同批改） |
| 18 | `backend/internal/repository/cloud_agent_resource_lease.go:94,103` | `CloudAgentCanvasMutationChain` / `Latest...ForCanvas` 的状态过滤 `[]string{"applied","not_undoable"}`——remove `not_undoable` 值后改为只过滤 `applied`（**保持这两个方法的功能**，它们支撑写路径新鲜度/租约判定，不是撤销） |
| 19 | `backend/internal/kernel/agent_errors.go:11,18-20` | 删 `ReasonAgentUndoConflict` 常量 + `AgentUndoConflict()` 构造函数 |
| 20 | `backend/internal/apierr/reasons_agent.go:10`、`reasons_http.go:44` | 删 `agent_undo_conflict` 错误码注册；**注意** apierr 有完整性/CI 守卫（错误码枚举与契约同步），删后跑全量 backend test 确认无 baseline 失配，若有则同步基线 |
| 21 | Agent 工具注册链补充：`backend/internal/agent/registry/definitions.go:89`、`registry/catalog.go:43`、`agent/receipt/receipt.go:34-35`（已在 §8.2 #13）**外加** `canvasruntime/canvas_tool_rules.go:12`、`session_dispatch.go:13-14,71`、`tool_categories.go:22`、`tool_compile.go:329`、`tool_receipt.go:115-116`、`tool_support.go:80,113`、`write_preview.go:44` | 全部移除 `canvas_undo`/`canvas_redo` 枚举行（§8.2 #13 已列此处做完整锚点，避免漏改） |
| 22 | `backend/internal/handler/openapi.yaml` | 删除 `POST /agent/runs/{id}/undo` 路由定义（handler 路由见 §8.2 #9）；`handler/openapi_contract_test.go` 要求规范无未注册路由 |
| 23 | `backend/internal/architecture/cmd_bootstrap_shrink_baseline.json`、`cmd_composition_ratchet.json` | 若删除 bootstrap 文件/函数导致基线条目失效（冻结值 > 实际值属允许的下调，但条目引用不存在的符号可能报错），跑 architecture 守卫测试，按结果收紧/删除对应条目 |
| 24 | `backend/cmd/server/bootstrap/cloud_agent_preflight.go:230`、`cloud_agent_run_control.go:461` | §8.2 #4 已列，补锚点：两个文件同时含 `CloudAgentUndoResult` 别名与 `canvas_undone` 事件发射（`run_control.go:461`），一并删除 |
| 25 | `backend/internal/canvas/agentadapter/canvasruntime/canvas_mutation_record.go` | §8.2 #10 已列；补：`not_undoable` 状态赋值（`:50,67`）删除后，`CloudAgentCanvasMutation.Status` 只保留 `applied` |
| 26 | 迁移：新增 `backend/internal/database/migrations_<new>_remove_agent_undo.go`，迁移号 **122**（当前最大 `canvasSnapshotBaselineMigrationVersion=121`，见 `migrations.go`；**不是** 115），checksum 自定义 | 在 fresh cut 语义下删除 `before_json/after_json/before_snapshot_hash/after_snapshot_hash/has_submitted_task/undone_at` 列；`status` 列保留（审计值 applied）；更新 `CurrentSchemaVersion` 链尾、`schema.go` / `migrations_agent.go` 的模型注册不变（表仍在） |
| 27 | 前端完整集：`web/src/lib/agent/agent-run-undo.ts`、`web/src/lib/canvas/agent-run-undo.ts`、`web/src/lib/canvas/agent-run-undo.test.ts`、`web/src/lib/agent/agent-tool-presentation.ts:23-24,99-100,180`、`web/src/lib/canvas/agent-approval-presentation.ts:48,167`、`web/src/lib/agent/conversation-events.ts`、`web/src/lib/canvas/cloud-agent-events.ts:7,94`、`web/src/services/agent-canvas-sync.ts:24,71`、`web/src/components/agent/agent-chat-ui.tsx`、`agent-panel-controls.tsx`、`web/src/components/canvas/canvas-cloud-agent-chat-ui.tsx`、`web/src/services/api/error-codes.ts` | 全部移除撤销相关的工具展示、事件类型（`canvas_undone`）、错误码映射、UI 入口；§8.2 #14/#15 已列部分，此处补全 |
| 28 | CI 契约：`scripts/verify-agent-canvas-parity.py:413,457-476`（`undo_restores_middle_node_order` / `multi_step_undo_redo_branch` 等场景） | 删除/改写撤销测试场景；该脚本是 quality.yml 门禁，CI 会跑 |
| 29 | 测试全集：`backend/cmd/server/bootstrap/legacy_cloud_agent_undo_test.go`、`backend/internal/handler/agent_undo_test.go`、`agent_undo_conflict_test.go`、`backend/internal/canvas/agentadapter/runops/*undo*test.go`、`agentreceipt/receipt_test.go:43`、所有含 `canvas_undo`/`canvas_redo` 场景的测试 | 随实现删除/收窄 |

> 写集全量约 **40+ 文件**，横跨后端生产/迁移/测试、前端展示/API/UI、CI 脚本、契约与架构基线。首派已验证：这是单次重构，不是"删几个文件"。派发时用 `git grep`（而非本文清单）作为最终核对源，逐个符号清零生产代码引用。

### 8.3 不可碰清单（删除撤销时最容易误伤的安全契约）

| 项 | 原因 |
|---|---|
| `web/src/lib/canvas/**` 的 `canvas` 命令 snapshotHash 校验（如 `canvas_board.go:95`、`canvas_layout.go:155`、`canvas_drawing.go:157`、`canvas_batch_table.go:202`、`canvas_command_write.go:35`） | **所有写工具的 fail-closed 新鲜度契约**（stale_snapshot → 拒绝写），与撤销无关。删了会让 Agent 在过期画布上覆盖他人修改 |
| `cloud_mutation_plan.go:prepareCloudAgentCanvasMutation` 与 plan 里的 `BeforeSnapshotHash` | 写前校验 + 写后回执用，属写路径安全，不是撤销锚点。只停"落库到 mutation 表的快照字段"，不动 plan 自身 |
| `CloudAgentCanvasMutation` 表本身、mutation chain / `canvas log` 审计（`canvas_read_rules.go:416-430`） | 审计与运行追踪用途；已用迁移号不得挪用（当时写作「v75 之后」；2026-12-11 实测 fork Agent 运行时到 v78），删列需新迁移号（fresh cut 可删列但要有迁移） |
| `commands/history.go` 前端 Undo/Redo、`web/src/pages/canvas/use-canvas-operation-history.ts` 前端撤销栈 | 用户明确保留的前端动作撤销 |
| 事件链 consumer / install / authority-probe / lifecycle | D2 收口安全缝 |
| `field_merge.go` strict/eligible 分流 | D2 安全载体 |
| `docs/design/pr9-step18-final-composition.md` | 并发 session 写集（若仍存在），禁止触碰 |

### 8.4 验收

1. `cd backend && go test ./internal/canvas/... ./internal/handler/... ./cmd/server/... -count=1` 全绿；`go vet ./...`。
2. `cd web && bun run typecheck` 0 error；相关 bun test 全绿。
3. `go run ./cmd/export-agent-tool-schema` 产出的 `agent/harness` 制品与仓库一致（CI 契约）。
4. 前端不再有 Agent run 撤销入口；`POST /agent/runs/:id/undo` 返回 404；前端动作撤销（Ctrl+Z / 操作历史）仍可用。
5. Agent 写工具的 stale_snapshot 拒绝行为保持不变（抽查 `canvas_apply_ops` 过期 hash 仍被拒）。
6. `git diff --check` 干净。

### 8.5 派发纪律

- 本批 R1 **串行单 agent**（写集跨后端多目录 + schema + 前端 + 工具制品，并行易冲突）。
- 接单 agent 完成全部验收后自行 `git add` 限定写集（显式列路径，不用 `git add -A`）+ `git commit`（中文 message，说明"移除 Agent 画布撤销链，保留 mutation 审计与写路径新鲜度校验"），报告 commit hash；默认不 push。
- 写集以 §8.2 + §8.2.1 为基线，但**最终核对源是 `git grep`**：逐个符号（`UndoResult`/`UndoOperation`/`canvas_undo`/`canvas_redo`/`canvas_undone`/`not_undoable`/`UndoneAt`/`undoAgentRun`/`agent_undo_conflict` 等）清零生产代码引用；发现未列消费者属预期内，按同类规则一并清理即可，不必停下。
- 唯二需要**停下报告**的情形：① 写工具的 snapshotHash fail-closed 校验与撤销锚点无法干净分离；② 删除快照字段/错误码导致 architecture baseline 或 apierr 完整性守卫无法在不改语义的前提下通过。这两种交主 agent 裁决。
