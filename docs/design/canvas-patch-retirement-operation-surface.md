# patch 退役与前端「操作面」形态定稿

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中 `internal/app` 与 `canvas_realtime.go` 引用；两者均已不存在。
> 仍有效：「前端 = 带读写操作请求聚合的操作面 + 高频编辑本地持有」的裁决。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**裁决定稿，未实施**。2026-12-03。
> 触发：用户在字段行真相源（R1–R4）与统一 CRUD 内核（A1）定稿后进一步裁决——「前端不一定非得持有副本，在现在的内核下前端可能就只是一个带读写操作请求聚合的一个操作面」；并补充「前端本身也需要持有一些高频编辑内容，只有涉及画布真正业务数据 CRUD 时才与后端内核交互」。这是对「前端=持有工作副本的实时编辑面」产品形态的修正，并把 patch 三层的最后一层（合并层）也判了退役。§1.1 精确区分前端持有的**交互态**与**业务真相副本**——「不持副本」仅指后者。
> 基座：`canvas-structured-source-cutover-plan.md`（R1–R4 切换总流程）、`canvas-unified-crud-facade-plan.md`（A1/B1/C1/D1）、`canvas-crud-kernel-final-decisions.md`（C'①）。本文是这三份的**同步/前端形态细化**，不重定义内核。
> 证据基于 HEAD `14403c71f` 与既有只读侦察；未改生产代码、未提交、未 push。

---

## 0. 结论先行

**patch 作为一个独立特性，在生成层和合并层都被消解，只剩「变更集投递」作为内核原语活下来。**

| 层 | 旧定位（整份 JSON 真相源 + 前端持副本） | 新判定（字段行真相源 + 前端操作面） | 依据 |
| --- | --- | --- | --- |
| **生成层** | app 层 Agent 特例：`cloudAgentObjectChanges` 按 id diff + `cloudAgentShrinkChange` 几何瘦身 + `cloudAgentPatchCoversDocument` 全量对账（`cloud_agent_canvas_events.go:20-97,267-292`） | **退役**：写入本身就是字段行 upsert，改了哪几行是写操作的输入，不需要对整份文档 before/after 再挖一遍；`Receipt.Changes`（`service.go:600-605`）是原生产物，不是 diff 出来的派生物 | 字段行写入天然携带变更集；C'① 已裁决信任内核 diff |
| **投递层** | SSE `canvas_updated` 带 `canvasPatch`，仅 Agent 写 | **保留，换内容**：载体从「文档差分 patch」换成「字段变更集」（`ChangeSet`，`contracts.go:175-181`），三面通用；`surface`/`origin`/`seq`/`mutationId` envelope 字段语义继续有效（D1 一套 route） | 后端写后前端仍需知道变了什么；内核回执已是三面共用 |
| **合并层** | 前端 `agent-canvas-patch.ts:147-175` 递归三方合并（值比较 + keyed 数组 + 顺序），带 `needsRefresh` 兜底 | **退役**：前端不再持有**画布业务真相副本**，无「本地业务值 vs before/after」可合并；前端刷新走「按需读 assemble 投影」，`complete=false`/`slimmed` 的回退判定随合并层一并消失。注意前端仍持有高频交互态（见 §1.1），那不是业务副本、不参与合并 | 用户裁决：前端只是操作面；仅业务数据 CRUD 与内核交互 |

一句话：**「patch」这个名字该退休，因为不再有 patch 这条流水线；活的实体是 `Receipt.Changes` 字段变更集 + 一套通用投递 + 前端按需读投影。**

---

## 1. 前端形态修正：从「实时编辑面 / 工作副本」到「操作面」

用户裁决原文要点：前端**不一定持有副本**；在有内核的前提下，前端可能只是**带读写操作请求聚合的一个操作面**。

| 维度 | 旧形态（R1–R4 前的产品裁决） | 新形态（本次定稿） |
| --- | --- | --- |
| 前端持有什么 | store 里的整份画布工作副本（`use-canvas-project-lifecycle.ts`、`user-data-sync.ts` 的 rebase） | **不持有业务真相副本，但持有高频交互态**（草稿文本、选中/聚焦、拖拽中间位置、面板展开态、未提交表单——见 §1.1）；业务数据只以读写请求与内核交互，渲染按需读后端投影 |
| 写路径 | 本地改副本 → 生成 operations → 写后全量 GET 对齐（`user-data-sync.ts:1781`） | 交互 → 读写请求（聚合/批量/幂等）→ 内核；内核幂等 + CAS + 批量负责正确性，前端不需要 rebase 状态机 |
| 读路径 | 整份 GET + 本地 store + 三方合并 | **按需读 assemble 投影**（R3 已定：GET / 历史 / 分享 / 备份读投影）；读的频率、范围由前端按视图需要决定 |
| 冲突处理 | 三方合并 + `needsRefresh` 回退 | 内核三重 CAS（epoch + revision + entity version，`service.go:530,587`）拒绝过期请求；前端重放，不合并 |
| 后端角色 | 存真相 + 收 operations | 唯一真相源 + 唯一读写内核；前端只是它的操作面 |

