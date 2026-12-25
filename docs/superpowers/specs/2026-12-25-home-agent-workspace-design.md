# HomeAgent 样板设计稿：共享 `AgentWorkspace` + 独立路由 `/agent/*`

- 日期：2026-12-25
- 基线：`pr55_checkout` @ `def2466f1`（PR #55 worktree，含 P0 及技能债务登记）
- 状态：**待审阅，未实施**
- 范围：纯前端 `web/src` 架构收口 + 删除 P0 `AgentHome*` 过渡壳；**不改 Go 后端、不改 Node Worker、不改 HTTP 路径、不改 SQL/数据库**。

> **替代关系**：本文替代 [2026-12-25-home-agent-entry-design.md](./2026-12-25-home-agent-entry-design.md) 中的「`/` 内存两态 + `AgentHome*` 独立平行壳 + 同页并存 `platform/self` 浮窗」设计，以及 [2026-12-25-home-agent-p1-handoff.md](../plans/2026-12-25-home-agent-p1-handoff.md) §2.1 中「fake 审批接线 / 不改 URL 却加历史侧栏」的收敛口径。
>
> 本文不动未跟踪文件 `docs/superpowers/plans/2026-12-25-home-agent-entry-review-draft.md`。

---

## 1. 背景与要解决的结构问题

前一轮 P0 → P1 讨论中暴露了 4 个结构性矛盾：

1. **层级错位**：对话态锁死在 `CreationHomeRoute` 的内存 `pending` state，无 URL、刷新即回 landing，却计划加入历史侧栏，体感与「和画布平级的一等入口」矛盾。
2. **双 `platform/self` 同页打架**：`AppShell` 在 `/` 仍挂载 `AgentPanelMount`（`PLATFORM_DECLARATION`，`platform/self`），与首页整页对话共用后端同一批会话，前端却刻意割成两个互不可见的 UI。
3. **平行造壳反噬**：P0「不动浮窗」的约束在 P1 对齐完整能力时被迫复制第二套 `AgentHome*` 外壳，并在多处做双模式补丁。
4. **把未接通的欠账混进样板**：全仓目前没有「前后端 + 读写工具 + 审批 + 技能」全闭环的业务样板：
   - `drama`：后端 4 个只读工具 + 上下文接通，但前端未挂声明（仍落回 `platform/self`），无写工具/审批，且存在 `drama_episode` / `dramaapi` 特例尾巴；
   - `canvas`：前端挂了声明，但后端 `agentworker_catalog.go:298-304` 的 `agentWorkerScopeEnabled` 不含 `canvas`，`modules/canvas/surface/` 下无 `surface/agent/`；
   - `platform/self`：前后端唯一端到端跑通的链路，但为零工具 / 零上下文 / 无技能 / 无权限声明。

因此本批目标：**把 HomeAgent 做成全仓第一个真正端到端跑通的「工作区内核 + 双壳 + 独立路由」样板**，只接真实已通的能力，为后续 `drama` / `canvas` 接入留出零返工接缝。

---

## 2. 已拍板的核心架构

### 2.1 一套内核 + 两种薄壳

```text
features/agent/ui/
  workspace/
    agent-workspace.tsx        # 唯一工作区内核（chat / history / settings / trace）
  agent-page-host.tsx          # 整页宿主：每挂载新建 createAgentStore()，接收 route/mode
  agent-page.tsx               # 整页薄壳：全屏布局 + 宽屏常驻侧栏/窄屏抽屉 + 新建/返回
  agent-panel-host.tsx         # 浮窗宿主：默认沿用全局 useAgentStore（可注入）
  agent-panel.tsx              # 浮窗薄壳：floating/docked、拖拽、缩放、Ctrl/⌘+J 开合
```

- **删除 P0 过渡平行实现**（直接替换，不保留双份）：
  - `web/src/features/agent/ui/home/agent-home-conversation.tsx`
  - `web/src/features/agent/ui/home/agent-home-composer.tsx`
  - `web/src/features/agent/ui/home/agent-home-header.tsx`
  - `web/src/features/agent/ui/home/agent-home-conversation.test.tsx`
  - `web/src/features/agent/hooks/use-home-agent-conversation.ts`
  - `web/src/app/routes/home-agent-route.ts` / `home-agent-route.test.ts`（收敛为 `/agent/new` 路由启动 state 的窄 helper，见 §4.3）
