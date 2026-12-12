# 画布统一 CRUD 门面：收敛三面写入支路的提案

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中对 `internal/app` 与 `canvas_realtime.go` 的引用；两者均已不存在。
> 已过时：`UpsertCanvasProject` 符号不存在；写入口是 `Repository.UpsertCanvasDocument` / `Repository.DeleteCanvasProject`，投影 `projectCanvasWrite`。
> 仍有效：A1/B1/C1/D1 四项裁决与统一写核门面形态。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**方案定稿，未实施**。2026-12-03 用户已裁决 §6 四项：**A1 / B1 / C1 / D1**；本文按定稿口径描述，未改生产代码、未提交、未 push。
> 上游决策：`canvas-json-source-three-surface-facade-plan.md`（三面门面化；真相源口径已由 R1–R4 改为 S1 字段行表，JSON 降为导出投影）。真相源切换总施工入口见 `canvas-structured-source-cutover-plan.md`（刀 1–4）：写路径 / B1 账本 / patch 直读 S1 字段行，GET / 历史 / 分享 / 备份读 assemble 投影，pre-launch 不保留 `payload_json` 列。
> 相关：`canvas-sync-three-surface-facade-view.md`（本文的同步细化，接管落地路径）、`canvas-sync-freshness-event-bus-design.md`（**已退役为调研档案**，CSLM 量化 / 三座桥等事实结论继续有效，落地路径以本文及同步细化为准）。
> patch 口径补充（2026-12-03 用户裁决）：patch 生成层与合并层已退役、投递层换为字段变更集 `Receipt.Changes` 三面通用、前端为不持副本的「操作面」按需读投影；详见 `canvas-patch-retirement-operation-surface.md`（本文涉及 patch 的表述按此口径理解）。
> 所有结论带 `文件:行号` 证据；数字来自只读核查（定稿时 HEAD `14403c71f`，原核查 `37fdafaf7`）。

## 0. 结论先行

**可行，且不需要新造内核——代码里已经有一个能力完整的 CRUD 内核：`backend/internal/canvas/commands.Service.Execute`。** 当前"支路太多"的根因不是缺 CRUD，而是三面各自实现了一遍幂等 + CAS + 落库：

| 面 | 写入口 | 幂等机制 | CAS 机制 | 提交后通知 |
| --- | --- | --- | --- | --- |
| 前端浏览器 | `canvas/operations_apply.go:57` `ApplyUserCanvasOperations` | `CanvasMutationReceipt` 按 MutationID + digest（`:99-113`） | `LockCanvasMutation` + `BaseRevision`（`:35,96`） | notifier（`repository/canvas_change_notifications.go:31-33`） |
| Agent | `repository/canvas_commands.go:180` `SaveAgentCanvasWrite` | 无独立幂等键，靠 before/after | `before.Revision` 比对 + 租约（`:190-210`） | 同 notifier（`:215+`） |
| 程序/宿主 | `repository/repository_assets_canvases.go:105` `UpsertCanvasProject` 等直写 | 视调用点 | 视调用点 | 不一致 |

而 `commands.Service.Execute`（`commands/service.go:511-628`）已经把三样都做全了：`Command{Protocol, CanvasID, DocumentEpoch, OperationID, ClientID, BaseRevision, ExpectedEntityVersions, Operations}`（`commands/contracts.go:131-140`），事务内 `CommandReceipt` 幂等（`:533-540`）、epoch + revision + entity version 三重 CAS（`:530,587`）、`AfterCommit` 钩子（`:625-627`）、`Receipt.Changes` 记录实体/字段/顺序变化（`:600-605`）。

**定稿方案（A1）**：把这个内核升格为唯一 `Mutate`，三面各写一个**薄 adapter** 把自己的请求翻译成 `Command`；共享的部分只留一份。三面的专属语义（浏览器编辑凭据、Agent 读账本 fail-closed、程序 actor）通过注入 port / 前置门留在 adapter，**不进内核协议**。用户已排除"新写一层 CRUD"（A2），无双轨。

## 1. 为什么"前端自己控制频率"天然成立

这是统一 CRUD 层最直接的收益，无需新机制：

| 内核已有能力 | 证据 | 对前端的含义 |
| --- | --- | --- |
| 幂等：`OperationID` + canonical body 比对，重放返回同一回执 | `service.go:515,533-540` | 网络重试、重复提交零副作用 |
| CAS：`BaseRevision` + `DocumentEpoch` + `ExpectedEntityVersions` | `service.go:530,587` | 过期请求被拒，交给前端重放，不必服务端强推频率 |
| 批量：单次 `Command` 最多 500 operations | `operations_apply.go:32`（现有口径，内核继承） | debounce 窗口和批次大小是前端策略，不是后端契约 |
| 冲突可重试语义 | `operations_apply.go:83-86` `Retryable` | 前端可自行决定退避/合并时机 |

