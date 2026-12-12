# 基于统一 CRUD 门面的画布增量同步形态

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：表格「必须留外壳（`internal/app`）」一列；`internal/app` 已删除，读集规范推导与 stale 判定现在 `backend/internal/agent/**`。
> 增量同步落点已收口到 `backend/internal/canvas/commands` + 事件链，以契约 §6/§8 为准。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**同步细化文档，跟随统一 CRUD 门面提案，未实施**。2026-12-03。
> 定位：本文是 `canvas-unified-crud-facade-plan.md`（唯一基座）的**同步细化**，不再是「给另一方案的补充观点」。增量同步的落点与归属已收口到统一 CRUD 内核 `canvas/commands.Service.Execute` + 三面薄 adapter 之下，本文只讲同步这一面的确定形态。
> 与基线方案 `canvas-sync-freshness-event-bus-design.md` 的关系：其 CSLM 压力模型、三座桥、patch envelope、`origin`/`seq`/`mutationId` 去重等**调研与量化结论继续有效**；本文**接管其落地路径**——把「缺的三座桥」映射为统一 CRUD 内核与 adapter 的既有能力/明确落点，不再另起一套 route。
> 上游决策：`canvas-json-source-three-surface-facade-plan.md`（三面门面化；真相源口径已由 R1–R4 改为 S1 字段行表，JSON 降为导出投影）。真相源切换总施工入口见 `canvas-structured-source-cutover-plan.md`（刀 1–4）：写路径 / B1 账本 / patch 直读 S1 字段行，GET / 历史 / 分享 / 备份读 assemble 投影，pre-launch 不保留 `payload_json` 列。
> 证据锚点随文标注；基线数字来自当前 HEAD `37fdafaf7` 只读核查。本文未改任何生产代码。

## 0. 一句话观点

**变更集是内核写入的原生产物（`Receipt.Changes`，实体/字段/顺序变化，`commands/service.go:600-605`），投递三面通用；前端不持副本、无合并层，按需读投影**（2026-12-03 用户裁决，详见 `canvas-patch-retirement-operation-surface.md`）。写入天然产出字段变更集，不另建 patch 投影模块、也不对导出投影文档做裸 before/after diff（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。于是「写后读什么/读多频」与「`ls -l` 字段泛化」不再是两个问题：它们共用 `capability.Field` 这一唯一字段语义声明，前者靠回执变更集按需读投影收敛，后者靠门面投影收敛。

## 1. 与基线方案的接口：三座桥在统一 CRUD 下的落点

| 基线方案已覆盖（结论有效） | 统一 CRUD 下的落点 |
| --- | --- |
| 三座桥 #2「通用写路径生成 patch」缺位（§3.5） | 内核写入天然产出字段变更集（`Receipt.Changes`，`:600-605`），生成层（diff/shrink/covers）退役，三面写统一投递，无需再抽 Agent diff 特例 |
| 三座桥 #3「`canvas_changed` 携带 patch」缺位（§3.5） | 走 repository `transact` 提交后的 `canvasChangeNotifier` 唯一通道投递 `Receipt.Changes` 扇出，`surface` 随回执带出（删去未接线的内核 `AfterCommit`） |
| 三座桥 #5「前端实时增量 apply」缺位（§3.5） | 前端操作面按需读 assemble 投影，合并层（`agent-canvas-patch.ts:147-175` 三方合并）退役；不持副本、无 apply |
| §3.6 patch envelope（`actor`/`origin`/`seq`/`complete`/`slimmed`） | 保留 `surface` / `origin` / `seq` / `mutationId` 等 envelope 字段语义；`before` / `after` / `complete` / `slimmed` / `previousNodeOrder` / `previousConnectionOrder` 随合并层退役作废；`source` 由 adapter 翻译 Command 时确定（见 §2） |
| §3.2 agent 读账本 ≠ 前端新鲜度，不统一 | 结论继续有效；读账本重定位为 **agent adapter 的前置门**（经 `FreshnessPort` 注入），不进 CRUD 内核、不降级为普通 CAS（见 §3） |
| §2.5「写后全量 GET 降级为按 revision 拉」 | 读本就是操作面的工作方式，问题改为「读什么/读多频」（见 §4）；无 `needsRefresh` / `complete=false` 兜底链 |

