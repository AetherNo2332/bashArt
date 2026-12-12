# 画布 CRUD 内核定稿：task 独立、内核包化与 C'① 信任模型

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`backend/internal/app/*adapter.go` 行与「agent 侧读账本/审批在 `internal/app` adapter」的落点；现为 `backend/internal/agent/**`。
> 已过时：文中 `internal/canvas/tasks` 路径；该路径不存在，任务绑定用 `canvas/commands` + `canvas/application` + `task/canvasbinding`。
> 已过时：`UpsertCanvasProject` 符号不存在；写入口是 `Repository.UpsertCanvasDocument` / `Repository.DeleteCanvasProject`，投影 `projectCanvasWrite`。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 日期：2026-12-03。状态：**架构裁决定稿 + 只读侦察证据，未改生产代码、未提交、未 push**。**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**；本文 C 阶段编号仅作阶段号引用，施工按刀 1→4。
> 前置：`canvas-unified-crud-facade-plan.md`（A1/B1/C1/D1）、`canvas-crud-kernel-audit.md`（三子 agent 审计）。本文记录用户本轮新裁决与两项侦察结论，是把 A' 补裁决收敛后的定稿。
> 侦察方法：两个只读子 agent（commands 来源 / 两链开销），主 agent 复核依赖方向与上游 diff。

---

## 0. 用户本轮裁决（原文要点）

1. **task 系统独立于画布 CRUD 存在**；画布 CRUD 内核本身与 agent run 等无关、不能耦合，画布只管画布自己的事，agent 相关最多放在 adapter。
2. **C' 选①：信任内核 diff，Inverse 纳入 Receipt。**
3. 提出两套旁路（命令内核 vs 整份写回）的架构优劣与服务器开销问题，并问 `commands` 是否为 4AI 为 agent command 系统加入。（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）
4. 若 commands 内核架构更先进但缺实现，考虑从当前生产内核搬代码过去完善；内核应算作一个包，内部还要加别的模块。

---

## 1. 侦察结论一：commands 包是本地自研，不是 4AI 为 agent command 加入的【事实，带证据】

**判定：`commands` 包源头是本地 Codex 线 `e62290e18`（2026-10-12），2026-10-18 经 merge `9024339be` 反哺进 4AI 主线；当前本地 HEAD 与 `fork4ai/main` 的该包 72 文件逐字节相同（diff 为空）。本地相对上游在命令系统上的真实增量是 `backend/internal/canvascommand/` 全套 facade/gate/plan 编排层（`85a6425b0c`，2026-12-01），上游完全没有 facade。**

| 判据 | 证据 |
| --- | --- |
| 4AI 初始 commit（`aea35896e`，2026-07-22）无此包 | `git ls-tree -d aea35896e backend/internal/canvas/commands/` → 空 |
| commands 最早出现在本地线 root commit | `e62290e18`（Codex，2026-10-12）一次引入 33 文件 / 9233 行，含 `contracts.go`/`service.go`/`host_mutation.go`/`planner.go` |
| 两线无共同祖先 | `git merge-base aea35896e e62290e18` → 空 |
| 合流 merge 来自本地侧 parent | `9024339be` 的 parent2 `89fe79a0`（含 e62290e18、不含 aea35896e）带入该包 |
| 本地与上游零差异 | `git diff --stat HEAD fork4ai/main -- backend/internal/canvas/commands/` → 空；双方均 72 文件 |
| facade 是本地二开 | 上游 `git ls-tree fork4ai/main | grep facade/canvascommand` → 空；本地 `85a6425b0c`（2026-12-01）引入 |
| 上游 agent 写链也是整份写回 | `fork4ai/main:cloud_agent_canvas_command_write.go:213` `applyCloudAgentCanvasCommand` + `canvas_bridge.go:351`；task/previs 写回才走 `ExecuteHost` |

**这条结论直接回答用户的问题**：`commands` 不是"4AI 为 agent command 加的、需要小心守的上游结构"——它是本地自研、已反哺上游、双方一致的共用内核。因此"从生产内核搬代码过去完善这套内核"**不存在"改坏上游 agent 专属结构"的风险**，本质是本地代码的内部整合。

### 1.1 追问：`Execute` 生产零调用是不是上游仓库某分支引入又删除导致【事实，全证伪】

