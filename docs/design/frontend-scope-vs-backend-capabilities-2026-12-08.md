# 前端 scope 治理 vs 直接消费后端能力（2026-12-08）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 现状：前端依赖方向由 `web/scripts/architecture-guard.mjs` 守卫，存量冻结在 `web/scripts/architecture-baseline.json`（只降不升）。
> 已过时：文中对后端模块落点的路径描述；`internal/app` 已删除，能力包与消费域包划分见现状文档 §2。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 性质：架构侦察 + 方向裁决。**不改生产代码、不派发施工**。
> 触发：用户提出「后端已有 identity 等模块实现，前端有些功能不必做太复杂，可考虑直接消费后端后续建起来的能力包」。
> 证据口径：codegraph sync + 前后端代码对照。
> **修订（2026-12-08 13:58）**：初稿基于 merge `d0b6d626c`（PR #6 Phase 2 后端域包提取）之前的快照。merge 带入会话隔离提交 `d26481df3`/`0284e0edb`——前端**已存在 `SessionScope` 捕获式隔离机制**（见 §1.1），本节结论据此修订。

## 0. 结论（先行）

用户方向**部分成立**，但要精确拆分三层，不能笼统说"前端消费后端 scope 包"：

| 层 | 前端 scope 语义 | 后端对应 | 能否直接消费后端能力 |
| --- | --- | --- | --- |
| **资源获取 / 真相源** | `services/api/resources.ts` 调 `/api/resources/*` | `backend/internal/storage` + resource handler（签名 URL、range、上传、access） | **能，且已经在消费**；本地 blob 缓存应作为服务端资源的可失效副本，不再是独立事实源 |
| **浏览器本地分区** | 两套并存：旧的 `getActiveUserScope()`（localStorage userId，169 符号）与新的 `SessionScope` 捕获式快照（7 文件，见 §1.1） | 无对应物——后端 `identity.Principal` 是**服务端授权主体**（actor/owner/capabilities，authz 铸造），不是浏览器存储分区键 | **不能**；这是浏览器侧关注点。正解是**推广前端已有的 `SessionScope`**，而非外包给后端 |
| **任务完成通知状态机** | `generation-completion-tracker.ts` 的 `activeTasks`/`announcedTaskIds`/`listeners` + `getActiveUserScope()` | `/api/tasks/*` 与 SSE `/tasks/{id}/text-events` 已是任务状态真相源 | **可改为消费后端事件**，把前端模块级 Map 降级为"本标签页已通知去重"的薄层；属可施工方向 |

一句话：**资源与任务状态应消费后端真相源并弱化本地状态；浏览器本地分区是前端固有职责，且前端已有更严谨的 `SessionScope` 机制——正解是推广它，不是外包给后端**。

## 1. 概念澄清：两个 "scope" 不是同一东西

| 维度 | 前端 `getActiveUserScope()` | 后端 `identity.Principal` |
| --- | --- | --- |
| 定义位置 | `web/src/lib/user-scope.ts:22` | `backend/internal/identity/principal.go:14` |
| 来源 | `window.localStorage.getItem("yingce:active-user-scope")` | authz 层铸造，consumers 不得自行从 user ID / cookie / 持久化行重建 |
| 内容 | 一个 userId 字符串，`guest` 兜底 | `ActorRef` + `OwnerScope` + `Capabilities`，含 legacy ID/Role/Scopes 别名 |
| 用途 | IndexedDB / localStorage 键前缀，切账号不串数据 | 服务端授权：grant subject、能力判断、owner 隔离 |
| 影响面 | codegraph impact **169 符号** | 服务端 handler / 域包 |

**裁决**：不能把 `getActiveUserScope()` 换成"消费后端 identity 包"——它们解决的是不同问题（浏览器存储分区 vs 服务端授权）。

### 1.1 关键发现：前端已有更严谨的 SessionScope（merge 带入，初稿漏记）

merge `d0b6d626c` 带入会话隔离提交 `d26481df3`（统一 SessionScope 基础合同）、`0284e0edb`（捕获 SessionScope + fail-closed 拦截迟到写回）。这是**比 `getActiveUserScope()` 更严谨的既有机制**：

- `lib/session-scope.ts`：`SessionScope { userId, generation }` 不可变快照 + `validateSessionScope` 强校验 + `StaleSessionScopeError` fail-closed。`generation` 让同一账号重新登录也隔离。
- `user-scope.ts:38-57`：`beginUserSession` / `getActiveSessionScope` / `assertActiveSessionScope` / `assertSessionScopeNotStale` —— 会话建立时**捕获一次**，异步任务随快照传递。
- 文件头注释明确纪律："消费者必须在会话建立时捕获一次 SessionScope…不得调用 getActiveUserScope、读取用户 store 或重新读取 localStorage 来获取当前账号"。

