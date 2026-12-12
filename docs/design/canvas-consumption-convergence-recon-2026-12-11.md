# 画布链路收敛调研与分批施工单

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：§6「`eventbus/frame` 名义上有 3 个 handler 消费者、真正写 SSE 帧的只有 `relay_sse.go`」；实测 6 个生产 handler import `eventbus/frame`（`routes.go`、`agent.go`、`agent_wake_stream.go`、`drama_routes.go`、`ecommerce_skill_catalog_routes.go`、`relay_sse.go`）。
> 已过时：「ecommerce 已接入」的隐含口径；`handler/ecommerce_agent_stream_routes.go` 仍手写帧（`Fprintf(c.Writer, "data: %s\n\n")`、`: preparing`），未接 `frame`。
> 仍有效：W7/W10 结论、consumer 871 行、零消费者设施清单与 §11 的冻结建议。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：调研完成。全部结论均回源码核对过行号；无一项经过实测，实测计划见 §10。
> 日期：2026-12-11。基线 HEAD `fec9dc30e`，分支 `codex/local-changes-bundle-pr9`。
> 本文只回答问题，不预设"应该重写"。凡标【推断】者为推理，凡标【未验证】者为无实测证据。

## 1. 定位与边界

本文处理三件事：

1. 画布事件消费编排（`web/src/services/canvas-event-consumer.ts`，1130 行）现在还有没有可再收敛的余量。
2. 后端 canvas 侧还需不需要再抽通用能力包，才能在**降低服务器开销**的同时统一功能、降复杂度。
3. 外部产品（Higgsfield Canvas）的"厚交互层"里，哪些机制真的可迁移。第 3 项单独立文：`docs/design/higgsfield-thick-interaction-layer-reference-2026-12-11.md`（外部参考附录，不得作裁决依据）。

与既有文档的关系：

- `docs/design/canvas-frontend-event-consumption.md` 是消费编排的主设计文档，本文不重复其分节结构，只做增量判断。
- `docs/design/eventsync-unified-module-施工单-2026-12-11.md` §4.4 已裁决"canvas 不迁移到通用模块"，本文不复核该裁决，只记录其后果（见 §6）。
- `docs/design/canvas-changes-consumption-wiring-recon-2026-12-10.md` 提出的三个接线点已全部落地（见 §4），本文不重开。

## 2. 基线：消费管道与触发点

画布同步是三面结构：前端本地写、WS 通知、HTTP 权威读。内容刷新的职责已经收敛到单一管道，`sync-status` 只负责状态不再承担内容 GET（`web/src/pages/canvas/use-canvas-project-lifecycle.ts:395-400`）。

### 2.1 触发点

| 触发 | 位置 | 行为 |
| --- | --- | --- |
| 打开画布就绪 | `use-canvas-project-lifecycle.ts:389` + `canvas-event-authority-probe.ts:127` | 立即一次追赶（无确认记录时 `after=0`） |
| WS `canvas_changed` | `use-canvas-project-lifecycle.ts:405-412` | 只推 `{revision, documentEpoch, eventSeq}` 进通知入口 |
| WS `invalidate` / 断线 | 同上 `:414-418` | 置强制核对位 + 唤醒 |
| 前台恢复 / `online` | `canvas-event-authority-probe.ts:57-68` | 置强制位，由下一次 tick 消费 |
| 30s 兜底 | `canvas-event-authority-probe.ts:4,110-115` | 前台距上次核对 ≥30s 才核对；纯状态 tick 不触发内容核对 |
| 状态轮询 | `use-canvas-project-lifecycle.ts:407` | `connected && !agentActive ? 30000 : 2000` |
| 键入租约 | `canvas-edit-leases.ts:310-330` | 键入期 ≥5s 续约；已保存且 idle ≥2s 释放 |
| 本地写 → 保存 | `user-data-sync.ts:988-1006` | 去抖 `min(1200, max(0, 5000 - 已排队时长))` |

### 2.2 管道八步

1. **单飞**：同画布同 scope 同时只跑一条追赶。
2. **水位早退**：帧水位 ≤ 已提交位点则零网络返回（`canvas-event-consumer.ts:697` `isWatermarkCovered`）。
3. **合并批**：40ms 窗口合并同一帧内多次通知（`:268`）。
4. **按页读**：`GET /canvas-projects/:id/events?after&epoch`（`web/src/services/api/canvas-events.ts:73-79`，15s 超时，**不传 limit** → 服务端默认 200）。
5. **分类**：`contiguous` / `missingOrStale`（reset）/ `epochMismatch`（换代 reset）。
6. **锁内 CAS 提交**：基线代次与确认位点在 scope 锁内新鲜读后比对再写，防倒退。
7. **明细分类**：`ignoredDetails` 区分顺序项与数据承载项，数据承载项阻断确认推进（`web/src/lib/canvas/canvas-changes.ts`）。
8. **降级**：存储不可写时持久关闭 + 内存镜像续追 + `persisted:false` 可观测（R5-B）。

