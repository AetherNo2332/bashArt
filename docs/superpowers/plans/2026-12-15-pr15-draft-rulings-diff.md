# PR15（draft）读取与本地文档口径差异 · 2026-12-15

> 读取对象：`AetherNo2332/bashArt` PR #15（**OPEN / draft**，作者 `yyvan`），分支
> `codex/canvas2-greenfield-demo-draft`，head `186e139fbb3b457085aef3e1fef06a96c61ad828`，base `main`。
> PR 自述：`greenfield canvas demo (unwired)` — "for discussion/review only, NOT wired up yet,
> not intended to merge into main"；`gh pr checks 15` = no checks，reviews=0，comments=0。
> 我已 fetch 到本地 `origin/pr15`（未 merge、未改工作树）。`origin/docs/rewrite-consolidation`（PR13）也 fetch 了。

## 0. 一句话

PR15 不只是 canvas demo——它带来 **一批新的用户口径/最新裁定**，主要落在
**① 守卫按 capability/modules 分层（数字预算对 modules 降级为 observe）② canvas2 节点模型/声明生成链
③ canvas 归外协、前端分工 ④ 新增 `AGENTS.md` 的"按性质判，不按数字判"总则**。
这些和**我们本地文档（基于旧版 greenfield/01 的"全部零豁免 + 硬 G1 预算"）**有实质口径差异；
**对正在做的 W1–W3（全部是 capability）无影响，继续用 capability 严格档**。

## 1. PR15 的"最新裁定"（我们本地文档里没有 / 被覆盖的）

### 1.1 守卫分层：capability 严格，modules 只保留纯性质检查（影响最大）

来源：PR15 新增 `AGENTS.md` §2.1 + 改写 `backend/ARCHITECTURE.md` §7 + G1/G3/G4/G5 的代码改动。

- 新总则：**「按性质判，不按数字判」**——方法数/符号数/interface 数/行数/字段数不是结构判据，只是信号。
- `capability/*`：**保持全部严格约束**（导出预算、`New(Deps)`、门面零兄弟 import、api/deps 端口仅组合根引用、禁裸事务令牌等）。
- `modules/*`（业务域）：只保留**纯性质**检查（ORM 不外泄、门面无状态、目录黑名单、声明单一真源、禁 init/后置注入、IO 隔离、测试无 t.Skip）；以下**能力包专属形式约束放行**：
  - 数字预算降为 `arch: observe`（G1 导出数、G4 函数袋）；`api/` 允许导出纯函数；
  - `api/deps.go` 端口可由本域子包引用；子包门面允许兄弟依赖；
  - 域内声明表/自定义错误哨兵可放包级；经注入 Store 端口的 `Commit(ctx, tx)` 不算裸事务令牌；
  - G5"每个不变量子包必须有测试"也只对 capability 强制。
- **与本地差异**：`docs/greenfield/00` 和 `docs/greenfield/01`（本地旧版）说全仓"零豁免/硬 G1 预算"；我们 W0–W1 的几份计划一直按此。新口径下 **capability 仍完全按旧的硬预算**（W1–W3 不受影响）；但 **`modules/workbench` / `modules/canvas` 不能再套 capability 的数字预算**，D 的 S2 是在旧守卫下写的，合入后需按新分层复核，不要直接说 `modules/workbench` 违 G1。
- 另：PR15 的 `backend/ARCHITECTURE.md` 细节和我们的 W0 版有差异（我们改过 G2 cmd→migrations、`ApplyDialect`）；**不能整文件覆盖**。

### 1.2 canvas2 节点模型的 2026-12-15 最新裁决

来源：PR15 对 `docs/design/gen2/canvas2/02-node-model.md`、`01-module-map.md` 的修改 + 新增 `docs/design/gen2/declaration-ledger.md` + `docs/build/canvas-node-types-batch-2026-12-15.md` 等。

