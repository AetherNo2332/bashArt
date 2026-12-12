# 写响应 Receipt 收窄到 CanvasEvent 口径与事件链联动设计（侦察/定稿 2026-12-10）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`canvas-event-consumer.ts:949-954` 等行号在 W7/W10 后已漂移（现 871 行）。
> 仍有效：D3（receipt 不直接安装）、D5（WS `canvas_changed` 仅作水位信号）。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 基线：当前工作区 P0 未提交改动（N1 三项 + N2-4 + N3 install delta 能力）。本文只定稿方案与施工边界；**consumer / user-data-sync / listener / lifecycle 一整条事件链在本文落盘后才允许改动**。
> 上游文档：`canvas-field-native-write-design-2026-12-09.md` §8/§11（N2-4、N3-b）、`canvas-unified-action-behavior-module-design-2026-12-09.md`（U1–U5）、`canvas-frontend-event-consumption.md`（D2 事件消费协议）。

## 0. 结论先行

| 编号 | 裁决 | 理由 |
| --- | --- | --- |
| D1 | 写响应 `receipt` **不再另立内部副本**，统一投影为 `commands.CanvasEvent` 白名单（单条事件口径）：`eventSeq / documentEpoch / revision / operationId / actorKind? / changes / occurredAt`；`reset` 恒为 nil（omitempty）。 | 写响应回执就是"自己这次写产生的事件"，与 `GET /canvas-projects/:id/events` 的行必须同 schema；两套回执结构会立刻漂移。 |
| D2 | 从写响应中删除 `protocolVersion / canvasId / clientId / actorId / entityVersions / entityGenerations / inverse / reset`。 | 与 `events_public.go:63-76 / 225-257` 的 D1-7 公共白名单完全一致；内部 CAS/归属/撤销素材不出域。 |
| D3 | 写响应 `receipt` **不直接安装到页面**。它只作为目标水位提示与 ACK 等值证据；安装仍以事件页为唯一权威路径，经 consumer 的配对/检查点/CAS/草稿保护。 | 直接安装会绕过 D2-18 草稿谓词、R5-C CAS 与 ACK-after-install 次序。 |
| D4 | N3-b 把 `changes` 沿 **consumer → user-data-sync(acceptProjection) → agentCanvasListeners → lifecycle → installCanvasProjectionEvent** 传到页面，事件页 `changes` 与构造 P 的事件序列同源同序；reset 不传 delta。 | install 已有 `changes?` 能力（`install-canvas-projection-event.ts:30-35,249-252`），当前链路断在投影缝之前，页面仍走整份 9 字段谓词。 |
| D5 | WS `canvas_changed` 仍是**水位信号帧**：lifecycle 只消费 `revision/documentEpoch/eventSeq`。其 `changes?` 字段保持现状但永不安装；本轮不改 WS 协议。 | 沿用既有裁决：业务动作帧被拒、后端统一队列不做；WS 传 delta 会让鉴权/顺序/确认无处落地。 |

本轮**不做**：后端撤销/Git 式重放；前端 install 语义改动；WS 动作帧；写响应直接触发安装；换账号/画布切换语义；`acknowledgedProjects`/LEGACY/PAIRING 双键退役（N5/N6）。

---

## 1. 当前事实与证据链

### 1.1 写响应侧（当前工作区，未提交）

| 位置 | 现状 | 证据 |
| --- | --- | --- |
| `backend/internal/canvas/operations_apply.go:34-70` | 新增独立 `CanvasWriteReceipt`，含 `protocolVersion/canvasId/documentEpoch/operationId/clientId/actorId/actorKind/revision/eventSeq/changes/entityVersions/entityGenerations`；已排除 inverse/reset。 | 与 `commands.CanvasEvent` 相比多 5 个内部字段、少 `occurredAt`。 |
| `backend/internal/canvas/user_data.go:40-42` | `UserDataSummary.Receipt *CanvasWriteReceipt`，`json:"-"`；通过顶层单独字段输出。 | 不应让 receipt 混入 summary/project。 |
| `backend/internal/handler/user_data_canvas.go:133` | `PATCH .../operations` 返回 `{project, mutationId, receipt}`。 | handler 只转发，不做投影。 |
| `backend/internal/canvas/commands/contracts.go:33-48,167-182` | 内部 `Receipt` 全集 + `ChangeSet` 形态。 | 内部真相，不直接出域。 |
| `backend/internal/canvas/commands/events_public.go:63-76,225-257` | 公共 `CanvasEvent` 白名单；`publicCanvasEvent` 逐字段重建并剥离内部字段。 | 收窄目标口径。 |
| `backend/internal/canvas/commands/document_commit.go:104,249-250,287,413,489` | 同一次 commit 的 `now` 同时写入 `row.CreatedAt/UpdatedAt` 与 `CanvasCommandEvent.CreatedAt`。 | 写响应 `occurredAt` 可安全取 `committed.Row.UpdatedAt`（同一时点事实，无需新时钟）。 |