## 3. 请求基数：一次编辑到底发生了什么

下列数字由常量推导，**不是实测**（合同 §8.2 禁止把推导当实测收益）：

| 项 | 量 | 来源 |
| --- | --- | --- |
| 本地写 → 云同步去抖 | `min(1200, 5000 - 已排队)` ms | `user-data-sync.ts:988-1006` |
| 单次保存分片上限 | 500 operations / POST | `canvas-mutation-batches.ts:5` |
| 每次本地编辑的事件页 GET | **至少 1 次** | see below |
| 单页事件数 | 200（服务端默认与上限同值） | `backend/internal/canvas/commands/events_public.go:22-23` |
| 单次追赶最坏页数 | 50 页 → **10,000 事件** | `canvas-event-consumer.ts:265` |
| 状态轮询 | 空闲 30s / agent 活跃 2s | `use-canvas-project-lifecycle.ts:407` |
| reset 页附加载荷 | **整份 `document`** | `api/canvas-events.ts:31-34` |

**"每次编辑至少一次事件页 GET"是设计使然，不是漏接线。** 写响应回执（receipt）只被当作"等值证据"用来收尾 journal，注释明确写着"不安装 receipt.changes、不触碰 store/确认检查点两键"（`web/src/services/user-data-sync.ts:1366-1395`）。因此本次编辑产生的事件不可能被水位早退覆盖，必须回读一次权威页。要省掉这一次 GET，等价于允许写响应参与覆盖判定或安装，会绕过基线锚哈希、锁内 CAS 与草稿三谓词——**不建议**。

## 4. 已落地且不应重做的优化（含台账勘误）

| 优化 | 状态 | 证据 |
| --- | --- | --- |
| E-A 写响应回执 ACK | 已落地 | `user-data-sync.ts:1366-1395`；接线测试 `web/test/canvas-event-chain-wiring.test.ts` |
| E-B 帧水位早退 | 已落地 | `canvas-event-consumer.ts:697`；测试 `E-B/W2(a)-(e)` 全绿 |
| E-C 状态与内容分离轮询 | 已落地 | `use-canvas-project-lifecycle.ts:395-400` 注释 + `:407` 节奏 |
| S3/E2 页内 changes 聚合 | 已落地 | 测试 `S3/E2` 三例全绿 |

**台账勘误**：`docs/content/docs/progress/pending-test.mdx:160` 记录 `canvas-event-consumer` §7 ③⑤ 存在时序竞态。本轮在 HEAD 实测 `bun test test/canvas-event-consumer.test.ts`：**80 pass / 0 fail / 472 expect，1.97s**。该记录属历史批次残留，**不可再作为"现有编排不稳定"的证据**，也不应为无关的简化方案背书。

## 5. 不可动的红线（全部有测试钉住）

`web/test/canvas-event-consumer.test.ts` 的 80 个用例覆盖以下不变式，任何收敛方案必须先逐条证明不破坏它们：

1. **配对锁**：检查点与信封两键按 scope 原子提交，锁面收敛同一锁名，LEGACY 域不在锁面。
2. **按页锁内 CAS**：旧写迟到一律被拒，两键不倒退；等锁期间切 scope 则拒绝且两键零写。
3. **`nextCursor` 绝不解析**：只做不透明续传（`:452,472,488`）。
4. **零行 ≠ 完成**：必须核对权威 `eventSeq`（`:515`）。
5. **reset 三态与 CAS**：`:527,546,553,1376`。
6. **`ignoredDetails` 分类**：顺序项放行、数据承载项阻断（`:1435,1446,1473`）。
7. **代次/scope 审计点**：`:866-1013`。
8. **草稿三谓词与 reset 缝**：`:814,1727-1806`。
9. **降级 `persisted:false`**：`:1201-1410`。

## 6. 治理缺口：零生产消费者的通用设施

这是本轮最该先处理的"复杂度问题"，但它不是流量问题：

