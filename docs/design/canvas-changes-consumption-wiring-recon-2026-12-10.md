# 画布 changes 接线差距复核与施工定稿（2026-12-10）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`canvas-event-consumer.ts` 的行号（`:697`、`:698-715` 等）在 W7/W10 重构后已漂移，现文件 871 行；判定语义未变。
> 仍有效：E-A/E-B 结论与「receipt 只作等值证据、不直接安装」口径。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 触发：用户指出「后端 `Receipt.Changes` 已投递、前端 client 也存了 `state.change.changes`，但业务侧零消费，仍按 revision 全量回读 + 30s/2s 轮询；12-05 报告 §5 的 P0 至今未落地」。
> 性质：**接线（wiring）差距，不是架构差距**。后端内核与前端类型层均已就位，缺的是把已投递的 changes 接到消费路径上。
> 上游：`canvas-perf-opportunities-recon.md` §5 P0（12-05 原始诉求）、`canvas-write-receipt-canvas-event-chain-design-2026-12-10.md`（D1–D5 裁决）、`canvas-field-native-write-design-2026-12-09.md`。

## 0. 结论先行（含对原始诉求的两处校正）

| # | 裁决 | 说明 |
| --- | --- | --- |
| C1 | **诉求成立**：`changes` 确属零消费。WS 帧带 `changes`（`realtime.go:171-193`）、client 存进 `state.change.changes`（`canvas-realtime-client.ts:189`），但 lifecycle 只把 `{revision, documentEpoch, eventSeq}` 交给通知入口（`use-canvas-project-lifecycle.ts:411`），`notifyCanvasEventChange` 的 hint 签名根本没有 changes 槽（`canvas-event-consumer.ts:698`）。写响应 `receipt?` 类型已加（`canvas-mutation-batches.ts:10`），但没有任何生产代码读它。 | 事实确认 |
| C2 | **校正一：consumer 不是「全量回读」**。它按 `after = checkpoint.eventSeq` 增量拉事件页（`canvas-event-consumer.ts:867,897`），只有无有效配对/首次恢复才 `after=0` 全量重建（:865,869）。真正浪费的是「每次通知都发一次 HTTP 事件页往返」——哪怕事件页零行也要走网络（:899-900,956）。 | 诉求里的「全量回读」措辞不准确，缺口是「零往返判定」缺位。 |
| C3 | **校正二：不能把 WS changes 当安装源**。昨天裁决 D5 明确「WS changes 永不安装」仍有效：WS 帧可能 reorder（client:180 注释）、丢帧、无检查点/CAS 上下文，直接安装会绕过 D2-18 草稿谓词、R5-C CAS、ACK-after-install 次序。**changes 的正确用法是「加速/判定」，不是「安装」**：权威安装永远走事件页 → consumer 缝。 | 不重开 D5；本批是 D5 框架内的接线，不是推翻。 |
| C4 | **P0 可落地形态**：把已投递的 changes 接到三个「省一次往返/省一次轮询」的点——(a) 自写 receipt 直接 ACK（不必等事件页回读匹配 operationId）；(b) changes 水位足够时跳过零事件页往返；(c) 内容核对从 30s/2s 状态轮询解耦为事件驱动。三点全部保留 consumer 权威缝，零生产安全语义变化。 | 这是 12-05 P0「按需读投影」的可实施版本。 |
| C5 | B3（前端读 generated manifest）与本次 changes 接线写集不重叠，可并行派发。 | 见 §5。 |

## 1. 事实与证据链（当前代码，非文档措辞）

### 1.1 后端已投递（内核侧完备）

| 面 | 现状 | 证据 |
| --- | --- | --- |
| 事件行 changes | commit 时把 `changesJSON` 写入 `CanvasCommandEvent`，与 receipt 同源 | `commands/document_commit.go:274,335` |
| 公共读面 | `CanvasEvent.Changes = receipt.Changes`，白名单含 changes | `commands/events_public.go:240` |
| WS 帧 | `PublishCanvasChange` 从 `change.ChangesJSON` 填入 `RealtimeEvent.Changes`，与事件行同源；同时带 revision/surface/operationId/documentEpoch/eventSeq | `canvas/realtime.go:170-193` |
| 写响应 | `receipt` 收窄为 `CanvasEvent`（含 changes），handler 顶层转发 | `operations_apply.go:48`、`handler/user_data_canvas.go` |

