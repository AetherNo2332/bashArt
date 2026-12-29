# 首页 Agent 输入 → 同页整页对话（方案 A）设计评审稿

- 日期：2026-12-25
- 基线：`pr55_checkout` @ `d4501ff00`（PR #55 worktree）
- 状态：**待评审，未实施**
- 范围：前端 `web/src` 接线 + Go `backend/assembly` 最小 `platform/self` 支持；不改 HTTP 路径、不改数据库结构

---

## 1. 目标与边界

### 1.1 目标结果

1. `/` 首页 Hero 输入框直接作为 Agent 输入框；输入后发送 = 开启一条 Agent 会话。
2. 登录门禁通过后，`/` **原地**切换为整页 Agent 对话界面；不新增路由、不改变 URL。发送后的界面类似参考图（消息流 + 底部输入器），而不是现有悬浮/停靠面板。
3. 首发才创建会话：空白 landing / 只输入不发送 / 未登录取消都不会产生 Agent 会话或消息；首条消息由服务端首次发送事务原子建会话。
4. 对话页可继续发送、流式接收、失败重试、运行中停止；"新建对话/返回"回到 landing，旧会话服务端保留。
5. 现有全局悬浮 Agent 面板完全不改：仍由 `Ctrl/⌘+J` 独立开合，仍走原来的全局单例 store；与首页对话页状态互不可见。

### 1.2 已选方案 A 的语义

- 仅 `/` 路由两态：`landing` ↔ `conversation`，状态只存在 `CreationHomeRoute` 内存中。
- 浏览器刷新 `/` 回到 landing；不把 `sessionId` 写进 URL，不做会话直达/分享。
- 浏览器后退会离开 `/`（不承担 landing↔conversation 历史导航）。
- 账号切换/退出：清空 pending start，卸载对话页，回到 landing；不把旧账号状态带入新账号。

### 1.3 架构约束（不得让渡）

1. **单一协议实现**：首发/续聊、幂等键、run id 发现、SSE 订阅与事件归约、断线对账、取消都复用 `features/agent` 现有的 `useAgentConversation` 与会话通道；首页不另写一套发送/SSE 逻辑。
2. **浮窗与页面面隔离**：现有 `AgentPanel` / `AgentPanelHost` / `AgentPanelChrome` / `AgentComposer` / `useAgentPanelLayout` / `useAgentPanelSurface` 不改造成"整页形态"；首页对话页是 `features/agent/ui/home/` 下的新页面面，使用页面局部 store 实例。
3. **业务页不持有 Agent 会话事实**：`features/creation` 只保留 landing 结构、Hero 草稿与登录门禁；不持有 `SessionID`、不 import `features/agent` 内部实现、不直接调会话接口。跨域接线只落 `app/`。
4. **无第二份协议/业务规则**：幂等键复用、SSE 归约、错误分类仍来自现有 agent 能力通道与 `agent-capability-ports`；不在首页重算模型能力或会话规则。
5. **声明驱动 + 唯一命名**：平台 Agent 的 `definitionId` 统一为后端默认定义 `platform.agent`；`configId` 仍为 `platform`，不改历史文档。
6. **无新 UI 库、无轮询、无第二主题**：沿用 Radix/shadcn、`lucide-react`、`--bc-*` token 与 i18n 单一内核；状态变化只消费 SSE，不新增 `setInterval` / 周期拉取。

### 1.4 P0 明确不做

- 不做附件上传、`@` 引用、`/` 技能、待发队列/插队、审批交互、模型选择器、推理/权限控件、上下文用量环、历史侧栏/历史会话恢复。
- 不改 `/create` 页面（`CreatePage` / `ThreadComposer` 保持现状）；不改 `/canvas`、`/drama` 等面板声明与接线。
- 不做首页对话草稿/未确认提交的跨刷新持久化；不做旧会话从 landing 恢复。
- 不新增后端 HTTP 合同、不新增表、不触碰数据库/驱动/PG。

---

## 2. 现状核查与实现阻塞

### 2.1 已经具备的接线

