# 前端公共消费能力包审计与裁决（2026-12-08）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`cloud_agent_*` 文件与「后端 24 个生产 previs 文件」的路径口径；`internal/app` 已删除，相关实现现在 `backend/internal/agent/**`。
> 现状：Agent 面板唯一实现 `components/agent/agent-panel.tsx`，经 `services/agent/panel-config.ts` + `configs/*` + `panel-adapters.ts` 声明，禁止复制聊天组件。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 性质：架构裁决 + 侦察基线。**本文不改生产代码、不派发施工**。
> 触发：用户问「前端有没有类似后端的抽取公共消费的能力模块和能力包的可能性」。
> 证据口径：4 路只读侦察（generation/task、agent/skill/plugin、事件/媒体/存储、跨页面 UI/状态），主 agent 对每路的决定性断言独立复核；**codegraph 图依赖交叉排查**（12-08 增量 219 + 25 文件，5200 文件 / 89197 节点 / 315027 边）；git 工作区保留上一批 B1 反向依赖清理的 21 个改动 + 4 个新文件（全绿，未提交）。
> 状态更新（2026-12-08 11:40）：§8 补录 previs 退役可行性裁决与 codegraph 对本文结论的修正。
> 上游文档：[后端能力分包裁决](agent-cloudagent-capability-split-audit-2026-12-07.md) §12、[可先成包的能力候选](package-extraction-candidates-2026-12-07.md)、[前端优化施工规划](canvas-frontend-optimization-plan-2026-12-08.md)。

## 0. 结论（先行）

| # | 结论 | 判断 |
| --- | --- | --- |
| 1 | 前端**有**同类机会，而且不止一个；但"包"的形态与后端不同 | 成立 |
| 2 | 最值得做的不一定是拆大文件，而是把**藏在 store / 页面里的纯规则 + DTO 协议**抽出来接上服务端下发 | 成立，价值最高的一条 |
| 3 | 后端 `BudgetsView` 已下发、SDK `AgentBudgets` 已定义，前端**零处消费**，5 处硬编码同值 | **硬双真相，最高优先级债务** |
| 4 | 事件消费是**画布专属**，前端没有事件总线事实源，后端 §12.5 明确未授权施工 | 不建议抽公共总线 |
| 5 | `lib/canvas`（266 文件 / 34426 行）是**业务域包**，不是能力包；其中的 spatial-index / LOD / render-budget 消费者全在 canvas | 不要误判为能力包 |
| 6 | UI 基础（EmptyState / AppModal）已共享 93 文件，是**假重复** | 不新建包 |

**一句话**：后端抽的是"从组合根里漏出来的纯规则"，前端要抽的是"从 store 和页面里漏出来的纯规则"——形态不同，病根相同。

---

## 1. 形态裁决：前端的"包"是什么

后端是 Go `internal/<domain>` 包 + `package_roles` 登记 + AST 守卫；前端是**单 Vite 应用**，`tsconfig.json` 只有一条 `@/* → ./src/*` 别名，**没有 npm workspace**。

照搬 Go 包形态会做错。前端"能力包"的可执行定义是三件事：

| 要素 | 落地形态 | 现有先例 |
| --- | --- | --- |
| 目录边界 | `web/src/lib/<domain>/` 作为包物理落点 | `lib/agent/`、`lib/canvas/`、`lib/media-conversion/` |
| 导出面门面 | services / lib 顶层保留零逻辑 re-export，消费者不感知搬迁 | B1 已验证：`canvas-cloud-agent-chat-ui.tsx` 改 alias 后导出面不变 |
| 依赖守卫 | 扩展现有 `eslint.config.js` 的 `no-restricted-imports`（已有 Empty / Modal.confirm 先例） | B2 守卫的现成载体 |

