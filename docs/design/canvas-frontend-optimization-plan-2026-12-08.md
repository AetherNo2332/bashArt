# canvas 前端优化施工规划（2026-12-08）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「单文件 ≤600 行、函数 ≤120 行、圈复杂度 ≤20」的规模基线；前端守卫 `web/scripts/architecture-guard.mjs` 至今只锁依赖方向，不检查行数与复杂度。
> 现状：存量冻结在 `web/scripts/architecture-baseline.json`（当前 128 条 allowances），只降不升。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 范围更新（2026-12-08 11:10）：经全局审计确认，结构问题是**全前端**的，canvas 只是最严重的点。本文 §10 新增全前端审计与扩展规划；B2 架构守卫从一开始就要按全前端设计，不能只圈 canvas。
>
> 性质：施工规划 + 侦察基线。**本文不自行实施**，按批次派发。
> 基线：HEAD `7722c3c63`，分支 `codex/pr3-takeover`，工作区干净；codegraph `sync` 219 文件后取证。
> 上游：[后端 Agent/Cloud Agent 拆包终态裁决](agent-cloudagent-capability-split-audit-2026-12-07.md)、[可先成包的能力候选](package-extraction-candidates-2026-12-07.md)、[画布性能最终方案](canvas-final-performance-architecture.md)、[性能机会侦察](canvas-perf-opportunities-recon.md)、[前端事件消费 D2](canvas-frontend-event-consumption.md)。

## 1. 判断：拆包只做了一半，且集中在后端

后端已把 canvas 拆成 15+ 子域包（`commands` / `document` / `fieldsource` / `references` / `mediaversions` / `connection` / `relation` / `layout` / `snapshots` / `previs` / `submapworkflow` / `submappreset` / `capability` / `legacymigrate` 等），`app` 内残留 canvas 生产文件仅 10 个 / 2038 行。更重要的是**纪律已工程化**：`backend/internal/architecture` 用 AST 守卫单文件 ≤600 行、函数 ≤120 行、圈复杂度 ≤20、依赖方向 + `baseline.json` 棘轮（只减不增）。

前端没有任何对等守卫。CI 只跑 typecheck + format + 受限 lint（`bun run lint` 仅禁 antd Empty 和静态 `Modal.confirm`，不是风格检查）。所以前端结构问题不会被自动拦住，拆完也会回潮。

| 层 | 文件数 | 热点 | 状态 |
| --- | --- | --- | --- |
| `pages/canvas` | 57 | `project.tsx` 4003 行（60 useState / 75 useCallback / 40+ hooks / 174 JSX 标签） | 关键热点 |
| `components/canvas` | 180 | `previs-viewport.tsx` 2749、`canvas-previs-workbench.tsx` 2602 | 关键热点 |
| `lib/canvas` | 205 顶层（共 3956 行，均值 19 行） | 大量 <40 行碎片；11 处反向 import components | 边界问题 |
| `stores/canvas` | 6 | `use-canvas-store.ts` 815 行，持久化 journal 混 store 定义 | 职责混杂 |
| `services/canvas-*` | 19 | `canvas-event-consumer.ts` 1097 行（D2 刚落地） | 相对健康 |

## 2. 批次总览与依赖顺序

```text
B1 反向依赖清理（本轮派发，3 组并行）
   ↓ 清零后才有干净的 lib 边界
B2 前端架构守卫（依赖 B1 提供基线）
   ↓ 基线冻结后才能追上帝组件
B3 project.tsx 拆解（依赖 D2 复审 PASS + B2 守卫）
   ↓
B4 previs 子系统拆分（独立域，可与 B3 并行）
B5 lib/canvas 碎片治理（独立，低优先）
```

**D2 边界**：`canvas-event-consumer.ts` / `canvas-changes.ts` / `use-canvas-project-lifecycle.ts` 处于复审修复轮（文档标注 D2 未 PASS）。B1 明确不碰这些文件；B3 必须等 D2 收敛后再排。

## 3. B1：反向依赖清理（本轮派发）

### 3.1 完整清单（11 处，穷举）

`lib/* → components/*`（TS 声明文件依 AGENTS.md §3 属 lib 基础能力，不得依赖 UI）：