| 设施 | 位置 | 生产消费者（2026-12-11 晚复核） |
| --- | --- | --- |
| 后端 `eventbus/bus` | `backend/internal/eventbus/bus/*` | **0**（`NewMemoryBus`/`NewRedisFanout`/`NewReplayWindow`/`NewDedupWindow` 全部调用点落在 `*_test.go` 与 `facade.go` 薄转发） |
| 后端 `eventbus/transport` | `backend/internal/eventbus/transport/*` | **0**（唯一引用者是 `facade.go`） |
| 后端 `eventbus` 根门面 | `backend/internal/eventbus/facade.go` | **1**（仅 `internal/eventsync/contract.go` 取 `ErrReplayGap` 与 `Envelope/Cursor/Scope` 别名） |
| 后端 `eventsync` 门面 | `backend/internal/eventsync/*` | **2**（`canvas/eventsync_adapter.go`、`canvas/commands/events_public.go`；W3 后已接线） |
| canvas 适配器 | `backend/internal/canvas/eventsync_adapter.go` | 自有（同上，经 `eventsync` 门面） |
| 前端 `createEventSync` | `web/src/lib/event-sync/factory.ts` | **1**（`services/canvas-event-consumer.ts:1258`；W7 后已接线） |
| 前端 `createEventBusClient` / `createLocalBus` / `createEpochGuard` | `web/src/services/event-bus/index.ts`、`lib/event-bus/scope.ts` | **0**（仅测试） |
| 前端 `createSSETransport` / `createWSTransport` | `web/src/services/event-bus/{sse,ws}-transport.ts` | **4**（`services/api/agent.ts`、`services/api/task-center.ts`、`sdk/agent/client.ts`、`services/canvas-realtime-client.ts`） |

同一语义（水位 / gap / 四态）曾有三处实现：canvas 消费编排自持、前端 `event-sync` factory、后端 `eventsync` 门面。经 W3/W7 后**前三处已收敛到后两者**，剩余缺口不再是"多套实现"，而是**L1 帧层与游标原语零消费者、而消费者各自手写**（见 §9.2）。

**更正一处统计口径**：`eventbus/frame` 名义上有 3 个 handler 消费者，其中 `drama_routes.go:57` 与 `ecommerce_skill_catalog_routes.go:37` 是 `application/zip` 下载路径，只借 `NewSSEWriter(...).Flush()` 当 flusher，与 SSE 无关。真正写 SSE 帧的 handler 只有 `relay_sse.go`。

配套的具体缺陷（全部位于零消费者的能力包内，属潜伏而非线上事故）：

1. **适配器绕过 epoch 硬规则**：`eventsync_adapter.go:120-124` 在 `q.Epoch` 为空时回退 `keyEpoch`；两者皆空则 `epoch == ""`，`:139` 的 `epoch != "" && epoch != watermark.Epoch` 整段跳过 → 跨世代续传不再被拦，而 `NextCursor` 照常推进。公共读面对同一情形是硬拒绝：`events_public.go:125-129` 返回 `canvas_events_epoch_required`，并写入 `openapi.yaml`。**建议按缺陷修**（复刻 `after>0 && epoch==""` 拒绝语义）。
2. **前后端 `Cursor` 不同形**：后端 `contract.Cursor` 是字符串（`eventbus/contract/contract.go:10`），前端 `EventCursor` 是 `{seq, revision?, eventId?}` 对象（`event-bus/contracts.ts`）。语义一致、线上形状不一致，仓库内无映射层。任何"跨语言同源"表述目前不成立。
3. **scope 编码重复实现**：`eventsync_adapter.go:68-95` 重写了 `contract.Scope.Key()` 的 length-prefixed 解析。改 `Key()` 会让适配器静默 fail-closed 到 `ErrCanvasEventScope`（不误读，但整域不可用）。
4. **页大小字面量两处**：`eventsync_adapter.go:31-32` 与 `events_public.go:22-23` 各写 200/200，因后者 unexported 而无法单点。
5. **VERSION 未随 HEAD 更新**：`VERSION` = `v1.8.3(9dfaaf3)`，HEAD = `fec9dc30e`；`node scripts/changelog.mjs --check` 退出 0 但带 bump 警告。按 `AGENTS.md` §9 属交付前必修项。
6. **文档未登记**：`docs/content` 内无 `event-sync` / `createEventSync` / `eventsync` 任何命中，`pending-test.mdx` 亦未登记这三批。

## 7. 后端开销：热点在事务内重复，不在缺少抽象

### 7.1 一次浏览器保存（`POST` operations，最多 500 条）的成本