### 1.2 事件链侧

入口与出口已具备，但 delta 未贯通：

| 环节 | 当前行为 | 证据 |
| --- | --- | --- |
| WS 通知 | lifecycle 订阅 `canvas_changed`，只把 `{revision, documentEpoch, eventSeq}` 交给 `notifyCanvasEventChange`；`changes` 未使用。 | `use-canvas-project-lifecycle.ts:402-417`、`canvas-realtime-client.ts:8-19,178-190` |
| consumer | 每页逐事件 `applyCanvasChangeSet(projected, event.changes)` 构造 P；投影缝只传 `{canvasId, projected, previous, kind, watermark}`。 | `canvas-event-consumer.ts:925-944,962-991`、`CanvasCatchUpProjectionInput:93-105` |
| user-data-sync | `runCanvasEventCatchUp` 注入 `acceptProjection`，做草稿保护/store 落点/LEGACY 落盘，然后广播 `agentCanvasListeners(..., "event")`。 | `user-data-sync.ts:489-551`，广播 `:538` |
| listener | `subscribeAgentCanvasRefresh` 签名 `(project, previous, source)`，无 delta。 | `user-data-sync.ts:474-481` |
| lifecycle | `source==="event"` 用 install 完整投影；`sync/restore` 用同一 install，但传当前 refs。 | `use-canvas-project-lifecycle.ts:244-327` |
| install | 已支持可选 `changes` + `previous` 时走字段级安装；无 delta 时仍走全量 9 字段谓词。 | `install-canvas-projection-event.ts:30-35,131-238,249-252` |

### 1.3 不变量（改动前后都必须保持）

1. **安装唯一路径**：远端内容只能经 consumer 的事件页/reset 安装；写响应 receipt 与 WS 帧均不得直接落 store/journal。
2. **ACK 次序**：`onSelfAck` 在安装 + 检查点持久之后触发；命中不跳过安装（`canvas-event-consumer.ts:1010-1011`）。
3. **确认水位**：按页取本页最后已安装事件四要素；完成点取顶层四要素；不得用写响应或顶层水位拼接（`canvas-event-consumer.ts:949-954`）。
4. **草稿保护**：`acceptProjection` 缝内三谓词（journal 有条目 ∨ store≠确认基线 ∨ 在途存在）继续生效；字段级安装只缩小判定范围，不取消保留语义。
5. **隔离存储所有权**：PAIRING 两键只由 consumer 写；LEGACY 键只由旧链写；事件链改动不得交叉读写。
6. **字段级引擎同源**：前端 `changes` 与后端 `commands.ChangeSet` 一一镜像，禁止新增第二套字段描述。

---

## 2. 写响应 Receipt 收窄口径（D1/D2）

### 2.1 字段映射

| `CanvasEvent`（目标） | 写响应当前 `CanvasWriteReceipt` | 处理 | 来源 |
| --- | --- | --- | --- |
| `eventSeq: number` | `eventSeq` | 保留 | `receipt.EventSeq` |
| `documentEpoch: string` | `documentEpoch` | 保留 | `receipt.DocumentEpoch` |
| `revision: number` | `revision` | 保留 | `receipt.Revision` |
| `operationId: string` | `operationId` | 保留（ACK 等值键，只比较不解析） | `receipt.OperationID`（= `req.MutationID`） |
| `actorKind?: string` | `actorKind` | 保留；浏览器写为空→省略 | `receipt.ActorKind`；`browserOperationsCommitRequest` 只设 `Actor="browser"` |
| `changes: ChangeSet` | `changes` | 保留 | `receipt.Changes`，与事件行 `EventJSON` 同源 |
| `occurredAt: string` | **缺失** | **新增** | `committed.Row.UpdatedAt`（= commit `now` = 事件行 `CreatedAt`） |
| `reset?: CanvasEventReset` | 无 | 不产出（nil，omitempty） | 写路径不产生 reset 事件 |
| — | `protocolVersion` | 删除 | 内部协议版本，事件公共面已剥离 |
| — | `canvasId` | 删除 | 端点路径与 `project.id` 已给出，事件行按 URL 归属 |
| — | `clientId / actorId` | 删除 | D1-7 明确排除的内部归属字段 |
| — | `entityVersions / entityGenerations` | 删除 | 写侧 CAS 素材，不属于事件公共面 |
| — | `inverse`（当前已无） | 保持不出现 | 后端只记录、不提供撤销路径 |