**判定口径**（对齐后端）：①依赖轻（不依赖业务域 / 页面 / store）；②自包含（明确输入输出协议、无隐式全局状态）；③≥2 个独立业务域消费；④不与在途施工撞车（D2 复审、`canvas-event-consumer.ts` / `canvas-changes.ts` / `use-canvas-project-lifecycle.ts`）。

---

## 2. 四路侦察汇总

### 2.1 候选能力包清单（按裁决优先级）

| 优先级 | 候选包 | 建议落点 | 消费者 / 归属域 | 轻 / 自含 / 多域 | 撞车 |
| --- | --- | --- | --- | --- | --- |
| **P0** | generation-consumption/protocol | `lib/generation-consumption/`，services 门面 re-export | canvas（5 hooks）、create、账号切换、asset-sync | 3/3/3 | 不撞 D2 / B1 |
| **P0** | agent-budget DTO | `lib/agent/agent-budget.ts` | 5 处硬编码 + 后端下发 + SDK 契约 | 4/5/4 | 落 DTO 安全；改消费者是独立排期 |
| P1 | chat-types 门面收口（D-FE-9） | `agent-chat-ui.tsx` 改 re-export | canvas + 公共面板 | 5/5/2 | 零写域冲突，死导出 |
| P1 | attachment preflight | `lib/attachment/preflight.ts` | agent（`agent-panel.tsx:27,480`）、canvas（`use-agent-composer-attachments.ts:3,63`） | 3/3/3 | core 不撞；消费者 `canvas-cloud-agent-chat-ui.tsx` 属 B1，只建包不迁 |
| P1 | model-config 纯规则 | `lib/model-config/` + store 零逻辑 re-export | `lib/agent/model-requirements.ts:3`、`services/api/generation-task.ts:14` 等公共层 | 3/3/3 | 触及 `use-config-store`，消费者迁移另排 |
| P2 | generation-consumption/completion-tracker | `lib/generation-consumption/completion-tracker.ts` | task-center / workbench / creation-runs / 全局提醒（4 消费者） | 2/2/3 | 依赖 `getActiveUserScope` + 模块级 Map，随 scope 治理 |
| P2 | blob/scoped-media-store | `lib/blob/scoped-media-store.ts` | canvas / assets / workbench / profile | 2/2/3 | 远程侧事实源已有 `resource-blob-cache.ts:37`；只抽本地双通道共性 |
| P2 | download-naming | `lib/media/download-naming.ts` | canvas / workbench / assets | 3/3/2 | 3 份 MIME→扩展名 + 文件名净化重复 |
| P2 | image-geometry | `lib/media/image-geometry.ts` | `image-crop-dialog.tsx:4`、`use-image-tool-source.ts:3`、`profile-avatar.ts:1` | 3/3/2 | 零 import，安全 |
| P2 | API 错误协议 | `lib/api-error/` + `http` 门面 | `request.ts:21-40,52-69` + 4 处页面 reason 分支 | 3/3/2 | 低风险低收益 |
| P2 | tool-presentation 合并 | `lib/agent/agent-tool-presentation.ts` 补 `drama_read_episode` | agent + canvas 4 处 | 5/5/4 | canvas 那份在 B1/D-FE-1 写域，需协调 |
| P3 | scope/会话/存储协议收目录 | `lib/session-scope.ts` / `user-scope.ts` / `localforage-storage.ts` | canvas store / ecommerce-session / tasks | 3/3/2 | 已自包含，收益次要 |
| 不单列 | generation-consumption/artifact-store、task-effect-store | — | 前者仅 2 个基础设施消费者（有模块级 tail 隐式态）；后者单消费者 | — | 随 P0 包收敛，不成独立包 |

### 2.2 明确不建议成包