- 首页：`web/src/features/creation/ui/home-page.tsx` → `ui/landing/hero-composer.tsx`；当前发送走 `useCreationSession().submit` → `CreationPorts.submitGeneration`，而端口 `available=false`，实际只显示 generation/task/eventbus 占位文案，不会创建 Agent 会话。
- 统一 Agent 浮窗：`web/src/app/layout/app-shell.tsx` 在非画布路由全局挂载 `AgentPanelMount`（`PLATFORM_DECLARATION`），`features/agent/ui/agent-panel-host.tsx` 注册内置 config/adapter、运行 `useAgentData`（会 `openSession` 取该 scope 最近会话）与 `AgentPanel`；`Ctrl/⌘+J` 开关。
- 真实 Agent 通道已存在：
  - `web/src/capabilities/agent/adapter.ts`：会话列表/详情/消息/上下文/轨迹、`POST /agent/conversations/messages`、run 级 SSE、取消、审批、队列。
  - `web/src/app/adapters/agent-capability-ports.ts`：能力包 → `AgentPorts`/`AgentTransport`；显式/指纹幂等键、收到成功回执后轮换、SSE 映射、run 发现等。
  - 首发不需要先建会话：空 `sessionId` 时 wire body 不带 `session_id`，Node 首次发送事务里建会话并返回 `session_id`。
- 登录门禁：`web/src/app/routes/creation-route.tsx` 的 `useCreationSubmitGate`；`/` 是 `RequireAuth` 的游客白名单页（`route-guards.tsx:isGuestWorkspacePath`），未登录发送时打开全局登录弹窗并中止本次提交，当前草稿保留。

### 2.2 阻塞一：后端（Go）尚未开放 `platform/self`

证据（当前 worktree）：

- `backend/assembly/agentworker_catalog.go`：`agentWorkerScopeEnabled` 闭集仅 `asset`、`drama`、`drama_episode`，`platform` 返回 false；`serveAgentWorkerProfile` 据此返回 `scope_enabled=false`。
- `agent/src/management/service.ts:185-219`：首次发送解析 profile 后，`!profile.scope_enabled` 直接抛出 `AgentStoreError('invalid', 'scope is not enabled for the agent')`。因此前端接线完成后，首页发送仍会失败，必须同批补齐。
- 不能只把 `"platform"` 加入 `agentWorkerScopeEnabled`：
  - `serveAgentWorkerProfile` 会经 `agentWorkerToolScopeMatches` 把 `Scopes` 为空的跨 scope 工具列给 platform，违反平台助手"零业务工具"边界；
  - `agentworker_context.go` 的 `context/fetch` 是同一开关门控，会进入业务 context provider 路径；
  - `agentworker_tools.go` 的工具调用也依赖该开关与工具目录，应保持 platform 被拒绝。

**结论**：Phase 0 必须在 Go `assembly` 做 `platform/self` 的最小显式分支（见 §4.4），不改变其他 scope 行为。

### 2.3 阻塞二：平台默认定义命名漂移

- 后端/Node 默认定义为 `platform.agent`（`backend/assembly/agentworker_wiring.go:66`、`backend/assembly/agentworker_catalog.go:34`、`agent/src/management/config.ts:14`）。
- 前端静态声明、适配器与测试仍写 `platform.default`（共 13 处，见 §4.5）。虽然 `sendMessage` wire 当前不发送 `definitionId`，不影响立即请求，但会造成声明真源与后端不一致；本批统一改为 `platform.agent`（`configId` 仍为 `platform`；历史 PRD/recon 文档作为 legacy 记录不改）。

### 2.4 阻塞三（前端）：全局单例 store 不能给首页对话页直接用

- `useAgentConversation` 直接读写模块级单例 `useAgentStore`（selector 与 `useAgentStore.getState()` 多处）。
- 若首页直接挂同一 hook：
  - 首页消息/流式增量会串进悬浮面板，悬浮面板的 `useAgentData.openSession` 又可能覆盖首页的新会话；
  - 两个 hook 实例各自注册队列读取、run 订阅、发送副作用，会重复请求/重复订阅；
  - 现有 `AgentPanelHost` 挂载时还会用全局 store 打开最近会话，首页需要的是空白新会话。
- 若在首页另写发送/SSE 逻辑，则违反单一协议实现纪律。

**结论**：给 `useAgentConversation` 增加可选的 **store 注入**，首页用独立 store 实例；浮窗不传参继续使用全局单例（行为零变化）。

---

## 3. 总体接线

### 3.1 `/` 两态状态机（`app/routes/creation-route.tsx`）

