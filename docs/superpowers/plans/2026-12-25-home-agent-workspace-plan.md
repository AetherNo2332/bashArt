# HomeAgent 样板实施计划（共享 `AgentWorkspace` + `/agent/*` 路由）

- 日期：2026-12-25
- 对应设计稿：[2026-12-25-home-agent-workspace-design.md](../specs/2026-12-25-home-agent-workspace-design.md)
- 基线：`pr55_checkout` @ `def2466f1`
- 前置约束：纯前端 `web/src` 改动，不改 Go/Node/SQL；不修改/不提交未跟踪的 `docs/superpowers/plans/2026-12-25-home-agent-entry-review-draft.md`；不主动 push / 开 PR。

> Windows PowerShell 5.1 提示：命令之间用 `;` 并检查 `$LASTEXITCODE`，不用 `&&`/`||`；所有命令在 worktree `C:\Users\13537\.gemini\antigravity\worktrees\bashart\pr55_checkout`（前端命令在 `web/`）执行。

---

## 阶段总览

| 阶段 | 目标 | 退出条件 |
| --- | --- | --- |
| Task 1 | 扩充 `AgentTransport`（`loadSession` / `getTrace`）与适配器实现 | `agent-capability-ports.test.ts` 通过，404/403 显式抛错 |
| Task 2 | 共享 hooks 与展示件彻底 store-aware（`useAgentData` / `useAgentConversation` / `useAgentPanelConfig` / `useAgentPanelStatus` / `AgentContextTrace` / `AgentSceneCapsules` / `AgentSkillLibraryModal`） | `blank` / `by-id` / `switchSession` / `rename` / `archive` / `refreshTrace` 单测绿；不写全局 store |
| Task 3 | 抽取 `AgentWorkspace` 内核，按真实能力门控 `AgentPanelSettings` / `AgentControls`，扩展 `AgentSessionSidebar`（rename/archive，可选 pin），`AgentPanel` 回归且接通 `onSelect` | `agent-panel.mount.test.tsx` / `agent-panel.connected.test.tsx` 全绿（含历史切换新用例） |
| Task 4 | 新增 `AgentPage` / `AgentPageHeader` / `AgentPageHost`，更新 `features/agent/index.ts`，删除 P0 `AgentHome*` 平行壳 | `agent-page.test.tsx` 全绿（含新建回填 URL 不断 SSE 用例）；全仓无 `AgentHomeConversation` 残留 |
| Task 5 | 新增 `/agent`、`/agent/new`、`/agent/:sessionId` 路由与 `AppShell` 独立分支（不挂浮窗），改造 `CreationHomeRoute` 与 `route-modules.ts`，更新 i18n | `route-paths.test.ts`、`creation-route.test.tsx`、`agent-route.test.tsx` 全绿 |
| Task 6 | 全套前端门禁 + 本地三进程联调验收 | `i18n:check` / `typecheck` / `guard` / `build` / `size` 全通过；本地实测记录边界 |

---

## Task 1：扩端口与真实适配器

**涉及文件**：
- `web/src/features/agent/api/ports.ts`
- `web/src/app/adapters/agent-capability-ports.ts`
- `web/src/app/adapters/agent-capability-ports.test.ts`

**步骤**：
1. 先核查 `web/src/capabilities/agent/` 的 `AgentManagementPort` 是否已有 `getSession` / `getSessionTrace` / `renameSession` / `archiveSession` 的精确签名（只读确认，不猜字段）。
2. 在 `ports.ts` 的 `AgentTransport` 增加两个可选方法：
   - `loadSession?(sessionId: string, signal?: AbortSignal): Promise<AgentSessionSnapshot>`
   - `getTrace?(sessionId: string, signal?: AbortSignal): Promise<{ stats: AgentTraceStats; rows: AgentTraceRow[] }>`
3. 在 `agent-capability-ports.ts` 抽出内部 `loadSessionSnapshot(sessionId, signal)`：
   - `openSession` 先 `listSessions` 选最近非归档会话，再调 `loadSessionSnapshot`；
   - `loadSession(sessionId, signal)` 若会话不存在或无权访问（404/403）必须抛出原错误，不吞成空快照；
   - `getTrace(sessionId, signal)` 调 `management.getSessionTrace(sessionId, signal)` 并经既有 `toSessionTrace` 映射；
   - 保持 `capabilities` 的 `{ available: false, permissionModes: [], skills: [], writeTools: [] }` 不变。
4. TDD 补测试：
   - `loadSession` 正常返回快照（非终态 run 带出，终态 run 不带出）；
   - `loadSession` 404/403 抛错；
   - `getTrace` 映射正确。
5. 运行：`bun test src/app/adapters/agent-capability-ports.test.ts`（在 `web/` 下）。

---

## Task 2：共享 hooks 与展示件 store-aware 化