- 浮窗 `AgentPanel` 与整页 `AgentPage` 内嵌**同一个 `AgentWorkspace`**，消息流（`AgentMessageList`）、输入器（`AgentComposer` + `AgentMessageQueue` + `AgentControls` + `AgentContextRing`）、历史侧栏（`AgentSessionSidebar`）、设置视图（`AgentPanelSettings`）、轨迹视图（`AgentContextTrace`）、审批卡插槽（`AgentApprovalCard`）均只有一份实现。

### 2.2 平级路由与单一 `platform/self`

| 路径 | `feature` | 登录门禁 | `AppShell` 行为 |
| --- | --- | --- | --- |
| `/` | `creation` | 游客白名单（不变） | 保留 `AppTopNav` + `AgentPanelMount`（`platform/self`）；Hero 提交走登录门禁后跳 `/agent/new` |
| `/agent` | `agent` | `RequireAuth`（非白名单） | **不挂 `AgentPanelMount`**；推荐保留 `AppTopNav` + 固定视口高 `overflow-hidden` 容器（见 §8-1） |
| `/agent/new` | `agent` | `RequireAuth` | 同上；读一次性 `location.state` 首发，拿到 `sessionId` 后 `replace` 为 `/agent/:sessionId` |
| `/agent/:sessionId` | `agent` | `RequireAuth` | 同上；按 URL 的 `sessionId` 直接加载快照并挂接非终态 run |

- 任意时刻屏幕内**最多只有一个 `platform/self` UI**：在 `/agent/*` 上绝不叠加右下角 `Ctrl/⌘+J` 浮窗。
- 业务页（`/canvas/:canvasId`、未来 `/projects/:projectId`）继续使用浮窗壳 `AgentPanelMount`。

### 2.3 Store 隔离规则（零全局泄漏）

- **内核与所有共享 hooks/展示组件一律 store-aware 或纯 props**，不允许在共享组件里直接 import `useAgentStore`：
  - `useAgentConversation`：已有 `store?: AgentStoreApi`；补齐 `switchSession` / `renameSession` / `archiveSession`；
  - `useAgentData`：改为必传或可选 `store?: AgentStoreApi` + `mode: 'restore-latest' | 'blank' | 'by-id'` + `sessionId?: string`；
  - `useAgentPanelConfig(declaration, store?)`：消除对全局 `useAgentStore` 的硬引用（现有 `use-agent-panel-config.ts:12`）；
  - `useAgentPanelStatus(store?)`：消除硬引用（现有 `use-agent-panel-status.ts:47-49`）；
  - `AgentContextTrace`：改为纯 props（`stats`、`rows`、`onBack`、`loading?`），消除硬引用（现有 `agent-context-trace.tsx:70-71`）；
  - `AgentSceneCapsules` / `AgentSkillLibraryModal`：改为纯 props 或接受 `store?`，确保共享层不隐式耦合全局单例（`agent-scene-capsules.tsx:20`、`agent-skill-library-modal.tsx:40-41`）。
- **宿主决定 store 生命周期**：
  - `AgentPageHost`：每次挂载 `createAgentStore()` 创建页面独立实例，卸载销毁（不污染全局 `useAgentStore`）；
  - `AgentPanelHost`：默认沿用全局 `useAgentStore`（保留 `props.store?` 供测试隔离），确保现有 `agent-panel.mount.test.tsx` / `agent-panel.connected.test.tsx` 零破坏。

### 2.4 本批能力口径：真通必做，空能力留槽不造假