```text
landing（CreationHomePage）
  │ 空草稿 → 发送不可用
  ├─ onRequireAuth() === false（未登录：弹登录框 / 取消）
  │     → 留 landing，草稿保留；不建 pending，不发请求
  └─ 门禁通过
        → app 生成 PendingStart { prompt, idempotencyKey, accountScope }
        → conversation（AgentHomeConversation）
              │ 挂载首发：startPrompt(prompt, { idempotencyKey })
              │   POST /agent/conversations/messages（无 session_id）
              │   回执 session_id → 页面局部 store 持有
              │   run 级 SSE → 消息流式渲染
              │ 续聊：同一局部 store 带 session_id 发送
              │ 停止：POST /agent/runs/{rid}/cancel
              └─ “新建对话/返回” → onExit → 清 pending → landing
```

- `PendingStart` 在进入 conversation 时生成一次并保持不变；`idempotencyKey` 用 `crypto.randomUUID()`（不可用时回退 `crypto.getRandomValues` 十六进制；不使用 `Math.random`）。
- `PendingStart.accountScope` 记录创建时的 `profile.user_id ?? ''`；`accountScope` 变化且与 pending 不一致时清 pending 回 landing，避免刚登录的 `'' → userId` 变化误清或旧账号串会话。
- 退出/新建只卸载页面 component / 清空页面局部 store；不调用 `cancelRun`，服务端已受理的 run 继续执行；本地 SSE 订阅与未完成请求在 unmount 清理中 abort。
- 每次从 landing 成功发送都会生成新的 `PendingStart`（新会话）；旧会话服务端保留，但 P0 不恢复。

### 3.2 Store 注入与隔离（`features/agent`）

1. `model/store.ts` 提取切片组合函数，导出：
   - `export type AgentStoreApi = StoreApi<AgentStoreState>`（vanilla store）
   - `export function createAgentStore(): AgentStoreApi`（每次新建独立实例）
   - `export const useAgentStore` 保持现有单例 API（`useAgentStore(...)`、`getState`、`setState`）与行为不变。
2. `use-agent-conversation.ts`：
   - 参数增加 `store?: AgentStoreApi`，默认 `useAgentStore`。
   - hook 内所有 selector 读取改为经传入 store 的订阅（Zustand `useStore(store, selector)`），所有写操作/读取当前状态改为 `store.getState()` / 对应 action，**不允许残留直接 `useAgentStore` 引用**。
   - 浮窗调用点不传 `store`，现有 `agent-panel.mount.test.tsx`、`agent-panel.connected.test.tsx` 作为回归守卫。
3. 首页页面局部 store：
   - `features/agent/hooks/use-home-agent-conversation.ts` 在 component 生命周期内创建 `useState(() => createAgentStore())`，卸载即丢弃。
   - 首页不调用 `useAgentData`（它会在挂载时 `openSession` 恢复最近会话并写入全局/局部 store）；首页初始状态天然为空会话，由首发创建新会话。
   - 页面面不调用 `useAgentPanelLayout` / `useAgentPanelSurface` / `useAgentPanelStatus` 等浮窗协作 hook，避免依赖浮窗布局/开合/全局偏好。
4. 首次发送入口：`useAgentConversation` 返回值增加窄动作：
   ```ts
   startPrompt(prompt: string, options: { idempotencyKey: string }): void
   ```
   复用现有内部发送管线（与 `send` 共用请求构建、错误卡、草稿恢复、run 发现、SSE 归属），仅把 prompt 与显式幂等键传进去；`send` 的既有行为不变。
5. 页面首发只触发一次：
   - `AgentHomeConversation` 挂载后由 effect 调用一次 `startPrompt(start.prompt, { idempotencyKey: start.idempotencyKey })`，以 `start.idempotencyKey` 作一次性标记，重渲染不重复发送。
   - 若发生重复挂载/重试，同一显式幂等键使后端返回同一会话/消息回执；客户端按 receipt 的 `messageId` 去重，不产生第二条用户消息或第二个会话。
6. 首发 pending 气泡：`start.prompt` 在回执前由页面投影为一条 pending 用户气泡；store 中出现回执对应的用户消息后撤下 pending；失败则显示错误卡并回填草稿（不留下"假成功"气泡）。
7. 首发失败与重试：
   - 走 `useAgentConversation` 既有错误处理：错误卡 + `retryText` 恢复草稿；同内容重试由能力通道既有指纹幂等键映射复用同一 key（同一提交成功前不轮换），服务端按 key 去重/重放。
   - 无适配器/端口不可用：明确错误卡，不伪造回复、不静默空白。
