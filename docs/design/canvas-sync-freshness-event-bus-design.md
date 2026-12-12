# 画布同步架构：Higgsfield 对标、压力量化与新鲜度/事件总线设计评估

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「必须留外壳（`internal/app`）」与全部 `backend/internal/app/cloud_agent_*.go` 引用；`internal/app` 已删除（step 18），对应实现在 `backend/internal/agent/**` 与 `backend/internal/canvas/**`。
> 本文已由 `event-layer-contract.md` 与 `canvas-frontend-event-consumption.md` 取代，仅作调研档案。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 日期：2026-12-03
> 状态：**已退役为调研档案**（2026-12-03 用户裁决 D1：与统一 CRUD 合并，只留一份落地方案）。原为「调研 + 设计评估（未实施）」。
> 证据来源：外部产品前端 bundle 实测、官方帮助中心与 MCP 工具文档（**历史归档，详见下方失效声明**）；本地代码逐行核查（文件:行号随文标注）
> 关联纪律：B6 特色保护带（`cloud_agent_feature_guard_test.go`）、`AGENTS.md` §1/§3、`.gitattributes` 全仓 LF

> **外部对标内容失效声明（2026-12-10）**：本文中以外部产品为研究对象的实证、量化对比与证据索引（§0 首三行、§1 全节、§2 中含该产品的列/行/胜方判断、§4 第 1 条、§5 第一节）**仅为当时的历史调研记录，已失效，不得再作为任何设计裁决、产品决策或施工依据**。撤销原因：该类对标属外部噪声，且经复核其"版本快照用于撤销"等推断缺乏官方证据。本文仍然有效的只有**从本地代码与测试直接得出的结论**：§2 的 CSLM 压力模型公式与指标定义（去掉外部产品列后）、§3.2 两类新鲜度区分、§3.3 可抽内核/必留外壳划分、§3.6 patch envelope 字段语义、§4 第 2–7 条、§5 的本地读账本与同步链路索引。落地形态一律以 `canvas-unified-crud-facade-plan.md` 与 `canvas-sync-three-surface-facade-view.md` 为准。

> **退役说明（D1 · 2026-12-03）**：本文的 **§1 Higgsfield 实证、§2 CSLM 压力量化、§3.2 两类新鲜度区分、§3.3 可抽内核/必留外壳划分、§3.6 patch envelope 字段语义、§4 风险与留白、§5 证据索引**继续有效，作为设计依据被引用；**落地路径整体作废**，以 `canvas-unified-crud-facade-plan.md`（基座）与 `canvas-sync-three-surface-facade-view.md`（同步细化）为准，尤其：
> - §3.8 的 P0–P4 分阶段路线作废 → 替换为 C0–C5；
> - §3.4/§3.5 的「新建 canvas-event-bus + 通用写路径 before/after diff」方案作废 → patch 改由内核 `Receipt.Changes` 投影，经 post-commit notifier 携带，前端走门面 `Subscribe` apply；
> - §3.2 读账本结论保留且强化 → B1 裁决：读账本是 **agent adapter 侧独立前置模块**（`FreshnessPort` 注入、fail-closed 不降级），不进 CRUD 内核、不与其他面共享。
>
> 本档案不再更新落地形态；如后续事实变化，只改上述两份现行文档。

---

## 0. 结论摘要

| 问题 | 结论 | 置信度 |
| --- | --- | --- |
| Higgsfield Canvas 主体程序在哪 | 后端权威节点图 + 执行编排；前端厚交互层。不是「前端主程序 + 后端快照」，也不是「瘦前端投影」 | 高 |
| 实时通道用什么 | WebSocket（自研 `/api/flow/connect/{id}?ticket=`，JSON 帧），16ms 批量 op；SSE 只用于 Supercomputer chat | 高（bundle 实证） |
| 两种形态谁对服务器压力小 | 范式上「前端状态机 + 低频批量写」更省，但本地当前实现被「写后全量回读 × 文档大小」和「整份 payload 落库的写放大」拖垮；中/大文档活跃编辑场景反而是 Higgsfield 的增量方案更省 | 中高 |
| 读账本能否抽成通用新鲜度模块给前端用 | **部分可抽，但不建议按此路径做**。算法内核可抽；agent 外壳不可抽；且前端同步新鲜度与 agent 写前校验是两个不同问题，强行统一会稀释 fail-closed 语义 | 高 |
| 事件总线门面 + 后端推 patch 替代轮询 | **方向正确，基础设施已完成一半**。缺三座桥：通用写路径生成 patch、`canvas_changed` 携带 patch、前端实时增量 apply + 断线补发 | 高 |