> 用户追问（2026-12-03 晚）：`commands.Service.Execute` 生产零调用、仅 13 个测试调用，是不是 open-ai-canvas 上游仓库某分支引入又删除、导致生产端没接上。用户最终明确对象为 **GitHub 官方 `ddcat-ai/open-ai-canvas`**（不是 gitee fork，也不是 4AI 仓）。**判定：否。因果不成立，四路证据如下。**

| 线 | tip（本次核实） | commands 包状态 | 与 e62290e18（源头）关系 |
| --- | --- | --- | --- |
| GitHub 官方 `ddcat-ai/open-ai-canvas` `main` | `e88774e80`（ls-remote 现行 tip；本地陈旧 `ghup/main`=`a8fca0fa` 11-26 同结论） | GitHub API `commits?path=backend/internal/canvas/commands/` 与 `.../service.go` **均返回 `[]`（全历史零提交，含删除）**；官方仓仅 4 分支（main + 3 dependabot），无一带入该包 | `e62290e18` 不是 `ghup/main` 祖先、`merge-base` 为空 → **无共同祖先，官方仓从未有过该包** |
| gitee fork `origin/main`（`yyvan1/open-ai-canvas`） | `536771c69`（2026-11-25） | **0 文件、0 提交历史、0 增删事件**；`git grep 'canvas/commands'` 零命中；写链只有 `ApplyUserCanvasOperations → UpsertCanvasProject` 整份写回 | `merge-base` 为空、`is-ancestor` 为否 → 同样无共同祖先 |
| 4AI GitHub `origin/main`（`open-ai-canvas4AI`） | `edb8112da`（2026-12-03） | **72 文件常在**；增删事件全是文件级增改，无整包删除；`ExecuteHost` 生产在用（tasks/previs/storyboard） | e62290e18 经 `9024339be` 反哺进此线，至今保留 |
| 本地 Codex 线 `e62290e18`（2026-10-12） | — | 初始提交即含 `Execute`（`service.go:396`）与整包 33 文件/9233 行 | 源头；**从诞生起 `Execute` 就只有测试调用** |

**`Execute` 零调用的真实因果**：不是"上游删除遗留"，而是**入口分流 + 生产从未给 `Execute` 接消费者**。`Execute`（`service.go:396`）是给 browser/agent 通用命令设计的入口，`ExecuteHost`（`host_mutation.go:16`）是给 task/program 后台任务设计的入口；生产的 task 走 `ExecuteHost`（`tasks/service.go:71`、`materializer.go:76`、`previs.go:21`、`cloud_agent_storyboard_generation.go:241`），browser 走 `ApplyUserCanvasOperations`，agent 走整份写回 `SaveAgentCanvasWrite`（`canvas_bridge.go:351`）。`Execute` 的目标消费者（browser/agent 通用命令）始终未被迁入，故只有 13 个测试在调——**这正是 A1「复用 `Execute` 作统一内核」要补的接线，与 origin/main 无关**。

可回溯：`git log -1 origin/main` / `git ls-tree -r origin/main -- backend/internal/canvas/commands/` / `git log --diff-filter=AD origin/main -- backend/internal/canvas/commands/` / `git merge-base origin/main e62290e18` / 4AI 仓 `git ls-tree -r origin/main -- backend/internal/canvas/commands/` / `git log --all -S '.Execute(' -- 'backend/internal/app/*.go'`。

---

## 2. 侦察结论二：两链开销对比——内核不省落库写放大，省的是读与 CPU【事实 + 推算】

### 2.1 关键反驳成立：链 A 不省 payload 落库

`commands.Service.Execute` 的 `s.persist` 同样把**整份文档**重新序列化落库（`service.go:636 canonical(plan.Document)` → `canvas_commands.go:205-206 UPDATE payload_json`），同样写 history / events / entity versions / epoch / receipt（`service.go:654,669,687,692,693,696,701,717`）。两链都落在调研文档的 10²–10³× 写放大区间（`canvas-sync-freshness-event-bus-design.md:74,88`）。（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）

### 2.2 内核相对整份写回的真实收益（仅三项）