| 项 | 原因 | 证据 |
| --- | --- | --- |
| `canvas-generation-consumer.ts`（631 行） | 强绑 `useCanvasStore` / `useAssetStore` / `types/canvas`，属画布业务私有 | `services/canvas-generation-consumer.ts:15-31` |
| 事件总线 / 通用订阅协议 | 前端无 `event-bus` 事实源；canvas 是 GET 分页 + epoch + 基线 CAS + Web Locks，与 agent/task 的 SSE seq 游标协议不同 | `api/canvas-events.ts:39-61`、`canvas-event-consumer.ts:57,299,522,692`；后端裁决 §12.5 未授权 |
| D2 三文件 | `canvas-event-consumer.ts` / `canvas-changes.ts` / `use-canvas-project-lifecycle.ts` 在复审修复轮 | 规划文档 §1 D2 边界 |
| 整套聊天 UI | `agent-chat-ui.tsx`（1353 行）与 `canvas-cloud-agent-chat-ui.tsx`（1327 行）是历史双份，§3 明禁重新注册或复制 | AGENTS.md §3 |
| UI 基础（EmptyState / AppModal） | 已共享 93 文件；lint 闸门已禁 antd Empty 与静态 Modal.confirm | `empty-state.tsx:41-51`、`eslint.config.js:3-6,49-61` |
| `lib/canvas` 266 文件 | 是业务域包，不是能力包；spatial-index / LOD / render-budget 消费者全在 canvas | 全局依赖审计 |
| 三方存储 revision 合并 | `canvas-storage-revision.ts:114-171` 与 `asset-storage-revision.ts:106-148` 真重复，但前者含冲突记录 / 字段特例 | 高数据风险，不现在抽 |
| `ark-asset-upload.ts` / editor 插件 | 前者属方舟图片校验上传、不在消费链；后者 8 处反向依赖属 B6 | B6 在途 |

---

## 3. 关键发现：配置双真相

这是后端能力包设计里最忌讳的形态——**协议已下发、门面未消费**。

### 3.1 硬双真相：budgets（最高优先级）

| 层 | 现状 | 证据 |
| --- | --- | --- |
| 后端真相源 | `BudgetsView` 下发 4 组字段（permissionMode / credits / steps / generation） | `agentprofiles/capabilities.go:83-94,115-137` |
| profile 配置 | canvas 200/60、drama 20/12、platform 20/12 | `profiles/*.yaml` |
| SDK 契约 | `AgentBudgets` 已定义同构字段 | `sdk/agent/contract.ts:222-227,254` |
| 前端消费 | **零处消费 `capabilities.budgets`** | 全库搜索仅命中 `text-thinking` 的思考档位，另一语义 |
| 前端硬编码 | 5 处写死 `maxCredits: 20, maxSteps: 12` 等 | `agent-panel.tsx:271,860`、`canvas-agent-adapter.tsx:155`、`adapters/drama.ts:21`、`adapters/platform.ts:12`、`api/drama-agent.ts:20` |

**裁决**：抽 `lib/agent/agent-budget.ts` DTO（安全、可在侦察边界内落地）；把 5 处硬编码改成消费服务端下发属于**消费者迁移**，须独立排期（见 §4 B8）。

### 3.2 降级双真相

- `agentDefinitionId` 前端硬编码 7 处（`configs/*.ts:6`、`platform-context.ts:8`、`drama-agent-context.ts:25`、`pages/canvas/project.tsx:508,511`、`use-agent-director-launch.ts:46`、`pages/projects/detail.tsx:122,125`），后端真相源 `profiles/*.yaml:3` + `agent_definition_registry.go:49,60,66`。
- 面板文案 `configs/*` 与后端 `profiles/*.yaml` 逐字重复，但 `panel-capabilities.ts:20-25` 有服务端覆盖，属可容忍降级。
- 模型筛选**无**双真相（`agent-panel.tsx:308` 用服务端 `modelRequirements`），符合 §3。

### 3.3 公共层反依赖 store

`lib/agent/model-requirements.ts:3` 与 `services/api/generation-task.ts:14` 从 `stores/use-config-store` 拿 `logicalModelIDForConfig` / `resolveModelRequestConfig` 等纯规则。这是后端"能力包禁 import 业务域/app"规则在前端的对应违规形态——抽 `lib/model-config/` 后，store 改为零逻辑 re-export（现成先例：`:29-31`）。

