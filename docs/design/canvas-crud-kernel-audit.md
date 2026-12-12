# 统一 CRUD 内核审计：提升空间、旁路与架构 friction

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`app/cloud_agent_canvas_commandrun.go`、`app/cloud_agent_tool_dispatch.go`、`app/cloud_agent_storyboard_generation.go` 等路径；`internal/app` 已删除，现为 `backend/internal/agent/**`。
> 已过时：`UpsertCanvasProject` 符号不存在；画布写入口是 `Repository.UpsertCanvasDocument`（`repository/repository_assets_canvases.go:130`）/ `Repository.DeleteCanvasProject`（`:203`），投影函数 `projectCanvasWrite` 在 `repository/canvas_command_projection.go`。
> 仍有效：内核 `ExecuteHost` 入口与旁路审计方法。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 日期：2026-12-03。状态：**只读审计，未改生产代码、未提交、未 push**。**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**；本文 C 阶段编号仅作阶段号引用，审计所记整份写回主链为 R1–R4 前现状、R1–R4 后退役。
> 基线：`canvas-unified-crud-facade-plan.md`（A1/B1/C1/D1 已定稿）。审计范围 HEAD `14403c71f`；并发 session 正在改的 `cloud_agent_canvas_command*.go` 只读，不碰。
> 方法：三个只读子 agent 分维度审计（旁路 / 内核机制 / agent 语义承载），主 agent 对 P0 结论逐条复核（`Execute` 调用点、`AfterCommit` 注入、`ledger=nil` 传参均已亲自核实）。
> 证据规则：**【事实】**=代码可直接验证；**【推论】**=基于调用链的判断，需联调或压测确认。

---

## 0. 结论先行

**内核本身能力确实完整，但 A1 的落地前提有瑕疵：`commands.Service.Execute` 在生产中零调用，真正承载绝大多数写入的是另一条无命令级幂等的整份写回链**（审计时现状主链，R1–R4 后退役：此为 R1–R4 前现状，结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。这不是"内核不够好"，而是"内核是测试用能力，生产走旁路"——C1 若直接把 browser 迁入 `Execute`，会迁进一个从未在生产跑过的入口。

| # | 发现 | 紧迫度 | 对已定裁决的影响 |
| --- | --- | --- | --- |
| 1 | `commands.Service.Execute` 生产零调用，仅 13 个测试调用；生产命令写走 `ExecuteHost` 与 facade `WritePort` | **P0** | A1 需补充裁决：是把 `Execute` 真正接通生产，还是把"唯一 Mutate"改定义为命令包全入口（`Execute`/`ExecuteHost`/history）共用内核 |
| 2 | Agent / 4AI 整份写回链（facade → `saveCloudAgentDocument` → `saveCreationCanvasWithHistory` → `SaveAgentCanvasWrite`）绕开 CommandTransaction，只有 revision 单重 CAS、无 CommandReceipt、写端口显式传 `ledger=nil`（审计时现状主链，R1–R4 后退役：此为 R1–R4 前现状，结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） | **P0** | B1 前置门与真正落库不在同一 CAS 口径，字段级过期在窗口内兜不住——C2 开工即撞 |
| 3 | 幂等键含 `DocumentEpoch` 与 `ClientID`（agent 的 clientID = `"agent:"+run.ID`），跨 epoch / 跨 run 重试绕过幂等造成重复写 | **P0** | 需在 C0 补充"稳定幂等键契约"裁决：runID 移出幂等键、跨 epoch 复用 `CommandReceiptAnyEpoch` |
| 4 | `AfterCommit` 生产从未注入，真正通知走 repository 级 `canvasChangeNotifier`；两套通知机制割裂 | **P0** | C4 patch 公共化前必须二选一，否则双通道语义分叉 |
| 5 | `Receipt.Changes` 只有 after 值（before 在 `PlanResult.Inverse` 但 `Receipt` 不带），且无 `cloudAgentPatchCoversDocument` 等价完整性校验 | **P0** | patch 从 Changes 投影的"信任转移"需显式裁决；否则前端三方合并缺 before 与安全阀 |
| 6 | `s.mu` 是进程级单例锁，所有画布写在进程内串行；但 DB 级 revision CAS 跨实例有效 | P1 | C1 已定不放宽频率，锁暂不改造；扩容时改 per-canvas 分片 |
| 7 | `ExpectedEntityVersions` 在多数 agent/task 写路径为空，三重 CAS 退化为单 revision CAS | P1 | C1/C2 入口需强制填 `BaseRevision` + 读集 entity versions，否则"三重 CAS"名不副实 |
| 8 | 审批/preview 状态在 `StateJSON` 独立 CAS，与画布本体两套幂等键空间 | P1 | 属结构性第二写链，协议无法合并；adapter 需建立显式关联键 |

