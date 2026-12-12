# Canvas D2 收口与 D3/D4/D5 归档裁决（2026-12-10）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`canvas-event-consumer.ts:949-1020` 等行号（现 871 行）；W10 已把适配层抽到 `web/src/services/canvas-event-sync/`。
> 仍有效：D2 收口结论与 D3/D4/D5 归档裁决。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：已收口、已 push（2026-12-10 18:40，`3c29e92cc..8d3119cbb` → `bashart/codex/local-changes-bundle-pr9`，快进 20 commits）。
> 本文是对 `pr189-implementation-contract.md` / `pr189-d2-independent-review.md` 的接管口裁决，不追溯改写历史 PASS/BLOCKED 印章。

## 1. 结论

| 项 | 裁决 |
| --- | --- |
| D2 实质安全面 | **已闭合**：5 类数据安全不变量、受影响专项、相关构建均通过；本会话 push 前的端到端接线复核 + 旁路扫描未发现真旁路或 D3 红线突破 |
| D2 正式 PASS 印章 | **未盖章**：历史 `3135bf69` 版本仍是 BLOCKED（7 P1 + 3 P2）；接管后定向 106 pass + typecheck 0 按原文档明写「不构成 D2 全量或隔离 VM PASS」 |
| D3（canvas 迁 eventbus） | **归档为不做**：`internal/eventbus` 骨架已建但语义面零接线；持久事件页比内存 ReplayWindow 可靠，迁入是倒退；本会话已裁决不扩展 eventbus |
| D4（task/ecommerce 迁传输 + 结构守卫） | **归档为不做**：后端 AST 架构守卫已落地（且本会话废除机械 600 行硬限），但 eventbus 消费守卫无接线前提；task/ecommerce 各自语义应保留 |
| D5（性能机会） | **逐项按实测收益单独决策，不按旧阶段表施工**：P0 两条（changes 消费 + 轮询拆分）已由 W1–W3 落地；其余项需核实最新源码与实测数据，不适用/低收益项登记依据，不标「已实施」 |

## 2. 接线终审与旁路扫描（push 前）

只读子 agent 对 canvas 主线做端到端复核，结论「主线已接通、未见真旁路、未发现 D3 红线突破，可按设计 push」。逐项证据：

| 接线点 | 判定 | 证据 |
| --- | --- | --- |
| 三面写入收敛 `CommitDocument` | 已接通 | `operations_apply.go:95`、`user_data.go:289`、`shortplay/persistence/canvas.go:34,76`、`step17_canvas_host_document.go:28` |
| receipt 只做 ACK/null 回退，不安装 changes | 已接通 | `user-data-sync.ts:1379-1465` |
| changes 经 consumer/install 安装，WS 仅水位 | 已接通 | `canvas-event-consumer.ts:949-1020`、`use-canvas-project-lifecycle.ts:291-311,408-412` |
| W2 水位早退 / W3 轮询解耦 / B3 manifest+CI / N7 冻结 / N6 双键 | 均闭合 | 子 agent 逐项核验 |
| 第二写路径 / 直写 store / PayloadJSON 第二真相 / 残余轮询 / WS 直接安装分支 | 未发现真旁路 | 合理例外与死代码已分类 |

唯一被标记为「口径风险」的后端 `operations.go:73,120,145` 的 Go `diffCanvasObject` 经核实为**误报**：D-DIFF 裁决仅收敛前端 `user-data-sync.ts`，后端该函数是字段行写核本身的生产 diff 实现，不在收敛范围。

## 3. D2 PASS 的两套口径（必须区分）

### 3.1 原合同口径

`pr189-implementation-contract.md` §9.1/§9.3：

- **内容**：三面事件消费、待提交操作、自身 ACK、代次隔离；内容与租约/运行状态分开；先降频。
- **门禁**：常规小变化不逐次全量 GET、草稿不丢、遗漏可恢复，且**独立复审明确 PASS**。
- R14 后复审角色由「Claude Code 客户端」改为「协调 Codex 主会话」，但「每阶段 PASS 才进下一阶段」不变；**无回复、自评、测试绿都不能替代 PASS**。

### 3.2 历史结论与接管口径

`pr189-d2-independent-review.md`：

- `3135bf69` 版本 D2 独立复审结论为 **BLOCKED（7 P1 + 3 P2）**，历史印章不追溯改写。
- §16 接管后 D2 不再是「逐项清零的瀑布阶段」，改以**数据安全不变量 + 受影响专项 + 相关构建**为准。5 类不变量：跨 scope 写入、覆盖未确认编辑、首次恢复跳过安装、远端新增被本地数组遮蔽、普通 Agent 通知产生全量读。本会话做的就是这类复核。
- 同文档明确：定向 106 pass + typecheck 0「**不构成 D2 全量或隔离 VM PASS**」。

### 3.3 凑齐正式 PASS 仍需四件

1. 每项 finding 有修复提交 + 生产接线 + 定向用例；
2. 隔离 VM 上精确 HEAD / 命令 / 退出码 / 原始日志齐备；
3. 冻结新版本由独立复审方明确 PASS；
4. PASS 后补文档 / VERSION / CHANGELOG，再对最终精确版本跑 full。

R15 另规定：D2 PASS 后暂停 D3–D5、开 PR；未授权合并与生产部署。

## 4. D3 / D4 / D5 原定内容与现状对照

| 阶段 | 原定内容 | 原门禁 | 现状与裁决 |
| --- | --- | --- | --- |
| **D3** | 从 canvas 链路抽 `internal/eventbus` 与前端纯类型/传输模块；登记包角色与窄测试映射；app 不承接新业务 | 独立复审 PASS | 骨架已建（`contract/frame/bus/transport`），语义面零接线；已裁决不扩展 eventbus；canvas 有持久事件页（`canvas_command_events`），迁入内存 ReplayWindow 是倒退 → **归档不做** |
| **D4** | 迁 task/ecommerce 合适传输；启用后端 AST + 前端 ESLint 精确结构守卫与合法反例测试 | 架构基线只减不增、不新增豁免；独立复审 PASS | 后端 AST 架构守卫已落地（本会话废除机械行限、保留函数 120 行/圈复杂度 20）；eventbus 消费守卫无接线前提；task/ecommerce 语义应保留 → **归档不做** |
| **D5** | 分项处理视频整 Blob 预热、assemble/diff、versions 读取、receipt 体积、首帧与渲染等性能机会 | 先核实源码与实测收益，最小充分改动，每项完成即复审；不适用/低收益登记依据，不标「已实施」 | P0 两条已由 W1–W3 落地；其余按实测收益逐项单独决策，不按旧阶段表施工 |

## 5. 未覆盖与风险

- 本会话的复核是**实施方视角的终审**，不是独立复审方盖章；若需对外宣称 D2 PASS，仍须按 §3.3 走完整门禁。
- 工作区仅剩并发 session 的 `docs/design/pr9-step18-final-composition.md` 未提交，非本批写集，未碰、未提交。
- 推送目标为 `bashart/codex/local-changes-bundle-pr9`；未设置 upstream，后续推送需显式 refspec。