---

## 1. Higgsfield Canvas 架构实证

### 1.1 前后端职责边界

| 层 | 职责 | 证据 |
| --- | --- | --- |
| 浏览器（厚交互层） | 画布渲染、手势与视口、本地交互态（撤销重做/草稿/乐观反馈）、非权威副本 | 前端 JD 明确要求 timelines/editors/大体积媒体界面、minimal bundle size、smooth interactions |
| 服务端（权威状态机） | 图文档权威（节点 id/坐标/尺寸/文本/连线）、图语义解析（连线填充节点输入槽）、生成依赖闭包与调度、计费、协作/版本/权限、外部可写通道 | MCP `canvas_read` 可读完整图；`canvas_add/update` 改动即时对所有查看者生效；`canvas_run` 运行目标节点及其依赖 |

判定性证据：MCP 可在**完全不打开浏览器**的情况下按 `room_id` 读写画布并触发执行，改动实时出现在所有查看者眼前——权威状态不可能只在前端。`canvas_run` 的两段式计费（`confirm=false` 报价、`confirm=true` 扣费）与依赖闭包解析都在服务端完成。

### 1.2 WebSocket 协议实证

从 `https://higgsfield.ai/canvas` 实际加载的 bundle 中提取（主 agent 下载后 grep 复核）：

- chunk `548e0f3a-umN8LhWDA3KAIAfW.js`（旧）/ 现行 `qLieds3jFyv5W_T-.js`
- 端点：`wss://canvas-worker.higgsfield.ai/api/flow/connect/{canvas_id}?ticket=...&format=json`
- 握手：`GET /api/flow/{id}/auth` 换 ticket
- 自定义关闭码：`Zm(e){ return e.code===4001 && e.reason==="canvas_deleted" }`
- 生产 `wsMessageFormat="json"`（binary 为备选，自研紧凑 codec：首字节 `4`=op、`3`=awareness，非 MessagePack/protobuf）
- SSE 只用于 Supercomputer chat（`/claudesfield/chats/{id}/stream|resume-events|poll-events`），**不是画布通道**；bundle 里另有 Yjs/Cloudflare Workers 同步栈，标识 `projectId`、路径 `/p/{id}/sync/socket`，属其他产品，勿误认

### 1.3 写模式与关键参数

| 参数 | 值 | 性质 |
| --- | --- | --- |
| 写模式 | 逐 op `send([op])` 入队 → 16ms 批量窗口合帧 | 代码实测 |
| 单客户端写帧上限 | ≈ 62.5 帧/s（16ms 推导） | 代码实测 |
| JSON 帧信封 | `{"type":"op","payload":{"kind":"op","ops":[...]}}` | 代码实测 |
| 增量同步 | 按 `seq`/`pendingOpIds` 续传，落后才回退快照（`sync_result.mode ∈ ops/snapshot/snapshot_stream`） | 代码实测 |
| 心跳 / 判死 / 重连 | ping 30s / 45s / 1s→30s 指数退避 | 代码实测 |
| awareness 节流 | 50ms | 代码实测 |
| snapshot chunk | 默认 256KB，钳制 [1KB, 768KB] | 代码实测 |
| 单 op JSON 大小 | ≈ 180–250B（按 schema 推算） | 推测 |
| 每房间连接数 | 上限未知，保守假设 10–50 | 推测 |

### 1.4 与本地的形态对照

| 维度 | Higgsfield | 本地 |
| --- | --- | --- |
| 权威位置 | 服务端权威节点图 | 前端 Zustand + IndexedDB 持有可编辑副本，服务端 revision CAS |
| 写频率 | 16ms 批量，20–60 帧/s（拖拽） | debounce 1.2–5s，0.2–0.83 次/s |
| 写粒度 | 增量 op | 请求是增量 operations，但后端整份 `payload_json` 覆盖落库 |
| 变更推送 | op 内容经 WS 广播 | WS 只推 `canvas_changed{revision, actor}` 通知，不推内容 |
| 读回机制 | 增量 seq 续传，快照兜底 | 写后全量 GET + 三方 rebase；轮询 30s/2s |
| 写放大 WAF | 未抓到后端（推测低） | 10²–10³×（整份 payload + history + receipt + command + entity versions） |