也就是说：**发送频率、批量窗口、去重策略都可以由前端编辑面自由决定**；内核只保证"同一请求幂等 + 过期请求拒绝 + 变更可回执"。这与基线方案的判断一致——压力来自写后全量回读和整份落库（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan），不是来自"前端持有状态机"。

⚠️ 一个真实约束：`commands.Service.Execute` 有进程级 `s.mu.Lock()`（`:519`）串行化写入。当前实测写频率 0.2–0.83/s 完全够用；若前端要把写频率提升到 16ms 批量窗口级别，必须先做并发压测，不能默认可放宽。

## 2. 目标结构与依赖方向

```
三面（browser / agent / program）
  → 薄 adapter
      ├─ browser：editProofs 前置校验 + MutationID→OperationID 映射
      ├─ agent：读账本 fail-closed【B1 独立模块】+ 审批/preview
      └─ program：actor=system 声明
  → 统一 CRUD 门面（Read / Mutate / Subscribe）
  → commands.Service.Execute（幂等 · CAS · 事件序列 · 回执）
  → S1 字段行表 canvas_fields + canvas_entities（唯一真相源，R1–R4；旧裁决（已被 R1–R4 覆盖）：payload_json 唯一真相源）
  → assemble 投影（GET / 历史 / 分享 / 备份读；写路径 / B1 账本 / patch 直读字段行）
  → post-commit notifier → 投递 Receipt.Changes（带 surface）→ 前端按需读投影
```

**B1 归属细化（用户裁决原文："B1 作为 adaptor 的 agent 侧独特模块"）**：读账本不是与门面平行的独立服务，也不是三面共享的新鲜度组件；它是 **agent adapter 内部独有的前置模块**，由 `FreshnessPort` 注入，只在 agent 把请求翻译为 `Command` 之前生效。browser / program adapter 没有这个模块；内核完全不知其存在。

依赖方向保持 `handler → service(alias only) → app → canvas/repository`（`AGENTS.md` §3 硬禁令：域包不得回 import app/service）。统一门面接口放 `internal/canvas` 域包；`internal/service` 只做 alias 再导出（参照 `service/doc.go:1-4`）。

## 3. 字段变更集投递从"Agent 特例"升为"内核公共产物"

现在 patch 只在 Agent 写后由 `cloud_agent_canvas_events.go:99-153` 从 before/after 文档 diff 生成，浏览器/程序写只推 revision（`repository/canvas_change_notifications.go:12-16`）（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。统一后：

- `Receipt.Changes`（`service.go:600-605`）本就是内核写入时天然产出的字段变更集（实体/字段/顺序变化），不另建投影模块；投递层直接序列化它，三面写统一投递。
- 这正好补齐基线方案"三座桥"中的 #2（内核写入天然产出字段变更集，生成层退役）与 #3（`canvas_changed` 投递 `Receipt.Changes`）。
- envelope 的 `surface` 维度继续有效（D1 一套字段变更集投递 route），由 adapter 翻译 Command 时确定；`before` / `after` / `complete` / `slimmed` 等完整性判定随合并层退役一并作废。
- `cloudAgentPatchCoversDocument`（`cloud_agent_canvas_events.go:267-292`）随 patch 生成层退役（diff/shrink/covers 一并删除），`complete=false` / `slimmed` 的回退判定作废；前端不持副本、读本就是操作面的工作方式（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。

## 4. 分阶段路线（每阶段独立可验证）

| 阶段 | 动作 | 收口闸门 |
| --- | --- | --- |
| C0 · 契约裁决 ✅ 已定稿 | §6 四项裁决已拍板（A1/B1/C1/D1）；`Command` 为唯一写协议、`surface` 进 patch envelope；operations 保留为写请求协议（非真相源）；`AgentFieldExclusions` 四类排除升格为 adapter 门面投影契约 | 提案定稿，零生产改动（本轮已完成） |
| C1 · browser 迁入 | `ApplyUserCanvasOperations` 改为生成 `Command` 调内核；`editProofs` 前置校验留 adapter；`UserDataSummary` 由 adapter 翻译回执 | 现有 operations 测试全绿；写后全量 GET 暂保留 |
| C2 · agent 迁入 | `SaveAgentCanvasWrite` 收进内核；**读账本作为 agent adapter 独立前置模块**（B1），经 `FreshnessPort`（`canvascommand/ports.go:45-58`）注入，fail-closed 不降级；审批/preview 留 adapter | Agent 写测试全绿；B6 保护带（HEAD 已退役）不复活；契约测试 `agentFields ⊆ programFields` 通过 |
| C3 · program 迁入 | 宿主直写改走门面，`actor=system`；清理绕开投影的写点 | 守卫测试：所有画布写点均经门面 |
| C4 · 字段变更集投递公共化 | `Receipt.Changes` 即字段变更集，写入天然产出、不另建投影；notifier 直接序列化投递（带 surface），三面通用 | 三面写均投递字段变更集；`surface` 随回执带出，无三方合并 |
| C5 · 前端=操作面按需读投影（C1 已定频率不放宽） | 前端不持副本、不 rebase；交互聚合为读写请求，命中幂等回执拿 `Receipt.Changes` 决定刷新哪些视图、按需读 assemble 投影，无写后回读兜底链；**维持低频大批次，不做 16ms 高频**；契约号同批发布 | S=500KB 时出口字节显著下降；按需读投影正确 |