| 能力 | 本批处理 | 说明 |
| --- | --- | --- |
| 惰性建会话 + 显式幂等首发 | **必做** | 空白 `/agent/new` 不 POST；首发才由服务端建会话并返回 `session_id` |
| 流式 SSE + 按 `afterSeq` 断线重试 + 停止 | **必做** | 复用既有 `useAgentConversation` 与 `ff9d36f36` 续读修复 |
| 历史会话（切换 / 新建 / 重命名 / 归档 / 删除） | **必做** | 扩 `loadSession(sessionId)`；顺手接通浮窗 `onSelect`（不再是 `() => undefined`） |
| 置顶（Pin） | **不做假** | 后端无 pin 接口；`AgentSessionSidebar` 仅在传入 `onPin` 时渲染按钮，本批不传 |
| 队列托盘 + `queue/interject` 发送模式 | **必做** | 复用 `AgentComposer` + `AgentMessageQueue`（推翻 P0 隐藏队列裁决） |
| 模型选择 + 推理强度 | **必做** | 复用 `AgentControls` + `listModels`（后端已返回真实 text 模型及 `reasoning`） |
| 上下文用量环 + 轨迹视图 | **必做** | 复用 `AgentContextRing` + `AgentContextTrace`；仅在进入轨迹视图或 run 终态后**一次性**刷新（禁轮询）；趋势图如无数据诚实显示空态 |
| 审批卡 `AgentApprovalCard` | **仅留槽，不做假测试接线** | 保留 `AgentWorkspace` 内的审批卡渲染槽位（仅 `conversation.approval !== null` 时渲染）；因 `platform/self` 零工具，本批不为零工具 scope 伪造审批事件，真实审批验收留给首个带写工具业务域 |
| 权限模式 / capabilities 明细 | **按真实能力门控隐藏** | `agent-capability-ports.ts:625` 当前硬编码 `permissionModes: []`；`AgentControls` 与 `AgentPanelSettings` 在 `permissionModes.length === 0` 时不展示可切换假控件（权限裁决仍未落） |
| 技能（选择 / 技能库 / `skill_ids`） | **全部不做（隐藏）** | 归 `DEBT-SKILLS-01` / `DEBT-AGENT-SKILLS-01`；`platform/self` 下不露技能库入口、设置技能段与头部技能计数，不发 `skill_ids`，禁止消费端 `platform → global` 映射 |
| 附件上传 / `@` 引用 | **不做** | 沿用既有禁用菜单/排除项 |
| 平台业务工具 / context | **不做** | `platform/self` 保持零工具 / 零业务 context |

---

## 3. 关键状态机与防踩坑规则

### 3.1 首页 `/` → `/agent/new` → `/agent/:sessionId` 数据流

```text
/（CreationHomeRoute，游客可访问）
  │ Hero 输入文本 → 提交
  ├─ 空草稿 → 不动作
  ├─ onRequireAuth() === false（弹登录框 / 取消）→ 留 /，保留草稿，不建会话
  └─ 门禁通过
        → navigate('/agent/new', { state: { prompt, idempotencyKey, accountScope } })

/agent/new（AgentRoute → AgentPageHost）
  │ 无有效 state（直接访问或刷新 /agent/new）
  │     → mode='blank'，展示空白欢迎态 + 输入器，不 POST、不报错
  │ 有有效 state 且 accountScope 匹配当前登录 user_id（或空字符串匹配刚登录）
  │     → mode='blank'（仅拉 models + sessions，不调 openSession 恢复最近会话）
  │     → 微任务防 StrictMode 假卸载后调用 startPrompt(prompt, { idempotencyKey })
  │     → 收到回执 session_id
  │           → store.setSessionId(sid)
  │           → onSessionCreated(sid) → navigate('/agent/' + encodeURIComponent(sid), { replace: true })
  │           → 【关键】同一 AgentPageHost 实例不卸载、不重跑 by-id 快照，SSE 持续流式不中断！

/agent/:sessionId（AgentRoute → AgentPageHost）
  │ 首次直达 / 刷新 / 浏览器前进后退，且 urlSessionId !== store.sessionId
  │     → mode='by-id'，调用 loadSession(urlSessionId)
  │     → 加载消息 / context / trace / 最新 run（非终态则自动续订 SSE，终态不订阅）
  │     → 404/403/失败 → 显示明确错误卡（不吞成空白会话），提供「返回新对话」按钮
  │ 用户在侧栏点击另一会话 targetId
  │     → navigate('/agent/' + encodeURIComponent(targetId))
  │     → 触发 switchSession(targetId)：abort 旧 SSE/队列请求、清审批/旧错误、递增请求代际、忽略迟到响应；
  │       【不调用 cancelRun】，后台 run 继续执行
  │ 用户点击「新建对话」
  │     → navigate('/agent/new')（清空 state 与本地会话投影；不取消旧 run）
  │ 账号切换 / 退出
  │     → 清空本地 store、abort 所有订阅/请求，返回 /（或交 RequireAuth 拦截）
```

### 3.2 「新建 → `replace` 到 `/agent/:sessionId`」防打断不变量（必须单测锁死）