| 收益 | 证据 | 当前是否生效 |
| --- | --- | --- |
| 少 2 次 payload 行读（2 次 vs 4 次），尤其**无落库后重读** | A `service.go:76,81` + `canvas_commands.go:188`；B 多 `cloud_agent_canvas_command_write.go:99`、`canvas_bridge.go:312`、`cloud_agent_canvas_events.go:104-111` | ✅ 生效 |
| 少 ≥3 次 O(S) 全文档比较/反序列化，diff 一次算出并复用 | A `planner.go:158-159` + `service.go:659-717`；B `canvas_bridge.go:328`、`canvas_command_projection.go:89-143`、`cloud_agent_canvas_events.go:116-118,267-292`。推算 A≈O(2S)、B≈O(7–9S)，CPU 差 3–4 倍 | ✅ 生效 |
| 回执带 `Changes`，理论上替代前端全量 GET | `service.go:675` | ❌ **规划态**：`AfterCommit` 生产未注入，前端仍 `user-data-sync.ts:1781` 全量 GET |

**结论**：想降服务器开销，正解是"**迁到内核 + 补齐 patch 投递**"这一完整形态；只迁写路径只拿到 CPU/DB 读一半收益，网络回传不变。两链各管各的（选项③）与降开销诉求直接冲突；给内核补链 B 的 patch 但两链并存（选项②）会制造"第二个修改点"。

### 2.3 三选项裁决

| 选项 | 收益 | 代价/风险 | 裁决 |
| --- | --- | --- | --- |
| ① 把整份写回迁到命令内核（带 patch 能力完整迁移） | 省 DB 读 + CPU；幂等/CAS/diff 内核化；单一正确性口径 | 需把 shell 命令语义翻成 `commands.Operation`；patch 算法与投递需从 B 搬到内核侧 | **采纳**（= 用户"搬代码过去完善内核"的具体化） |
| ② 给内核加 patch 能力、两链并存 | 迁移风险低 | 两链仍并存，开销问题未解；两套 before/after 口径易漂移 | 否决 |
| ③ 两链各管各的 | 零改动 | 开销与正确性边界持续分裂 | 否决 |

---

## 3. 裁决 A' 收敛：task 独立 + 内核包化

### 3.1 依赖方向事实（决定可行性）

- **单向依赖成立**：`tasks` 包 10 个文件 import `canvas/commands`（`tasks/service.go:20` 持有 `*commands.Service`；`tasks/contracts.go:31,39,42` 直接复用 `commands.Command`/`Receipt`），而 `commands/*.go` **不 import** `tasks` / `internal/app` / agent（`grep` 零命中）。
- `ExecuteHost`（`commands/host_mutation.go:16-146`）是 task 写入用内核的桥：`tasks/service.go:71`（task_submit）、`tasks/materializer.go:76`（task_result）、`tasks/previs.go:21`、`tasks/uncertainty.go:21`、`app/cloud_agent_storyboard_generation.go:238`。
- `ExecuteHost` 与 `Execute` 共用 `s.persist` / `CommandReceipt` / `SaveAgentCanvasWrite`，差异是门禁：`task_result` 故意跳过 `checkVersions`（`host_mutation.go:102-106`，迟到结果不能丢）。

### 3.2 A' 定稿：命令包内部分层（内核包化）

用户裁决"task 独立于画布 CRUD、内核与 agent run 无关、agent 只在 adapter"，与 A1 不冲突——**A1 复用的是内核机制（幂等/CAS/persist/回执），不是把 task/agent 语义塞进内核**。定稿形态：

```
backend/internal/canvas/commands/   ← 唯一画布 CRUD 内核包（与 agent run / task 无关）
  ├─ contracts / service / planner / history       ← 画布自己的事：文档、CAS、幂等、diff、事件
  └─ 变更集 = Receipt.Changes 原生，无独立投影模块   ← 写入天然产出，投递层直接序列化；Inverse 仅为 history/undo/审计回看
                    ↑ 单向 import
backend/internal/canvas/tasks/      ← task 系统（独立于 CRUD）：持有 commands.Service 作写端口
backend/internal/canvascommand/     ← agent 命令编排门面（本地二开）：facade/gate/plan/execute
backend/internal/app/*adapter.go    ← agent 专属语义：读账本 B1 / 审批 / run 归属（不进内核）
```