### 2.2 落点

1. `backend/internal/canvas/operations_apply.go`：删除 `CanvasWriteReceipt` 与 `publicCanvasWriteReceipt` 的独立字段表，改为构造 `commands.CanvasEvent`（或精确别名）并填 `OccurredAt`；零值 Receipt（幂等重放）仍返回 `nil`，**不伪造事件/时间戳**。
2. `backend/internal/canvas/user_data.go:42`：`Receipt *commands.CanvasEvent`（`json:"-"` 不变）。
3. `backend/internal/handler/user_data_canvas.go:133`：顶层 `receipt` 不变；handler 无改动。
4. `web/src/services/api/user-data.ts:202-208`：`applyRemoteCanvasOperations` 返回类型加 `receipt?: CanvasEventDto`，类型从 `services/api/canvas-events.ts` 引入，**不在 user-data.ts 复制字段表**。
5. `web/src/services/canvas-mutation-batches.ts:9`：`MutationResponse` 补 `receipt?`（本轮只透传，不改变分片/基线纪律）。

### 2.3 测试

- `backend/internal/canvas/operations_apply_receipt_test.go`：断言写响应 JSON **不含** `protocolVersion/canvasId/clientId/actorId/entityVersions/entityGenerations/inverse/reset`；含且仅含目标字段；`occurredAt` 非零；幂等重放 receipt 为 null。
- `backend/internal/canvas/commands/events_public_test.go:156-245` 保持绿：公共读面白名单与写面白名单取同一 `commands.CanvasEvent` 结构，禁止两套剥离逻辑。
- `web/test/*` 增加一个 DTO 编译/结构断言（类型从 canvas-events 复用，不新增本地镜像）。

---

## 3. 事件链 delta 贯通（D4）

### 3.1 目标链

```
写响应 receipt(CanvasEvent) ──提示/ACK──┐
WS canvas_changed(水位信号) ─────────────┤
                                          ▼
                  consumer: GET /events 页 → 逐事件应用 → 构造 P
                           │ 同源同序聚合并页 changes
                           ▼
        CanvasCatchUpProjectionInput{projected, previous, kind, watermark, changes?}
                           ▼
        user-data-sync.acceptProjection → agentCanvasListeners(project, previous, source, changes?)
                           ▼
        lifecycle(source="event") → installCanvasProjectionEvent({..., changes})
                           ▼
        applyCanvasChangeSet（已有纯函数）→ 页面字段级安装 + 草稿字段保留
```

### 3.2 逐环节改动

| 步骤 | 文件 | 改动 | 约束 |
| --- | --- | --- | --- |
| E1 | `web/src/lib/canvas/canvas-changes.ts` | 新增纯函数 `mergeCanvasChangeSets(list): CanvasChangeSet`：按事件顺序折叠。`entities` 按出现顺序拼接（同 key 后到覆盖，delete 后到生效）；`fields` 后到覆盖；`nodeOrder/connectionOrder` 取最后一个定义值；`recreatedEntities` 合并且后到覆盖。零输入返回空 `ChangeSet`。 | 与 `applyCanvasChangeSet` 顺序语义一致；不引入过滤/补字段。 |
| E2 | `web/src/services/canvas-event-consumer.ts` | `CanvasCatchUpProjectionInput` 增 `changes?: CanvasChangeSet`；`runCatchUp` 对本页 `page.events` 的 `changes` 调 E1，随 `projectionInput.changes` 传出；reset 路径不传（全量安装）。 | `changes` 必须只覆盖构造本次 P 的页，不跨页累积、不取顶层水位；空事件页传 undefined。 |
| E3 | `web/src/services/user-data-sync.ts` | `agentCanvasListeners` 与 `subscribeAgentCanvasRefresh` 类型增第 4 个可选参数 `changes?: CanvasChangeSet`；`acceptProjection` 广播时透传。其余 `sync/agent/restore` 调用保持三参、不传 delta。 | 不改变 listener 集合、source 枚举和 LEGACY 落盘顺序。 |
| E4 | `web/src/pages/canvas/use-canvas-project-lifecycle.ts` | `source==="event"` 分支把第 4 参 `changes` 传入 `installCanvasProjectionEvent`；`sync/restore` 仍不传（保留其安装语义，尤其 restore 的"放弃本地编辑"行为）。 | viewport 仍由 install 返回的 installedViewport 纳管；observedContentRef 仍取 projection。 |
| E5 | `web/src/pages/canvas/install-canvas-projection-event.ts` | **不改语义**，复用现有 `changes?` 分支；只补注释明确 `changes=本次页级 delta`，`previous` 缺失时仍走全量谓词。 | 不重做字段级引擎；不新增第三套 dirty 判定。 |