**结论**：后端三路投递（事件行 / WS 帧 / 写响应）的 changes 是同一份 `ChangeSet`，同源同序。差距纯在前端消费。

### 1.2 前端已存但未用

| 面 | 现状 | 证据 |
| --- | --- | --- |
| client 存 changes | `state.change.changes = event.changes`（unknown 原样存） | `canvas-realtime-client.ts:16,152,178-192` |
| lifecycle 丢弃 | `canvas_changed` 回调只取 `{revision, documentEpoch, eventSeq}` 传给通知入口 | `use-canvas-project-lifecycle.ts:408-412` |
| 通知入口无槽 | `notifyCanvasEventChange(canvasId, hint)` 的 hint 只有三字段，只推进 target 水位 | `canvas-event-consumer.ts:698-715` |
| receipt 类型加了没读 | `MutationResponse.receipt?: CanvasEventDto`，`submitCanvasMutationBatches` 返回 response 但不读 receipt | `canvas-mutation-batches.ts:10,30-43` |
| 自写 ACK 靠回读 | ACK 靠事件页里 `operationId ∈ inFlight` 匹配后 `onSelfAck`，即必须等一次事件页 GET | `canvas-event-consumer.ts:926,933,1022`、`user-data-sync.ts:506-512` |
| 内容核对挂轮询 | `startCanvasAuthorityProbePolling` 的状态轮询体每次 `beginProbe(false)`，30s 门控 + 前台/重连强制位 | `canvas-event-authority-probe.ts:71-124`、`use-canvas-project-lifecycle.ts:389-421` |

### 1.3 为什么不直接装 changes（安全不变量）

1. **安装唯一路径**：远端内容只经 consumer 事件页/reset 安装；WS 帧与写响应均不得直接落 store/journal（沿用 D3/D5）。
2. **顺序与丢帧**：Redis fan-out 可能 reorder（client:180 明注），WS 帧不保证送达；散发帧不能充当确认位点。
3. **确认水位**：检查点写需要 CAS + 配对键 + 顶层四要素；这些只在事件页上下文成立。
4. **草稿保护**：`acceptProjection` 缝内三谓词继续生效；任何加速路径不得绕过。
5. **同源同序**：changes 加速只读不写权威态，与事件页 changes 一一镜像，禁止第二套字段描述。

## 2. 三个可落地接线点

### E-A：自写 receipt 直接 ACK（省事件页回读往返）

现状：写完一批 operations，服务端返回 `receipt`（含本次 `operationId/eventSeq/revision/changes`），但业务只用 `project.revision` 推进分片，ACK 仍等后续事件页 GET 匹配 `operationId`。

目标：`submitCanvasMutationBatches` 拿到非空 receipt 时，把它作为**自写 ACK 等值证据**直接触发本批 journal 收尾（条件：receipt.operationId == 本批 mutationId，且 epoch 一致），不再等事件页回读。**不改变安装**：receipt.changes 不落 store，只证明"这次写已被权威接受"。

- 落点：`canvas-mutation-batches.ts`（回传 receipt 给调用方）、`user-data-sync.ts`（`applyCanvasOperationsReplayingConcurrentWrites` 之后消费 receipt 做 ACK 收尾）。
- 幂等：幂等重放 receipt 为 null（后端 S1 裁决），此时退回既有事件页 ACK 路径，不伪造。
- 不变量：ACK 收尾仍在安装语义允许范围；receipt 只做"等值证据"，D3 不变。

### E-B：changes 水位足够时跳过零事件页往返

现状：`notifyCanvasEventChange` 收到帧就排程 `consumeCanvasEvents`，后者无条件发 `GET /events?after=checkpoint.eventSeq`，哪怕 `revision` 已追平（零行页，:956 只是防御性校验）。

目标：通知入口用已有的 `{revision, documentEpoch, eventSeq}` 做**水位等值判定**——若帧水位 ≤ 本地已确认水位（`context.lastCommitted`），不排程消费（纯 AS-IS 的早退，零网络）。changes 字段本身**仍不安装**，仅 revision/seq 用于判定。

- 落点：`canvas-event-consumer.ts` 的 `notifyCanvasEventChange` / `scheduleCatchUpRun`，在排程前加"水位已覆盖"早退。
- 边界：异 epoch 仍置 `resetCheckRequired`（D2-20 不变）；有 reset 标记时必须排程；`sync/restore` 触发点不走这条早退（它们用 bootstrap/权威读，不是水位通知）。
- 收益：稳态下 agentActive=false 的 2s 状态轮询 + WS 心跳不再产生冗余事件页 GET。