**但覆盖面只有 7 个文件**：`session-scope.ts`、`user-scope.ts`、`user-session.ts`、`pages/tasks/{index,task-session-scope}.tsx`、`services/api/task-center.ts`、`services/user-data-sync.ts` + 集成测试。而 `getActiveUserScope()` 仍有 **169 符号 / 59 文件**在用（rg 口径：4 个 infra/半接入 + 55 个真遗留），包括 blob-cache / completion-tracker / file-storage / image-storage 这些 D-FE-20 相关文件。

**接入范式**（二次侦察 14:06）：不是 Context、不是参数层层透传，而是**模块级注册表 + 显式快照注入**——`beginUserSession`（`user-session.ts:59` 唯一生产调用点）写 `activeSessionScope`（`user-scope.ts:7,36-40`）；异步入口 `getActiveSessionScope()` 捕获快照（`task-center.ts:193-195,203,257`），快照随任务传递，写回前 `isSessionScopeActive`/`assertActiveSessionScope`（`user-scope.ts:42-57`）判定。纪律**只靠文件头注释 + 3 个测试**保证，`eslint.config.js:46-62` 并未禁 `getActiveUserScope`。另：`sessionScope*Key` 4 个 helper **零消费者**——generation 刻意不进持久化键（`user-data-sync.ts:107-110`），推广时不得把 generation 编进存储键。

**这意味着**：D-FE-20 的正解不是"等一个假想的 scope 治理"，而是**把已有的 `SessionScope` 捕获式机制推广到遗留的 169 符号消费者**——尤其是任务域已经先行（`task-center.ts` 已接入），generation-completion-tracker 属同域却未接入，是最自然的下一批。这一步是前端内部纪律推广，与后端能力包无关，也验证了用户"不必做太复杂"的直觉——**机制已存在，只是没铺开**。

## 2. 用户方向成立的部分：直接消费后端真相源

### 2.1 资源获取（已成立，且在消费）

`web/src/services/api/resources.ts` 已全量走后端 `/api/resources/*`：上传（multipart + 分片）、import、`/resources/access` 批量取访问凭证、签名 file URL。后端 `backend/internal/storage`（`s3.go` / `objects.go` / `delivery.go`）提供签名、range、CDN 能力。

**前端 `resource-blob-cache.ts` 的定位应明确为**：服务端资源的可失效本地副本（带 userScope 元数据、三级预算、下载队列），**不是独立事实源**。这一点与审计 D-FE-17 的裁决一致——不能再抽一层本地 store 与它竞争。

### 2.2 任务完成通知（可改造方向）

后端 `/api/tasks/*` + SSE `/tasks/{id}/text-events` 已是任务状态真相源（SSE 实际由 `task-center.ts:566-659` 消费）。`generation-completion-tracker.ts`（64 行）当前用模块级 `Map`/`Set` 存"运行中/已通知/监听者"，并直接调 `getActiveUserScope()` 做隔离——这是"前端再造一层状态机"的典型。

**改造方向（二次侦察修订，分两步）**：
1. **先只做 SessionScope 化**（S1，P0）：把 `ActiveEntry.scope: string` 改为 `SessionScope`，判定用 `isSessionScopeActive`，消除 `getActiveUserScope()` 直读；**不改 SSE 消费语义**。这比"抽 `lib/generation-consumption/completion-tracker.ts`"更彻底——后者只是搬隐式态。
2. **再评估直连 SSE**：把 tracker 降级为"本标签页已通知去重"薄层、任务状态完全消费 SSE，属运行时行为变更，**不宜与 SessionScope 化同批**，独立排期。

## 3. 对 D-FE-20 的修订

原 D-FE-20（scope 治理后才能抽 blob-store / completion-tracker）细化为两条独立路径：

| 项 | 原计划 | 修订后 |
| --- | --- | --- |
| blob-store | 先做 scope 注入治理，再抽 `lib/blob/scoped-media-store.ts` | **取消独立成包**——`resource-blob-cache.ts` 已是本地副本单一落点；只保留"服务端资源副本"定位，不造第二个 store |
| completion-tracker | 先做 scope 注入治理，再抽 `lib/generation-consumption/completion-tracker.ts` | **改为消费后端任务事件 + 接入既有 SessionScope**——把模块级状态机降级为薄去重层；scope 改用 `beginUserSession` 捕获快照（对齐 `task-center.ts` 同域先例），不再读 `getActiveUserScope()` |
| 遗留 169 符号 / 59 文件 | 未纳入 | **新增推广批次**：把 `SessionScope` 捕获机制推广到 `getActiveUserScope()` 的遗留消费者。优先级按二次侦察修订为 **任务域（P0）→ 高风险跨异步缓存（P1）→ 页面 UI（P2）**；**blob 域 17 文件降为可选**（缓存是可失效副本，推广收益低），持久化键继续用 userId，**不得把 generation 编进存储键** |