| # | 步骤 | 位置 | 成本 |
| --- | --- | --- | --- |
| 1 | 进程级存储锁 | `backend/internal/canvas/operations_apply.go:86-88`；锁实体见 `backend/cmd/server/bootstrap/host_adapter_0.go:341-346` | 单一 `sync.Mutex`，**与 Agent 云运行、恢复、媒体写入共用** |
| 2 | 全局服务锁 | `backend/internal/canvas/commands/service.go:29`；`CommitDocument` 起手 `s.mu.Lock()`（`document_commit.go:64`） | 单实例内**所有用户所有画布**的写入串行 |
| 3 | 行锁 | `document_commit.go:94` → `LockCanvasWrite`（实现对 `users`、`canvas_projects` 各做一次空 UPDATE） | 2 次 UPDATE |
| 4 | 读画布行 + 装配文档 | `document_commit.go:124-152` | 1 次行读 + `HasTable`×2 + 查询×3 |
| 5 | 装配内部二次全量读 | `canvas_field_source_reads.go:32-41` 读完 entities/fields 后调 `AssembleCanvasDocument`，后者在 `canvas_field_source.go:61,65` **再读一遍同样两张表** | 全量字段读 ×2 |
| 6 | 租约校验 ×2 | `document_commit.go:308` 与 `canvas_commands.go:305` | 同事务内重复 |
| 7 | 配额校验 ×2 | `document_commit.go:109`（`checkCommitQuota`）与 `canvas_commands.go:308`（`CheckStructuredCanvasQuota`） | 重复计算 |
| 8 | 命令写入再取一次行锁 + 再读画布行 | `canvas_commands.go:284-292` | 与 #3、#4 完全重复 |
| 9 | 字段增量决策再读全量活跃字段 | `canvas/commands/field_persist.go:159-166` | 全量字段读 ×3 |
| 10 | 版本双写 | `canvas_commands.go:57-104`：先全量读该 epoch 版本 → upsert → `syncEntityVersionsToEntities` 再 upsert 到 `canvas_entities` | 同内容写两张表 |
| 11 | 历史快照 | `canvas/snapshots/history.go:300-325` | 序列化整份 `afterDoc`；节流 `history.go:22-23` 是 5 分钟/20 份，只限**条数**不限**每写** |

净结果：一次保存内 **行锁 2 次、画布行读 2 次、全量字段扫描 ≥3 次、租约与配额各校验 2 次、实体版本写 2 张表**。

### 7.2 一次事件页读取的成本

- 不开 `s.mu`（`events_public.go:100-121` 全文无 `s.mu`），只有 `authorize` + `CanvasEventsWatermark` + `CommandEvents` —— 属正常成本，**不是热点**。
- 前端恒不传 `limit`（`web/src/services/api/canvas-events.ts:79-83` 用 `compactApiParams` 把 `undefined` 剔除），服务端默认 200（`events_public.go:22-23`）；单次追赶最坏 50 页（`canvas-event-consumer.ts:265`）= 10,000 条。
- **"每页重算整棵内容哈希"不成立**：`canvasContentHash` 按 `nodes` 引用走 `WeakMap` 缓存，`canonicalValue` 同样按对象引用缓存（`web/src/lib/canvas/canvas-content.ts:35,37`）。

### 7.3 索引现状

`ActiveCanvasFields` 的谓词 `WHERE canvas_id=? AND epoch=? AND deleted=?` 只能命中 `(canvas_id, epoch, entity_key, path)` 主键前缀，`deleted` 不在索引里 → **整 epoch 索引扫描 + 回表**，成本随画布规模线性增长（`backend/internal/model/models_canvas_commands.go` 表定义）。

### 7.4 裁决：后端还需不需要再抽通用能力包

**不需要为新抽象而抽包；只抽两处"纯函数 + 契约单点"。**

三条理由：

1. **真实开销是重复，不是缺抽象。** §7.1 的 11 步里有 5 步是同事务内的幂等重复（行锁、行读、租约、配额、全量字段读）。抽包不会消掉任何一次重复，只会把它们包进更多层调用。
2. **并发上限由锁面决定，抽包不改变锁面。** `Service.mu` 是进程级全局互斥，`Host.storageMu` 还跨到 Agent 与媒体写入。这两处是"粒度"问题，属内核层，不是"能力包"问题。
3. **同一语义已有三套实现、其中两套零消费者**（§6）。此时再引入"统一包"等于造第四套，与降复杂度目标相反。

| 候选 | 现状 | 处置 |
| --- | --- | --- |
| 事件页 gap/水位判定 | `commands/events_public.go` 的 `canvasEventCatchUpState` 与 `canvas/eventsync_adapter.go:163-172` 内联同义两份 | **抽纯函数单点**，并让适配器复用公共读面的 epoch 硬规则 |
| 页大小常量/校验 | `eventsync_adapter.go:31-32` 与 `events_public.go:22-23` 各写 200/200 | **单点化**（导出常量或校验函数），不新建包 |
| 文档装配 / 字段持久化 / 快照 | canvas 领域语义 | **不抽**；参数化后是垃圾抽象 |
| `Service.mu` 锁策略 | kernel 层 | **不抽、先测**；固化未验证假设有害 |
| 消费编排 | 已裁决不迁移（施工单 §4.4） | **不迁移** |