### 3.3 同源性不变量（必须写进测试）

- E2 聚合得到的 `changes` 应用到 `previous` 的结果，必须与 consumer 构造 `pFinal` 的字段终态一致（哈希口径排除 `revision/updatedAt/viewport`）。
- 同一字段在页内出现 A→B→C 时，传给 install 的必须是终态 C；`entities` 同 key 多次出现按序覆盖；删除后再新建按序生效。
- 本地脏字段（页面 ref ≠ previous 同字段）只被 install 保留，不被 consumer 的 P 反写；E2 不得因聚合而扩大或缩小脏字段集合。
- reset 与零事件权威安装：`changes` 缺省，install 走全量路径，草稿保护三谓词保持。

### 3.4 测试落点

- `web/test/canvas-changes-apply.test.ts`：补 `mergeCanvasChangeSets` 的终态/顺序/空输入/delete 用例。
- `web/test/canvas-event-consumer.test.ts`：断言 `acceptProjection` 收到的 `changes` 与本页事件一致；跨页不累积；reset 无 changes；现有 15 例矩阵不退化。
- `web/test/canvas-projection-event-install.test.ts`：断言 lifecycle 透传 delta 后字段级安装保留本地脏字段，viewport 与 observed 不变。
- `web/test/user-data-sync-message.test.ts`（或 listener 专测）：断言 listener 第 4 参仅 `source="event"` 有值，其他 source 不传。

---

## 4. 施工顺序与验收

| 批 | 内容 | 可独立验证 | 依赖 |
| --- | --- | --- | --- |
| S0 | 本文落盘（当前步） | 文档存在；无代码改动 | — |
| S1 | 后端收窄（§2.2 1-3）+ 后端测试 | `go test ./internal/canvas/... ./internal/handler/...`；JSON 不含禁用字段；`git diff --check` | S0 |
| S2 | 前端 API/batch 类型对齐（§2.2 4-5） | `yarn typecheck`（web）；无本地 DTO 副本 | S1 |
| S3 | E1-E2（helper + consumer 投影缝） | consumer 单测矩阵 + 聚合终态断言 | S2 |
| S4 | E3-E5（listener/lifecycle/install 注释） | 15 例矩阵 + install 专测 + lifecycle 集成 | S3 |

**总验收**：后端 `go test ./internal/canvas/... ./internal/handler/...`（含 architecture 守卫）/ 前端既有五套件 125 pass 基线不退化 / `git diff --check` 干净。已知非本批失败（previs testdata、Pi agent/dist、电商 SSE panic）保持原状，不借本批修。

---

## 5. 风险与回退

| 风险 | 表现 | 处置 |
| --- | --- | --- |
| `occurredAt` 与事件行时间不一致 | 写响应时间与后续 GET 事件行 `occurredAt` 不同 | 两者同源于 commit `now`（`document_commit.go:104/287/413/489`）；测试钉住；若未来拆事务，改从 `DocumentCommitResult` 显式带 CommitTime，**不**在前端猜。 |
| 幂等重放 receipt 为 null 被误当 ACK 缺失 | 前端等不到 ACK | ACK 以事件页 `operationId` 为准；null 只表示"本次未新增事件"，不触发安装/不伪造水位。 |
| 页内多事件聚合改变顺序语义 | A→B→C 变成 C→A→B | E1 按事件数组顺序折叠并在测试中钉住；不改用 Map 无序合并。 |
| delta 跨页累积导致重复安装 | 下一页把上一页字段再写一遍 | E2 只在单页内聚合；commit 后 `base = pFinal` 继续链式构造（`canvas-event-consumer.ts:1007-1009`），不重置也不回退。 |
| WS `changes` 被误用为安装源 | 绕过 consumer 检查点 | lifecycle 不读该字段；D5 保持信号语义；后续若收窄 WS，另文裁决。 |

---

## 6. 裁决留痕

- 用户 2026-12-10："收窄到 events_public.go 的 CanvasEvent 口径。consumer/user-data-sync/listener/lifecycle 一整条事件链改之前先落文档" → 本文即该文档；S0 完成前不改事件链代码。
- 与 `canvas-field-native-write-design-2026-12-09.md` §11.2 N2-4 的关系：N2-4 只确认"写响应回 Receipt 是真缺口"；字段口径以本文 D1/D2 为准（§11.2 表已附指针）。
- 与 WS/统一队列裁决的关系：本文不重开"WS 单动作上传 + 后端统一队列"议题；前端仍做字段终态聚合 + HTTP 批量提交 + 三面共用写核。