**关键澄清**：这是**目标形态**，不是现状。当前代码里前端确实持有 store 与 rebase；切换按 cutover-plan 刀 4 进行，与三面 adapter 统一同批。R3「前端 GET 读 assemble 投影」在新形态下反而更自然——投影本来就是给操作面渲染用的读视图，不再是「副本同步的输入」。

**对 12-02 / 12-03 旧裁决的关系**：「前端是产品交互主体」不变；「前端持有工作副本做本地编辑再对齐」被本次修正覆盖。`local-first-agent-product-plan.md` 是并发 session 的 M 状态文件，本文不碰它；其头部更正块里「前端只是实时编辑面」的措辞待那会话收口后补一句「进一步修正为操作面、不持副本，仅交互态留前端」。

### 1.1 前端持有的两类信息：交互态 vs 业务数据（用户补充定稿）

用户进一步澄清：**前端本身也需要持有一些高频编辑内容，只有涉及画布真正业务数据 CRUD 时才与后端内核交互**。所以「不持副本」精确为「不持业务真相副本」——交互态仍留在前端，这不是矛盾，而是必要的分层：

| 类别 | 内容 | 是否落后端 | 丢失后果 | 与内核的关系 |
| --- | --- | --- | --- | --- |
| **交互态（transient UI state）** | 正在输入的草稿文本、选中/聚焦节点、拖拽中的临时位置与缩放、面板展开态、未提交表单、本地 undo 栈的未提交段、光标/视口 | **不落画布真相**；最多 localStorage 会话恢复 | 只丢交互体验，画布业务数据无损 | **零交互**——高频、每帧级别，不能也不该每帧打内核；前端自行管理 |
| **业务数据（canvas truth CRUD）** | 节点/连线的字段值、删除/新建、顺序调整——即字段行 `canvas_fields` 的那些行 | **落字段行**（唯一真相） | 丢失即画布内容改变 | **聚合后走内核**：交互态在某个提交点（blur / debounce 窗口 / 显式保存）被翻译成 `Command` 写请求，内核幂等 + CAS + 批量负责正确性 |

**关键判据一句话**：*这个信息丢了，画布业务内容会不会变？* 不会（草稿、选中、视口）→ 前端交互态；会（字段值、连线、增删）→ 内核业务数据。

**这为什么不推翻合并层退役**：合并层服务的是「两份业务真相副本的列级/字段级对账」（本地 store 的字段值 vs 后端 before/after）。交互态从来不是业务真相副本，它不需要与后端做字段对账——它在提交点被翻译成写请求，写过就丢弃（或仅作会话恢复缓存）。因此「交互态留前端」与「合并层退役」是两个正交结论：前者是 UI 响应性所需，后者是业务真相唯一性所需。

**对 C1「前端请求聚合」的强化**：交互态→业务数据的提交点正是操作面的「聚合窗口」——前端把高频交互在提交点收敛成一批 `Command`，对应内核的批量 + 幂等 + CAS（C1 低频大批次，`:533-540,530,587`）。这与用户「带读写操作请求聚合的操作面」是同一件事的两面：聚合 = 交互态到业务请求的转译，操作面 = 这个转译的发生地。

**边界提醒**：交互态若被误当业务数据直接写内核，会把每帧拖拽变成写请求（撞内核 `s.mu.Lock()` 进程锁）；业务数据若被误当交互态只留前端，会在刷新时丢失。这条分界是操作面实现的核心契约，建议在前端代码里显式区分命名（如 `draft*` / `pending*` vs `committed*`），并在切到内核写请求处设单一转译函数。

---

## 2. patch 三层去留的细节与连带消解

### 2.1 生成层为什么连「投影模块」都不需要建

此前几份文档写「patch 投影模块搬入 `commands` 包」（`canvas-structured-source-cutover-plan.md` 刀 3、`canvas-crud-kernel-final-decisions.md` §3.2/§4）。按本次判定这条要撤销：

- 字段行写入的输入就是 `node:<id>#metadata.content` 这类叶路径 + 值（`operations.go:59-90,120-169` 的 `patch_node{Patch,Before}` 已是字段级，`capability.PatchField.Path` 是同一套路径语义）。**改了哪些字段行在写时已知**，不需要事后从文档 diff 反推。
- `ChangeSet`（`contracts.go:175-181`）本就是字段级：`Fields map[string]FieldChange` + `Entities` + `NodeOrder/ConnectionOrder` + `RecreatedEntities`。内核在 `Plan`/`Diff`（`planner.go:263-310`）时已经产出，随 `Receipt` 带出。
- 因此**不新增投影模块**：`Receipt.Changes` 就是变更集本身，投递层直接序列化它；反倒是 app 层的 diff/shrink/covers 生成层要**删除**（约 200+ 行，连同 128KB 事件上限的历史包袱一起消失）。
- C'①「Inverse 纳入 Receipt」（`contracts.go:182-193` 已有结构）继续成立，但它的用途从「支撑前端三方合并」变成「history/undo + 审计回看」——前端不合并了，before 值不再喂给合并算法。