## 8. 外部参考的可用输入

结论先给：Higgsfield 对影策**不构成架构转向的理由，只构成两个具体优化点**。细节与证据强度见附录 `docs/design/higgsfield-thick-interaction-layer-reference-2026-12-11.md`。

| 机制 | 可用性 | 理由 |
| --- | --- | --- |
| 显式批次收尾（`final` 语义） | **可抄** | 我们有 40ms 合并批与 `changes` 投递，但没有"这批改完了"的标记，订阅端无法区分"还在连写"与"已完成" |
| 读面过滤参数 | **可抄，优先级更高** | 我们成本大头是"一次读回整份投影"；过滤下推直接降出口字节 |
| WS `changes` 直接安装 | **不可抄** | 传输层已具备（`backend/internal/canvas/realtime.go:54-61` 携带 `changes`），但安装需基线锚哈希 + 锁内 CAS + `ignoredDetails` 分类；WS 载荷无这些锚点 |
| 字段级 LWW 写、autosave 承诺、60fps op 广播 | **不可抄** | 分别违反安全契约、弱化已建成的持久承诺、把无并发的场景按绘图工具设计 |

## 9. 分批施工单

排序原则：语义不变的去重先做（可独立 PR、可单独回滚），需要裁决的锁面与双写先测后改，治理项与流量无关但优先于任何新抽象。

### P0 语义不变，可独立 PR

| 编号 | 动作 | 写集 | 验收 | 收益口径（可计数，非百分比） | 风险 |
| --- | --- | --- | --- | --- | --- |
| P0-1 | 合并 `SaveCanvasCommandRow` 与 `commitDocumentInTx` 的重复行锁与画布行读 | `backend/internal/canvas/commands/document_commit.go`、`backend/internal/repository/canvas_commands.go` | `go test ./internal/canvas/... ./internal/repository/... -count=1` | `LockCanvasWrite` 2→1，画布行读 2→1 | 行锁在 SQLite WAL 下承担"提前取写预留"语义；合并后必须仍在事务内首次写之前，**不得移出事务** |
| P0-2 | 租约校验与配额校验收敛到单一位置 | 同上两文件 | 同上 + 既有 quota/lease 用例 | 每保存各 2→1 | 两层校验的错误码可能不同，收敛时须保留对外 reason |
| P0-3 | `CanvasDocumentForProject` 复用已读 entities/fields，取消 `AssembleCanvasDocument` 的二次全量读 | `backend/internal/repository/canvas_field_source_reads.go`、`canvas_field_source.go` | `go test ./internal/repository/... -count=1` | 全量字段读 2→1（装配段） | 装配顺序若有隐含依赖（entity 先于 field），需按原顺序保留 |
| P0-4 | `field_persist` 复用装配阶段的活跃字段 | `backend/internal/canvas/commands/field_persist.go:159-166` | `go test ./internal/canvas/commands/... -count=1` | 全量字段读 3→1 | 装配与写入之间若存在并发变更，需确认同一事务快照 |
| P0-5 | 事件页 `limit` 显式化（前端按场景传，不改变 200 上限） | `web/src/services/api/canvas-events.ts`、`web/src/services/canvas-event-consumer.ts` | `cd web && bun test test/canvas-event-consumer.test.ts`（80 例全绿） | 常规追赶页大小可小于 200 → 出口字节下降 | 改变页数分布；`S3/E2` 页内聚合语义必须保持不变 |

### P1 需裁决 + 实测，禁止先改后测

| 编号 | 待裁决项 | 为什么不能直接改 | 需要的证据 |
| --- | --- | --- | --- |
| P1-1 | `Service.mu` 粒度（全局 → 按画布分片） | 多实例部署下进程内锁本就无效，真实互斥靠行锁 + CAS；单实例下是否成瓶颈**无实测** | 并发写压测：不同画布并发保存的 p99 与排队时长 |
| P1-2 | `WithStorageLock` 是否按部署形态降级 | 该锁跨到 Agent 运行与媒体写入；在 SQLite/WAL 下可能是刻意保护，在 PostgreSQL 下是纯损失 | 生产实际驱动与实例数（`docker-compose.deploy.yml` 与运行实例，**未核对**） |
| P1-3 | `CanvasEntityVersion` 与 `CanvasEntity` 双写回收 | 迁移期产物，牵动回滚路径与既有 epoch 数据 | 回滚演练：删 legacy 表后旧 epoch 是否仍可读 |
| P1-4 | 快照节流按写入量而非条数；事件表保留窗口合同化 | 5 分钟/20 份只限条数；事件保留窗口直接决定 `missingOrStale` 判定边界与 30s 兜底能否降频 | 事件表实际增长曲线与最老可追溯 seq |