- **`markdown` 不做独立节点类型**（撤销当日早先加入的那一行）；`text.content` 可以是 Markdown 源码，编辑框自己做预览。
- **`frame` / `submap` 自身不带 `scopeId`**（旧表说可自持/必须持，已 2026-12-15 修正）；归属只放在子节点上。
- `Field` 新增 **`Control`**（text/longtext/number/select/switch/none）与 `Kind` 并列（`Kind` 增 `json` 仅运行域容器字段）；控件/标签/可编辑性全由声明派生。
- **跨端声明单一真源**：`modules/canvas/node` 的 declarations → 生成 `web/src/features/canvas/model/generated/node-declarations.json`；`declaration-ledger.md` 是跨端清单台账（改声明不重生成 → CI 红；前端出现 `path:` 字面量/第二份 key 列表 → 红）。
- **本轮不做 `convert`**；`html` / `svg` / `panorama` / previs / 行表 / batchtable 也明确不做；面板单击唤出、宽度 `clamp(节点宽×缩放×1.5, 680, 920)`（取代旧 320–640）等。
- **与本地差异**：本地 `docs/greenfield/00` 的 Slice 3 行仍写「按 text → draw → video → audio → **convert** → submap → frame 点亮节点类型」；这是旧口径，与 PR15 最新"convert 本轮不做"冲突。本地文档没有 `declaration-ledger.md`、`Control`、生成链这些内容（本地 docs 甚至没有 canvas2 设计稿正文，只在 `.ref-snapshot/pr13-docs` 里有旧版）。

### 1.3 canvas 的归属与排期

PR15 / 新的 `AGENTS.md` / `docs/build/canvas-construction-plan...` 写：
**后端基座与 `modules/canvas` 自 2026-12-14 起由外部协作者独立编写**；当前前端只做 canvas 内核，后端到了经 `services/api/canvas.ts` 适配；**W0-A / W1-C / W1-D / W2-E 等后端波次暂停**。
PR15 自带 `backend/modules/canvas/**`（21 文件）+ `web/**`（150+ 文件）demo，但 PR 自述是 **unwired demo，不应 merge**。
**与本地差异**：本地 `docs/greenfield/00` 把 Slice 3 写成我们自己的下一个后端分片（eventbus + project + canvas 由 new build 负责）；也没有"外协正在写 canvas"的排期。**这是最新口径，若采纳，本地 Slice 3–5 的排期/责任边界要改**；但 W1–W3 是 Slice 1 回补不受影响。

### 1.4 新增 `AGENTS.md` 总则（本地没有此文件）

PR15 新增根 `AGENTS.md`：R1–R6 域包级、S1–S6 子包级、三种边、守卫"第一天就有，零 baseline"、§2.1「按性质判，不按数字判」、声明单一真源/三件套、§10 施工纪律（禁止 `go test ./...` 全量等）、§11 文档索引。  
我们本地的 `docs/greenfield/00/01` 只是旧版精简规则，**没有这份 AGENTS.md**；其中「按性质判，不按数字判」与 §2.1 的判据表是新的。**需要决定是否把它作为根约定引入**（PR15 是 draft，不能直接 local 覆盖）。

### 1.5 前端标准

PR15 的 `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` 与 12-14 版基本同一份；唯一实务新增：§6.7 阻力清单增加一行 **声明生成物**（`go test ./node` 逐字节 + `guard.mjs declaration-mirror`）。
它 **没有恢复"移植优先"**——PR15 基线 main 的前端标准仍是"全新从零、legacy 只读"；与我们本地已回退的结论一致。注意 PR15 的 `docs/build/**` 里另有一堆 **bashcanvas 的前端重建计划/规范**（例如 `canvas-construction-plan`、`canvas-node-chrome-parity`），其中一些口径（比如面板尺寸、单双击）比 PR13 原件新——仅当进入 canvas/Slice 3 前端时才用。

### 1.6 文档路径与索引的机械差异

- PR15 把 canvas 施工文档放 **`docs/build/`**，而 PR13 把同批文档放 **`docs/design/build/`**（`docs/build/canvas-construction-plan...` vs `docs/design/build/canvas-construction-plan...`，git 识别为 R093/R100 rename）。**若合并 PR15 与 PR13，会同时出现两套路径**（同名/同图不同路径）；需要选一个。 
- PR15 的 `docs/README.md` 是一份 27 行的 `bashcanvas-tmp` 旧 docs 索引，**覆盖了 PR13 的 68 行 `docs` 总索引**（含 greenfield/distilled 等）。`git merge-tree origin/docs/rewrite-consolidation origin/pr15` 直接报 **唯一文本冲突 `docs/README.md`**；必须以 PR13 的 hub 为底，把 PR15 新增文档挂进去。
- PR15 的 `docs/design/gen2/...` 有大量 2026-12-15 更新（主要是去 BOM/路径校正 + 上节的 canvas 决策）；PR13 的 `docs/greenfield/04-slice2-w1bc-spec.md`、`05-gen2-impact...`、`docs/distilled/*` 在 PR15 基线上不存在（diff 看起来是 D），合并时不能 S2 把 PR13 的这几份丢了。
- 我们本地 `docs` 是一个**精简快照**：`docs/greenfield` 只有 00–03 + 我们改的 00 等，缺 PR13 的 `04-slice2-w1bc-spec.md`、`05-gen2...`；`docs/design` 只有旧 wave 文档，缺 gen2/canvas2/distilled。**不能拿本地 docs 整树覆盖 PR13 分支**——推送时只应追加/同步我们自有的新文档，PR13 原有文件以其当前 main-of-PR13 为准。
- 我们本地 `docs/greenfield/00` 有两个 PR13 没有的本地裁决注记：**前端改判已回退**、**后端可移植包裁决 B**（只在本地，PR13 远端还没这两段；推 PR13 时应保留）。
- 我们本地新增、PR13 没有的：`docs/legacy-s1-2/`（449 文件）、`docs/superpowers/plans/`（含本轮所有计划/评审/审计记录）以及根目录 4 份 S1–S2 审计报告；这些才是 "push 我们的文档" 的主体。