---

## 1. 旁路审计：`Execute` 悬空，整份写回才是主链（审计时现状主链，R1–R4 后退役）

### 1.1 `Execute` 生产零调用【事实，已复核】

全仓非测试代码中 `.Execute(` 的命中全部是**同名但不同类型**的方法：`facadeService.Execute`（`app/cloud_agent_canvas_commandrun.go:126`、`cloud_agent_tool_dispatch.go:400`）、`canvascommand/execute.Runner.Execute`、`ecommerceskills` / `emailtpl` 的同名方法。`commands.Service.Execute`（`service.go:511-628`）只被 13 个 `_test.go` 调用。`commands.Service.Create`（`:142`）同样无生产调用。

生产真正在用的命令入口是：`ExecuteHost`（`tasks/service.go:71`、`tasks/previs.go:21`、`tasks/materializer.go:76`、`app/cloud_agent_storyboard_generation.go:238`）与 facade 写端口（最终落到 `SaveAgentCanvasWrite`）。

### 1.2 三面真实写入链

| 面 | 真实链路 | 是否经 Service.Execute | 幂等 | CAS |
| --- | --- | --- | --- | --- |
| browser | `ApplyUserCanvasOperations`（`canvas/operations_apply.go:57,145`）→ `tx.UpsertCanvasProject` | ❌ | `CanvasMutationReceipt` by MutationID（`:99-113`） | `id+revision=?`（`repository_assets_canvases.go:158-160`） |
| browser 整份保存 | `user_data.go:302` → `canvas_history.go:37-75` → `upsertCanvasProjectProjected`（审计时现状主链，R1–R4 后退役：此为 R1–R4 前现状，结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） | ❌ | 无 receipt | 客户端 revision |
| agent / 4AI | facade `Execute` → `WritePort.Write` → `applyCloudAgentCanvasCommandWithLedger`（`facade_adapter.go:238`）→ `saveCloudAgentDocument` → `saveCreationCanvasWithHistory`（`cloud_agent_media.go:611-635`）→ `canvas_bridge.go:351` → `SaveAgentCanvasWrite`（审计时现状主链，R1–R4 后退役：此为 R1–R4 前现状，结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） | ❌ | 无 CommandReceipt | `before.Revision` 单重（`canvas_commands.go:195-213`） |
| agent 撤销 | `cloud_agent_undo.go:159-168` → 同一整份写回链（绕过 `commands.Service.Undo`）（审计时现状主链，R1–R4 后退役：此为 R1–R4 前现状，结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan） | ❌ | 无 | 同上 |
| program/task | `ExecuteHost`（`host_mutation.go:16-146`）→ `s.persist` → `SaveAgentCanvasWrite` | 经命令包，但非 `Execute` | CommandReceipt（body=`{domain,command,input}`） | epoch + 部分 checkVersions |
| shortplay | `shortplay_canvas.go:60` / `shortplay_canvas_cards.go:189` → 直 `UpsertCanvasProject` | ❌ | 无 | revision + 冲突回读 |

### 1.3 命令包内部不是"重复实现"（修正提案口径）

`Execute`、`ExecuteHost`、`Undo/Redo/RestoreVersion` 都复用同一 `s.persist`（`service.go:630-729`）、同一 `CommandReceipt` 表 / `receiptKey`（`:247-249,533-540`），最终物理写都收敛到 `SaveAgentCanvasWrite`（`:693`）。差异在前置门禁、幂等 body 形状、CAS 严格度与回执附加字段：

- `ExecuteHost`：`task_result` 故意跳过 `checkVersions`（`host_mutation.go:102-106`），靠 mutator 内任务绑定校验——**不能被硬塞进 `Execute` 的三重 CAS，否则迟到结果会丢**。
- `changeHistory`（Undo/Redo）：复用 persist，但不调用 `AbandonRedo`，回执不带 Reset（`history.go:151,212-214`）。
- `RestoreVersion`：提交后回写 receipt/event（`history.go:384-390`），形态最特殊。
- `media_versions.go`：只读 + planner 纯函数，**不是写旁路**（修正旧判断）。