这是本方案最容易踩的坑：首发拿到 `sessionId` 后 URL 从 `/agent/new` 变为 `/agent/:sessionId`，如果路由组件带 `key={sessionId}` 或 `useAgentData` 无脑响应 `sessionId` 变化，会把刚建好正在流式的 SSE 直接 abort 重拉！

**硬约束**：
1. `AgentRoute` 渲染 `<AgentPageHost />` **不以 `sessionId` 作 React `key`**（仅以 `accountScope` 作隔离边界或内部 effect 清态）。
2. `useAgentData` 内部比较 `targetSessionId` 与 `store.getState().sessionId`：
   - 当 `targetSessionId` 存在且 `=== store.getState().sessionId`（刚由当前实例 `startPrompt` 拿到回执回填 URL）→ **跳过 `loadSession`，不断开 SSE，不覆盖流式消息**；
   - 当 `targetSessionId` 存在且 `!== store.getState().sessionId` → 走 `switchSession(targetSessionId)`（`abort` 旧订阅 → 代际加一 → 调 `loadSession`）。
3. 首发 `state` 只在组件首次消费该 `idempotencyKey` 时触发一次；`replace` 导航不带 `state`，避免刷新后重复首发。

### 3.3 轨迹（trace）刷新时机（禁止轮询）

- `loadSession(sessionId)` 一次性带回快照 `trace`；
- 新建会话 / 发送新消息的 run 进入 terminal 后，允许触发一次 `getTrace`（或 `refreshTrace`）；
- 用户主动切换到 `trace` 视图且当前 `sessionId !== ''` 时，如本轮有新增完成 run 或尚未加载过最新 trace，拉取一次；
- 全程禁止 `setInterval` / 周期拉取。

---

## 4. 模块与文件改动设计

### 4.1 端口与适配器

1. `web/src/features/agent/api/ports.ts`
   - `AgentTransport` 新增可选窄方法：
     - `loadSession?(sessionId: string, signal?: AbortSignal): Promise<AgentSessionSnapshot>`（复用既有 `AgentSessionSnapshot` 返回形状；不破坏 DEV mock 与 unavailable 端口）；
     - `getTrace?(sessionId: string, signal?: AbortSignal): Promise<{ stats: AgentTraceStats; rows: AgentTraceRow[] }>`（可选，用于终态 / 进轨迹页一次性刷新）。
2. `web/src/app/adapters/agent-capability-ports.ts`
   - 抽取私有 `loadSessionSnapshot(sessionId: string, signal?: AbortSignal): Promise<AgentSessionSnapshot>`；
   - 现有 `openSession` 先 `listSessions` 选最近非归档会话，再调 `loadSessionSnapshot`；
   - 新增 `loadSession(sessionId, signal)` 直接调 `loadSessionSnapshot`（若 `management.getSession` 或主读轴返回 404/403，直接抛错，不伪造空会话；先核对 `management` 是否已有 `getSession` 方法，若无则在 `capabilities/agent` 核查现有端点或用 `sessionHistory/messages` 404/403 判据）；
   - 新增 `getTrace(sessionId, signal)` 包装 `management.getSessionTrace(sessionId, signal)`；
   - **不改** `capabilities` 的硬编码诚实空态 `{ available: false, permissionModes: [], skills: [], writeTools: [] }`（等权限/capabilities 端点立项再动）。

### 4.2 `features/agent`（共享底座 + 内核 + 双薄壳）

**修改 / 增强（共享底座）**：
- `hooks/use-agent-data.ts`
  - 签名扩展为 `{ ports, declaration, store?: AgentStoreApi, mode?: 'restore-latest' | 'blank' | 'by-id', sessionId?: string }`（默认 `store = useAgentStore`、`mode = 'restore-latest'`，兼容 `AgentPanelHost`）。
  - `restore-latest`：原逻辑（调 `openSession` + `listModels` + `listSkills` + `listSessions`）；
  - `blank`：只调 `listModels` + `listSessions`（`platform/self` 阶段不调 `listSkills` 避免无谓 400），**不调 `openSession`**；
  - `by-id`：调 `listModels` + `listSessions` +（当 `sessionId !== store.getState().sessionId` 时）`loadSession(sessionId)`。
  - 增加 `refreshTrace(sessionId)` 导出或在 `useAgentConversation` 中提供窄动作。