### 2.2 投递层保留什么、去掉什么

保留：
- 三面写统一产出变更集（D1 一套 route）——这是「通知变了什么」的载体；
- envelope 的 `surface`/`origin`/`seq`/`mutationId` 语义（基线方案 §3.6，D1 下继续有效）；
- post-commit notifier 经 `canvasChangeNotifier`（repository 外层 `transact` 提交钩子）唯一通道投递，停用未在生产接线的 `AfterCommit`。

去掉：
- `canvasPatch` 的 before/after 成对值与 `previousNodeOrder/previousConnectionOrder`——前端不合并，这些值没有消费者；
- `complete`/`slimmed`/`requiresRefresh` 这套完整性判定——它服务的是「合并失败要不要回退全量」，合并层退役后无意义；
- 按 frontend 门面可见面裁剪 patch 的逻辑——前端不持副本，裁剪没有对象；可见面声明（`agent ⊆ program`）继续用于**写请求的准入**与 `ls -l` 读面收窄，不再用于 patch 裁剪。

### 2.3 合并层退役后「写后全量 GET」的定性改变

旧形态下「写后全量 GET」是同步 defect：前端有副本，写完后必须回读对齐。新形态下前端本就没有副本要对齐，**读就是它的工作方式**——问题从「如何避免回读」变成「读什么、读多频、读哪块投影」：

- 写请求命中幂等回执（`service.go:533-540`）→ 前端拿回执里的 `Receipt.Changes` 即可知道渲染需要刷新哪些视图，按需读投影；
- 不再有 `needsRefresh` → 全量 GET 的兜底链；
- `complete=false` 判定（sync-view §4）整节作废。

---

## 3. 对既有裁决的影响矩阵

| 裁决 | 影响 | 说明 |
| --- | --- | --- |
| R1–R4 字段行真相源 | 不变，且更彻底 | 生成层退役是字段行的直接后果 |
| A1 复用内核 / D1 一套 route | 不变 | D1 的 route 内容从「patch」正名为「变更集投递」；route 仍只有一套 |
| B1 读账本 agent adapter 前置门 | 不变 | 与前端形态正交；前端不持副本不削弱 fail-closed |
| C1 低频大批次 / 前端请求聚合 | **强化** | 「前端聚合读写请求」正是 C1 的产品侧表述，两者一致 |
| C'① 信任内核 diff + Inverse 入 Receipt | 部分重定向 | Inverse 继续入 Receipt，用途从喂合并改为 history/undo/审计 |
| task 独立 | 不变 | 无关 |
| `agent ⊆ program` | 归属微调 | 仍为门面投影层不变量，用途从「patch 裁剪边界」收敛为「写准入 + 读面收窄」 |

---

## 4. 下游文档修正清单（本轮执行）

| 文档 | 需改口径 |
| --- | --- |
| `canvas-structured-source-cutover-plan.md` | 刀 2：补 `Receipt.Changes` 原生变更集、不建投影模块；刀 3：删「patch 投影模块搬入」，改「退役 Agent diff/shrink/covers」；刀 4：前端操作面、无合并层、无写后全量 GET 兜底，闸门改「变更集投递 + 按需读投影」 |
| `canvas-crud-kernel-final-decisions.md` | §3.2 包结构图删「patch 投影（新增模块）」，§4 瘦身行改为「diff/shrink 退役，128KB 上限消失」，Inverse 用途重定向 |
| `canvas-unified-crud-facade-plan.md` | C4「patch 公共化」→「变更集投递公共化」，删「前端增量 apply」；C5 写后回读收敛改为按需读投影；§3 `Receipt.Changes` 表述去掉「投影成 canvasPatch」 |
| `canvas-sync-three-surface-facade-view.md` | §0/§2 核心观点重写：投递层 = 变更集，合并层退役；§2.2 前端消费者表作废，改为操作面按需读投影；§2.3 可见面用途收敛；§4 写后回读收敛整节作废；§6 落点表 #5/#6/#7 更新 |
| `canvas-json-source-three-surface-facade-plan.md` | §1 前端定位行改为「操作面、不持副本」；§2 收敛点表述去掉「patch 从 Receipt.Changes 派生」的投影措辞，改为「变更集原生」；§4 ASCII 图与 C1/C4 闸门对齐 |
| `canvas-sync-freshness-event-bus-design.md` | 已退役调研档案，不改动（其 envelope 字段语义标注为继续有效即可） |

---

## 5. 边界声明

- 本文只改设计文档，未改生产代码、测试、配置。
- 未碰并发 session 的 `local-first-agent-product-plan.md`（M 状态）与 `cloud_agent_canvas_command*.go`。
- 未提交、未 push。