**纪律**：未上线项目走 fresh cutover——一步切换，不建兼容层/双写/开关；回退靠 git。各阶段以类型检查 + Go 测试收尾。**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**；旧 C 编号作为阶段号仍可引用，但施工按刀 1→4（C1 browser 迁入整体后移到真相源落地之后）。

## 5. 风险与硬约束

| 风险 | 说明 | 处置 |
| --- | --- | --- |
| Agent 读账本是安全契约 | fail-closed，不能降级成普通 CAS（基线方案 §3.2） | **裁决 B1**：作为 agent adapter 独立前置模块，经 `FreshnessPort` 注入；不进内核协议、不共享给其他面；语义不变 |
| B6 冻结文件 | `cloud_agent_read_ledger.go` / `cloud_agent_read_set.go` 曾字节级冻结；当前 HEAD `37fdafaf7` 已退役保护带改行为测试兜底 | 不复活冻结；改文件仍需行为测试全绿 |
| 两套幂等键 | browser `MutationID` vs 内核 `OperationID` | adapter 映射：`MutationID → OperationID`；canonical body 口径统一，不建双轨 |
| 回执形态不同 | browser 拿 `UserDataSummary`，内核拿 `Receipt` | adapter 翻译；前端不感知内核类型 |
| 全局写锁 | `s.mu.Lock()`（`:519`）串行 | **裁决 C1**：维持低频大批次，频率交前端自控但不放宽到 16ms；压测有结论后再议 |
| 字段语义唯一性 | `capability.Field` 是唯一字段语义声明 | 门面只做可见性/可编辑性投影，禁止第二张字段表 |

## 6. 裁决结果（2026-12-03 用户定稿：A1 / B1 / C1 / D1）

| # | 裁决 | 用户取向 | 落地含义 |
| --- | --- | --- | --- |
| A | **A1 · 复用 `commands.Service.Execute`** | 排除新写一层 CRUD | 内核唯一；C1–C3 只写 adapter 翻译；无第二套幂等/CAS/回执 |
| B | **B1 · 保留为 agent adapter 侧独立模块** | 用户原话："B1 作为 adaptor 的 agent 侧独特模块" | 读账本 fail-closed 不降级、不进内核、不与其他面共享；经 `FreshnessPort` 注入 agent adapter；browser/program adapter 无此模块 |
| C | **C1 · 维持低频大批次，不放宽 16ms** | 频率策略交前端自控，但维持当前负载画像 | C5 只做去写后全量 GET + 幂等重放 + 条件读兜底；不做并发锁改造/压测扩容 |
| D | **D1 · 合并，基线方案退役或更新到适配统一 CRUD** | 一套字段变更集投递 route，避免两套 envelope 分叉 | `canvas-sync-freshness-event-bus-design.md` 退役为调研档案（事实/量化结论继续有效），落地路径由本文 + `canvas-sync-three-surface-facade-view.md` 接管；三座桥对应内核回执 + notifier + Subscribe |

**裁决依赖顺序回顾**：A 定地基（内核载体）→ B 定安全边界（agent 专属模块）→ C 定性能策略（频率不放宽）→ D 定文档归口（一套 route）。四项互相不冲突，C0 已可视为关闭，进入 C1 开工无前置闸门。

## 7. 边界声明

- 本文未改任何生产代码、配置、测试；本轮只把 §6 四项裁决落档到本文件与三份附属文档、并把基线方案退役为调研档案（仅改其状态说明，事实章节未动）。
- 当前工作区有并发 session 的改动（`local-first-agent-product-plan.md` 为 M 状态、`cloud_agent_canvas_command*.go` 曾变动），本文未触碰。
- 未提交、未 push；遵守默认禁令。