## 2. 核心观点：变更集是内核写入原生产物，不是文档的裸 diff

### 2.1 问题

旧形态把 Agent 的 before/after diff 抽成通用逻辑用于三面，但 diff 只回答「哪些键前后不同」，不回答「这些键**该不该**发给这个消费面」。新形态下这个问题被消解：写入本身就是字段行 upsert，改了哪几行是写操作的输入，内核在 `Plan`/`Diff` 时已产出 `Receipt.Changes`（`:600-605`）字段变更集，随回执带出、投递层直接序列化；不另建 patch 投影模块，也不对导出投影文档做裸 before/after diff。app 层的 diff/shrink/covers 生成层（含 `cloudAgentPatchCoversDocument`）退役，128KB 事件上限的历史包袱一并消失。

### 2.2 `surface` 维度：归属从 app 临时贴标签改为 adapter 翻译 Command 时确定

保留 envelope 的 `surface` 维度（`program` / `agent` / `frontend`），但归属改写：

```
surface: "program" | "agent" | "frontend"   // 投递该变更集时依据的字段面
```

- `source` **不再由 app 临时贴标签**：三面 adapter 在把各自请求翻译为统一 `Command` 时确定 source（browser → `frontend`、agent → `agent`、program → `program`），随 `OperationID`/`ClientID` 一并进内核协议。
- `surface` **随回执带出**：内核 `Receipt.Changes` 本身不含面语义，但回执沿 Command 的 source 投影出 `surface`。
- **前端不再有消费者处理表与裁剪逻辑**：前端不持副本，没有「本地值 vs before/after」可合并，也不再按门面声明裁剪 patch 后 `applyAgentCanvasPatch`；`complete=false` / `slimmed=true` 这类「合并失败要不要回退全量」的判定随合并层一并作废。前端的读走按需读 assemble 投影（R3），读的频率、范围由前端按视图需要决定。

`frontend` 门面声明即 `frontendEditable ⊆ programFields`（P4 目标），在新形态下用途收敛为**写准入 + `ls -l` 读面收窄**，不再充当 patch 裁剪边界——一张表不再两用于合并（符合 `capability.Field` 唯一声明硬约束；详见 `canvas-patch-retirement-operation-surface.md`）。

### 2.3 `agent ⊆ program` 不变量属于门面投影层，与内核无关

`agentFields ⊆ programFields` 是**门面投影层（adapter）的声明不变量**，不是内核约束：内核只认 `Command`（`commands/contracts.go:131-140`），不认识「面 / 字段集」。其用途在新形态下收敛为**写请求的准入 + `ls -l` 读面收窄**，不再用于 patch 生成/裁剪边界。推论：

> agent adapter 写入产生的变更，其字段集一定是程序面字段集的子集；前端编辑面也是程序面的子集。因此 agent 回执投递出的变更集里不会出现前端声明体系之外的字段（除非 generation 不兼容字段被误纳入 agent 面——那正是 P3 逐项裁决掉的）。

因此基线方案 §3.6 里 `actor=agent` 事件的「字段合法性」运行时全量校验，可在 adapter 守卫通过的前提下省去，只保留 revision 连续性校验——把一道运行时 fail-closed 前移成编译期/测试期不变量，与「快照令牌永不进 agent 面」的契约闸同思路。注意：这道守卫属于 adapter，不写进内核协议；它管的是**写准入**，不是合并。

## 3. 与读账本的关系：重定位为 agent adapter 的前置门

基线方案 §3.2 的判断继续有效：agent 读账本（写前 fail-closed 安全契约）与前端同步新鲜度（变更后效率优化）是两个问题，不强行统一。**在统一 CRUD 下，读账本不再是「与同步平行的一套新鲜度」，而是 agent adapter 侧独立前置模块**（B1 已裁决）：

- 经 `FreshnessPort`（`canvascommand/ports.go:45-58`）注入 agent adapter，在把请求翻译为 `Command` **之前**做 fail-closed 判定；语义与基线方案 §3.2 完全一致。
- **agent 侧独特**：browser / program adapter 没有这个模块；它不是三面共享的新鲜度组件，也不与门面平行——它只在 agent adapter 内部生效。
- **不进 CRUD 内核**：内核只认 `Command` 的 epoch + revision + entity version 三重 CAS（`:530,587`），不承担写前读账本职责。
- **不降级为普通 CAS**（B1 裁决）：降级会静默覆盖他人字段；fail-closed 是安全契约，不可退化。