- `hooks/use-agent-conversation.ts`
  - 新增 `switchSession(sessionId: string)`（递增代际 ref、abort 旧 SSE/队列/审批/send 控制器、清 `approval`/错误/旧消息、调 `loadSession`；迟到响应按代际丢弃；若返回非终态 run 自动挂接 SSE；**绝不调 `cancelRun`**）；
  - 新增 `renameSession(sessionId: string, title: string)`、`archiveSession(sessionId: string)`（走现有 `transport.renameSession` / `transport.archiveSession`，成功后更新 `sessions` 投影并刷列表；失败走错误卡）；
  - 已有 `store?` 注入、`startPrompt`、`retryRun`、`deleteSession`、队列 CAS、审批决定保持。
  - 暴露 `refreshTrace()`（当 `transport.getTrace` 存在且 `sessionId !== ''` 时一次性拉取并写回 `store.setTrace`）。
- `hooks/use-agent-panel-config.ts`、`hooks/use-agent-panel-status.ts`
  - 增加可选 `store?: AgentStoreApi`（默认 `useAgentStore`），全部通过 `useStore(store, selector)` 读取。
- `ui/agent-context-trace.tsx`
  - 改为纯 props：`{ stats: AgentTraceStats; rows: AgentTraceRow[]; onBack: () => void; loading?: boolean }`（同时在 `agent-panel` / `agent-workspace` 由注入 store 传入）。
  - 趋势图无真实数据时维持诚实空态文案。
- `ui/agent-session-sidebar.tsx`
  - 增加可选 `onRename?: (sessionId: string, title: string) => void`、`onArchive?: (sessionId: string) => void`；
  - 仅在传入 `onPin` 时渲染置顶按钮（避免出现点不动的假置顶）；
  - 重命名使用行内输入（Enter 保存 / Esc 取消）或轻量 Dialog，走现有 `shared/ui` 原语 + i18n key；归档按钮调 `onArchive`。
- `ui/agent-panel-settings.tsx`
  - 增加可选显示控制（如 `showSkills?: boolean`、`showPermissions?: boolean`；默认由 `capabilities.permissionModes.length > 0` 与 `showSkills` 派生）：
    - `capabilities.permissionModes.length === 0` 时隐藏权限切换段（不显示虚假的「默认需要审批」控制态）；
    - `!showSkills` 时隐藏技能段、「打开技能库」按钮以及 header `trailing` 的技能启用计数；
    - 保留默认发送方式、推理强度、模型选择、能力只读明细与扩展槽。
- `ui/agent-controls.tsx`
  - 当 `props.capabilities.permissionModes.length === 0` 时不渲染权限下拉钮（不再显示不可选的占位盾牌菜单）。
- `ui/agent-composer.tsx`
  - 接受可选 `showAttachments?: boolean`（默认保留浮窗既有禁用下拉，整页壳可保持一致或按 config 收口）；其余队列托盘 / `sendMode` 切换 / `controls` / `submitAccessory` / 停止 / 发送完全复用。
- `ui/agent-scene-capsules.tsx`、`ui/agent-skill-library-modal.tsx`
  - 增加可选 `store?: AgentStoreApi`（或改成纯 props），消除共享 UI 对模块单例的直接依赖；当 `skillsEnabled=false` 时 `AgentWorkspace` 不挂载/不触发技能库弹窗。

**新增（内核 + 整页壳）**：
- `ui/workspace/agent-workspace.tsx`
  - 唯一工作区内容组件，接收：
    - `store: AgentStoreApi`
    - `conversation: AgentConversationActions`
    - `config: AgentPanelConfig | null`
    - `bindings: AgentPanelBindings`
    - `status: 'declared' | 'undeclared' | 'unknown'`
    - `layout: 'panel' | 'page'`
    - `sidebarMode: 'inline' | 'drawer'`
    - `headerSlot: ReactNode`（浮窗传 `AgentPanelChrome`，整页传 `AgentPageHeader`）
    - `skillsEnabled?: boolean`
    - `onSelectSession: (sessionId: string) => void`
    - `onNewSession: () => void`
  - 统一渲染：`settings` / `trace` / `chat+history` 视图切换、侧栏/抽屉、`AgentWelcome` / `AgentMessageList`（含 `*:stream-error` → `retryRun()` 与 `retryText` 回填）+ `AgentApprovalCard` 槽位（仅 `conversation.approval` 非空时出现）+ `AgentComposer`（队列 + `AgentControls` + `AgentContextRing`）。