### 3.4 copy-paste 残留

| 项 | 现状 | 裁决 |
| --- | --- | --- |
| D-FE-9 | `agent-chat-ui.tsx:51-61` 内联两个函数，`lib/agent/chat-types.ts:84-94` 有等价实现；内联版**无任何调用**，是死导出 | P1 直接收口，零风险 |
| tool-presentation | `lib/agent/` 与 `lib/canvas/` 两份，差 32 行（canvas 多 `drama_read_episode`） | P2 合并，需协调 B1 写域 |
| agent-tool-retry / agent-error-presentation | 两份 diff 为 0 / 差 4 行 | 随 tool-presentation 一并收 |
| 附件预检 | `agent-attachments.ts` 与 `agent-composer-attachments.ts` 的 `checkAgentAttachmentFiles` / `agentAttachmentFileKey` 重复；**canvas 版另多 66 行画布专属逻辑**（状态签名 / parse / mention token） | 只抽核心纯规则，不搬文件；mention token 保留各域 |

---

## 4. 施工批次（对齐规划文档 B1–B7）

| 批次 | 内容 | 前置 | 与现有批次关系 |
| --- | --- | --- | --- |
| **B8** | budgets 消费者迁移：5 处硬编码改消费 `capabilities.budgets` + `agentDefinitionId` 下发 | `lib/agent/agent-budget.ts` DTO 先落地 | 独立排期，价值最高；不改 DTO 之外的包 |
| **B9** | generation-consumption/protocol 成包：dedupe + lifecycle + materializer 协议 + services 门面 | 无 | 三项满分；不撞 D2 / B1 |
| **B10** | model-config 成包 + store 门面化；attachment preflight 成包 | B2 守卫上线（防回潮） | 两个独立写域，可并行 |
| **B11** | tool-presentation 合并 + api-error 下沉 / download-naming / image-geometry / blob store / completion-tracker | scope 治理（blob-store + completion-tracker） | **已施工**：B11-A 合并 + B11-B api-error 落地（见 §5）；download-naming 假重复、image-geometry 已收口；blob-store / completion-tracker 延期至 scope 治理（D-FE-20） |
| B2（既有） | 全前端架构守卫 | B1 已清零基线 | 规则域 `web/src` 全体；新增"公共 lib 禁 import pages / 业务 store" |
| B6（既有） | editor 8 处 + panel-adapters + D-FE-9 收口 | 可与 B9 并行 | D-FE-9 已纳入本审计 P1 |

### 建议顺序

```
B1（已完成）→ B2 守卫（冻结基线）→ B9 protocol 成包 → B10 model-config + attachment
                                    ↓
                              B8 budgets 消费者迁移（最高价值，独立排期）
```

**为什么 B2 在前**：后端能力包的纪律靠 AST 守卫固化，前端若只抽包不立守卫，拆完会回潮。B1 已把 canvas 域反向依赖清零，正是冻结基线的最佳水位。

---

## 5. 债务登记（接续 D-FE-9）

| ID | 债务 | 批次 | 退出条件 |
| --- | --- | --- | --- |
| D-FE-10 | budgets 硬双真相：后端下发 + SDK 契约已存在，前端 5 处硬编码零消费 | B8 | 5 处改消费 `capabilities.budgets`，无硬编码同值 |
| D-FE-11 | `agentDefinitionId` 前端硬编码 7 处，后端 profile 是真相源 | B8 | 改消费服务端下发，仅保留降级兜底 |