| # | 文件 | 符号 | 类型 |
| --- | --- | --- | --- |
| 1 | `lib/canvas/agent-error-presentation.ts:3` | `CloudAgentChatMessage` | type |
| 2 | `lib/canvas/cloud-agent-plan.ts:1` | `CloudAgentPlanItem` / `CloudAgentUserQuestion` | type |
| 3 | `lib/canvas/cloud-agent-events.ts:10` | `agentAssistantFinality` / `agentControlMessage` | **运行时值** |
| 4 | `services/cloud-agent-history.ts:2` | `CloudAgentChatMessage` | type（services 层同样受约束） |
| 5 | `lib/canvas/canvas-batch-input-snapshot.ts:1` | `buildNodeGenerationContext` | **运行时值** |
| 6 | `lib/canvas/canvas-generation-submission.ts:3,4` | `NodeGenerationContext` / `CanvasNodeGenerationMode` | type |
| 7 | `lib/canvas/canvas-project-generation.ts:17` | `CanvasNodeGenerationMode` | type |
| 8 | `lib/canvas/canvas-project-domain.ts:7,8` | `CanvasImageAngleParams` / `NodeGenerationInput` | type |
| 9 | `lib/canvas/canvas-asset-handoff.ts:1` | `InsertAssetPayload` | type |
| 10 | `lib/canvas/canvas-batch-table-state.ts:4` | `BatchGenerationSettings` | type |
| 11 | `lib/canvas/tool-registry/tool-registry.ts:4` | `FloatingDockEntry` | type |

`components/* → pages/*`（页面私有 hook 被跨页组件引用）：

| # | 文件 | 符号 |
| --- | --- | --- |
| 12 | `components/canvas/canvas-workspace-panel.tsx:16` | `useCanvasWorkspaceTasks` from `pages/canvas/use-canvas-workspace-tasks` |

合法、不动：`router.tsx:10` import `pages/canvas/canvas-refresh-shell`（路由引用页面是正方向）。
越界、不动：`lib/plugins/builtin/editor/*` → `components/editor/editor-context`（editor 域，不在 canvas scope）。

### 3.2 关键根因：cloud-agent 类型双份定义

`lib/agent/chat-types.ts` 已是公共真相源，`components/agent/agent-chat-ui.tsx` 已 alias 过去（`AgentChatMessage` 是超集）；但 `components/canvas/canvas-cloud-agent-chat-ui.tsx:41-95` 仍内联重复定义 `CloudAgentChatMessage` / `CloudAgentPlanItem` / `CloudAgentUserQuestion` / `agentAssistantFinality` / `agentControlMessage`。这是本批最值得消除的 copy-paste：**收口到 lib/agent/chat-types.ts，同时消掉 4 处反向依赖**。

### 3.3 三组写集（互不重叠）

| 组 | 写集 | 内容 |
| --- | --- | --- |
| A cloud-agent 类型簇 | `lib/agent/chat-types.ts`、`components/canvas/canvas-cloud-agent-chat-ui.tsx`、`lib/canvas/{agent-error-presentation,cloud-agent-events,cloud-agent-plan}.ts`、`services/cloud-agent-history.ts` | canvas 组件改为从 lib alias，删除内联定义；4 个 consumer 改 import |
| B generation 类型簇 | `lib/canvas/canvas-batch-input-snapshot.ts`、`lib/canvas/canvas-generation-submission.ts`、`lib/canvas/canvas-project-generation.ts`、`lib/canvas/canvas-project-domain.ts`、`lib/canvas/canvas-asset-handoff.ts`、`lib/canvas/canvas-batch-table-state.ts` + 新建 lib 类型落点；`components/canvas/canvas-node-generation.ts` 的导出调整 | 类型/纯函数下沉到 lib/types；含运行时值 `buildNodeGenerationContext` |
| C workspace + 零散 | `pages/canvas/use-canvas-workspace-tasks.ts`（迁出）、`components/canvas/canvas-workspace-panel.tsx`、`lib/canvas/tool-registry/tool-registry.ts` + `components/ui/aceternity/floating-dock.tsx` 导出调整 | hook 迁到 `hooks/` 或 `services/`；`FloatingDockEntry` 下沉 |