**旁路分级**（按对收敛的破坏程度）：

- **致命**：`Execute` 生产悬空；agent/4AI 整份写回无命令级幂等；browser `CanvasMutationReceipt` 与内核 `CommandReceipt` 双轨；整份保存/历史恢复共用无 receipt 底写口（审计时现状主链，R1–R4 后退役：此为 R1–R4 前现状，结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。
- **中等**：shortplay 直 Upsert；项目解绑直写（`repository_projects.go:398-410`）；创建画布走 Upsert 而非 `service.Create`；Undo/Redo 生产无调用者。
- **可接受**：一次性迁移（`migrations_media_versions.go:153-161` 有 revision CAS + 强制投影）；schema 工具；`storage_migration.go:159` 裸 `repo.Save` 无 CAS 但仅一次性且需标记。

---

## 2. 内核机制审计：四个 P0

### 2.1 幂等键漏洞【P0 · 事实】

`receiptKey`（`service.go:247-248`）= `(OwnerID, CanvasID, Epoch, ActorID, ClientID, OperationID)`，DB 主键同构（`model/models_canvas_commands.go:22-27`）。

- **跨 epoch**：键含 `Epoch`，旧 epoch 重放被 `:530-532` 拒绝（设计意图）；但**换新 epoch + 同 OperationID** 重放 → 键不同 → 重复执行。系统已有 `CommandReceiptAnyEpoch`（`repository/canvas_commands.go:81-85`，被 `cloud_agent_storyboard_recovery.go:68,158` 使用）却未用于 `Execute` 幂等路径。测试仅覆盖旧 epoch 被拒（`service_test.go:194-205`），未覆盖"新 epoch + 同 opID 重放"。
- **跨 run**：agent 的 `ActorID` 实际是 userID（`cloud_agent_media.go:501`），不变；但 `ClientID = "agent:"+run.ID`（同处），run 重启 → clientID 变 → 键变 → 幂等失效。审批 OperationID 是 `ato_<sha256(runID+taskID+callID)>`（`agent_scheduler.go:207`），同样与 run 绑定。`agentActor` 靠 `strings.CutPrefix(clientID, "agent:")` 反解 RunID（`service.go:731-739`），是"约定即协议"的脆弱点。

**建议**：actorID/clientID 用稳定标识，runID 移入事件元数据；跨 epoch 幂等查询接 `CommandReceiptAnyEpoch`；补重放测试。

### 2.2 AfterCommit 与通知双通道【P0 · 事实，已复核】

`ServiceOptions.AfterCommit`（`service.go:25`）在 `Execute`（`:625-627`）/ `ExecuteHost`（`host_mutation.go:142-144`）/ history（`:212-214,395-397`）尾部调用，但**生产构造 `NewService` 时从未注入**（`app/canvas_command_runtime.go:16`、`cloud_agent_storyboard_generation.go:231`、`cloud_agent_read_tool.go:163` 等均无此字段），只有测试赋值。

真正的生产通知是 repository 级 `canvasChangeNotifier`（注册于 `app/service.go:190-192`，`canvas_change_notifications.go:53-66` 事务提交后按 canvas 去重取最大 revision），发布 `canvas_changed{revision, actor}`（`canvas/realtime.go:155-164`）；Redis 失败仅告警、靠客户端状态校验兜底（`:204-218`），无 outbox。

**风险**：`AfterCommit` 在 `s.mu.Unlock()` 后同步调用、无 error / retry / recover，panic 会中断已提交 ACK 的返回。C4 若给生产注入 AfterCommit 推 patch，会与 notifier 形成双通道。

**建议**：C4 前裁决唯一事件通道——要么统一注入 AfterCommit 并废弃 notifier 的画布通知部分，要么 patch 也走 notifier、内核 AfterCommit 彻底删除。

### 2.3 Changes → patch 的安全阀缺失【P0 · 事实】

`ChangeSet`（`contracts.go:175-181`）含 Entities / Fields / NodeOrder / ConnectionOrder / RecreatedEntities；`Diff`（`planner.go:263-310`）确实覆盖文档全部变化，表达力足够。但：