> **B8-B 阶段落地（2026-12-08，用户裁决方案 B）**：已落 `lib/agent/agent-budget.ts`（纯规则：`budgetsFromCapabilities` / `hasBudgets` / `budgetDefaults` / `clampBudgetRequest` / `defaultPermissionModeOf`，7 测试通过），真相源对齐 SDK `AgentBudgets` 与后端 `BudgetsView`。**刻意不落任何 fallback 默认值**——那会把硬编码换个地方重生。5 处运行时消费者（agent-panel.tsx / canvas-agent-adapter.tsx / adapters/drama.ts / adapters/platform.ts / api/drama-agent.ts）**保持原状**，D-FE-10 未销账。
>
> 施工前取证发现两个原审计未覆盖的阻塞，构成 B8 消费者迁移的前置条件：
> 1. `AgentPanelConfig` 类型没有 `budgets` 字段，`agentPanelConfigWithCapabilities`（panel-capabilities.ts:10）只 overlay 标题/文案/控件，**不透传 budgets**——消费者迁移前必须先补 DTO 字段与 overlay。
> 2. 请求体 `budget` 用 `maxGenerationTasks` / `maxVideoSeconds`，而 `AgentBudgets.generation` 用 `maxTasksDefault` / `maxTasksCeiling` / `maxVideoSecondsDefault` / `maxVideoSecondsCeiling`——字段名不同，不是直接赋值，需经 `clampBudgetRequest` 转换（已实现）。
> 3. 这是**运行时行为变更**（预算来源从硬编码改为服务端下发），且 canvas 现值 `maxCredits: 200` 与 drama/platform `20` 分属不同 profile，改后一致性需产品确认 + 后端联调，不宜无裁决施工。
| D-FE-12 | 公共层（`lib/agent/model-requirements.ts`、`services/api/generation-task.ts`）反向 import 业务 store 取纯规则 | B10 | 纯规则下沉 `lib/model-config/`，store 零逻辑 re-export |
| D-FE-13 | generation 终态判定 / effectKey 去重在 5 个页面各写一份 | B9 | 统一消费 `lib/generation-consumption/` |
| D-FE-14 | 附件预检核心纯函数在 agent / canvas 两份实现 | B10 | 核心收口 `lib/attachment/preflight.ts`，mention token 保留各域 |
| D-FE-15 | tool-presentation / retry / error-presentation 双份 | B11-A | **已销账** `5ae830a93`：合并到 `lib/agent/`，canvas 侧零逻辑 re-export |
| D-FE-16 | MIME→扩展名 + 文件名净化 3 份 | B11-B | **侦察判定不成立，撤销条目**：6 处语义各异（替换符 `_`/`-`、上限 80/60/64/无、回退值按业务域不同、扩展名来源 MIME 大表/URL 路径兜底/blob.type 三元/includes 宽松匹配），非同一协议，合并只会变成塞参数的空壳包 |
| D-FE-17 | 本地 blob 存储双通道（file-storage / image-storage）重复，远程侧事实源已存在 | B11 延期 | **前置 scope 治理**：重复的核心恰是模块级 `objectUrls` / `activeTasks` 隐式态 + `getActiveUserScope()` 全局读取；远程侧 `resource-blob-cache.ts` 已是单一事实源（userScope 字段 + 三级预算 + 下载队列）。抽象需先注入 scope，否则只是搬隐式态 |