**冲突规避**：`components/canvas/canvas-node-generation.ts` 由 B 独占；`components/canvas/canvas-cloud-agent-chat-ui.tsx` 由 A 独占；`canvas-workspace-panel.tsx` 由 C 独占。三组的 consumer 文件集合不相交。

### 3.4 验收

- `cd web && bun run typecheck` 通过；
- `bun run lint` 通过；
- canvas 专项测试不回归；
- 重新审计 `rg "from [\"']@/components" web/src/lib` 与 `rg "from [\"']@/pages" web/src/components` 归零（editor 域与 router 例外登记）。

## 4. B2：前端架构守卫（P0，最高杠杆）

对标后端 `internal/architecture`，在 `web/scripts/` 新建 AST 守卫，纳入 `quality.yml` 的 web 分区：

1. **依赖方向**：`lib/**` 不得 import `components/**`、`pages/**`；`components/**` 不得 import `pages/**`；`services/**` 不得 import `components/**`。允许 `import type` 也要拦——方向违规与是否运行时无关。
2. **规模基线**：单文件 ≤600 行、函数（含闭包）≤120 行、圈复杂度 ≤20。存量登记 `web/scripts/architecture-baseline.json`，身份（文件 + module specifier，不含行号）+ 额度 `max` + 原因；**只能下调或删除**，新增键与放宽额度都失败。不追行数指标本身，只做棘轮。
3. **例外登记**：router 引用页面、editor 域的既有反向依赖，走显式 baseline 条目，不新建第二套规则。

**为什么先做 B1**：B1 清零后基线才能冻结在干净水位，避免把 12 处违规写进 baseline。

## 5. B3：project.tsx 上帝组件拆解

**非目标**：不再继续抽 `use-canvas-*` hook（已有 40+，继续抽只是搬行数）。

**目标形态**：页面只做编排，把 UI 子树拆成子面板组件（`CanvasNodeLayer`、`CanvasDialogHost`、`CanvasToolbarDock` 等），把 `project.tsx` 里残留的 60 useState / 75 useCallback 按内聚度收敛进对应子面板或 session 上下文对象，减少跨 hook 的 prop 传递。

**前置**：D2 复审 PASS；B2 守卫上线（基线冻结当前 4003 行，只减不增）。

## 6. B4：previs 子系统拆分

`previs-viewport.tsx`（2749）+ `canvas-previs-workbench.tsx`（2602）是独立域，已具备 `lib/canvas/previs/` 与 `components/canvas/previs/` 目录基础。按"世界引擎 / 视口渲染 / 序列器 / 道具库"四片拆，每片独立 typecheck。与 B3 无写集交集，可并行。

## 7. B5：lib/canvas 碎片治理（低优先）

205 个顶层 .ts 共 3956 行、均值 19 行。**不要无脑合并**：`agent-context-usage.ts` 等是兼容 re-export 桩，合并会破坏旧调用方。只筛真正零引用文件（codegraph `callers` 为空且非入口），逐个小批删除，每批 typecheck。收益有限，排最后。

## 8. 不在本规划范围

- 性能专项（小地图虚拟化、整 Blob 预热移除 2GiB 预算、帧预算 P95 埋点、LOD 固定参数自适应）——`canvas-final-performance-architecture.md` 已有完整方案，不重复立项。
- D2 事件消费后续修复——属独立复审轨道。
- 后端拆包与 app 清零——已有终态裁决文档。

## 9. 债务登记

| ID | 现象 | 归属 | 退出阶段 |
| --- | --- | --- | --- |
| D-FE-1 | `lib`→`components` 12 处反向依赖（含 services 1 处） | B1 | B1 验收 |
| D-FE-2 | cloud-agent 消息类型双份定义 | B1 组 A | B1 验收 |
| D-FE-3 | `project.tsx` 4003 行上帝组件 | B3 | B3 验收 |
| D-FE-4 | 前端无架构守卫 | B2 | B2 验收 |
| D-FE-5 | `lib/canvas` 过度碎片 | B5 | B5 验收（可常开） |
| D-FE-6 | editor 插件 8 处 `lib→components/editor-context` 反向依赖 | B6 | B6 验收 |
| D-FE-7 | `services→components` 2 处（`cloud-agent-history`、`panel-adapters`） | B1 / B6 | 随对应组 |
| D-FE-8 | admin 页 122 文件、ecommerce 2823 行单文件等非 canvas 热点 | B7 | B7 验收 |
| D-FE-9 | `components/agent/agent-chat-ui.tsx:51-61` 仍内联 `agentAssistantFinality`/`agentControlMessage`（A 组已把 canvas 侧收口到 lib，公共面板未跟进） | B6 | B6 验收 |