- **无 before**：`ChangeSet` 只有 after 值或 Delete 标记（`contracts.go:166-174`）；before 在 `PlanResult.Inverse`（`:182-193`）里，`Receipt` 不带。agent envelope 需要 `{before,after}` 成对值与 `previousNodeOrder/previousConnectionOrder`（`cloud_agent_canvas_events.go:138-143`）——从 `Receipt.Changes` 投影必须补第二数据源（自留 before 或查 `CanvasActorHistory.InverseJSON`）。
- **无安全阀**：`cloudAgentPatchCoversDocument`（`cloud_agent_canvas_events.go:267-292`）只对 app 层 before/after 文档 diff 生效（`:115-122`），**不校验 `Receipt.Changes`**。若前端从 Changes 投影 patch 并确认 revision，缺"遗漏检测"。
- **影子字段口径不一致**：完整性判定豁免 `title/updatedAt/viewport/row metadata`（`:279,283`），`Diff` 却会把它们放进 `Fields`——投影时需统一，否则下发"被认为无变化"的字段。
- **`RecreatedEntities` / `Receipt.Reset`**：前者是 Changes 独有生命周期语义，完整性判定不感知；后者只在 undo/redo 设置（`history.go:383`），`Execute` 的 persist 不设。

**建议**：把完整性判定抽为域包纯函数，Changes 投影后校验；或显式裁决"信任内核 diff"并把 before/Inverse 纳入 `Receipt`。

### 2.4 全局锁与 CAS 实际强度【P1 · 事实】

`Service` 是进程级单例（`app/service.go:103`、`app/canvas_command_runtime.go:11-18`），`s.mu`（`service.go:30`）被 Execute / ReadSnapshot / Create / Undo / ExecuteHost 共用，覆盖整个事务（`:519-624`）——跨画布写在进程内串行。但 `SaveAgentCanvasWrite` 的 `UPDATE ... WHERE revision=?` + `RowsAffected != 1 → conflict`（`canvas_commands.go:205-212`）与账号/画布行锁（`agent_compat.go:151-161`）跨实例有效，所以全局锁是"进程内一致性 + 幂等读防竞态"，不是唯一正确性兜底。

`checkVersions`（`service.go:438-461`）：`ExpectedEntityVersions` 为空时退化成只比 `BaseRevision`（`:446-451`）。entity version key 是 `node:<id>` / `connection:<id>` 等实体级（`planner.go:167-215`），Generation 是生命周期计数而非字段值；字段级 CAS 靠 `Operation.FieldBaselines`（`field_merge.go:94-153`，仅 `update_node` 有效）。多数 agent/task 写路径不填这些字段（`tasks/materializer.go:71`、`cloud_agent_storyboard_generation.go:237`）。

**建议**：C1/C2 adapter 强制填 `BaseRevision` + 读集 entity versions + `FieldBaselines`；锁分片留作扩容项（C1 已定不放宽频率，不阻塞开工）。

---

## 3. Agent 语义承载 friction（C2 开工即撞）

| # | agent 专属语义 | 内核支持 | adapter 必须做 | 风险 |
| --- | --- | --- | --- | --- |
| 1 | 读账本 fail-closed 前置门 | ❌（`Command` 无账本字段，`contracts.go:131-140`） | 保留 `FreshnessPort`，但当前 facade 写端口传 `ledger=nil`（`facade_adapter.go:238,248`），判定与落库不在同一 CAS 口径 | **高**：字段级过期在窗口内兜不住 |
| 2 | 唯一 Mutate = `Execute` | ❌ 当前未成立 | 把 `Write/Land` 端口改投 `Command`，带 `BaseRevision=读取时 revision` + FieldBaselines | **高**：`saveCloudAgentDocument` 与内核并存 |
| 3 | 字段级过期检测 | 部分（需 adapter 投影 FieldBaselines） | 把读账本 `TargetFields` 指纹还原为 `FieldBaselines`；否则退化为 revision CAS | 中 |
| 4 | `{before,after}` + 完整性闸门 | ❌（Receipt 无 Inverse） | 自留 before 或新增 Inverse 查询；重定义差集全等证明 | **高**：第二数据源 |
| 5 | envelope `eventId/origin/complete/slimmed/mutationId` | ❌ | 全部 adapter 补；统一 mutationId 与 OperationID 键空间 | 中 |
| 6 | 审批 / preview / 逐 op 决策 | ❌（协议字段缺失） | 保留 `cloudAgentApproval` / `PlanState` 投影，建立与 Receipt 的关联键 | **高**：`MutateCloudAgent` 独立 CAS，结构性第二写链 |
| 7 | 编辑租约 | ✅（`service.go:693` → `canvas_commands.go:199` → `canvas_edit_leases.go:83-145`） | 无需额外工作；agent 无凭证、`node_locked` 语义保留 | 低 |
| 8 | actor/run 归属 | 部分（ActorID=userID，ActorKind 恒 agent） | 规范 clientID；跨 run 续轮幂等键延续需验证 | 中 |