### E-C：内容核对与状态轮询解耦（心率分离）

现状：`startCanvasAuthorityProbePolling` 把"内容核对"（`beginProbe` → `runCatchUp`）挂在 30s/2s 状态轮询的每次 tick 上（:82-90），状态轮询本体只拿 `agentActive`/租约（lifecycle:391-399，status 端点零内容 GET）。

目标：明确两条独立心率——
- **状态心率**：30s（connected && !agentActive）/ 2s（agentActive）——只做 `getCanvasSyncStatus` + 租约，不触发内容核对。
- **内容心率**：事件驱动（WS `canvas_changed` → `notifyCanvasEventChange` → 排程）+ 前台/重连强制核对（forceNow）+ 启动一次。去掉"每次状态 tick 都 `beginProbe(false)`"的隐式绑定，改为仅 `forced`（前台/重连/启动）时核对。

- 落点：`canvas-event-authority-probe.ts`（poll tick 不再无条件 beginProbe）、`use-canvas-project-lifecycle.ts`（listen 里已有 `requestProbe()` 处理 invalidate/断线，保持）。
- 边界：`probeIntervalMs` 的 30s 前台门控保留作为**低频兜底**，不整段删状态轮询（12-05 明确 "agentActive/租约不可整段删"）。本次只切断"状态 tick → 内容核对"的自动耦合，保留强制核对路径。
- 可测：注入 `now`/`hidden` 的假时钟测试断言——纯状态 tick 不产生 runCatchUp；forced 时才产生。

> 三点合计：不新增事件表、不扩展 eventbus、不改 WS 协议、不改安装语义、不碰双键退役（N5/N6）。全部是"已投递数据的消费接线"。

## 3. 写集与批次

| 批 | 内容 | 写集 | 依赖 |
| --- | --- | --- | --- |
| W1 | E-A receipt ACK | `web/src/services/canvas-mutation-batches.ts`、`web/src/services/user-data-sync.ts`、`web/test/canvas-mutation-receipt-ack.test.ts`（新增） | 无 |
| W2 | E-B 水位等值早退 | `web/src/services/canvas-event-consumer.ts`、`web/test/canvas-event-consumer.test.ts` | 无（与 W1 写集不重叠） |
| W3 | E-C 心率解耦 | `web/src/services/canvas-event-authority-probe.ts`、`web/test/canvas-event-authority-probe.test.ts`、`web/src/pages/canvas/use-canvas-project-lifecycle.ts`（仅确认不改语义） | W2 的早退语义 |
| B3 | 前端读 generated manifest | `web/src/lib/canvas/canvas-reference-fields.ts` 等 5 文件（详见 C1 侦察文档） | 无，可并行 |

W1/W2/W3 写集互不重叠；W3 依赖 W2 的早退语义（同画布通知幂等），按顺序派。B3 完全独立，并行。

## 4. 验收与风险

- 前端 `bun run typecheck` 0 error；相关套件 + 既有五/七套件基线不退化。
- W2 必须证明：15 例 D2 矩阵不退化、reset/异 epoch 早退例外仍排程、跨页不累积。
- W3 必须证明：纯状态 tick 零 `runCatchUp`、forced 路径仍核对、30s 兜底仍在、agentActive 心跳不变。
- `git diff --check` 只查本批写集（全仓因并发文档 `pr9-step18-final-composition.md` 空行有 warning，非本批）。
- 风险回退：任一早退导致远端变更未安装 → 立即回退该点，保留事件页权威链；宁可多一次往返，不可漏安装。

## 5. 裁决留痕

- 用户 2026-12-10："差距不在架构而在接线：后端 Receipt.Changes 已投递、前端 client 也存了 state.change.changes，但业务侧零消费，仍按 revision 全量回读 + 30s/2s 轮询。12-05 报告列的 P0 至今未落地。"
- 本文澄清两点措辞偏差（consumer 实为增量；WS changes 不可直接安装），在不推翻任何既有裁决的前提下给出可实施的 P0 落地路径。
- 12-05 报告头部已声明 §5 P0–P2 为「建议而非裁决」，本文是其可施工版本。