8. 网络中断：沿用现有 `getRun` 对账逻辑；终态按权威状态收尾，未终态显示连接断开提示与重试，不周期轮询。
9. 停止：运行中页面输入器显示停止钮，调用既有 `stopRun` → `cancelRun`；停止失败仍走错误卡，不改写本地消息为成功。

---

## 4. 模块设计

### 4.1 `features/creation`（只留 landing）

- `ui/home-page.tsx`
  - 新增 prop：`onStartAgentConversation?: (prompt: string) => void`（由 `app/routes/creation-route.tsx` 注入）。
  - `/` 不再使用 `useCreationSession` / `useComposer` / `CreationPorts`；只保留 greeting、Hero 输入、最近画布、footer 与 `appearance` 等 landing 内容。
  - 移除 Hero 下的 generation/task/eventbus 占位提示。
- `ui/landing/hero-composer.tsx`
  - 保留现有视觉外壳：`SpotlightSurface` → `InputBezel` → `PromptInput` → `PromptInputTextarea` + 发送按钮。
  - 移除模式下拉（image/video/text/agent）、模型下拉、报价占位与占位提示；只保留文本输入 + 发送按钮。
  - `Enter` / 点击按钮提交；`Shift+Enter` 换行；IME 组合输入不误触发。空草稿禁用发送。
  - 发送按钮调 `useHomeAgentEntry` 的 `submit`。发送成功后由 app 切换到 conversation，landing 自然卸载（草稿清空）。
- 新增 `hooks/use-home-agent-entry.ts`
  - 持有本地草稿 `draft` 与 `submitting`（防连点）；
  - `submit()`：`normalizePrompt(draft)` 非空 → `await onRequireAuth?.()`；返回 false 时保留草稿并留在 landing；返回 true 调用 `onStartAgentConversation(prompt)`。
- `messages/{zh-CN,en-US}.ts`
  - 更新 Hero 文案/占位符（如需要新 key）；删除或保留仅在别处使用的旧占位 key（由 i18n codegen 检查未用 key/缺失 key）；保持两种语言同步。
- `/create` 的 `CreatePage`、`ThreadComposer`、`use-creation-session.ts`、`model/ports.ts` 保持不变。

### 4.2 `features/agent`（新增页面面，浮窗不动）

新增文件：

- `hooks/use-home-agent-conversation.ts`
  - 入参 `{ ports: AgentPorts; start: AgentHomeStart }`。
  - 创建页面局部 `createAgentStore()`；确保内置注册已执行（`registerBuiltinAgentPanelAdapters()` / `registerBuiltinAgentPanelConfigs()`，幂等，不依赖全局 `AgentPanelHost` 是否已挂载）；
  - 调用 `useAgentConversation({ ports, adapter: getAgentPanelAdapter('platform'), declaration: platformPanelDeclaration, scopeId: 'self', store })`；
  - 挂载后一次性调用 `startPrompt(start.prompt, { idempotencyKey: start.idempotencyKey })`；
  - 返回页面需要的窄状态/动作：`messages`、`draft`、`setDraft`、`send`、`stopRun`、`running`、`stopping`、`sending`、`connected`、`runStatus`、`toggleReasoning`、`expandedReasoning`、`startPrompt` 等；不暴露 store 实例或 `sessionId` 给 UI 外部。
- `ui/home/agent-home-conversation.tsx`
  - 门面组件，props：
    ```ts
    export interface AgentHomeStart {
      prompt: string
      idempotencyKey: string
    }
    export interface AgentHomeConversationProps {
      ports: AgentPorts
      start: AgentHomeStart
      onExit: () => void
    }
    ```
  - 不接收 `sessionId` / `owner` / `userId` / `scope`；内部固定使用 `platform/self` + `platform.agent`（经现有 `platformPanelDeclaration` + platform adapter）。
  - 布局：`flex h-full min-h-0 flex-col`，位于 AppShell 顶栏之下的 `main` 区域；顶部 `AgentHomeHeader`，中间消息滚动容器，底部 `AgentHomeComposer`。
  - 消息渲染**直接复用现有 `AgentMessageList`**（纯 props，无任何 store/hook 依赖；全应用唯一消息列表），页面只包裹居中滚动容器与空态；不复制第二份消息气泡/工具/错误/Markdown 渲染。
  - 错误重试：`AgentMessageList` 的 `onRetryMessage` 把 `retryText` 回填到草稿并聚焦输入器（与浮窗当前行为一致），用户在输入器再次发送；不自动重复扣费/提交。