### P2 治理（与流量无关，但优先于任何新抽象）

| 编号 | 动作 | 验收 |
| --- | --- | --- |
| P2-1 | 冻结零消费者设施：`backend/internal/eventsync`、`canvas/eventsync_adapter.go`、`web/src/lib/event-sync` 显式标注"待接线能力包"，并写明"禁止新增第四套水位实现" | 文档 + 包注释 |
| P2-2 | 修适配器 epoch 硬规则缺陷（`eventsync_adapter.go:120-124`）：复刻 `after>0 && epoch==""` 拒绝语义 | `go test ./internal/canvas -run TestCanvasEventSync -count=1` |
| P2-3 | 为 `Cursor` 补 string↔object 窄映射，或删除"跨语言同源"表述 | 类型层单测 |
| P2-4 | `decodeCanvasScope` 复用 `contract.Scope.Key` 的编码实现 | 同上 |
| P2-5 | `VERSION` bump 到 HEAD；`pending-test.mdx` 登记三批；`docs/content` 补条目 | `node scripts/changelog.mjs --check` 无 bump 警告 |


### 9.1 事件层工序派发（2026-12-11 晚）

> 与 §9 的 P0–P2 并行但写集互不重叠。原则：一个工序一个写者，读证工序可与写工序并行。

| 工序 | 内容 | 写集 | 依赖 | 状态 |
| --- | --- | --- | --- | --- |
| W1 | 通用读面四要素（+`Revision`）与 `ConfirmedSeq`→`ClaimedSeq`（G-1/G-6） | `backend/internal/eventsync/contract.go`(+test)、`canvas/eventsync_adapter.go`(+test)、`web/src/lib/event-sync/{contracts,factory}.ts` | 无 | 已完成（三包测试 + 11 例前端测试 + typecheck 通过） |
| W2 | V-1 跨世代续传安全取证（只读，不改码） | 无 | 无 | **已完成：结论"安全"**——事件主键 `(canvas_id, sequence)`、读面谓词无 epoch 过滤、换代只轮换 `Epoch` 串不重置序列、重复撞主键整体回滚；epoch 门禁是"旧客户端读新世代"的语义门而非数据门 |
| W3 | gap 判定单点化：把 `canvas/commands` 与 canvas 适配器各自内联的"零行但 head 越过游标 / 首行 > after+1"收敛为 `eventsync.PageHasGap` 纯函数（两个真实消费者，满足准入判据） | `backend/internal/eventsync`（新文件+test）、`canvas/commands/events_public.go`、`canvas/eventsync_adapter.go` | W1 ✅ | **已完成并复核**：新建 `eventsync.PageHasGap` + 9 列表驱动；`commands` 与适配器两侧内联条件改为调用同一函数（净删两处 switch 分支）。`gofmt`/`vet` 干净，`go test ./internal/eventsync ./internal/canvas/...` 全绿，`internal/architecture` 通过 |
| W4 | probe 30s 内容核对能否降级 | 裁决记录；若不可降级则零代码 | W2 ✅ | **已裁决：不降级，零代码**。 **前提已具备，建议不降级**：V-1 安全 + 无清理窗口 ⇒ 服务端可自证无缺口；但收益仅每 30s 一次请求，而它是通知丢失的唯一自愈路径 |
| W5 | 集成验收 + `pending-test.mdx` 登记 + `VERSION` bump | `docs/content/docs/progress/pending-test.mdx`、`VERSION`、`CHANGELOG.md` | W1/W3 | 待做 |
| W6 | 通用层补协议端口：`commit` 替代裸 `persist`、`reduce` 返回 `{state, effect}` 且"存在 blocked 即不得确认"、`Freshness.degraded` | `web/src/lib/event-sync/{contracts,factory,index}.ts`(+test) | W1 ✅ | **已完成并复核**：17 例 + typecheck + prettier 全绿（回流点②③） |
| W6.5 | 补齐 W7 前置的三个协议缺口：逐页提交（`commitPerPage`）、全 ignored 批推进确认、失败可观测（`onError`/`Freshness.lastError`） | 同上 | W6 ✅ | **已完成并复核**：27 例通过；逐页模式完全不进批窗口，三类页尾（有事件/全 ignored/零事件完成页）都提交 |
| W6.6 | 完成页取页顶层四要素（与 canvas 现状一致）+ 零事件页权威超前抛协议异常 | 同上 | W6.5 ✅ | 已派发 |
| W7 | canvas 追赶内核迁回通用层：分页循环/按页水位/分类/提交协议由引擎承担，canvas 保留配对存储、基线链、投影缝与通知外壳 | `web/src/services/canvas-event-consumer.ts`、`web/src/lib/event-sync/*` | W6.6 | **已完成并复核**：`runCatchUp` 现在只做"加载配对 → R4 基链 → `createEventSync({commitPerPage:true})`"，50 页循环与逐事件循环已删除。**测试文件零改动**，画布 5 文件 129 例（80+49）全绿、event-sync 37 例、typecheck 与 Prettier 干净 |