> **B11 施工裁决（2026-12-08，3 组并行子 agent，codegraph sync + impact 复核后派发）**：
>
> | 批次 | 结论 | 提交 / 证据 |
> | --- | --- | --- |
> | B11-A | tool presentation/retry/error 三份收口 | `5ae830a93`：canvas 版是超集（多 `drama_read_episode` + `read→读取技能`），合并进 `lib/agent` 真相源后与超集 diff=0；canvas 三文件零逻辑门面，导出面 16/4/4 全 MATCH，消费者零改动，净 -482 行 |
> | B11-B | 3 候选中**仅 api-error 成立** | `e88b80c33`：`BackendEnvelope` + `isRetryableStatus` + `retryAfterMilliseconds` 下沉 `lib/api-error/`，`ApiError` class 与 axios 逻辑保留 `request.ts` + 门面再导出；`sdk/agent/client.ts:126` 语义非同构且夹具耦合，未迁 |
> | B11-B | download-naming 不成立 | 6 处实现见 D-FE-16；`workbenchDownloadName` 3、`extensionFromMime` 4 符号，均为各自业务语义，未造包 |
> | B11-B | image-geometry 已收口（债务提前销账） | `lib/canvas/image-operation-plan.ts:29-70` 已是纯规则真相源，`image-crop-selection.ts:6-54` 复用它，`canvas-image-data.ts:4-5` 零逻辑门面；审计快照写于 11:40，B9/B10 后已自然收口 |
> | B11 延期 | blob-store / completion-tracker | 均依赖 `getActiveUserScope()` 全局读取 + 模块级集合隐式态（`activeTasks`/`announcedTaskIds`/`listeners`），抽象须先做 scope 治理；`generation-completion-tracker.ts` 4 消费者消费的是状态机副作用而非纯函数 |
>
> **共同裁决线索**：B11 中真正"轻、自包含、多域消费"的候选在前几批已抽完（generation-consumption / model-config / attachment / api-error / tool-presentation）；剩下的要么语义不同（假重复），要么核心价值恰在隐式状态里——后者不能靠"抽目录 + re-export 门面"解决，须先做 scope 治理。这批被标为"低优先可常开"不是被遗漏，而是被正确推迟到前置条件之后。
>
> B11 另立新债务：D-FE-20（scope 治理：blob 双通道与 completion-tracker 的 `getActiveUserScope()` 全局读取 + 模块级隐式态，需依赖注入化后才可成包），退出条件 = scope 注入缝落地后抽 `lib/blob/scoped-media-store.ts` 与 `lib/generation-consumption/completion-tracker.ts`。

---

## 6. 边界与不做的事

1. **本文不改生产代码**。上一批 B1 的 21 个改动仍在工作区未提交；本审计全程只读，未触碰。
2. **只建包 + 门面，不迁消费者**（对齐后端 §10.10 交付边界）。消费者迁移是独立批次，避免单 PR 爆炸。
3. **不碰 D2 三文件**。事件消费在复审修复轮，任何成包建议都不以它为施工对象。
4. **不把 `lib/canvas` 266 文件当能力包**。它是业务域；能力包是横跨 ≥2 域的纯规则 / DTO 协议。
5. **不重建 UI 基础包**。EmptyState / AppModal 已共享，lint 闸门已生效。
6. **不建事件总线**。前端无事实源，canvas 协议与 agent/task SSE 协议不同，后端 §12.5 未授权施工。

## 7. 验证记录

四路侦察的决定性断言已由主 agent 独立复核：

| 断言 | 复核结果 |
| --- | --- |
| generation 3 个内核模块零 / 近零 import | 成立：dedupe / lifecycle / artifact-sink / asset-repository 零 import；materializer 仅 `import type` |
| effectKey 手写副本 | 成立：`canvas-generation-consumer.ts:216,349` 手写 `Array.from(new Set(...))` |
| 跨页终态判定重复 | 成立：ecommerce `task-queue.tsx:11`、tasks `task-shared.tsx:19,42`、workbench `workbench-batches.ts:36` |
| 前端零消费 `capabilities.budgets` | 成立：全库 `budgets` 命中均属 `text-thinking` 思考档位 |
| D-FE-9 死导出 | 成立：`agent-chat-ui.tsx:51-61` 只有定义、无调用 |
| 公共 agent 目录违反 §3 禁画布 import | **不成立**：`canvas*` import 均指向 `lib/agent/*` 自身模块，非画布 store / 类型 |
| UI 基础已共享 | 成立：93 文件消费；静态 `Modal.confirm` 仅注释出现 |
| 附件预检"整文件逐字重复" | **需修正**：核心两函数重复，canvas 版另多 66 行画布专属逻辑 |
| 前端无事件总线 | 成立：全库 `event-bus` / `EventBus` / `createEventBus` 零匹配 |