- `ui/home/agent-home-header.tsx`
  - 左侧标题（平台 Agent / 首页助手文案 key），右侧"新建对话/返回"按钮（调 `onExit`）；执行中可显示轻量状态文本/停止提示，不接入浮窗拖拽、停靠、缩放、关闭 X、设置、历史、轨迹、Skills 等 chrome。
- `ui/home/agent-home-composer.tsx`
  - 页面专属输入器：自适应高度 textarea + 发送/停止按钮；只用 `conversation.draft / setDraft / send / stopRun / running / stopping / sending / canSubmit / connected`。
  - `Enter` 发送、`Shift+Enter` 换行、IME 组合保护；空输入/未连接/发送中禁用；运行中显示停止按钮。
  - 不接附件、`@`/`/` 候选、队列/插队、模型选择、推理/权限控件、上下文环；视觉/文案与现有页面对齐，全部文案走 i18n key。
- `ui/home/agent-home-conversation.test.tsx`（行为测试，见 §6）。
- `messages/{zh-CN,en-US}.ts`：新增页面面文案（标题、新建/返回、输入占位、发送/停止、连接/错误/空态等）；无硬编码中文，不写模块级 `translate()`。

修改文件：

- `model/store.ts`：增加 `createAgentStore()` 与 `AgentStoreApi` 类型（§3.2）。
- `hooks/use-agent-conversation.ts`：store 注入 + `startPrompt` 动作（§3.2）；浮窗默认路径零行为变化。
- `index.ts`：门面导出 `AgentHomeConversation` 组件与 `AgentHomeConversationProps` / `AgentHomeStart` 类型；不导出 `createAgentStore`、内部 hooks 或浮窗私有类型。
- `model/configs/platform.ts`、`model/run-request/platform.ts`：`definitionId` / `agentDefinitionId` 改为 `platform.agent`。
- `model/panel-config.test.ts`、`ui/agent-panel.connected.test.tsx`：同步命名 fixture。

### 4.3 `app/` 装配层（唯一跨域接线处）

- `routes/creation-route.tsx`
  - `CreationHomeRoute` 持有 `pendingAgentStart: PendingStart | null`；保留 `useCreationSubmitGate`；
  - 读取 `useIdentitySession()` 的 `accountScope`，按 §3.1 规则检测变化清 pending；
  - landing：渲染 `<CreationHomePage ... onStartAgentConversation={...} />`；回调生成 `PendingStart`（prompt 去空白 + 新 `idempotencyKey` + 当前 accountScope）并 set state；
  - conversation：渲染 `route-modules.ts` 提供的 `AgentHomeConversation`（已注入真实 `AgentPorts`），`start={pendingAgentStart}`、`onExit={() => setPendingAgentStart(null)}`；
  - 仍在 `/` 同一路由、同一 `AppShell` 顶栏之下切换，不改变 URL。
- `routes/route-modules.ts`
  - 抽取现有 `AgentPanelHost` 的生产端口构建逻辑为共享 helper（`useIdentitySession` → `accountScope` → `createAgentCapabilityPorts(appAgentAdapter, { accountScope, skills })`），让 `AgentPanelHost` 与新的 `AgentHomeConversation` 共用，避免两份能力端口装配。
  - 新增 `export const AgentHomeConversation = componentFrom<'agent', AgentHomeConversationProps>('agent', ...)`：动态加载 `agent-runtime` / `skills-runtime` / `agent-capability-ports` 与 `features/agent` 页面组件，支持 `props.ports` 覆盖（测试注入 fake ports，口径同 `AgentPanelHost`）。
  - 加入 `FEATURE_PAGES.agent` 预加载清单；可在 landing Hero 聚焦/悬停时预热该 chunk（可选，不阻塞主链）。
- `layout/app-shell.tsx`
  - 仅将 `PLATFORM_DECLARATION.definitionId` 从 `platform.default` 改为 `platform.agent`；结构、挂载点、`Ctrl/⌘+J` 行为不变；全局 `AgentPanelMount` 继续常驻 `/`，与首页页面面通过独立 store 共存。
- `adapters/agent-capability-ports.ts`：逻辑不改；仅相关测试 fixture 命名同步（如涉及）。

### 4.4 后端 Phase 0：Go 侧最小 `platform/self` 支持