**边界规则**：
1. `commands` 包不得出现 `agent run` / `task` / `approval` / `lease 归属` 等业务语义；它只认 `Command{operations}`、`Document`、CAS、Receipt。
2. task 系统**保留在 `canvas/tasks`**，通过显式写端口调用内核（现状 `tasks.Service` 持有 `*commands.Service` 已是此形态），不再让 `ExecuteHost` 成为"内核里的 task 特例"——把 `task_submit`/`task_result` 的 domain 参数与 mutator 回调留在 tasks 侧，内核只暴露通用 `ExecuteMutator`（后续 C 阶段细化；**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**）。
3. agent 侧读账本 / 审批 / preview / runID 归属全部在 `internal/app` adapter 与 `canvascommand` 门面，符合 B1。
4. 退役 Agent patch 生成层（diff/shrink/covers，`cloud_agent_canvas_events.go:20-97,267-292`），不新建模块；app 层只保留字段变更集投递（选项①的完整形态）。

---

## 4. C'① 定稿：信任内核 diff，Inverse 纳入 Receipt

用户裁决①落地为内核协议变更（`canvas-crud-kernel-audit.md` §2.3 的 P0 缺口收口）：

| 项 | 定稿 |
| --- | --- |
| before 值来源 | `Receipt` 新增 `Inverse ChangeSet`（复用 `PlanResult.Inverse`，`contracts.go:182-193` 已存在），不再从 adapter 自留 before 快照或查 `CanvasActorHistory.InverseJSON`；**用途=history/undo/审计回看，不再喂前端三方合并** |
| 顺序对 | `Inverse.NodeOrder` / `Inverse.ConnectionOrder` 随回执带出，供 history/undo/审计回看；`previousNodeOrder/previousConnectionOrder` 等合并回退字段作废 |
| 完整性判定 | 信任内核 `Diff` 的 before→after 覆盖用于 history/undo/审计；`cloudAgentPatchCoversDocument` 的豁免口径（`title/updatedAt/viewport/rowMetadata`，`cloud_agent_canvas_events.go:279,283`）作为侦察事实留档，但该函数随生成层退役，`complete=false` / `slimmed` / `requiresRefresh` 等合并回退判定整节作废，不再做独立于文档的二次全量对账 |
| 瘦身 | `cloudAgentShrinkChange`（`:53-97`）随生成层一起退役，不新建模块，128KB 事件上限压力消失 |
| 信任转移的代价 | 接受"patch 未遗漏编辑"从"服务端重新对账快照"转为"内核 diff 算对"——由内核 diff 单测 + 契约测试兜底（`TestDiffRoundTrip` 类），不再有 app 层第二套对账 |

---

## 5. 对已定 A1/B1/C1/D1 的影响

| 裁决 | 本轮变化 |
| --- | --- |
| A1 复用内核 | **不变**，但"唯一 Mutate"的确切含义按 §3 收敛为"命令包内核 + 三面 adapter"，task 独立、agent 语义不进内核 |
| B1 读账本 agent adapter 独立模块 | **强化**：§3.2 边界规则 3 明确它不得进入 commands 包 |
| C1 低频大批次 | 不变 |
| D1 基线方案退役 | 不变；两链开销结论（§2）由基线方案量化档案支撑，落地归本文 |

---

## 6. 与并发 session 的协作边界

- `cloud_agent_canvas_command*.go`（并发 session 正在改）本轮只读；其 facade 写端口 `ledger=nil`（`:238,248`）是 B1 落库窗口缺口（`canvas-crud-kernel-audit.md` §3），但修复属 C2，不在本轮动手。
- 本轮未改任何生产代码、配置、测试；只新增本设计文档。
- 未提交、未 push；遵守默认禁令。

## 7. 可回溯命令

```bash
cd "F:/Trae projects/open-ai-canvas"
git log --reverse --format="%h %ad %s" --date=short -- backend/internal/canvas/commands/
git ls-tree -d aea35896e backend/internal/canvas/commands/
git show --stat --oneline 9024339be | head -12
git diff --stat HEAD fork4ai/main -- backend/internal/canvas/commands/
git log --oneline -- backend/internal/canvascommand/facade/facade.go | tail -3
grep -rn "canvas/commands" backend/internal/canvas/tasks/*.go | grep -v _test.go
grep -rn "canvas/tasks\|internal/app\|cloud_agent" backend/internal/canvas/commands/*.go | grep -v _test.go
grep -n "ExecuteHost" backend/internal/canvas/tasks/*.go | grep -v _test.go
```