**涉及文件**：
- `web/src/features/agent/hooks/use-agent-data.ts`
- `web/src/features/agent/hooks/use-agent-conversation.ts`
- `web/src/features/agent/hooks/use-agent-panel-config.ts`
- `web/src/features/agent/hooks/use-agent-panel-status.ts`
- `web/src/features/agent/ui/agent-context-trace.tsx`
- `web/src/features/agent/ui/agent-scene-capsules.tsx`
- `web/src/features/agent/ui/agent-skill-library-modal.tsx`
- 新增/更新测试：`src/features/agent/hooks/use-agent-data.test.tsx`、`src/features/agent/hooks/use-agent-conversation.store.test.tsx`

**步骤**：
1. 先写失败测试覆盖：
   - `useAgentData` 在 `mode: 'blank'` 时拉 `listModels`/`listSessions`，**不调 `openSession`、platform 下不调 `listSkills`**，写入注入 store 且不污染 `useAgentStore`；
   - `useAgentData` 在 `mode: 'by-id'` 且 `sessionId === store.getState().sessionId` 时**跳过 `loadSession`**；不同时调 `loadSession` 并更新消息/context/trace/run；
   - `useAgentData` 的 `loadSession` 404/403 时写入明确的 `dataError`（区分于静默空态）；
   - `useAgentConversation.switchSession(A → B → A)`：abort 旧 SSE/队列/审批请求、递增请求代际丢弃迟到响应、**不调 `cancelRun`**、非终态 run 自动续订 SSE；
   - `renameSession` / `archiveSession` 更新 `sessions` 投影，失败展示错误卡；
   - `refreshTrace()` 仅按需单次调用 `transport.getTrace`。
2. 最小实现：
   - `useAgentData` 全部改用 `useStore(store, selector)` + `store.getState()`，默认 `store = useAgentStore`、`mode = 'restore-latest'`；
   - `useAgentConversation` 增加 `switchSession`、`renameSession`、`archiveSession`、`refreshTrace`；确保 `switchSession` 与 `resetConversation` 共用一致的 abort / 代际清理函数（不漏旧请求）；
   - `useAgentPanelConfig(declaration, store?)`、`useAgentPanelStatus(store?)` 改为可选注入 `store`；
   - `AgentContextTrace` 改为纯 props `{ stats, rows, onBack, loading? }`；
   - `AgentSceneCapsules` / `AgentSkillLibraryModal` 接受可选 `store?: AgentStoreApi`。
3. 跑窄测确认全绿。

---

## Task 3：抽出 `AgentWorkspace` + 诚实能力门控 + 浮窗回归

**涉及文件**：
- 新增：`web/src/features/agent/ui/workspace/agent-workspace.tsx`
- 修改：
  - `web/src/features/agent/ui/agent-session-sidebar.tsx`（可选 `onRename` / `onArchive`，仅传 `onPin` 时渲染 pin 钮）
  - `web/src/features/agent/ui/agent-panel-settings.tsx`（`capabilities.permissionModes.length === 0` 隐藏权限段；`showSkills === false` 隐藏技能段、技能库钮与 header 计数）
  - `web/src/features/agent/ui/agent-controls.tsx`（`permissionModes.length === 0` 隐藏权限图标下拉钮）
  - `web/src/features/agent/ui/agent-panel.tsx`（薄壳化，内嵌 `AgentWorkspace`，接通 `onSelect → switchSession`、`onRename`、`onArchive`；移除 `onPin: () => undefined`）
  - `web/src/features/agent/ui/agent-panel-host.tsx`（增加可选 `store?: AgentStoreApi`，默认 `useAgentStore`）
  - `web/src/features/agent/messages/{zh-CN,en-US}.ts`（补充 rename / archive / 整页头部 / loadError 所需文案，执行 `bun run i18n:gen`）
  - 测试：`agent-panel.mount.test.tsx`、`agent-panel.connected.test.tsx`

**步骤**：
1. 核查 `agent-panel.mount.test.tsx` / `agent-panel.connected.test.tsx` 是否断言了技能/权限按钮在空态下的存在；如有，按「真实能力门控」同步澄清（仅保留真实契约断言，不削弱现有行为覆盖）。
2. 实现 `AgentWorkspace`，将 `chat` / `history` / `settings` / `trace` 视图切换、滚动区、`AgentMessageList`（含 `*:stream-error` → `retryRun()` 与 `retryText` 回填）、`AgentApprovalCard` 槽位（仅 `conversation.approval` 非空渲染）、`AgentComposer`（含队列托盘 / `sendMode` 切换 / `AgentControls` / `AgentContextRing`）集中到一处。
3. 在 `AgentWorkspace` 接入轨迹按需刷新：切到 `trace` 视图或 `runStatus` 刚进入终态时调用一次 `conversation.refreshTrace()`（无 `setInterval`）。
4. `AgentPanel` 回归测试跑绿，并新增用例断言浮窗侧栏点击历史项真正调用 `loadSession`。

---

## Task 4：新增整页薄壳 `AgentPage*` 并删除 P0 `AgentHome*`

**涉及文件**：
- 新增：
  - `web/src/features/agent/ui/agent-page-header.tsx`
  - `web/src/features/agent/ui/agent-page.tsx`
  - `web/src/features/agent/ui/agent-page-host.tsx`
  - `web/src/features/agent/ui/agent-page.test.tsx`