- `ui/agent-page-header.tsx`
  - 整页头部：侧栏折叠开关（窄屏开抽屉/宽屏折叠）+ 标题与运行状态副标题 + 新建对话 + 轨迹 + 设置（复用 `AgentPanelChrome` 的语义按钮与 token，不含拖拽手柄/停靠/缩放/浮窗关闭 X/技能入口）。
- `ui/agent-page.tsx`
  - 整页薄壳：全屏 `flex h-full min-h-0 flex-col` 布局；宽屏内联侧栏（复用 `shouldInlineSidebar` 宽度判据或 `md:`/`lg:` 响应式阈值），窄屏覆盖抽屉；居中约束消息列与输入器最大宽（如 `max-w-[760px]`）保持阅读舒适度；内部渲染 `AgentWorkspace`。
- `ui/agent-page-host.tsx`
  - 整页宿主：
    - 入参 `{ ports: AgentPorts; sessionId?: string; start?: AgentPageStart; onSessionCreated?: (sessionId: string) => void; onSelectSession?: (sessionId: string) => void; onNewSession?: () => void; onExitHome?: () => void }`；
    - 挂载时 `useState(() => createAgentStore())`，固定 `platformPanelDeclaration` + `getAgentPanelAdapter('platform')` + `scopeId: 'self'`；
    - 确保幂等注册 `registerBuiltinAgentPanelConfigs()` / `registerBuiltinAgentPanelAdapters()`；
    - 调用 store-aware 的 `useAgentData`（有 `sessionId` 且非空走 `by-id`，否则 `blank`）与 `useAgentConversation`；
    - 消费一次性 `start`（StrictMode 微任务延迟 + `idempotencyKey` 防重，复用现有经验）；监听回执 `sessionId` 从空到非空时回调 `onSessionCreated(sid)`；
    - 账号 `accountScope` 变化时清态并回调 `onExitHome`；
    - 传入 `skillsEnabled={false}`（`platform/self` 阶段不露技能入口，不发 `listSkills`）。
- `ui/agent-panel.tsx`
  - 改为浮窗薄壳：保留 `fixed` / `floating` / `docked` / `compact` 布局、resize 手柄、`AgentPanelChrome`、`AgentSkillLibraryModal`；内部内容列替换为 `<AgentWorkspace ... />`；
  - `sidebarProps.onSelect` 真正接线到 `conversation.switchSession(targetSessionId)`（顺手修复浮窗历史选择失效欠账！），`onRename` / `onArchive` / `onDelete` 同步接线，`onPin` 暂不传入。
- `ui/agent-panel-host.tsx`
  - 保留默认全局 `useAgentStore`，增加可选 `store?: AgentStoreApi`；透传给 `useAgentData`、`useAgentPanelConfig`、`useAgentPanelSurface`、`AgentPanel`。
- `index.ts`
  - 移除 `AgentHomeConversation`、`AgentHomeConversationProps`、`AgentHomeStart`；
  - 导出 `AgentPageHost`、`AgentPageHostProps`、`AgentPageStart`；不导出 `createAgentStore` 或内部 hooks。

**删除（P0 过渡壳）**：
- `ui/home/agent-home-conversation.tsx`
- `ui/home/agent-home-composer.tsx`
- `ui/home/agent-home-header.tsx`
- `ui/home/agent-home-conversation.test.tsx`
- `hooks/use-home-agent-conversation.ts`

### 4.3 `app/` 装配层

- `web/src/app/routes/route-paths.ts`
  - `EXACT` 增加 `'/agent': 'agent'`；
  - `PREFIX` 增加 `['/agent/', 'agent']`；
  - `GUEST_WORKSPACE_PATHS` 保持 `Set(['/', '/create'])`（`/agent*` 走 `RequireAuth`，与 `/canvas*` 一致）。
- `web/src/app/routes/route-paths.test.ts`
  - 补充 `/agent`、`/agent/new`、`/agent/s1` 的域解析断言。
- `web/src/app/router.tsx`
  - 在工作区 `children` 中登记（均 `handle: { feature: 'agent' }`）：
    - `{ path: 'agent', element: <AgentRoute />, handle: { feature: 'agent' } }`
    - `{ path: 'agent/:sessionId', element: <AgentRoute />, handle: { feature: 'agent' } }`
    （其中 `:sessionId === 'new'` 识别为新建态，避免路由歧义；或在 `agent/new` 独立声明在 `agent/:sessionId` 之前——推荐显式 `{ path: 'agent/new', ... }` 在前更直观）。