事实核查（保留基线方案 §3.3 的「可抽内核 / 必须留外壳」划分，结论对齐到 agent adapter 前置门）：

| 层 | 内容 | 在统一 CRUD 下的归属 |
| --- | --- | --- |
| 可抽内核（纯函数，只依赖 `internal/canvas` 域包） | 7 字段账本结构 / 档位常量、`cloudAgentReadSetHash` / `Normalize` / `IDs` / `TargetFields`、节点投影四件套、连线抽行过滤、全局档投影哈希、账本记账三函数、对账主逻辑 + fail-closed 五道门 + 快路径 | 抽出的纯函数落在 `internal/canvas/capability`，供 agent adapter 前置门与 patch 字段裁剪共用 |
| 必须留外壳（`internal/app`） | `agentCanvasOp` → 读集规范推导、`cloudAgentStaleReadError` / `Issue=stale_snapshot`、`cloudAgentReadSetReadAction` / `GlobalLabel`、`cloudAgentRuntime.CanvasRead` + `StateJSON` 续轮恢复、prewarm 账本 | 留在 agent adapter 外壳（app 层），经 `FreshnessPort` 注入；不进内核协议 |
| 已有域包雏形 | `internal/canvascommand` 的 `Freshness{Version,Revision,Partial}` + `FreshnessPort` + `gate.CheckFreshness` | 即 agent adapter 前置门的落地载体，必须与账本内核合并口径，避免「字段级账本」与「revision 快路径账本」两套修改点并存 |

关键：`capability.Field` 是唯一字段语义声明（`field_contract.go:36-68`）；可抽的是「给定节点类型 + 面，返回可见字段键集合」这一个纯函数，不可抽的是任何带账本状态、run state、错误契约的部分（基线方案 §3.3 划分继续适用）。注意区分：这里共享的是**字段投影函数**，不是把两个「新鲜度」统一。

**B6 警告（按当前 HEAD `37fdafaf7` 更新）**：`cloud_agent_read_ledger.go` / `cloud_agent_read_set.go` 曾字节级冻结，但当前 HEAD **已退役保护带，改由行为测试兜底**（CRUD 提案 §5-B6：以 `cloud_agent_feature_guard_test.go` 行为测试全绿为准）。因此不再沿用「冻结文件禁止改」的旧口径：若确需调整这两个文件，属 C2（agent 迁入）阶段，**不得复活字节级保护带**，以行为测试全绿为闸门即可。

## 4. 前端操作面按需读投影

基线方案 §2.5 的目标是「S=500KB 时出口从 ~250KB/s 降到近零」（C5 阶段）。新形态下前端不持副本，读本就是操作面的工作方式——问题从「如何避免写后回读」变成「读什么、读多频、读哪块投影」（2026-12-03 用户裁决，详见 `canvas-patch-retirement-operation-surface.md`）：

```
写响应 / 门面订阅事件到达时：
  1. 命中幂等回执（相同 OperationID + canonical body，service.go:533-540）→ 拿回执里的 Receipt.Changes 决定刷新哪些视图，按需读 assemble 投影；无重复 apply、无回退链
  2. CAS 拒绝（BaseRevision/DocumentEpoch/ExpectedEntityVersions 过期，:530,587）→ 前端重放（内核幂等 + 三重 CAS + 批量负责正确性），不 rebase、不视为「变更集不完整」
  3. 没有 needsRefresh → 全量 GET 的兜底链；没有 complete=false / slimmed 判定，整节作废
  4. 读的频率、范围由前端按视图需要决定：GET / 历史 / 分享 / 备份读 assemble 投影（R3），写路径 / B1 账本 / 变更集直读字段行
```

这条规则把「patch 不完整 → 一律全量」整体替换为「命中幂等回执 → 按 `Receipt.Changes` 决定刷新哪些视图 → 按需读投影」。判定依据是内核回执变更集与门面声明，不是文档字节——统一 CRUD 把「字段泛化」转成结构不变量后，直接反哺按需读投影。