- 修改：`web/src/features/agent/index.ts`（导出 `AgentPageHost` / `AgentPageHostProps` / `AgentPageStart`，移除 `AgentHomeConversation*`）
- 删除：
  - `web/src/features/agent/ui/home/agent-home-conversation.tsx`
  - `web/src/features/agent/ui/home/agent-home-composer.tsx`
  - `web/src/features/agent/ui/home/agent-home-header.tsx`
  - `web/src/features/agent/ui/home/agent-home-conversation.test.tsx`
  - `web/src/features/agent/hooks/use-home-agent-conversation.ts`

**步骤**：
1. 先写 `agent-page.test.tsx` 覆盖设计稿 §5.1 第 3 条全部场景：
   - `start` 首发一次、StrictMode 不双发、拿到 `sessionId` 调 `onSessionCreated(sid)` 且紧接着传入同一 `sessionId` **不 abort SSE、不重拉快照**；
   - 无 `start` 直达 `/agent/new` 保持空白欢迎态不 POST；
   - `sessionId` 直达/刷新调用 `loadSession`；404 显示错误卡 + 返回新对话；
   - 队列托盘动作与 `queue/interject` 发送模式；
   - 模型/推理选择带入请求；
   - 设置视图隐藏假权限与假技能；
   - 轨迹视图读局部 store 且不污染 `useAgentStore`；
   - 账号切换清态并回调 `onExitHome`。
2. 实现 `AgentPageHeader`、`AgentPage`、`AgentPageHost`（内嵌 `AgentWorkspace`，`skillsEnabled={false}`）。
3. 删除 `ui/home/*` 与 `use-home-agent-conversation.ts`，并全仓搜索 `AgentHomeConversation` / `useHomeAgentConversation` 确认无残留引用。
4. 运行 `agent-page.test.tsx` 与 `agent-panel*.test.tsx` 全绿。

---

## Task 5：平级路由 `/agent/*`、`AppShell` 去浮窗与首页入口接线

**涉及文件**：
- `web/src/app/routes/route-paths.ts` / `route-paths.test.ts`
- `web/src/app/router.tsx`
- 新增：`web/src/app/routes/agent-route.tsx`、`web/src/app/routes/agent-route.test.tsx`
- 替换：`web/src/app/routes/home-agent-route.ts` / `.test.ts` → `web/src/app/routes/agent-start-state.ts` / `.test.ts`
- `web/src/app/routes/creation-route.tsx` / `creation-route.test.tsx`
- `web/src/app/routes/route-modules.ts`
- `web/src/app/layout/app-shell.tsx`

**步骤**：
1. 在 `route-paths.ts` 登记 `'/agent'` 与 `['/agent/', 'agent']`，游客白名单仍保持 `['/', '/create']`。
2. 在 `route-modules.ts` 用 `AgentPageHost` 替换 `AgentHomeConversation`（复用 `loadAgentProductionDeps` + `useAgentProductionPorts`），更新 `FEATURE_PAGES.agent`。
3. 在 `router.tsx` 的工作区 `children` 中添加 `agent`、`agent/new`（置于 `agent/:sessionId` 前）、`agent/:sessionId`。
4. 在 `app-shell.tsx` 增加 `isAgentPage` 分支：保留 `AppTopNav`，容器 `flex h-full min-h-0 flex-col overflow-hidden`，**不挂 `AgentPanelMount`**。
5. 实现 `agent-route.tsx`（**不给 `AgentPageHost` 加 `key={sessionId}`**）；`onSessionCreated` 用 `navigate('/agent/' + encodeURIComponent(sid), { replace: true })`（不带 state）。
6. 简化 `creation-route.tsx`：移除 `pending` 两态，门禁通过后直接 `navigate('/agent/new', { state: createAgentStart(prompt, accountScope) })`。
7. 跑 `route-paths.test.ts`、`creation-route.test.tsx`、`agent-route.test.tsx` 与 `src/features/creation/ui/creation-pages.mount.test.tsx`。

---

## Task 6：门禁与本地端到端验收

1. 在 `web/` 依次运行：
   - `bun run i18n:gen`（若有文案变更）
   - `bun run i18n:check`
   - `bun run typecheck`
   - `bun run guard`
   - `bun run build`
   - `bun run size`
   - 定向 `bun test`（汇总 Task 1–5 所有涉及测试文件，不跑无参全量）
2. 检查 `git status --short`：只含本批改动 + 原未跟踪 `*-review-draft.md`。
3. 启动/确认本地三进程（Web 5273 / Backend 8080 / Agent 18081），完成设计稿 §5.2 验收：
   - `/` 未登录发送留 `/` 且保留草稿；
   - `/` 登录后发送 → `/agent/new` → `/agent/:sid` 流式不断；
   - `/agent/:sid` 上按 `Ctrl/⌘+J` 无第二个 `platform/self` 浮窗；
   - F5 刷新停留在 `/agent/:sid` 并恢复历史；
   - 侧栏切换 / 重命名 / 归档 / 删除生效，切走不取消后台 run；
   - 切回 `/` 后浮窗正常打开且历史选择生效。
4. 记录实际验证边界（是否使用本地 mock 上游；不宣称外部上游 HTTP/TLS 或 PG 已验证）。