侦察agent 均未修改文件、未运行测试；主 agent 复核均为只读 grep / diff。

---

## 8. codegraph 交叉排查与修正（2026-12-08 11:40 补充）

用户追问"整体侦察是否用了 codegraph"。**原四路侦察与首次复核均为纯文本 grep/diff，未用图依赖**。本节补做：先 `codegraph sync`（25 个变更文件 / 新增 3 / 修改 22 / +1306 节点），再用 `impact` / `query` 做图依赖交叉验证。索引规模：5200 文件 / 89197 节点 / 315027 边。

### 8.1 对 §2–§3 结论的修正

| 检查项 | 文本侦察结论 | codegraph 图依赖 | 修正 |
| --- | --- | --- | --- |
| `generationEffectApplied` 影响面 | 3 个域 | **16 个符号**，含 `use-canvas-operation-history.ts:212`、`creation-runtime.ts`、3 个测试文件 | B9 消费者清单要加上 hook 影响链；门面 re-export 不能漏 |
| `createGenerationTaskMaterializer` | 2 个装配点 | 5 个符号：materializer、`project-asset-sync.ts:630,638`、测试 | 一致 |
| `checkAgentAttachmentFiles` | 2 份实现 | 4 个符号：两份定义、`useAgentComposerAttachments:22`、消费 | 一致，无第三份 |
| `resolveModelRequestConfig`（model-config） | 2 处公共层 import | **97 个符号**：services 11 / test 10 / lib 9 / pages 6 / components 5 / stores 1 | **B10 规模被低估**，不能按"小改动"排期；store 门面化必须保留所有调用点语义 |
| `PrevisShot`（previs） | — | **237 个符号**：lib/canvas 40 / test 13 / components/canvas 13 / pages/canvas 9 / types 2 / services 2 / stores 1 / timeline 1 / plugins 1 | 见 §8.2，退役影响远超"两个大组件" |

**结论**：纯 grep 对"符号定义 + 直接 import"够用，但对**间接影响面系统性低估**。`resolveModelRequestConfig` 的 97 符号与 `PrevisShot` 的 237 符号都是 grep 数不出来的。后续批次规划必须以 codegraph `impact` 为准，grep 只做定位。

### 8.2 previs 退役可行性裁决（用户提问：director 是否还在用 previs）

**结论：director 仍在深度使用 previs，前端 previs 不可直接退役。B4 应从"独立域拆分"重定位为"director 运行时依赖的子系统拆分"。**

图依赖强证据：`directorOpenTargetReady`（`lib/canvas/agent-director-launch.ts:90`）显式检查 `node.metadata.previsSceneId === event.sceneId` 且 scenes 含该 id；影响链直达 `pages/canvas/project.tsx:268`（上帝组件）与 `use-agent-director-launch.ts:38`。

穷举证据（第 5 路只读侦察，与图依赖吻合）：

| 消费者 | 归属域 | 类型 | 证据 |
| --- | --- | --- | --- |
| director hook / 工具 | director | 运行时 | `use-agent-director-launch.ts:24,31,38,63-65` → `agent-director-launch.ts:79-92` 调 `openPrevisWorkbench` |
| 手动"世界引擎"入口 | canvas 主流程 | 运行时 | `add-node-menu-tools.tsx:42`、`project.tsx:2793,3157,3320,3579` |
| 图片→3D 预演台 | canvas 主流程 | 运行时 | `project.tsx:538-554,3515`、`image-to-previs-agent.ts:5-14` |
| 节点点击打开/回写 | canvas | 运行时 | `canvas-node.tsx:319-321`、`use-canvas-previs.ts:150-311` |
| 场景持久化/导出 | 基础/Sync | 运行时 | `use-canvas-store.ts:44,740,767`、`user-data-sync.ts:1305,1333` |
| 时间轴/渲染模型 | canvas | 类型+运行时 | `canvas-timeline-dialog.tsx:39,617`、`use-canvas-render-model.ts:19,335` |
| dev repro | 开发 | 运行时 | `router.tsx:118,121`、`web/scripts/previs-p0-chrome-e2e.mjs` |
| 测试/文档 | 测试/文档 | 残留但量大 | `web/test/previs-*.test.ts`、`director-*.test.ts`（约 91 文件含相关引用）；17 个后端 previs 测试 |