目标：让 `platform/self` 成为**纯文本、零业务工具、零业务上下文**的合法 Agent scope；不改 HTTP 路由/响应形状；Node 侧预期无需改代码。

1. `backend/assembly/agentworker_catalog.go` — `serveAgentWorkerProfile`
   - 保留现有认证、委托 owner 校验、owner active 校验、文本模型目录筛选逻辑。
   - `scope.type == "platform"` 时不再走 `agentWorkerScopeEnabled` 业务闭集，改为显式判断：
     - `scope.id == "self"`：`scope_enabled = true`，`tools = []`（**不遍历 catalog**），`models` 仍为当前启用的 `capability=text` 模型去重列表；
     - `scope.id != "self"`：`scope_enabled = false`，`tools = []`（fail-closed，让 Node 按现有逻辑报 `invalid`）；
   - owner 非 active/未知返回现有 inactive profile（owner_active=false, scope_enabled=false, models=[], tools=[]）。
2. `backend/assembly/agentworker_context.go` — `serveAgentWorkerContextFetch`
   - 在认证/委托人/owner active 校验之后、调用任何 context provider 之前增加 `platform` 分支：
     - `scope.type == "platform" && scope.id == "self"`：
       - 非空 `selections` → `400 invalid`（平台 scope 不接受业务选择，避免未来误读业务数据）；
       - 空 `selections` → `200 { providers: [] }`，**不遍历 `h.contextProviders`**；
     - `scope.type == "platform" && scope.id != "self"` → `403 scope_not_enabled`。
3. `backend/assembly/agentworker_tools.go`
   - 不改逻辑：因不将 `"platform"` 加入 `agentWorkerScopeEnabled`，现有 `tools/invoke` 分支仍返回 `403 scope_not_enabled`；叠加 profile 返回 `tools=[]` 的双层防御。补充测试断言。
4. Go 定向测试
   - `agentworker_catalog_test.go`：`platform/self` → owner_active=true、scope_enabled=true、仅文本模型、tools JSON 为 `[]` 且不泄露 catalog 中跨 scope 工具；`platform/other` → scope_enabled=false、tools=[]；owner inactive → 全 false/空；认证/委托错误仍拒绝。
   - `agentworker_context_test.go`：`platform/self` 空 selections → `providers=[]` 且注入的业务 provider 调用次数为 0；非空 selections → 400 invalid 且 provider 0 次；`platform/other` 或伪造 owner → 403。
   - `agentworker_tools_test.go`：`platform/self` 工具调用被 `scope_not_enabled` 拒绝，provider 0 次。
5. Node 侧：不改协议/表/调度；`resolveSendWireDefaults` 已能消费 profile；默认定义已是 `platform.agent`。若本地 smoke 暴露缺口再按最小改动补测试，不先改 Node。

### 4.5 命名对齐（`platform.default` → `platform.agent`）

仅改 `web/src` 代码与测试中的 13 处引用（`configId` 保持 `platform`）：

- `web/src/features/agent/model/configs/platform.ts`（declaration `definitionId` 与 config `agentDefinitionId`）
- `web/src/features/agent/model/run-request/platform.ts`（`buildPlatformRequest.definitionId`）
- `web/src/app/layout/app-shell.tsx`（`PLATFORM_DECLARATION.definitionId`）
- `web/src/features/agent/model/panel-config.test.ts`
- `web/src/features/agent/ui/agent-panel.connected.test.tsx`
- `web/src/app/adapters/agent-capability-ports.test.ts`

历史设计/侦察文档（PRD、recon）保持 legacy 记录，不追改。

---

## 5. 页面面 UI 规格（`AgentHomeConversation`）

- 位置：`AppShell` 顶栏下的 `main` 区域，占满可用高度；`/` 不再是 landing 时由 `CreationHomeRoute` 直接渲染该组件。
- 结构：
  - 顶部细栏 `AgentHomeHeader`：标题 + "新建对话/返回"（调 `onExit`）；不出现浮窗拖拽手柄、停靠/缩放/关闭 X、设置、历史、轨迹等控件。
  - 中间滚动区 `flex-1 min-h-0 overflow-y-auto`，内部居中列（最大宽约 760px，具体对齐现有页面 token）；空态显示简短提示（无假消息）；有消息时复用 `AgentMessageList`：用户气泡右对齐、助手 Markdown 流式/工具/错误/重试渲染均由现有列表组件提供。
  - 底部输入器 `AgentHomeComposer`：居中列、贴底、自适应高度 textarea；发送/停止按钮状态与 `aria-busy` / `aria-label` 完整；运行中输入可编辑（停止按钮替代发送），空草稿禁用。