- `web/src/app/routes/agent-route.tsx`（新增，替代原 `creation-route.tsx` 的两态编排）
  - 解析 `useParams().sessionId` 与 `useLocation().state`（经纯函数 `parseAgentStartState` 校验 `{ prompt, idempotencyKey, accountScope }`）；
  - 当 `sessionId === 'new'` 或缺失时传 `start`（若 state 有效且匹配当前 `accountScope`）且 `sessionId={undefined}`；
  - 当有真实 `sessionId` 时传 `sessionId`；
  - 回调：
    - `onSessionCreated(sid)` → `navigate('/agent/' + encodeURIComponent(sid), { replace: true })`（**不带 state**）
    - `onSelectSession(sid)` → `navigate('/agent/' + encodeURIComponent(sid))`
    - `onNewSession()` → `navigate('/agent/new')`
    - `onExitHome()` → `navigate('/')`
  - 不给 `AgentPageHost` 加 `key={sessionId}`，保护新建回填 URL 时不断 SSE。
- `web/src/app/routes/home-agent-route.ts` / `home-agent-route.test.ts`
  - 重命名或收窄为 `agent-start-state.ts`（或保留窄纯函数）：`createAgentStart(prompt, accountScope)`、`parseAgentStartState(state, accountScope)`、`isAgentStartCurrent(start, accountScope)`。
- `web/src/app/routes/creation-route.tsx`
  - 移除 `pending` 两态和 `AgentHomeConversation` 渲染；`CreationHomeRoute` 只渲染 `CreationHomePage`，`onStartAgentConversation(prompt)` 直接 `navigate('/agent/new', { state: createAgentStart(prompt, accountScope) })`；
  - `features/creation` **无需改动**（已经解耦成 `onStartAgentConversation` 回调）。
- `web/src/app/routes/route-modules.ts`
  - 将 `AgentHomeConversation` 替换为 `AgentPageHost`（共用现有 `loadAgentProductionDeps` + `useAgentProductionPorts`）；同步更新 `FEATURE_PAGES.agent: [AgentPanelHost, AgentPageHost]`。
- `web/src/app/layout/app-shell.tsx`
  - 增加 `const isAgentPage = pathname === '/agent' || pathname.startsWith('/agent/')`；
  - 在 `isAgentPage` 分支：**不挂 `AgentPanelMount`**，容器改为 `flex h-full min-h-0 flex-col overflow-hidden bg-app text-fg`（保留 `AppTopNav`，内部 `<main className="min-h-0 flex-1 overflow-hidden"><Outlet /></main>`）。

---

## 5. 测试与验收标准

### 5.1 必须覆盖的窄测（TDD）

1. **适配器 `agent-capability-ports.test.ts`**：
   - `loadSession(sid)` 复用 `loadSessionSnapshot`，返回消息 / context / trace / 活跃 run（终态 run 不带回 `run`）；404/403 明确抛错不造空态；
   - `getTrace(sid)` 返回正确统计与行。
2. **数据装载 & 会话控制器**：
   - `useAgentData`：`blank` 模式拉 models/sessions **不调 `openSession`、不调 `listSkills`（platform）**、不写全局 `useAgentStore`；`by-id` 模式按 `sessionId` 调 `loadSession`；`urlSessionId === store.sessionId` 时跳过重拉；
   - `useAgentConversation`：`switchSession(A → B → A)` abort 旧订阅、递增代际丢弃迟到结果、不调 `cancelRun`、非终态 run 自动挂接 SSE；`renameSession` / `archiveSession` 更新列表投影并正确报错误卡；`refreshTrace` 仅按需单次调用。