**B1 的最实质问题**：当前 facade 在入口判一次新鲜度（`canvascommand/facade/facade.go:273-284` → `gate.CheckFreshness` fail-closed），但随后 `Write` 端口传 `ledger=nil`（`facade_adapter.go:238`），`prepareCloudAgentCanvasCommandPlan` 因 ledgers 为空跳过账本检查（`cloud_agent_canvas_command_write.go:112-117`），重新现读画布并在新 doc 上执行命令（`cloud_agent_read_ledger.go:37-39` 注释自承：revision CAS 在"同一把写锁内刚读到，对更新型写入恒成立"）。**即判定通过后到落库之间，字段级过期实际不被兜住**——这正是 B1 要求 fail-closed 要防的事。

---

## 4. 对 C0 裁决的影响与建议补充裁决

审计**不推翻**四项裁决，但暴露 A1 的落地前提需要补一条契约裁决。建议 C0 补三项：

| # | 补充裁决 | 选项 | 建议 |
| --- | --- | --- | --- |
| A' | "唯一 Mutate"的确切定义 | ① `Execute` 单入口（需把 ExecuteHost 的 task_result 特例、history 的 Reset 特例搬进来）／② 命令包全入口共用内核（Execute+ExecuteHost+history 已是事实），adapter 面只有薄翻译 | ②：符合代码现实，强制 task_result 三重 CAS 会丢迟到结果 |
| B' | 稳定幂等键契约 | ① 现状（epoch+runID 进键）／② actorID/clientID 稳定化、runID 移元数据、跨 epoch 用 `CommandReceiptAnyEpoch` | ②：否则跨 epoch/跨 run 重试重复写 |
| C' | patch 信任模型 | ① 信任内核 diff，把 Inverse 纳入 Receipt + 完整性纯函数／② 保留 adapter before 快照与差集全等证明 | ①：与"patch 是内核回执投影"的 D1 定稿一致，但需补安全阀 |

C1 开工本身不依赖这三项（browser 迁入可用 `Execute` 或 `ExecuteHost` 任一，按 A' 定）；但 **C2（agent 迁入）在 B'/C' 定稿前会撞幂等与 patch 两道 P0**。

---

## 5. 可回溯命令

```bash
cd "F:/Trae projects/open-ai-canvas"
# 内核悬空与入口
rg -n '\.Execute\(' backend/internal --include=*.go | grep -v _test.go
rg -n 'commands\.NewService|canvasCommands' backend/internal/app --include=*.go
rg -n 'AfterCommit' backend/internal --include=*.go | grep -v _test.go
# 旁路
rg -n 'canvas_projects|UpsertCanvasProject\(|SaveAgentCanvasWrite\(' backend --include=*.go | grep -v _test.go
rg -n 'applyCloudAgentCanvasCommandWithLedger|ledger.*nil' backend/internal/app/cloud_agent_canvas_command_facade_adapter.go
# 幂等与 CAS
rg -n 'receiptKey|CommandReceiptAnyEpoch|checkVersions|FieldBaselines|AfterCommit' backend/internal/canvas/commands
# patch 完整性
rg -n 'cloudAgentPatchCoversDocument|cloudAgentShrinkChange|Inverse|Reset\s*=' backend/internal/app backend/internal/canvas/commands
```

## 6. 边界声明

全程只读：未改生产代码、配置、测试；未 git add / commit / push。并发 session 修改的 `cloud_agent_canvas_command*.go` 仅只读检索。审计文档新增于 `docs/design/`，未改已定稿提案的裁决表（影响以本文 §4 补充裁决形式给出）。