- 视觉/主题：只用 `web/src/styles.css` 的 `--bc-*` token、`shared/ui` 原语、`lucide-react`；不引入 AntD、不建第二套主题、不硬编码中文（全部走 i18n key）。
- 可访问性：焦点管理（进入对话页后焦点落输入器；新消息到达不抢焦点）、`aria-live`/`aria-busy`、`prefers-reduced-motion` 友好（沿用现有动效 token）。
- 错误态：
  - 首发失败：显示错误卡（诊断来自服务端/网络分类），草稿恢复；不显示假助手回复。
  - SSE 中断：先 `getRun` 对账；终态按真实状态收尾；未终态展示中断提示与重试入口（重新建立订阅），不造 terminal。
  - 连接不可用/端口 unavailable：输入器禁用并给出明确错误卡，不调用假成功。

---

## 6. 测试与验收

### 6.1 前端窄测（按域执行，不跑无参全量）

- `features/creation`：
  - 空草稿不触发 `onStartAgentConversation`；提交前先走 `onRequireAuth`；
  - `onRequireAuth` 返回 false（未登录/取消登录）保留草稿、不触发回调、不渲染 conversation；
  - 通过后回调收到 trim 后 prompt；`/` 不再渲染模式/模型/报价/占位提示；
  - `/create` 原有 `creation-pages.mount.test.tsx` 回归通过。
- `app/routes/creation-route`：
  - landing 提交 → 生成一次 `PendingStart { prompt, idempotencyKey, accountScope }` → 渲染 `AgentHomeConversation`；`onExit` 清 pending 回 landing；
  - `accountScope` 变化清 pending；非 `/` 路由不触发该两个态；URL 保持 `/`；
  - `AppShell` 在 `/` 仍挂载全局悬浮面板（结构未变），与页面面互不干扰。
- `features/agent`：
  - `createAgentStore()` 实例独立：在页面局部 store 上发消息/流式更新不会改动 `useAgentStore` 单例；全局浮窗现有挂载/connected 测试不传 store 全绿；
  - `AgentHomeConversation`（fake `AgentTransport` + fake ports）：
    - 首发 `startPrompt` 以空 `sessionId` 发送，带显式幂等键；回执 `session_id` 写入局部 store 并用于续聊；
    - 回执前显示 pending 用户气泡，回执后按 `messageId` 去重不重复显示；
    - 处理 `text_delta` / `tool_call` / `tool_result` / `terminal` 事件归约并渲染；SSE 中断触发 `getRun` 对账，不伪造终态；
    - 首发失败显示错误卡、回填草稿，同内容重试复用同一幂等键；空回复/未连接不伪造成功；
    - 运行中停止调用 `cancelRun`；退出/新建触发 `onExit` 且不调用取消；
    - 重渲染不重复调用首发；挂载/卸载、重复挂载场景同一 `PendingStart` 不产生新会话；
    - 页面面不引用浮窗 layout/chrome/composer/store 单例（组件测试 + 守卫）。
- 命令（在 `web/` 下）：
  - `bun test <上述具体测试文件列表>`
  - `bun run i18n:gen` → `bun run i18n:check`
  - `bun run typecheck`
  - `bun run guard`
  - `bun run build`
  - `bun run size`（前端产物体积对比；首页移除控件、增加页面面，记录变化）

### 6.2 后端定向测试（在 `backend/` 下）

- `go test ./assembly -run 'TestAgentWorker(Profile|ContextFetch|Tools)' -count=1`（新增 platform 用例跑绿，现有 asset/drama scope 与工具/上下文用例不回归）。
- 变更不涉及 SQL/迁移/DB，无需 PG；若实施中触碰任何 store/迁移，必须按 AGENTS.md 追加真实 PostgreSQL 验证。

### 6.3 本地无 Docker 端到端验收（必须）

使用现有本地实例（Web `5273` / Backend `8080` / Agent `18081`，SQLite + memory Redis）：