3. **共享工作区与整页/浮窗回归**：
   - `AgentPageHost`（新增 `agent-page.test.tsx`）：
     - `/agent/new` 有效 `start`：只发一次空 `sessionId` 请求 + 显式幂等键；StrictMode 不双发；回执 `sessionId` 触发 `onSessionCreated(sid)`，且**随后传入相同 `sessionId` prop 时不断 SSE、不重拉快照**；
     - `/agent/new` 无 `start`（直接打开或刷新）：空白欢迎态，不 POST、不报错；
     - `/agent/:sid` 刷新/直达：调用 `loadSession(sid)` 恢复消息与非终态流；404 显示错误卡与返回新对话按钮；
     - 队列托盘（暂停/恢复、编辑、插队、撤回）与 `queue/interject` 发送模式切换；
     - 模型/推理选择按模型 `reasoning` 能力过滤并带入请求；
     - 设置视图不露假权限切换与假技能段/技能计数；
     - 轨迹视图从注入 store 读取并按需一次性刷新，不写全局 store；
     - 账号切换清态并回调 `onExitHome`。
   - `agent-panel.mount.test.tsx` & `agent-panel.connected.test.tsx`：全绿，且新增历史 `onSelect` 触发 `switchSession` 的断言。
4. **路由与外壳**：
   - `route-paths.test.ts`：`/agent`、`/agent/new`、`/agent/s1` 归属 `agent`；游客白名单仍不含 `/agent*`；
   - `creation-route.test.tsx`：`/` 提交通过门禁后跳 `/agent/new` 并带 `{ prompt, idempotencyKey, accountScope }`；未登录取消仍留 `/` 保留草稿；
   - `agent-route.test.tsx`（新增）：`new` → `sessionCreated` 触发 `replace` 到 `/agent/:sid`（无 state）；`AppShell` 在 `/agent/*` **不渲染 `[data-agent-panel]`（无浮窗）**。
5. **工程门禁（`web/` 下）**：
   - `bun run i18n:gen` / `bun run i18n:check`
   - `bun run typecheck`
   - `bun run guard`
   - `bun run build`
   - `bun run size`（关注 agent / 首屏 chunk 体积变化）

### 5.2 本地无 Docker 端到端验收

- `/` 未登录发送 → 弹登录框，取消保留草稿，无会话 POST。
- `/` 登录后发送 → 跳 `/agent/new` → 首发回执后 URL `replace` 为 `/agent/:sid`，SSE 流式无中断；页面内按 `Ctrl/⌘+J` **不弹出第二个 `platform/self` 浮窗**。
- 在 `/agent/:sid` 按 F5 刷新 → **停留在同一会话并恢复历史消息**（非终态 run 可继续收流）。
- 点侧栏历史 A → B → 重命名/归档/删除均生效，URL 同步变化；切走不取消旧后台 run。
- 切回 `/` → 右下角 `Ctrl/⌘+J` 浮窗正常工作，且浮窗里点历史会话也能真正切换。
- 无真实外部上游时明确标注仅以本地 mock 验证，不宣称外部上游 HTTP/TLS 已验证。

---

## 6. 明确不纳入本批（留待后续立项）

1. **三层 scope 词表统一**（前端 `AgentScope` / Go `agentworker_catalog.go` / `capability/skills`）：单独立项，顺手清理 `drama_episode` 散落特例与 `agentworker_context.go` 对 `dramaapi` 错误哨兵的直接耦合。
2. **业务域闭环样板**：
   - 低成本第一步：给 `drama` 把前端声明挂进 `app-shell.tsx`，复用本批 `AgentWorkspace` 验通真实只读工具 + 上下文；
   - 写工具 + 审批验收：待 `canvas` 的 `surface/agent` 与 `agentworkerScopeEnabled` 落地后，点亮 `AgentWorkspace` 内预留的 `AgentApprovalCard` 槽位。
3. **技能与权限模式**：归 `DEBT-SKILLS-01`、`DEBT-AGENT-SKILLS-01` 与 permission mode 裁决文档，落地后直接打开 `AgentWorkspace` 对应能力门控。
4. **后端 / Node / SQL 改动**：本批零后端变更。

---

## 7. 待审阅确认项（正文已按推荐写入）

1. **`/agent/*` 是否保留 `AppTopNav`**：推荐**保留**（用户可随时切画布/短剧/设置/首页，同时固定视口高 `overflow-hidden` 且不挂 `AgentPanelMount`）；若你希望像画布一样做成完全独立的无公共顶栏整页，可在实施前改这一条。
2. **P0 `AgentHome*` 过渡代码**：已按你的拍板直接删除替换。
3. **历史置顶按钮（Pin）**：后端无 pin 接口，推荐整页与浮窗均不传 `onPin`（隐藏无后台支持的假按钮）；若需保留 disabled 占位请说明。