| W8 | 前端 SSE 续传游标来源单点化：`sse-transport.ts` 增 `cursorFrom`，删三个消费者的手写 URL 重写与 header 注入 | `web/src/services/event-bus/sse-transport.ts`、`services/api/{task-center,agent}.ts`、`sdk/agent/client.ts` | 无 | **已完成并复核**：`sse-transport.ts` +15 行（`cursorFrom` 端口 + `advanceCursor` 单调守卫），三个消费者净删 43 行（删两个逐字相同的 `streamURL`、一个 `rewriteTaskTextStreamCursor`、一个 `withoutLastEventId`）。主 agent 复跑：55 + 3 + 93 例全绿、`typecheck` 0 error、架构守卫 132 条基线未增 |
| W9 | 后端 SSE 帧与游标解析回流 `eventbus/frame`：删 `taskTextEventCursor` / `firstAgentCursor` 两套游标合并、`writeTaskTextSSE` / `writeAgentSSE` / `agentWakeSSE.write` 三套帧拼接、三处心跳字面量 | `backend/internal/handler/{routes,agent,agent_wake_stream}.go`、`internal/eventbus/frame` | W8 经验 | **已完成并复核**：新增 `frame/cursor.go`（两个语义入口 + `NumericCursor`/`SequenceCursor` 区分可选与必写 id）与 `frame/sse.go` 的 `WriteJSON`/`WriteJSONSequence`，`transport.ParseCursor` 改为委托。删除 `firstAgentCursor` 整函数、`writeTaskTextSSE`、`writeAgentSSE`、`agentWakeSSE.write` 手写拼接与 `flush`（deadline 归 `SSEWriter`）、三处心跳字面量，**净减 63 行**。主 agent 复跑：`eventbus` 四包全 ok、架构守卫 ok、W9 专项 17 例全 PASS、handler 仅 1 例既有环境失败（缺 `agent/dist/src/runner.js`） |
| W10 | canvas 消费适配器下沉（G-14）：适配层抽为 `canvas-event-sync/{contracts,adapter}.ts`，consumer 保持公开面不变 | `web/src/services/canvas-event-consumer.ts` + `web/src/services/canvas-event-sync/` | W7 | **已完成并复核**：consumer **1297 → 871 行（净减 426，−32.8%）**，新增 `contracts.ts` 257 行 + `adapter.ts` 268 行（含类型块搬移，非复制）。测试零改动：核心 80 例 / 472 expect 与改动前逐字一致，其余 6 文件 58 例、引擎 37 例全绿；typecheck 0 error、架构守卫 1554 文件零新增违规、基线该条 `max 2→1` 收紧。未下沉：失败/reset 状态机、`runCatchUp` 编排、两键存储实现 |

**G-3 复核结论（2026-12-11）**：原"拆 `maxPages`"属误判——空转保护已由 `compareCursor(next, after) <= 0 → drained` 独立实现（`factory.ts`），`maxPages` 本身就是有界工作片。因此只在契约 §7 固化语义区分，不改代码。

不在本批：P2「后端读面收口（canvas 改用 eventsync 门面）」仍是主线决策，需在 W1/W3 落地后单独派发；它动的是 epoch 判定与分页一致性，风险高于本批。

### 9.2 泛化能力包的接线裁决（2026-12-11 晚，只读核查）

问"后续还有什么待接线/待扩充的泛化能力包"的结论：**没有第四套要造，也没有第四套该造**。剩下的是把已有的 L1 帧层与游标原语接到已经在重复实现它们的地方。

**待接线（有能力、消费者为零，且确有重复实现可删）**

| 序 | 接线 | 删除物 | 风险 |
| --- | --- | --- | --- |
| 1 | 后端 SSE 帧与游标合并回流 `eventbus/frame`（→ W9） | 游标合并 2 套（`routes.go:227` 取 max、`internal_agent.go:465` 取 header-first）+ 帧拼接 3 套（`routes.go:301`、`agent.go:500`、`agent_wake_stream.go:127`）+ 心跳字面量 3 处 | 中。架构守卫已放行 `frame.NewSSEWriter`，无需新豁免；但三处帧格式有细微差异（是否带 `event:`、是否设写超时） |
| 2 | 前端 SSE 续传游标来源回流 `sse-transport.ts`（→ W8） | URL 重写函数 3 个（`task-center.ts:840`、`agent.ts:231`、`client.ts:53`，其中后两者逐字相同）+ 内联游标比较 3 处 | 低。transport 已承担重连/退避/看门狗/解析，只缺"游标来自载荷而非帧 id" |
| 3 | `canvas/realtime.go` → L1（G-4） | — | **高，不建议接**：334 行里约六成是 presence 状态机，L1 无 presence 语义。属契约切分新工序 |