---

## 2. CSLM 量化标准（画布同步服务器压力模型）

### 2.1 统一前提

所有比较必须在同一工作负载下做。定义 6 个可独立测量指标：

| 指标 | 定义 / 公式 | Higgsfield | 本地 | 证据强度 |
| --- | --- | --- | --- | --- |
| M1 入口写帧率 | 携带业务变更的帧/s/用户 | ≤62.5，典型 20–60 | 0.2–0.83 次/s | 双方代码实测 |
| M2 出口字节率 | 广播 + 回读 bytes/s/用户 | `λ×400B×(R−1)` + awareness ≈7KB/s | `f_write × S` | 混合 |
| M3 写放大 WAF | 物理写字节 ÷ 逻辑变更字节 | 未抓到，留白 | 10²–10³× | 本地实测，Higgsfield 留白 |
| M4 连接密度 | 长连接数/会话 + 常驻内存 | 1 条全量 op WS | 1 条轻量通知 WS + 轮询/租约 | 双方实测 |
| M5 空闲成本 | 无编辑时服务器消耗 | awareness 20 帧/s ≈7KB/s + ping 30s | 轮询 30s/2s + 租约，近零 | 双方代码实测 |
| M6 服务端 CPU/编辑 | 单次逻辑编辑 CPU 周期 | op 校验 + 图语义 + 依赖闭包 + 广播序列化 | diff + 整份序列化 + CAS + 投影 + 回读序列化 | 静态不可判定，需 profiler |

### 2.2 成本合成公式

```
C ≈ N × [空闲成本(M4+M5)]
    + N × λ × [入站处理 + WAF×b + 广播×(R−1)]     // A 主导项
    + N × f_write × S                              // B 主导项（写后回读 + 整份落库）
```

关键性质：**A 的成本随 λ 和 R 线性增长但与 S 几乎无关（增量 seq 续传）；B 的成本与 λ 弱相关但与 S 强相关**。交叉点由 `f_write × S` vs `λ×b×(R−1)` 决定。

### 2.3 实例化（R=5 小团队）

| 场景 | Higgsfield 出口 | 本地出口 | 胜方 |
| --- | --- | --- | --- |
| λ=0 空闲 | ~7KB/s（awareness 空转） | ~0 | 本地 |
| λ=3，S=20KB | ~12KB/s | ~4KB/s | 本地 |
| λ=3，S=500KB | ~12KB/s | ~100KB/s | Higgsfield |
| λ=3，S=2MB | ~12KB/s | ~400KB/s | Higgsfield |
| λ=20，S=20KB | ~39KB/s | ~10KB/s | 本地 |
| λ=20，S=500KB | ~39KB/s | ~250KB/s | Higgsfield |
| λ=20，S=2MB | ~39KB/s | ~1MB/s | Higgsfield |

### 2.4 判定流程

1. **采样**：生产/压测埋 6 点——PATCH 次数/时长、PATCH 请求体字节、PATCH 后 GET 响应字节、WS 帧数/时长、awareness 帧字节、每次写触发的 DB 行数。
2. **代入公式**：算每会话每秒 `C_A`、`C_B`，乘并发会话数 N。WAF 必须实测，不能按 operations 数组长度估。
3. **判定**：`C_A/C_B` < 0.8 判 A 优，> 1.25 判 B 优，中间持平。多负载按 `0.3×空闲 + 0.5×轻度 + 0.2×重度` 加权。

### 2.5 对本地的直接推论

压力来自实现细节，不是「前端持有状态机」这个选择。按收益排序：

| 改进 | 作用指标 | 预期收益 |
| --- | --- | --- |
| 去掉写后全量 GET（`user-data-sync.ts:1781`），改为只在 revision 落后时按 ETag 拉 | M2 主导项 | S=500KB 时出口从 ~250KB/s 降到近零，翻转 6 格 |
| 落库从整份 `payload_json` 改增量存储 | M3 WAF | 10²–10³× → 近 1，同时省 history 体积 |
| 保留 WS 只推 revision 通知的现状，不学 Higgsfield 推 op 内容 | M2/M4 | 本地已做对，别丢 |