### 3.1 推广分片（二次侦察 14:06，无银弹，需逐文件替换）

59 文件中 40+ 处各自手写 `const scope = getActiveUserScope()` + `scope !== getActiveUserScope()`，只有弱杠杆（`user-scope.ts:22-25` 唯一 localStorage 读取点、`localForageStorageForScope` 被 18 文件共用），**没有"改一处全好"的方案**，只能逐文件替换。三片独立写集：

| 片 | 优先级 | 文件 | 量/风险 | 施工结果（2026-12-08 14:35） |
|---|---|---|---|---|
| **S1 任务域收口** | P0 | `generation-completion-tracker.ts`、`task-center.ts`（5 处订阅缝）、`generation-success-notifier.tsx`、`api/workbench.ts`、`api/creation-runs.ts` | ~60-90 行 / 中 | ✅ `998bd7959` — tracker scope 改 SessionScope，5 缝全收口；SSE 消费未动 |
| S2 服务层 guard | P1 | `approved-tool-execution.ts`、`creative-agent-controller.ts`、`ecommerce-session.ts`、`canvas-edit-leases.ts`、`canvas-event-consumer.ts`、`canvas-realtime.ts`、`use-asset-store.ts` | ~150-250 行 / 中高 | ✅ `5b2ec60ff`+`0c5ac1552` — 6 文件改造；**`canvas-event-consumer.ts` 排除（D2 禁动）**；持久化键仍 userId |
| S3 页面 guard | P2 | `pages/ecommerce/{skill-picker,index}.tsx`、`pages/create/index.tsx`、`pages/canvas/project.tsx` | 大 / 高 | ✅ `79b5a7faa`+`c64270a87` — 3 文件叠加 SessionScope；**`project.tsx` 逐行确认无可改内存守卫，未动** |

**明确不动**：B 组 blob 17 文件（收益低）、C1 纯 UI 8 文件（仅展示键/无用 import）、`user-data-sync.ts:107-110` 的持久化读取（改了会丢草稿）、`sessionScope*Key` helper（零消费者，不为"用上"而改）。

### 3.2 施工纪律与模式（S1-S3 共性）

三片统一采用 **"字符串协议保留 + SessionScope 快照叠加"** 模式，而非整文件替换：

- **字符串协议**（`userScope` 后端参数、`conversationScope`/`canvasStorageScope` 持久化键、组件 key、`createEcommerceSession(scope)`）一律保持 userId 字符串，**generation 绝不编进任何存储键**（刷新后同账号仍能读到缓存/草稿）。
- **内存有效性判定**（`!== scope` 异步守卫、`useRef` 快照、模块级 Map 判定）才叠加 `getActiveSessionScope()` 捕获快照 + `isTrackedSessionScopeCurrent()`（null 放行 + `isSessionScopeActive`）——同时防切号（字符串比对）与同账号重登（generation 快照）。
- **抛错 vs 静默**：执行路径（工具执行器 `assertLive`）保留 AbortError；通知/UI 写回路径静默丢弃，避免污染调用方。
- **兼容旧测试**：`ecommerce-skill-upload.test.tsx:213` 只调 `setActiveUserScope` 不建会话，故 skill-picker 保留字符串比对再叠加 SessionScope（纯替换会让其失效）。
- 累计验证：typecheck / lint / 架构守卫（1524 文件 / baseline 132 未增）全绿；S1 相关 228 pass、S2 相关 201 pass、S3 相关 997 pass（5 skip 需真实后端），均 0 fail。

## 4. 不做什么

- 不把前端 `getActiveUserScope()` 换成后端 `identity.Principal`——概念不同层。
- 不为"对齐后端"在前端造一个假的 scope 能力包——后端 `identity` 是授权主体，不是本地存储分区服务。
- 不改 D2 三文件、不改 B4 director 契约。

## 5. 后续

本侦察结论并入能力包审计 §5 D-FE-20 与规划文档 §10.6 待办表。S1-S3 已完成 SessionScope 化（见 §3.1/§3.2）；**completion-tracker 直连 SSE 的进一步降级仍独立排期**（运行时行为变更，本批只做 SessionScope 化、SSE 消费保持 `task-center.ts:566-659` 原样）。

**剩余 scope 事项**：blob 17 文件 + C1 纯 UI 8 文件按裁决不动；`user-data-sync.ts:107-110` 持久化读取保持；D2 三文件（含 `canvas-event-consumer.ts`）禁动。前端 scope 治理主线至此收口。