## 10. 全局前端审计（2026-12-08 11:10 补充）

用户追问"需要优化的是否不止 canvas 前端"。全局取证结论：**是结构性问题，遍布整个 `web/src`，canvas 只是最严重的点，不是孤例**。

### 10.1 反向依赖全局分布

| 方向 | 处数 | 分布 |
| --- | --- | --- |
| `lib → components` | 20 | canvas 11（B1 已派发）、editor 插件 8（`lib/plugins/builtin/editor/*` → `components/editor/editor-context`）、tool-registry 1（B1 C 组） |
| `components → pages` | 1 | canvas-workspace-panel（B1 C 组） |
| `services → components` | 2 | `cloud-agent-history`（B1 A 组）、`services/agent/panel-adapters.ts:7` → `components/agent/agent-prompt-editor`（未派发） |
| `router → pages` | 1 | 合法正方向，例外 |

editor 插件那 8 处与 canvas 完全同构：`editor-context` 提供 `useEditorHostContext` / `useEditorStoreContext`，被 8 个 `lib/plugins/builtin/editor/*.tsx` 反向 import。根因一致——**类型/context 定义住在 components，被 lib 消费**。这不是 canvas 特有的坏习惯，是全项目缺少分层守卫的必然结果。

### 10.2 全局体量与热点

| 目录 | 行数 / 文件数 |
| --- | --- |
| `pages/` | 105,530 行 / 388 文件 |
| `components/` | 82,741 行 / 402 文件 |
| `lib/` | 60,587 行 / 471 文件 |
| `services/` | 29,218 行 / 178 文件 |

单文件 TOP（>1000 行）：`canvas/project.tsx` 4003、`ecommerce/index.tsx` 2823、`previs-viewport.tsx` 2749、`canvas-previs-workbench.tsx` 2602、`use-canvas-media-tools.ts` 2227、`user-data-sync.ts` 1977、`workbench/image-workbench-page.tsx` 1662、`create/index.tsx` 1549、`canvas-cloud-agent-chat-ui.tsx` 1376、`agent/agent-chat-ui.tsx` 1353、`assets/index.tsx` 1262、`admin/payments/payments-page.tsx` 1251、`agent-panel.tsx` 1188、等等。

**关键判断**：canvas 的 `project.tsx` 4003 行不是孤例——`ecommerce/index.tsx` 2823、`workbench/image-workbench-page.tsx` 1662、`create/index.tsx` 1549、`assets/index.tsx` 1262 都是同类页面级上帝组件。`admin/` 122 文件也是全项目最大的页面目录。这套问题在所有大业务页上重复出现。

### 10.3 规划调整

1. **B2 守卫必须全前端一次性覆盖**，不能只圈 `lib/canvas`——否则 editor / services 的同类违规会继续新增。规则域 = 整个 `web/src`。
2. **B1 之外新增 B6：editor 域反向依赖清理**，与 B1 同构但写集独立（`lib/plugins/builtin/editor/*` + `components/editor/editor-context` + `services/agent/panel-adapters.ts`）。可在 B1 完成后并行派发，或复用同一守卫规则由各域 owner 各自清理。
3. **B3 从"project.tsx 专项"升级为"页面级上帝组件治理"**，按体量排序依次处理 project → ecommerce → workbench → create → assets → admin/payments。每页同样先等 D2 / 各自业务复审收敛。
4. **规模基线的覆盖面**：`baseline.json` 等价物登记全部 >600 行生产文件（约 30 个），只减不增；不追"平均行数"这种可指标化的假目标。

### 10.4 建议的新批次顺序