**后端闭环**：`cloud_agent_director_tool.go:18-33,121-145,259,445` 是唯一操作导演台的工具 → `cloud_agent_tool_dispatch.go:358-363` 发 `director_open` → `cloud_agent_previs.go:14,192` 读写场景；`canvas.default.yaml:12` 仍下发 `director`。注意 `cloud_agent_tool_slimming_test.go:44-45` 退役的是旧名 `previs_scene_*` / `director_block_scene`，**不是当前 `director` 工具**——别误读为已下线。storyboard 是并行链路（`cloud_agent_tool_compile.go:214-236`、`cloud_agent_tool_dispatch.go:164-165`），`cloud_agent_storyboard_workflow.go:297` 只保护已有 previs 产物字段，未取代 previs。

**退役裁决：不能删**。阻塞项：director 工具闭环、3 类手动入口、持久化字段 `previsScenes` / `previsSceneId`、内置 Skill（`admin_agent_skill_defaults.go:196-201`）、后端 24 个生产 previs 文件（核验值）、测试套件。删除会同时 break 前端 typecheck / E2E 与后端能力视图（孤儿能力）。唯一条件分支 `add-node-menu-tools.tsx:42`（simple 模式隐藏）只是 UI 降级，不构成"功能已废弃"证据。

**B4 重定位**：保留拆分，但先锁定 director↔workbench 契约（`DirectorPreviewJob` / `openPrevisWorkbench` / `director_open`），按"世界引擎 / 视口 / 序列器 / 道具库"切片，每片保持 `project.tsx` 编排层不变。若未来确要退役，顺序不可倒置：①产品裁决下线 `director` 工具与 profile 下发 → ②摘 3 个前端入口 → ③清数据字段 → ④清后端能力。

### 8.3 债务登记追加

| ID | 债务 | 批次 | 退出条件 |
| --- | --- | --- | --- |
| D-FE-18 | `resolveModelRequestConfig` 等模型配置规则被 97 个符号间接消费，纯 grep 低估规模 | B10 | B10 施工前用 `codegraph impact` 重新确认全量调用点，门面保留全部语义 |
| D-FE-19 | B4 原定位为"previs 独立域拆分"，忽略 director 运行时依赖 | B4 | **已销账** `d3e399033`：按 §8.2 锁定 `director_open` 契约后切片，`previs-viewport.tsx` 2749→2596、`canvas-previs-workbench.tsx` 2602→2543，外迁 3 个纯组件文件；director 契约符号与 `previsSceneId` 字段零改动，viewport 7 / workbench 2 导出面一致。`PrevisMannequinBody` 因 useEffect + 多依赖强耦合跳过 |
| D-FE-20 | scope 治理缺失：blob 双通道与 completion-tracker 均直接 `getActiveUserScope()` 全局读取 + 模块级隐式态（`objectUrls` / `activeTasks` / `announcedTaskIds` / `listeners`） | B12（新，scope 治理） | **已修订方向**（见 [前端 scope vs 后端能力侦察](frontend-scope-vs-backend-capabilities-2026-12-08.md)）：blob-store 取消独立成包（`resource-blob-cache.ts` 已是本地副本单一落点）；completion-tracker 改为消费后端 `/api/tasks` SSE、把模块级状态机降级为"本标签页已通知去重"薄层。注：前端 `getActiveUserScope()`（localStorage 分区键）与后端 `identity.Principal`（服务端授权主体）不同层，不能互相消费 |