**明确不该做（已写入契约 §11.1）**

1. 不为 `eventbus/bus` 补生产装配（Redis fanout / replay window）：当前单进程，`ReplayWindow` 是进程内内存态，多实例下接入会产生错误的"我这里有历史"判断。
2. 不把手写 SSE 全换成 `transport.NewSSEHandler`：那是"订阅 bus 并转发"，与现有"从 DB/service 拉增量"数据模型不同。**只换帧层，不换 transport**。
3. 不给 `lib/event-sync` 找第二个消费者：canvas 单消费者符合契约 §11 判据 3，凑数式接入是反向错误。
4. 不动 `RealtimeHub`（理由见上表第 3 行）。

**仍开着的验证项**：V-2（前端 `eventId` 不上线是否影响跨端去重，与 W8 直接相关）、V-3（事件表清理窗口是否存在）、V-4（`eventId` 被丢弃后重放是否幂等）。

## 10. 未验证项与实测计划

**未验证（不得当作已知）**：

1. 单次编辑的真实请求数/字节/延迟、后端查询行数——仓库内无任何实测记录。
2. ~~事件表保留/清理窗口~~ **已验证（2026-12-11）**：全仓无 `Delete(&model.CanvasCommandEvent)` / `Delete(&model.CanvasDocumentEpoch)` 路径，画布删除只删 `canvas_projects`；因此 `earliestSeq` 恒为首行、`missingOrStale` 当前不可达。30s 兜底仍建议保留——它是通知丢失的唯一自愈路径，而降级收益只有"每 30s 一次请求"。
3. WS 帧是否携带足以替代 2s 状态轮询的 agent 活跃信息【未验证】。
4. 多标签/多端、慢消费者、Redis 故障下的实际放大倍数【未验证】。
5. 本轮仅运行前端消费编排测试（80 例）与既有只读检查；未运行后端全量测试、未运行 typecheck/build、未做浏览器实测。

**实测计划（最小充分）**：`web/scripts/pr189-d2-real-wiring.ts` 已具备真实 HTTP/WS 接线与 `fetches` / `bootstrapReads` 计数缝，扩展它即可，不必新写脚手架：

| 场景 | 需要记录 |
| --- | --- |
| 拖一个节点 | `POST /operations` 次数与字节、`GET /events` 次数与字节、WS 帧数 |
| 连续拖 20 次 | 40ms 合并批的实际合并率 |
| agent 连写 20 次 | 追赶页数分布、reset 是否触发、`document` 全量载荷次数 |
| 断网 30s 后重连 | 是否 reset、最坏页数 |
| 双标签同画布 | 两条追赶是否重复拉取 |

## 11. 结论

1. **前端编排已经没有"省请求"的余量。** 每次编辑至少一次 `GET /events` 是安全约束的必然结果，不是漏接线：写响应回执只做等值证据，不安装 `changes`、不动确认检查点。想省掉这次 GET 等于绕过基线锚哈希与锁内 CAS，不建议。可做的只有**省那次 GET 的字节**（页大小、读面过滤）。
2. **后端不需要再抽通用能力包。** 真实开销是同一事务内的重复（行锁 2 次、画布行读 2 次、全量字段扫描 ≥3 次、租约与配额各 2 次、实体版本写 2 张表），抽包消不掉任何一次；并发上限由 `Service.mu` 与 `Host.storageMu` 的**粒度**决定，属内核层问题。第一刀应切 §9 的 P0-1～P0-4。
3. **"统一功能、降复杂度"的正确形态是冻结 + 单点化，不是再抽一层。** 同一水位语义已有三套实现、其中两套零生产消费者；此时引入"统一包"会造出第四套。唯一值得单点化的只有事件页 gap/水位纯函数与页大小常量。
4. **两件事必须先于性能工作完成**：适配器 epoch 硬规则缺陷（安全边界，虽当前零消费者）、`VERSION`/`pending-test`/`docs` 的补账（`AGENTS.md` §9 硬要求）。

一句话：**前端是"每次都问对了一次"，后端是"一次保存问了太多遍"。优化方向因此不同——前端只需把答案变小，后端需要把重复的问话合并。**