```text
B1 canvas 反向依赖清理（进行中，3 组）
B6 editor + services 反向依赖清理（可与 B1 并行，写集不重叠）
   ↓ 全前端反向依赖清零
B2 全前端架构守卫（规则域 = web/src 全体）
   ↓ 基线冻结
B3' 页面级上帝组件治理（project/ecommerce/workbench/create/assets/admin）
B4 previs 子系统拆分（可与 B3' 并行）
B5 lib/canvas 碎片治理（低优先）
B8-B11 公共消费能力包（见 frontend-capability-package-audit-2026-12-08.md）
```

### 10.5 公共消费能力包审计（2026-12-08 11:40 补充）

用户追问"是否不只是拆文件、而是抽公共消费能力模块/包"。4 路只读侦察 + 主 agent 复核已完成，裁决见 [前端公共消费能力包审计](frontend-capability-package-audit-2026-12-08.md)。对本文档的影响：

1. **新增 B8-B11**：budgets 消费者迁移（最高价值硬双真相）、generation-consumption/protocol 成包、model-config + attachment preflight 成包、零散协议收口。债务登记接续 D-FE-10 ~ D-FE-17。
2. **B2 守卫规则扩展**：在依赖方向之外，增加"公共 lib 禁 import pages / 业务 store"。现有 `eslint.config.js` 的 `no-restricted-imports` 已是可复用载体。
3. **形态裁决**：前端单 Vite 应用、无 npm workspace，"包" = `lib/<domain>/` 目录 + services/lib 零逻辑 re-export 门面 + 守卫，不照搬 Go `internal` 包形态。
4. **不碰 D2**：`lib/canvas` 266 文件是业务域不是能力包；事件消费是画布专属，前端不建事件总线。
5. **B4 重定位（2026-12-08 11:40）**：previs **不能退役**——director 工具仍闭环依赖（`director_open` → `openPrevisWorkbench` → `previsSceneId`，后端 `cloud_agent_director_tool.go:445` + `canvas.default.yaml:12` 仍下发）。B4 保留拆分但须先锁定 director↔workbench 契约；详见能力包审计 §8.2。
6. **证据纪律**：能力包审计初轮为纯 grep，codegraph 图依赖交叉排查发现 `resolveModelRequestConfig` 影响 97 符号、`PrevisShot` 影响 237 符号，grep 系统性低估间接影响面（审计 §8.1）。后续批次规划以 `codegraph impact` 为准，grep 只做定位。

### 10.6 施工收尾状态（2026-12-08 下午，均本地提交未 push）

| 批次 | 提交 | 结果 |
| --- | --- | --- |
| B1 | `ba7d409e0` | canvas 反向依赖清理 |
| B6 | `863e7cead` | 全局反向依赖清零，editor context 下沉 lib |
| B2 | `f3d1f7ddf` | 依赖方向守卫上线，路由注册表迁出 lib |
| B9 | `86ca8f668` | generation-consumption 协议成包 |
| B10 | `6ab55af65` | attachment preflight + model-config 成包 |
| B8-B | `647955db9` | agent-budget DTO + 钳制纯规则（**消费者迁移未做**，见 D-FE-10） |
| B11-A | `5ae830a93` | tool presentation/retry/error 三份收口 lib/agent |
| B11-B | `e88b80c33` | api-error 纯协议下沉 lib/api-error |
| B4 | `d3e399033` | previs 按 director 契约切片（不退役，见 §10.5-5） |

**未施工 / 延期**：

| 批次 | 状态 | 原因 |
| --- | --- | --- |
| B3' | 未施工 | 页面级上帝组件治理（project 4003 行等），需业务复审收敛后单独排期 |
| B5 | 未施工 | lib/canvas 碎片治理，低优先可常开 |
| B7 | 未施工 | admin / ecommerce 等非 canvas 热点 |
| B8 消费者迁移 | 阻塞 | AgentPanelConfig 无 budgets 字段 + overlay 不透传；运行时行为变更需产品确认 + 后端联调（见能力包审计 §5 D-FE-10） |
| B11 blob-store / completion-tracker | 延期 | scope 治理前置未满足（新 D-FE-20）；download-naming 假重复、image-geometry 已收口，均不施工 |

**基线既有测试问题**（非本批引入，diff 证据确认零交集）：`provider-neutral-generation-effects.test.ts` 两个 5s 超时用例会挂住全量 `bun test`；`studio-navigation-capabilities.harness.tsx:135` 的 `/docs` 帮助链接断言失败。两者需独立排期。