1. Go 改动后停 `8080`，在 worktree 重建 `.local/bashart-server.exe` 并重启；Node 不改则保持 `18081`。
2. 准备测试账号与至少一个启用的文本逻辑模型渠道（当前 handoff 待办：建账号/配渠道）。
3. 浏览器（`curl.exe --noproxy "*"` 或直接浏览器）访问 `http://127.0.0.1:5273/`：
   - 未登录点发送：弹登录框；取消后草稿仍在、无 Agent 会话产生。
   - 登录后输入并发送：Network 观察 `POST /api/agent/conversations/messages`（无 `session_id`）返回 `session_id`，随后 run SSE；`/` 原地切整页对话，用户消息与助手流式回复出现，无轮询请求。
   - 仅打开首页不发送：`GET /api/agent/sessions?scope_type=platform&scope_id=self` 无新增。
4. 点"新建对话/返回"回 landing；再次发送创建新 `session_id`，旧会话仍在服务端列表；刷新 `/` 回 landing。
5. 回归悬浮面板：`Ctrl/⌘+J` 开关、原有历史/消息不串入首页会话；退出首页对话不取消后台 run。
6. 模型渠道不可用时：首页对话页显示明确错误卡，不出现假回复/静默空白。

---

## 7. 建议实施顺序

| 阶段 | 内容 | 退出条件 |
| --- | --- | --- |
| Phase 0 | Go `platform/self` 最小分支 + 定向测试（profile/context/tools） | 后端单测绿；platform 零工具/零 provider；Node 首发送不再被 `scope_enabled` 拒绝 |
| Phase 1 | `createAgentStore()` + `useAgentConversation` store 注入/`startPrompt`；`platform.agent` 命名对齐；浮窗回归 | 浮窗既有测试全绿；独立 store 可驱动 fake 首发/SSE；`web/src` 无 `platform.default` |
| Phase 2 | `AgentHomeConversation` 页面面（header/list/composer）+ creation landing 接线 + `creation-route`/`route-modules` 装配 + i18n | `/` landing→对话→新建回 landing 闭环；类型/守卫/构建/i18n 通过 |
| Phase 3 | 失败/重试/停止/账号切换/重复挂载加固；本地三进程真实渠道 e2e；记录边界与遗留 | §6 全部验收通过；报告浮窗未改动、旧会话不恢复 |

---

## 8. 文件改动清单

```text
backend/assembly/
  agentworker_catalog.go
  agentworker_context.go
  agentworker_catalog_test.go
  agentworker_context_test.go
  agentworker_tools_test.go

web/src/features/creation/
  ui/home-page.tsx
  ui/landing/hero-composer.tsx
  hooks/use-home-agent-entry.ts          (new)
  messages/zh-CN.ts
  messages/en-US.ts
  ui/creation-pages.mount.test.tsx       (update / add home-entry cases)

web/src/features/agent/
  model/store.ts                         (createAgentStore)
  model/configs/platform.ts              (platform.agent)
  model/run-request/platform.ts          (platform.agent)
  model/panel-config.test.ts
  hooks/use-agent-conversation.ts        (optional store + startPrompt)
  hooks/use-home-agent-conversation.ts   (new)
  ui/home/agent-home-conversation.tsx    (new)
  ui/home/agent-home-header.tsx          (new)
  ui/home/agent-home-composer.tsx        (new)
  ui/home/agent-home-conversation.test.tsx (new)
  ui/agent-panel.connected.test.tsx      (fixture name)
  messages/zh-CN.ts
  messages/en-US.ts
  index.ts                               (facade export)

web/src/app/
  routes/creation-route.tsx
  routes/route-modules.ts                (shared ports helper + AgentHomeConversation wrapper/preload)
  layout/app-shell.tsx                   (definitionId naming only; structure unchanged)
  adapters/agent-capability-ports.test.ts (fixture name)

docs/  — 本设计稿；历史 PRD/recon 不改
```

---

## 9. 评审需确认点（正文已按推荐写入）

1. **Store 注入方案**：同意 `useAgentConversation` 增加可选 `store` 参数（默认全局单例不变），首页用 `createAgentStore()` 的页面局部实例隔离浮窗状态吗？
2. **P0 裁剪**：首页对话 P0 仅文本流 + 错误重试 + 停止 + 续聊 + 新建返回 landing；不做历史侧栏、附件、技能、审批、队列、模型选择等，是否确认？
3. **后端 Phase 0 同批**：是否把 Go `platform/self` 最小支持与命名 `platform.agent` 对齐放同批实施（否则首页发送不可用）？
4. **旧会话与退出语义**：退出/刷新首页不恢复旧会话、不取消服务端 run，是否确认？