## 5. 归属与依赖方向（与基线方案 §3.7 对齐）

- **变更集**由内核写入原生产出（`Receipt.Changes`，`:600-605`），无投影模块；投递层直接序列化，三面写共用，app 里的 Agent diff/shrink/covers 生成层退役。
- **`surface` 判定**在 adapter：三面 adapter 翻译请求为 `Command` 时确定 source，patch 随回执带出 surface（见 §2.2）；app 不再临时贴标签。
- **可见面声明**（`frontendEditable ⊆ programFields`）用于写准入与 `ls -l` 读面收窄，不再用于 patch 裁剪；前端不持副本、无合并层，按需读 assemble 投影（参照 `agent_metadata_typescript.go`）。
- **依赖方向不变**：`handler → service(alias only) → app → canvas/repository`（`AGENTS.md` §3 硬禁令：域包不得回 import app/service）。统一门面接口放 `internal/canvas` 域包，`internal/service` 只做 alias 再导出（`service/doc.go:1-4`）。

## 6. 统一 CRUD 下的落点表（每阶段独立可验证）

阶段号与 `canvas-unified-crud-facade-plan.md` 的 C0–C5 一致；基线方案的 P0–P3 调研结论被吸收到对应阶段。**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**；旧 C 编号作为阶段号仍可引用，但施工按刀 1→4（本表 C1/C2/C3 等三面迁入整体后移到真相源落地之后）。

| # | 落点 | 阶段 | 收口闸门 |
| --- | --- | --- | --- |
| 1 | ✅ 已裁决 A1/B1/C1/D1：`surface` 进 envelope、`Command` 唯一写协议、读账本为 agent adapter 独立模块、频率不放宽、基线方案退役 | C0 · 契约裁决（已定稿） | 提案定稿，零生产改动 |
| 2 | browser 写改生成 `Command` 调内核；`editProofs` 前置校验留 adapter；`MutationID → OperationID` 映射 | C1 · browser 迁入 | 现有 operations 测试全绿；写后全量 GET 暂保留 |
| 3 | agent 写收进内核；读账本 fail-closed 经 `FreshnessPort` 注入 adapter 前置门；审批/preview 留 adapter | C2 · agent 迁入 | Agent 写测试全绿；B6 保护带已退役，不得复活 |
| 4 | 宿主直写改走门面，`actor=system`；清理绕开投影的写点 | C3 · program 迁入 | 守卫测试：所有画布写点均经门面 |
| 5 | `Receipt.Changes` 投递公共化：投递层直接序列化原生变更集，post-commit notifier 经 `canvas_changed` 扇出，三面通用 | C4 · 字段变更集投递公共化 | 三面写均投递字段变更集；`surface` 随回执带出，无 apply |
| 6 | 前端按需读投影（无 apply）：命中幂等回执拿 `Receipt.Changes` 决定刷新哪些视图，不持副本、无三方合并 | C4 · 字段变更集投递公共化 | 按需读 assemble 投影正确；无 `needsRefresh` / `complete=false` 兜底链 |
| 7 | 按需读投影替代固定写后 GET（`user-data-sync.ts:1781`）：交互聚合为读写请求，内核幂等 + CAS + 批量负责正确性，前端不 rebase | C5 · 前端=操作面按需读投影 | S=500KB 出口字节显著下降；按需读投影正确 |

## 7. 边界声明

- 本文只改本设计文档的裁决状态（A1/B1/C1/D1 落点）；未改生产代码、配置、测试。
- patch 生成层与合并层退役口径见 `canvas-patch-retirement-operation-surface.md`；本轮同步修正本文 §0/§1/§2/§4/§5/§6 表述，§3 读账本前置门与前端形态正交、原文不动。
- **未提交、未 push**；当前工作区并发 session 对 `cloud_agent_canvas_command*.go`、`local-first-agent-product-plan.md` 等的改动，本文未触碰。
- **基线方案 `canvas-sync-freshness-event-bus-design.md` 已按 D1 退役为调研档案**（本轮只加状态说明与作废标注，事实/量化章节未动）：其 CSLM 量化、§3.2/§3.3 判断继续有效；落地路径以本文 + `canvas-unified-crud-facade-plan.md` 为准。