**不要为对标把画布改成服务端权威 + 16ms op 广播**：那会把入口写帧率从 0.2–0.83/s 抬到 20–60/s，并引入 20 帧/s 常驻 awareness 空转，在自己的负载画像下是净亏。

---

## 3. 用户构想评估：新鲜度模块 + 事件总线门面

### 3.1 构想拆解

用户提出：① 把画布读账本体系做成独立「新鲜度模块」，除 agent 编辑面外，前后端编辑读写逻辑都复用；② 藉此让前端不再需要全量读写；③ 甚至不需要轮询，后端改变直接在连接中推事件；④ 事件总线封装成模块，用门面给前后端消费。

### 3.2 关键概念辨析：两个「新鲜度」不是同一个问题

这是本次评估最重要的判断，直接决定方案走向。

| 维度 | Agent 读账本 | 前端同步新鲜度 |
| --- | --- | --- |
| 解决问题 | 模型基于它读到的快照做写，写时后端需确认它读的版本没过期，否则会覆盖别人字段 | 我本地副本是否落后服务端，落后就更新 |
| 触发时机 | **写前校验**（fail-closed：无法确认就拒绝） | **变更后同步**（落后就拉，不阻塞写） |
| 粒度 | 字段级指纹：目标节点整节点 / 目标节点写面字段 / 参考节点 / 连线拓扑 / 三个全局档 | 单个整数 revision + ETag `W/"canvas-N"` 304 |
| 状态载体 | 随 run 的 `StateJSON` 存亡，不跨会话、不持久化为表 | 前端 `remoteContentHash` + 本地 revision |
| 失真的后果 | 静默放行 = 模型覆盖别人字段（数据安全问题） | 多显示一会儿旧内容（体验问题） |
| 结论 | 安全契约，必须 fail-closed | 效率优化，可降级全量兜底 |

**推论**：让前端复用 agent 读账本，等于要求前端每次编辑前先声明「我读过哪些字段」并把账本记进 run state——前端不是 run，没有 `StateJSON`，这个模型套不上。两者唯一真正共享的是「字段级变更检测」这个底层算法，但它应该用于**生成增量 patch**，而不是用于前端写前校验。用户的直觉方向（复用、减少全量、事件驱动）是对的，但把「读账本」当成复用入口是概念错配。

### 3.3 读账本可抽内核 vs 必须留外壳

事实核查（`cloud_agent_read_ledger.go` 457 行 + `cloud_agent_read_set.go` 559 行）：

**可抽内核**（纯函数，只依赖 `internal/canvas` 域包）：
- `cloudAgentCanvasReadLedger` 7 字段结构、`cloudAgentReadSetSpec` 与档位常量
- `cloudAgentReadSetHash` / `Normalize` / `IDs` / `TargetFields`
- 节点投影四件套、连线抽行与过滤、全局档投影与哈希
- 账本记账三函数（`Capture`/`MergeSceneList`/`RecordFields`）
- 对账主逻辑（`VerifySpec`/`VerifyTargetFields`）+ fail-closed 五道门 + 快路径

**必须留外壳**（留在 `internal/app`）：
- `agentCanvasOp` → 读集规范推导（`agentCanvasOp` 是 app 的工具入参 DTO）
- `cloudAgentStaleReadError` / `Issue=stale_snapshot`（错误契约与前端 errorClass、模型自愈绑定）
- `cloudAgentReadSetReadAction` / `GlobalLabel`（硬编码 agent 工具名，model-facing 文案）
- `cloudAgentRuntime.CanvasRead` 字段 + `StateJSON` 序列化/续轮恢复
- prewarm 账本产出（与 `ToolReadResults` 缓存耦合）

**已有内核雏形**：`internal/canvascommand` 已定义域包级 `Freshness{Version,Revision,Partial}` + `FreshnessPort` + `gate.CheckFreshness`。这是「新鲜度」在域包层的落地，但它是 agent 命令门面的专用门，不是通用模块——若新包不合并它，会出现「字段级账本」与「revision 快路径账本」两套口径并存，正是代码注释反复警告的「第二个修改点」。

### 3.4 B6 保护带硬约束