## 2. 我们本地文档中已被 PR15 更新/应作废的表述

| 本地说法 | PR15 最新口径 | 动作 |
|---|---|---|
| `docs/greenfield/00`：全仓零豁免、硬 G1 数字预算适用于所有域 | capability 严格；modules 数字预算只 observe，形式约束放行 | **只对 modules/未来 S2 改**；W1–W3 capability 继续旧硬门禁，不改计划 |
| `docs/greenfield/00` Slice 3 "text→draw→video→audio→convert→submap→frame" | `convert` 本轮不做；`markdown` 不是节点类型；frame/submap 无 scopeId | 本地占位作废，改用 PR15 的 canvas2 02 |
| 本地无声明台账/`Field.Control`/生成链 | `declaration-ledger.md` + node-declarations.json + guard | 进入 canvas/Slice 3 之前必须读并遵守 |
| 本地 Slice 3–5 排期把 canvas 作为我们下一批后端 | 自 2026-12-14 canvas 后端由外协独立写；W0-A/W1-C/W1-D/W2-E 暂停 | 排期/责任边界改；W1–W3 不受影响 |
| 本地无 AGENTS.md | PR15 新增根 AGENTS.md（R/S/按性质判/施工纪律） | 待用户决定是否引入；若引入，别覆盖本地 greenfield 的路径与裁决注记 |
| 本地 `docs/README` 不是 PR13 hub 的那份（本地没放 hub） | PR13 的 hub 更全；PR15 的 README 是旧版 | push 时保留 PR13 hub，补链接，不覆盖 |

## 3. 对当前工作的影响结论

- **W1–W3（billing / identity / assets）全是 `capability/*`**：PR15 的"modules 放宽"**不影响**；继续用旧严格预算（billing 40/40、identity 40/40、assets 38/40 等）与我们的 W0 修复（G2 cmd→migrations 等）。
- **S2 的 `modules/workbench` 与最终合并后的 `modules/*`**：若采纳 PR15 的 `AGENTS.md`/`ARCHITECTURE.md`，它们不再需要按 capability 的数字预算（G1 导出上限等）被卡；但**纯性质检查不能放**（ORM 不外泄、无状态门面、声明单一真源、IO 隔离、无 t.Skip、依赖方向）。
- **SLICE 3 的 canvas 新裁定**先记录，不动当前代码；等 canvas/前端会话用。
- **PR15 仍是 draft、无 CI/评审**；不宜直接 merge。若采纳其中的 docs/rulings，先做一份"只取文档裁定、不带 guard 代码"的提交，guard 改动另行审查（因为它会改变我们 W0 后守卫的语义）。

## 4. 下一步建议

1. 这份差异先给主控确认：**哪些 PR15 裁定要落地**（至少 1.1 守卫分层、1.2 canvas 节点、1.3 外协排期）；未确认前只引用不落盘。
2. 待确认后：更新本地 `docs/greenfield/00` 的 Slice 3 行与"零豁免"总则（capability 严格 / modules 性质检查），并在 `docs/README`（或本地 README）挂上 PR15 的 `AGENTS.md` / `declaration-ledger.md` / `docs/build` 链接。
3. 再说 push 到 PR13：PR13 为 base 做 cherry-pick 式增量（`docs/legacy-s1-2`、`docs/superpowers/plans`、本地 00 里两段裁决），**不要**用本地精简 docs 整树覆盖；注意 `docs/README.md` 冲突。