`cloud_agent_read_ledger.go`（blob `657575e2…`）和 `cloud_agent_read_set.go`（blob `9b769d4f…`）都在 B6 字节级冻结清单内（19 字节级 + 2 符号级，共 21 项，由 `TestLocalFeatureGuardManifestIntegrity` 钉死数量）。

| 改动 | 触发红灯 | 失败信息 |
| --- | --- | --- |
| 改动 19 文件任一字节 | `TestLocalFeatureBlobHashGuard` | `保护文件已变化… want blob X got blob Y` |
| 文件缺失 / CRLF 化 | 同上 | `保护文件缺失或不可读` |
| 从清单删项 | `TestLocalFeatureGuardManifestIntegrity` | `保护清单应有 21 项` |
| 模型可见面出现 `snapshot` 字样 | `TestModelFacingSurfaceHasNoSnapshotToken` | `模型可见面出现快照令牌` |
| canvas 命令参数带版本令牌 | `gate.RejectModelTokens` | `canvas 参数不接受版本令牌；新鲜度由服务端读账本判定` |

**关键推论**：把两个文件的算法搬走并留空壳会改变字节 → 红灯。必须先人工审查确认是刻意重构，再更新 manifest 冻结值，并在提交正文写明原因。**抽象读账本的流程成本大于技术成本**——这是「不建议按此路径做」的第二个理由。

### 3.5 事件总线：已有基础设施与三座桥

**已具备（不用重造）**：
1. post-commit 变更通知钩子：`repository/canvas_change_notifications.go:21-66`，`WithCanvasChangeNotifier` + `CanvasChange{UserID,CanvasID,Revision,Actor}`，事务内按 canvas 去重、提交后释放，已覆盖 browser 与 agent 写
2. 跨实例扇出：`canvas/realtime.go:82-88,189-245`，WS 房间 + Redis pubsub + `source` 去重 + 慢消费者 cancel 重连
3. 前端 WS 客户端：`canvas-realtime-client.ts:52-218`，指数退避重连、watchdog(45s)、64 设备上限
4. 增量协议与合并算法：`agent-canvas-patch.ts:1-205`，`AgentCanvasPatch` / `applyAgentCanvasPatch` / `mergeValue` / `mergeKeyedArray`，不依赖 Agent 身份
5. 版本连续性校验：`user-data-sync.ts:533-546`，`baseRevision === remote.revision && revision === baseRevision+1`
6. 后端增量生成与瘦身：`cloud_agent_canvas_events.go:20-154,267-535`，before/after 计算、字段级 shrink、`cloudAgentPatchCoversDocument` 完整性判定
7. SSE 事件游标续传：`after` / `Last-Event-ID`，可作断线补发参考
8. 门面范式：后端 `internal/service` alias 再导出 + 前端 `canvas-realtime.ts` 的 client/facade 分层

**缺失需新建（三座桥）**：

| # | 组件 | 位置建议 | 现状 |
| --- | --- | --- | --- |
| 1 | 通用画布变更事件定义 `CanvasPatchEvent` | `backend/internal/canvas/event.go` 或扩展 `repository.CanvasChange` | 缺：现有 `CanvasChange` 只有 revision+actor |
| 2 | 通用写路径 patch 生成器：把 Agent recorder 从特例抽成 operations 提交事务内的 before/after diff | `backend/internal/app`（复用 `cloud_agent_canvas_events.go` 算法） | 缺：普通浏览器写只发 revision |
| 3 | `canvas_changed` 携带 patch：`RealtimeEvent` 增加 Patch 字段，经同一 Redis pubsub 扇出 | `canvas/realtime.go:47-60,155-164` | 缺：只推 revision+actor |
| 4 | 写响应携带 patch：`PATCH /operations` 响应从摘要扩展为 `{project, patch, mutationId}` | `services/api/user-data.ts:202-207` + handler | 缺：响应只有 summary+revision |
| 5 | 前端实时增量 apply：收到 `canvas_changed` 若有 patch 直接 `applyAgentCanvasPatch`，失败才回退全量 | `use-canvas-project-lifecycle.ts:376-386` | 缺：当前收到即拉全量 |
| 6 | 断线补发：重连后按 `sinceRevision` 拉增量序列或 outbox | 新 handler + `canvas-realtime-client.ts:115-124` | 缺：当前 welcome 只 emit invalidate → 全量轮询 |
| 7 | 乱序缓冲：WS 事件按 revision 排序 + 缓冲缺口 + 连续性校验 | 前端新 bus client | 部分：仅 Agent SSE 链有，WS 链只有「不回退」 |
| 8 | 门面与别名 | `service/aliases_canvas_events.go`（仅 alias）+ `web/src/services/canvas-event-bus.ts`（facade） | 缺 |
| 9 | 冲突降级统一入口：自动 rebase / 用户可见冲突 / 拉全量 | `user-data-sync.ts:568-571,1823-1836` | 部分：散落各路径 |

### 3.6 事件 payload 协议建议

基于现有 `canvasPatch` 与 `canvas_changed`/operations 结构，统一 envelope：

```ts
type CanvasPatchEvent = {
  // 路由/元数据（沿用 canvas_changed + SSE envelope）
  type: "canvas_changed" | "canvas_patch_applied";
  eventId: string;              // 新增：全局唯一，供断线补发与去重（参考 AgentEvent.eventId/seq）
  seq: number;                  // 新增：单调递增事件序号（参考 state.event 的 seq）
  canvasId: string;
  userId?: string;              // 后端 actor 归属；前端不必消费
  actor: "browser" | "agent" | "system";
  origin: "sse" | "websocket" | "write-response";  // 新增：区分来源，避免同一变更重复应用
  revision: number;             // 提交后 revision（对齐 canvas_changed.Revision）
  baseRevision: number;         // = revision - 1，复用已有严格连续性校验
  updatedAt: string;

  // 增量主体（原样复用 AgentCanvasPatch）
  nodes: Change<CanvasNodeData>[];          // {before,after}；删除 after=null
  connections: Change<CanvasConnection>[];
  nodeOrder?: string[];  previousNodeOrder?: string[];
  connectionOrder?: string[];  previousConnectionOrder?: string[];

  // 冲突/降级控制（复用已有降级语义）
  complete?: boolean;           // 对应 cloudAgentPatchCoversDocument；false → 直接拉全量
  slimmed?: boolean;            // 对应 canvasPatchSlimmed / requiresRefresh
  mutationId?: string;          // 对应写请求幂等键，用于写响应与 WS 事件去重
};
```

字段选取理由：`baseRevision/revision/order/previousOrder/before/after` 已被 `applyAgentCanvasPatch` 完整消费，无需重设计合并算法；`eventId/seq/origin/mutationId` 为解决 WS 链缺失的去重、断线补发、乱序、写响应与推送重复应用；`complete/slimmed` 保留「部分增量不确认 revision、改拉全量」的安全阀。事务提交后再发事件（沿用 post-commit 语义），避免发出未提交的 revision。

### 3.7 门面落点与依赖方向

后端链路必须保持单向：`handler → internal/service(alias only) → app → canvas/repository`。

- `backend/internal/service/aliases_canvas_events.go`：仅 alias 再导出（`doc.go:1-4` 明确 service 包只再导出类型/常量/函数）
- 实现放 `internal/app` 或 `internal/canvas`，域包不得 import `internal/service` / `internal/app`（`architecture/check.go:140-156` 硬禁令）
- 新包须在 `architecture/package_roles.go:5-21` 登记角色，否则报 `package_classification`
- 前端：`web/src/services/canvas-event-bus.ts`（facade）+ `canvas-event-bus-client.ts`（纯机制），仿 `canvas-realtime.ts` 按 `getActiveUserScope()` + canvasId 做多实例 key

### 3.8 分阶段路线（**已作废**，见文首退役说明；现行路线为统一 CRUD 提案 C0–C5）

> 下表保留作历史档案。现行落地阶段号、动作与闸门见 `canvas-unified-crud-facade-plan.md` §4 与 `canvas-sync-three-surface-facade-view.md` §6。

| 阶段 | 目标 | 可独立验证 |
| --- | --- | --- |
| P0 | 事件定义 + post-commit notifier 扩展为 `CanvasPatchEvent`（尚无 patch 内容，只带 revision） | 事件 sequence 与去重正确；不改 B6 文件 |
| P1 | 通用写路径 patch 生成（复用 Agent diff 算法，抽为 app 内共享函数，不动 B6 文件） | patch 与现有 Agent patch 逐字段一致；`cloudAgentPatchCoversDocument` 语义保留 |
| P2 | `canvas_changed` 携带 patch + 前端增量 apply，写后回读降级为兜底 | 写响应不再触发全量 GET；patch 应用失败正确回退 |
| P3 | 断线补发 + 乱序缓冲 + 门面封装；轮询降级为心跳/兜底 | 断线重连后 revision 连续；无全量轮询仍正确同步 |
| P4（待裁决） | 若确需统一新鲜度口径，再评估读账本内核抽象 + B6 manifest 更新 | 需要用户明示授权动 B6 保护带 |

**关键原则**：P0–P3 全部**不动 B6 保护带文件**。读账本抽象（P4）与事件总线（P0–P3）解耦——这不是优先级排序问题，而是它们本来就是两个不同的问题（写前安全校验 vs 变更后增量同步）。

---

## 4. 风险与留白

1. **Higgsfield 侧** M3（写放大）、M6（CPU/编辑）无法从 bundle 反推，相图中 A 的成本只算网络，属乐观下界——真实压力只会更高。若将来拿到 A 的 WAF 实测，A 优势区会进一步收缩。
2. **本地侧** M6 未 profiler；一次写触发的历史快照与 command 投影是 CPU 与 DB 连接的隐藏成本，同样被低估。SQLite/Postgres 写锁在很多场景比带宽更早成为瓶颈，标准里 M3 权重应按实际瓶颈调高。
3. **λ 分布**为机制上限推导，非用户实测；正式决策前建议埋一周真实编辑频率分布。
4. **Redis pubsub 部署形态**：`platform.NewCoordinator(...).Redis()` 是否在所有部署模式都非 nil 未知；若为 nil，`RealtimeHub` 退化为单实例内存扇出，跨实例事件不可达。
5. **事件持久化与保留期**：`after` 游标对应事件存储保留多久、断线期间能否补发历史 patch 未见独立 outbox，需查 schema 与运维策略。
6. **多端冲突率**：`canvas_edit_leases` + `editProofs` 已做写租约；patch 化后是否仍需租约、还是完全依赖三方合并，需压测决定。
7. `cloudAgentReadLedgerMergeSceneList` 无生产调用点，而 previs 路径仍有模型传 `canvasSnapshotHash` 的历史痕迹——未接线预留还是刻意豁免，从代码无法定性，需人工确认。

---

## 5. 附：关键证据文件索引

**Higgsfield**
- `https://assets.higgsfield.ai/tanstack/assets/548e0f3a-umN8LhWDA3KAIAfW.js`（及现行 `qLieds3jFyv5W_T-.js`）
- `https://huggingface.co/datasets/StarpowerTechnology/HiggsfieldMCP/blob/main/tools/{canvas_read,canvas_add,canvas_update,canvas_run,open_canvas}.md`（第三方镜像，工具名前缀与官方端点互证）
- `https://higgsfield.ai/canvas-intro` / `/zh/canvas-intro` / `creator-hub/help-center/tools/how-do-i-use-canvas`

**本地读账本**
- `backend/internal/app/cloud_agent_read_ledger.go:8-39,74-113,258-374`
- `backend/internal/app/cloud_agent_read_set.go:27-68,70-135,285-357,403-465,487-558`
- `backend/internal/canvascommand/ports.go:45-58,122-126`；`canvascommand/gate/gate.go:16-39,81-98`
- `backend/internal/app/cloud_agent_feature_guard_test.go:15-40,42-93,110-152,162-263,392-420`

**本地同步链路**
- `web/src/services/user-data-sync.ts:826-840,920-937,1236-1312,1749-1792`
- `web/src/services/canvas-realtime-client.ts:52-218`；`backend/internal/canvas/realtime.go:47-60,86-88,148-164,204-245`
- `web/src/services/canvas-sync-polling.ts:29-100`；`web/src/pages/canvas/use-canvas-project-lifecycle.ts:340-393`
- `web/src/services/agent-canvas-sync.ts:26-79`；`web/src/lib/canvas/agent-canvas-patch.ts:1-205`
- `backend/internal/app/cloud_agent_canvas_events.go:11-18,20-154,267-535`
- `backend/internal/repository/canvas_change_notifications.go:10-66`
