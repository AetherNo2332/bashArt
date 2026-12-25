# 首页 Agent 输入 → 同页整页对话 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `/` 首页 Hero 输入框成为 Agent 输入：登录门禁通过后首条消息原地切换为整页对话界面，惰性创建 `platform/self` Agent 会话，同时现有悬浮面板与全局状态完全不受影响。

**Architecture:** `app/routes/creation-route.tsx` 持有 landing ↔ conversation 两态与 `PendingStart`；`features/agent` 通过可注入 store 的既有 `useAgentConversation` 提供页面局部会话控制器，在 `ui/home/` 提供独立整页面；Go `assembly` 增加 `platform/self` 最小安全 profile/context 支持并拒绝工具；前端声明统一为 `platform.agent`。

**Tech Stack:** React 19 + TypeScript strict + Zustand + TanStack Query + Vite，Bun 测试；Go assembly 测试；本地无 Docker 实例（Web 5273 / Backend 8080 / Agent 18081）。

**Spec:** `docs/superpowers/specs/2026-12-25-home-agent-entry-design.md`

## Global Constraints

- 仓库根：worktree `C:\Users\13537\.gemini\antigravity\worktrees\bashart\pr55_checkout`；Windows PowerShell 5.1，不要使用 `&&` / `||`。
- 只跑窄测试：前端按具体测试文件 `bun test <files>`；后端 `go test ./assembly -run '<pattern>' -count=1`；禁止无参全量 `go test ./...` 或 `bun test`。
- 不新增 UI 依赖、后端 HTTP 路径、数据库表或迁移；不触碰 PG/Redis。
- 前端只用 `web/src/styles.css` 的 `--bc-*` token、`shared/ui` 原语、`lucide-react`；禁止 AntD、第二套主题、第二套 i18n、模块级 `translate()`、硬编码中文、周期轮询。
- i18n 新增/修改 key 必须同时更新 `messages/zh-CN.ts` 与 `messages/en-US.ts`，随后运行 `bun run i18n:gen`；无硬编码中文。
- 命名：前端 `definitionId` / `agentDefinitionId` 统一为 `platform.agent`；`configId` 保持 `platform`；历史文档不改。
- 不修改现有浮窗 `AgentPanel` / `AgentPanelHost` / `AgentPanelChrome` / `AgentComposer` 的行为与样式；`app-shell.tsx` 只改 `definitionId` 常量值。
- 测试/源码标识符不带波次标签（`W0`–`W5` 等）；提交信息格式 `<type>(<scope>): <业务模块> - <变更摘要>`。
- 不改动 worktree 中已有的未跟踪草案 `docs/superpowers/plans/2026-12-25-home-agent-entry-review-draft.md`，不要把它加入 git。

## Review Focus

- 未登录访客点发送后关闭/取消登录框：草稿必须保留、不得生成 `PendingStart` 或发任何请求；登录成功后再次发送才切页。
- 对话页活跃时账号切换/退出：旧 `PendingStart` 必须被清掉回 landing，不得把旧会话状态带给新账号。
- 首发 `POST` 响应丢失或网络失败后同内容重试：显式 `idempotencyKey` 必须保留并复用，服务端只产生一个会话/一条消息，不重复显示用户气泡。
- SSE 中途断开且 `getRun` 返回非终态：显示连接中断与重试，不伪造 terminal、不重复追加助手文本、不引入周期轮询。
- 后端安全隔离：`platform/self` 只允许空 `selections`、零业务工具、零 context provider 调用；错误 `scope.id`、跨 scope 工具、非 active owner 一律 fail-closed。

---

## Task 0: 提交已批准的设计稿与本计划

**Files:**
- Commit: `docs/superpowers/specs/2026-12-25-home-agent-entry-design.md`（已存在）
- Commit: `docs/superpowers/plans/2026-12-25-home-agent-entry-implementation-plan.md`（本文件）

**Interfaces:**
- Consumes: 已通过用户确认的方案 A 设计
- Produces: 后续任务可追溯的 spec/plan 基线提交

- [ ] **Step 1: 确认只暂存这两份文档**

Run:
```powershell
git status --short
```
Expected: 看到 `docs/superpowers/specs/...` 与 `docs/superpowers/plans/...implementation-plan.md`；不要暂存 `...review-draft.md`。

- [ ] **Step 2: 提交设计稿与计划**

```powershell
git add docs/superpowers/specs/2026-12-25-home-agent-entry-design.md docs/superpowers/plans/2026-12-25-home-agent-entry-implementation-plan.md
git commit -m "docs(agent): home-agent-entry - 冻结首页 Agent 输入整页对话设计稿与落地计划"
```

---

## Task 1: Go `platform/self` profile 最小支持（零业务工具）

**Files:**
- Modify: `backend/assembly/agentworker_catalog.go:467-486`（`serveAgentWorkerProfile` 的 scope 判定与工具收集）
- Test: `backend/assembly/agentworker_catalog_test.go`（新增 `TestAgentWorkerProfile_PlatformSelfHasNoBusinessTools`）

**Interfaces:**
- Consumes: 现有 `agentWorkerScopeEnabled`、`agentWorkerToolScopeMatches`、`serveAgentWorkerProfile` 的 owner/delegation 校验与文本模型筛选
- Produces: `POST /internal/platform/agent/v1/profile` 对 `{owner_user_id, scope:{type:"platform", id:"self"}}` 返回 `owner_active=true, scope_enabled=true, models=[文本模型], tools=[]`；`scope.id != "self"` 返回 `scope_enabled=false, tools=[]`

- [ ] **Step 1: 写失败测试**

在 `backend/assembly/agentworker_catalog_test.go` 追加（复用现有 `newAgentWorkerTestEnv` / `env.profile` 与 `toolapi` 夹具；`agentWorkerTestConfig{}` 默认提供 2 个文本模型）：
```go
func TestAgentWorkerProfile_PlatformSelfHasNoBusinessTools(t *testing.T) {
	crossScope := toolapi.Spec{
		Name: "test.tool.cross", Version: 1, Surfaces: []string{"agent"},
		InputSchema: agentWorkerTestInputSchema(), Write: false,
		Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none"},
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{toolSpecs: []toolapi.Spec{crossScope}})

	wire := env.profile(agentWorkerTestOwner, "platform", "self")
	if !wire.OwnerActive || !wire.ScopeEnabled {
		t.Fatalf("platform/self owner_active=%v scope_enabled=%v, want true/true", wire.OwnerActive, wire.ScopeEnabled)
	}
	if len(wire.Tools) != 0 {
		t.Fatalf("platform/self returned business tools: %+v", wire.Tools)
	}
	if len(wire.Models) != 2 {
		t.Fatalf("platform/self models = %+v, want 2 text models", wire.Models)
	}

	rec := env.do(agentgateway.PlatformBasePath+"/profile", env.headers(agentWorkerTestOwner),
		map[string]any{"owner_user_id": agentWorkerTestOwner, "scope": map[string]any{"type": "platform", "id": "self"}})
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw["tools"]) != "[]" {
		t.Fatalf("platform/self tools JSON = %s, want []", raw["tools"])
	}

	wrong := env.profile(agentWorkerTestOwner, "platform", "other")
	if !wrong.OwnerActive || wrong.ScopeEnabled || len(wrong.Tools) != 0 {
		t.Fatalf("platform/other owner_active=%v scope_enabled=%v tools=%d, want true/false/0", wrong.OwnerActive, wrong.ScopeEnabled, len(wrong.Tools))
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run:
```powershell
cd backend
go test ./assembly -run 'TestAgentWorkerProfile_PlatformSelfHasNoBusinessTools' -count=1
```
Expected: FAIL；`platform/self` 当前 `scope_enabled=false` 且/或泄漏工具。

- [ ] **Step 3: 实现显式 platform profile 分支**

在 `serveAgentWorkerProfile`（模型筛选之后）替换 `scopeEnabled := agentWorkerScopeEnabled(scope.Type)` 与工具收集判断：
```go
scopeEnabled := false
switch scope.Type {
case "platform":
	scopeEnabled = scope.ID == "self"
default:
	scopeEnabled = agentWorkerScopeEnabled(scope.Type)
}
tools := make([]agentWorkerToolView, 0)
if scopeEnabled && scope.Type != "platform" && h.catalog != nil {
	// existing catalog loop unchanged
}
```
不要修改 `agentWorkerScopeEnabled` 本身；保持 owner/delegation、模型目录读取、inactive profile 逻辑不变。

- [ ] **Step 4: 运行测试确认通过**

Run:
```powershell
go test ./assembly -run 'TestAgentWorkerProfile' -count=1
```
Expected: PASS（新增用例与既有 profile 用例全绿）。

- [ ] **Step 5: 提交**

```powershell
git add backend/assembly/agentworker_catalog.go backend/assembly/agentworker_catalog_test.go
git commit -m "feat(agent): agent-worker - 开放 platform/self profile 且不暴露业务工具"
```

---

## Task 2: Go `platform/self` context 空结果 + 工具调用拒绝

**Files:**
- Modify: `backend/assembly/agentworker_context.go:118-139`（owner active 校验之后、构建 turn 之前）
- Test: `backend/assembly/agentworker_context_test.go`（新增 `TestAgentWorkerContextFetch_PlatformSelfIsIsolated`）
- Test: `backend/assembly/agentworker_tools_test.go`（在 `TestAgentWorkerTools_ControlOwnerScopeAndArgGates` 内新增 platform 子用例；不改工具 handler）

**Interfaces:**
- Consumes: Task 1 的 platform/self 合法边界；现有 `agentWorkerContextFetchResponse` 类型
- Produces: `POST /internal/platform/agent/v1/context/fetch` 对 `platform/self` 空 selections 返回 `{"providers":[]}` 且不调用任何 context provider；非空 selections 返回 `400 invalid`；`platform/other` 返回 `403 scope_not_enabled`；`tools/invoke` 对 platform 仍返回 `403 scope_not_enabled`

- [ ] **Step 1: 写失败测试**

在 `agentworker_context_test.go` 追加：
```go
func TestAgentWorkerContextFetch_PlatformSelfIsIsolated(t *testing.T) {
	provider := &agentWorkerTestContextProvider{name: "gate.provider", requirement: agentcontextapi.Optional}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{contextProviders: []agentcontextapi.Provider{provider}})
	path := agentgateway.PlatformBasePath + "/context/fetch"

	wire := env.contextFetch(agentWorkerTestOwner, agentWorkerContextBody(agentWorkerTestOwner, "platform", "self", nil))
	if len(wire.Providers) != 0 {
		t.Fatalf("platform/self providers = %+v, want []", wire.Providers)
	}

	withSelection := agentWorkerContextBody(agentWorkerTestOwner, "platform", "self",
		[]map[string]any{{"id": "s1", "kind": "asset_image", "ref": "asset-1"}})
	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner), withSelection), http.StatusBadRequest, "invalid")

	wrongScope := agentWorkerContextBody(agentWorkerTestOwner, "platform", "other", nil)
	requireAgentWorkerError(t, env.do(path, env.headers(agentWorkerTestOwner), wrongScope), http.StatusForbidden, "scope_not_enabled")

	if calls, _ := provider.snapshot(); calls != 0 {
		t.Fatalf("platform context leaked into business provider: calls=%d", calls)
	}
}
```
在 `agentworker_tools_test.go` 的 `TestAgentWorkerTools_ControlOwnerScopeAndArgGates` 中，紧跟 `unknown_scope_type` 子用例追加：
```go
t.Run("platform_scope_never_enabled", func(t *testing.T) {
	expectNoCall(t, "platform_scope", func(b map[string]any) {
		b["scope"] = map[string]any{"type": "platform", "id": "self"}
	}, http.StatusForbidden, "scope_not_enabled")
})
```

- [ ] **Step 2: 运行测试确认失败**

```powershell
go test ./assembly -run 'TestAgentWorkerContextFetch_PlatformSelfIsIsolated' -count=1
```
Expected: FAIL（当前 platform 被 `scope_not_enabled` 拒绝或进入业务 provider）。

- [ ] **Step 3: 实现 platform context 分支**

在 `serveAgentWorkerContextFetch` 中 principal/owner active 校验之后、构造 `turn` 之前插入（`selections` 已在上方完成长度/字段校验）：
```go
if scope.Type == "platform" {
	if scope.ID != "self" {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusForbidden, "scope_not_enabled", "scope type is not enabled for context", false))
		return
	}
	if len(selections) > 0 {
		agentgatewayhttp.WritePlatformError(w, agentgatewayhttp.NewPlatformError(http.StatusBadRequest, "invalid", "platform scope does not accept selections", false))
		return
	}
	agentgatewayhttp.WritePlatformJSON(w, http.StatusOK, agentWorkerContextFetchResponse{Providers: []agentWorkerContextProviderView{}})
	return
}
```
不改 `agentworker_tools.go`（`agentWorkerScopeEnabled` 不含 platform 的既有拒绝就是纵深防御）。

- [ ] **Step 4: 运行测试确认通过**

```powershell
go test ./assembly -run 'TestAgentWorker(ContextFetch|Tools_ControlOwnerScopeAndArgGates)' -count=1
```
Expected: PASS；provider 调用为 0。

- [ ] **Step 5: 提交**

```powershell
git add backend/assembly/agentworker_context.go backend/assembly/agentworker_context_test.go backend/assembly/agentworker_tools_test.go
git commit -m "feat(agent): agent-worker - platform/self context 返回空且拒绝工具调用"
```

---

## Task 3: 前端平台声明命名统一为 `platform.agent`

**Files:**
- Modify: `web/src/features/agent/model/configs/platform.ts`（`definitionId`、`agentDefinitionId`）
- Modify: `web/src/features/agent/model/run-request/platform.ts`（`definitionId`）
- Modify: `web/src/app/layout/app-shell.tsx`（`PLATFORM_DECLARATION.definitionId`）
- Test fixture: `web/src/features/agent/model/panel-config.test.ts`
- Test fixture: `web/src/features/agent/ui/agent-panel.connected.test.tsx`
- Test fixture: `web/src/app/adapters/agent-capability-ports.test.ts`

**Interfaces:**
- Consumes: 后端默认定义 `platform.agent`（`backend/assembly/agentworker_wiring.go:66`、`agent/src/management/config.ts:14`）
- Produces: `web/src` 中零处 `platform.default`

- [ ] **Step 1: 更新声明、适配器与测试 fixture**

把上述 6 个文件中的 `'platform.default'` 改为 `'platform.agent'`（`configId`、`businessType` 不变）；不改测试断言语义。

- [ ] **Step 2: 运行定向测试**

```powershell
cd web
bun test src/features/agent/model/panel-config.test.ts src/features/agent/ui/agent-panel.connected.test.tsx src/app/adapters/agent-capability-ports.test.ts
```
Expected: PASS。

- [ ] **Step 3: 确认旧名清零**

```powershell
cd ..
git grep -n "platform\.default" -- web/src
```
Expected: 无输出（exit 1）。

- [ ] **Step 4: 提交**

```powershell
git add web/src/features/agent/model/configs/platform.ts web/src/features/agent/model/run-request/platform.ts web/src/app/layout/app-shell.tsx web/src/features/agent/model/panel-config.test.ts web/src/features/agent/ui/agent-panel.connected.test.tsx web/src/app/adapters/agent-capability-ports.test.ts
git commit -m "refactor(agent): platform-agent - 前端平台定义名对齐 platform.agent"
```

---

## Task 4: `createAgentStore()` 工厂与 `useAgentConversation` 可选 store 注入

**Files:**
- Modify: `web/src/features/agent/model/store.ts`
- Modify: `web/src/features/agent/hooks/use-agent-conversation.ts`
- Test: `web/src/features/agent/model/store.test.ts`（新增）
- Test: `web/src/features/agent/hooks/use-agent-conversation.store.test.tsx`（新增）

**Interfaces:**
- Consumes: 现有四个 slice（`createSurfaceSlice` / `createLayoutSlice` / `createConversationSlice` / `createDataSlice`）
- Produces:
  - `export type AgentStoreApi = StoreApi<AgentStoreState>`
  - `export function createAgentStore(): AgentStoreApi`
  - `export const useAgentStore` 既有类型与行为不变
  - `useAgentConversation(args: { ports; adapter; declaration; scopeId?; store?: AgentStoreApi })`：不传 `store` 时与原行为逐字等价

- [ ] **Step 1: 写失败测试**

新增 `model/store.test.ts`：
```ts
import { describe, expect, test } from 'bun:test'
import { createAgentStore } from './store'
import { useAgentStore } from './store'

describe('createAgentStore', () => {
  test('返回独立实例：写入彼此及全局单例互不影响', () => {
    const a = createAgentStore()
    const b = createAgentStore()
    a.getState().setDraft('only-a')
    expect(a.getState().draft).toBe('only-a')
    expect(b.getState().draft).toBe('')
    expect(useAgentStore.getState().draft).not.toBe('only-a')
  })
})
```
新增 `hooks/use-agent-conversation.store.test.tsx`（复用 `../ui/test-dom.test` 的 `win` 与 `initI18n`）：
```tsx
import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'

describe('useAgentConversation store 注入', () => {
  test('setDraft 写入注入 store，不污染全局 useAgentStore', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore, useAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { createUnavailableAgentPorts } = await import('../api/unavailable-ports')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    const store = createAgentStore()
    const ports = createUnavailableAgentPorts()
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({ ports, adapter: null, declaration: platformPanelDeclaration, store })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    await act(async () => { root.render(createElement(Harness)) })
    await act(async () => { current.setDraft('local-only') })
    expect(store.getState().draft).toBe('local-only')
    expect(useAgentStore.getState().draft).not.toBe('local-only')
    await act(async () => { root.unmount() })
    host.remove()
  })
})
```

- [ ] **Step 2: 运行测试确认失败**

```powershell
cd web
bun test src/features/agent/model/store.test.ts src/features/agent/hooks/use-agent-conversation.store.test.tsx
```
Expected: FAIL（`createAgentStore` 不存在；`store` 参数被忽略）。

- [ ] **Step 3: 实现 store 工厂与 hook 注入**

`model/store.ts`：
```ts
import { create } from 'zustand'
import { createStore, type StoreApi } from 'zustand/vanilla'
import type { StateCreator } from 'zustand'
// existing slice imports...

type AgentStateCreator = StateCreator<AgentStoreState, [], [], AgentStoreState>
const createAgentState: AgentStateCreator = (...args) => ({
  ...createSurfaceSlice(...args),
  ...createLayoutSlice(...args),
  ...createConversationSlice(...args),
  ...createDataSlice(...args),
})

export type AgentStoreApi = StoreApi<AgentStoreState>
export function createAgentStore(): AgentStoreApi {
  return createStore<AgentStoreState>()(createAgentState)
}
export const useAgentStore = create<AgentStoreState>()(createAgentState)
```
`hooks/use-agent-conversation.ts`：
- 入参接口加 `store?: AgentStoreApi`；
- 文件内 `const conversationStore = args.store ?? useAgentStore`；
- 所有 `useAgentStore((state) => ...)` 改成 `useStore(conversationStore, (state) => ...)`（`import { useStore } from 'zustand'`）；
- 所有 `useAgentStore.getState()` 改成 `conversationStore.getState()`；
- 文件内除默认值赋值外不得残留 `useAgentStore` 引用；
- 不改变任何 action 名称/返回字段/事件语义。

- [ ] **Step 4: 运行测试确认通过**

```powershell
bun test src/features/agent/model/store.test.ts src/features/agent/hooks/use-agent-conversation.store.test.tsx src/features/agent/ui/agent-panel.mount.test.tsx src/features/agent/ui/agent-panel.connected.test.tsx
```
Expected: PASS（含浮窗回归）。

- [ ] **Step 5: 提交**

```powershell
git add web/src/features/agent/model/store.ts web/src/features/agent/hooks/use-agent-conversation.ts web/src/features/agent/model/store.test.ts web/src/features/agent/hooks/use-agent-conversation.store.test.tsx
git commit -m "refactor(agent): agent-conversation - 支持注入独立 store，浮窗仍用全局单例"
```

---

## Task 5: `startPrompt(prompt, { idempotencyKey })` 显式首发入口

**Files:**
- Modify: `web/src/features/agent/hooks/use-agent-conversation.ts`（`AgentConversationActions` 加 `startPrompt`；抽出内部发送函数；请求写入显式幂等键）
- Test: `web/src/features/agent/hooks/use-agent-conversation.start.test.tsx`（新增）
- Test: `web/src/app/adapters/agent-capability-ports.test.ts`（追加“显式首发键失败后无键重试仍复用”用例）

**Interfaces:**
- Consumes: Task 4 的 `store` 注入、`platformAdapter`、`platformPanelDeclaration`
- Produces: `AgentConversationActions.startPrompt(prompt: string, options: { idempotencyKey: string }): void`；首发请求 `AgentRunRequest.idempotencyKey` 为传入值；`sessionId` 仍为空时由现有能力通道完成建会话

- [ ] **Step 1: 写失败测试**

新增 `hooks/use-agent-conversation.start.test.tsx`（复用 `win`/`initI18n`；fake transport 只需最小字段）：
```tsx
// 关键断言
const sends: Array<{ sessionId: string; request: AgentRunRequest }> = []
const transport: AgentTransport = {
  async openSession() { /* throw if called */ throw new Error('openSession must not be called by home start') },
  async sendMessage(sessionId, request) {
    sends.push({ sessionId, request })
    return {
      sessionId: sessionId || 's-new',
      messageId: 'm-1',
      messages: [{
        id: 'm-1', kind: 'user', author: 'user', text: request.prompt,
        reasoning: [], toolCalls: [], attachments: [], createdAt: 1,
      }],
      conflicts: [],
    }
  },
  async *subscribeEvents() {},
  async decideApproval() {},
  async listModels() { return [] },
  async listSkills() { return [] },
  async listSessions() { return [] },
}
const store = createAgentStore()
const ports: AgentPorts = { transport, accountScope: 'u-1' }
// Harness: useAgentConversation({ ports, adapter: platformAdapter, declaration: platformPanelDeclaration, store })
// act: current.startPrompt('  开始创作  ', { idempotencyKey: 'home-key-1' })
// waitFor: store.getState().sessionId === 's-new'
expect(sends).toHaveLength(1)
expect(sends[0]?.sessionId).toBe('')
expect(sends[0]?.request).toMatchObject({
  prompt: '开始创作',
  idempotencyKey: 'home-key-1',
  definitionId: 'platform.agent',
  scope: { kind: 'platform', id: 'self' },
})
expect(store.getState().draft).toBe('')
expect(store.getState().messages.filter((m) => m.kind === 'user')).toHaveLength(1)
```
在 `web/src/app/adapters/agent-capability-ports.test.ts` 的 sendMessage 用例组追加用例：
```ts
test('显式首发幂等键在失败后同内容重试仍被沿用（即使重试未显式传键）', async () => {
  // fake management.sendMessage 第 1 次抛 network，第 2 次成功
  // 第 1 次请求带 idempotencyKey: 'home-fixed'；第 2 次同 sessionId/scope/text/selections/model/mode 但不带 idempotencyKey
  // expect calls[0].idempotency_key === 'home-fixed'
  // expect calls[1].idempotency_key === 'home-fixed'
})
```

- [ ] **Step 2: 运行测试确认失败**

```powershell
cd web
bun test src/features/agent/hooks/use-agent-conversation.start.test.tsx src/app/adapters/agent-capability-ports.test.ts
```
Expected: 新用例 FAIL（`startPrompt` 不存在 / 显式键未保留）。

- [ ] **Step 3: 实现 `startPrompt` 并抽出共用发送管线**

在 `use-agent-conversation.ts` 中：
- 把现有 `send(mode)` 的请求构建与异步投递抽为内部 `submit(mode: SendMode, promptOverride?: string, explicitIdempotencyKey?: string)`；`send(mode)` 调 `submit(mode)`，行为与现状一致（读取 `state.draft`、忽略/保留既有 `idempotencyKey` 逻辑不变）。
- `startPrompt(prompt, { idempotencyKey })` 调 `submit('queue', prompt, idempotencyKey)`：校验 `canSubmitText(prompt.trim())`、`connected`、`sendingRef`，构建 `selection.prompt = prompt.trim()`，`adapter.buildRequest(selection, capabilities)` 后追加 `{ ...request, idempotencyKey }` 传入 `deliverRequest`；清除草稿、错误卡/回填草稿/`setSending` 语义与 `send` 完全共用。
- `AgentConversationActions` 与返回值增加 `startPrompt`。

- [ ] **Step 4: 运行测试确认通过**

```powershell
bun test src/features/agent/hooks/use-agent-conversation.start.test.tsx src/features/agent/hooks/use-agent-conversation.store.test.tsx src/app/adapters/agent-capability-ports.test.ts src/features/agent/ui/agent-panel.connected.test.tsx
```
Expected: PASS。

- [ ] **Step 5: 提交**

```powershell
git add web/src/features/agent/hooks/use-agent-conversation.ts web/src/features/agent/hooks/use-agent-conversation.start.test.tsx web/src/app/adapters/agent-capability-ports.test.ts
git commit -m "feat(agent): agent-conversation - 增加 startPrompt 显式首发幂等入口"
```

---

## Task 6: 首页整页对话面（`AgentHomeConversation`）与页面局部 hook

**Files:**
- Create: `web/src/features/agent/hooks/use-home-agent-conversation.ts`
- Create: `web/src/features/agent/ui/home/agent-home-conversation.tsx`
- Create: `web/src/features/agent/ui/home/agent-home-header.tsx`
- Create: `web/src/features/agent/ui/home/agent-home-composer.tsx`
- Create: `web/src/features/agent/ui/home/agent-home-conversation.test.tsx`
- Modify: `web/src/features/agent/index.ts`（导出 `AgentHomeConversation`、`AgentHomeConversationProps`、`AgentHomeStart`）
- Modify: `web/src/features/agent/messages/zh-CN.ts`、`en-US.ts`（页面面文案）
- Generated: `web/src/i18n/generated/registry.ts`（运行 `bun run i18n:gen`，勿手改）

**Interfaces:**
- Consumes: Task 4/5 的 `createAgentStore`、`useAgentConversation`（含 `startPrompt`）、`platformPanelDeclaration`、`getAgentPanelAdapter('platform')`、`AgentMessageList`（纯 props 复用）、`AgentStores` 仅通过注入 store 访问
- Produces:
  ```ts
  export interface AgentHomeStart { prompt: string; idempotencyKey: string }
  export interface AgentHomeConversationProps {
    ports: AgentPorts
    start: AgentHomeStart
    onExit: () => void
  }
  export function AgentHomeConversation(props: AgentHomeConversationProps): JSX.Element
  ```
  - `data-agent-home-conversation` 根节点；挂载后只触发一次 `startPrompt(start.prompt, { idempotencyKey: start.idempotencyKey })`
  - 不接收 `sessionId`/`owner`/`userId`；不调用 `openSession` / `useAgentData` / `useAgentPanelLayout` / `useAgentPanelSurface` / 全局 `useAgentStore`
  - 新增 i18n key（zh-CN / en-US 同步）：
    - `agent.home.title`: `'Agent 助手'` / `'Agent Assistant'`
    - `agent.home.newConversation`: `'新建对话'` / `'New conversation'`
    - `agent.home.placeholder`: `'输入消息，和 Agent 一起开始创作…'` / `'Message the agent to start creating…'`
    - `agent.home.emptyTitle`: `'开始一段新对话'` / `'Start a new conversation'`
    - `agent.home.emptyHint`: `'发送第一条消息后，回复会显示在这里。'` / `'Replies will appear here after you send the first message.'`
    - `agent.home.unavailable`: `'Agent 服务暂不可用，请稍后重试。'` / `'Agent service is unavailable. Please try again later.'`

- [ ] **Step 1: 写失败测试**

新增 `ui/home/agent-home-conversation.test.tsx`（按现有 `agent-panel.connected.test.tsx` 的方式使用 `win`、`initI18n`、`DeviceProvider(createFakeDevicePorts())`、`TooltipProvider`；fake `AgentTransport` 记录 calls 并可按测试控制 send/subscribe 行为）。必须覆盖：
1. 首发只调用一次：`startPrompt` 发送时 `sessionId === ''`、`request.prompt === start.prompt`、`request.idempotencyKey === start.idempotencyKey`、`request.scope` 为 `platform/self`、`definitionId === 'platform.agent'`；不调用 `openSession`；渲染 `data-agent-home-conversation`；挂载后焦点落在输入器 textarea，消息更新不抢焦点。
2. 回执前显示 pending 用户气泡；回执带回同一 `messageId` 后只显示一个用户气泡；随后 SSE `text_delta`/`tool_call`/`tool_result`/`terminal` 渲染到消息区。
3. 首发失败：显示错误卡、草稿回到输入框；再次点击发送发起第二次请求（fake transport 层面无需断言 key，生产 key 复用由 Task 5 的 adapter 用例守卫）。
4. 运行中点击停止按钮调用 `cancelRun(runId)`；`running` 时主按钮变停止。
5. 点击头部“新建对话”调用 `onExit` 且不调用 `cancelRun`；重渲染同一 `start` 不重复发送。
6. `ports.transport` 为 unavailable 时禁用输入/发送并显示 `agent.home.unavailable` 错误提示，不伪造回复。
7. 页面面只读/写局部 store：发送后全局 `useAgentStore` 的 `messages`/`sessionId`/`draft` 不变。
8. SSE 断开且 `getRun` 返回终态时按权威状态收尾；非终态时显示中断错误，不伪造助手完成文本（用 fake transport 让 `subscribeEvents` 抛错/提前结束，`getRun` 返回 `status:'completed'` 或 `'running'` 两分支）。
```tsx
// 关键断言示例（mount helper 省略，按现有测试风格实现）
const page = await mountHomeConversation({ start: { prompt: 'hello', idempotencyKey: 'home-key-1' } })
await waitFor(() => page.fake.calls.send.length === 1)
expect(page.fake.calls.send[0]).toMatchObject({
  sessionId: '',
  request: { prompt: 'hello', idempotencyKey: 'home-key-1', scope: { kind: 'platform', id: 'self' }, definitionId: 'platform.agent' },
})
expect(page.host.querySelector('[data-agent-home-conversation]')).not.toBeNull()
expect(useAgentStore.getState().messages).toHaveLength(0)
```

- [ ] **Step 2: 运行测试确认失败**

```powershell
cd web
bun test src/features/agent/ui/home/agent-home-conversation.test.tsx
```
Expected: FAIL（文件/组件未实现）。

- [ ] **Step 3: 实现页面局部 hook 与页面组件**

实现要点：
- `hooks/use-home-agent-conversation.ts`：
  - 文件 import 顶层调用一次 `registerBuiltinAgentPanelAdapters()`（幂等，不依赖全局 Host 是否挂载）；
  - `const [store] = useState(() => createAgentStore())`，用 `useMemo`/稳定常量取 `adapter = getAgentPanelAdapter('platform')`；
  - `const conversation = useAgentConversation({ ports, adapter, declaration: platformPanelDeclaration, scopeId: 'self', store })`；
  - `useEffect` 消费 `start`：`if (startedKeyRef.current === start.idempotencyKey) return; startedKeyRef.current = start.idempotencyKey; conversation.startPrompt(start.prompt, { idempotencyKey: start.idempotencyKey })`；依赖 `[start.idempotencyKey, start.prompt]`；
  - 返回 `conversation`（`AgentConversationActions`）。
- `ui/home/agent-home-header.tsx`：`<header>` 标题 `agent.home.title` + 按钮调用 `onExit`（`aria-label`/可见文案 `agent.home.newConversation`）。
- `ui/home/agent-home-composer.tsx`：
  - 用 `conversation.draft/setDraft/send/canSubmit/connected/sending/running/stopping/canStop/stopRun`；
  - textarea 挂载后聚焦一次（ref + `useEffect`，`prefers-reduced-motion` 不影响功能；后续消息更新不抢焦点）；
  - textarea `aria-label={t('agent.composer.input')}`，placeholder `agent.home.placeholder`；
  - `onKeyDown`：`event.nativeEvent.isComposing || event.keyCode === 229` 直接返回；`Enter` 非 Shift 时 `preventDefault(); conversation.send('queue')`；其它按键不拦截；
  - running 时渲染停止按钮（`aria-label={t('agent.composer.stop')}`，`disabled={stopping || !canStop}`，点击 `stopRun`）；否则发送按钮（`aria-label={t('agent.home.newConversation')}` 不行——用 `creation.home.send` 不存在于本域：使用现有 `t('agent.composer.send')`，`aria-busy={sending}`，`disabled={!canSubmit || !connected || sending}`）。
- `ui/home/agent-home-conversation.tsx`：
  - 调用 `useHomeAgentConversation({ ports, start })`；
  - 根 `<div data-agent-home-conversation className="flex h-full min-h-0 w-full flex-col bg-app">`；
  - 顶部 `AgentHomeHeader onExit={onExit}`；
  - 消息区：本地计算 `pendingUser`（当 `messages` 中没有 `kind === 'user'` 且没有 `kind === 'error'` 时用 `start.prompt` 生成临时 user 消息），`displayMessages` 传入复用 `AgentMessageList`；空消息且无 pending 时显示 `agent.home.emptyTitle` / `emptyHint`；`onRetryMessage` 把 `retryText` 回填 `conversation.setDraft`；`onPickOption` 追加/填草稿同现有面板；
  - `!conversation.connected` 时消息区显示 `role="alert"` 的 `agent.home.unavailable`，输入器禁用；
  - 底部 `AgentHomeComposer conversation={conversation}`；
  - 居中列容器 `mx-auto w-full max-w-[760px] flex-1 min-h-0 flex flex-col`（消息滚动 `flex-1 overflow-y-auto min-h-0`，输入器 `shrink-0`）。
- `index.ts`：只新增导出 `AgentHomeConversation` 与两个类型；不要把 `createAgentStore`/内部 hook 加入门面。
- i18n：在 `features/agent/messages/zh-CN.ts` / `en-US.ts` 添加 §Interfaces 中 6 个 key（zh-CN 为源语言；en-US 对齐），再运行 `bun run i18n:gen`。

- [ ] **Step 4: 运行测试确认通过**

```powershell
bun test src/features/agent/ui/home/agent-home-conversation.test.tsx src/features/agent/ui/agent-panel.mount.test.tsx src/features/agent/ui/agent-panel.connected.test.tsx
```
Expected: PASS。

- [ ] **Step 5: 提交**

```powershell
git add web/src/features/agent/hooks/use-home-agent-conversation.ts web/src/features/agent/ui/home/agent-home-conversation.tsx web/src/features/agent/ui/home/agent-home-header.tsx web/src/features/agent/ui/home/agent-home-composer.tsx web/src/features/agent/ui/home/agent-home-conversation.test.tsx web/src/features/agent/index.ts web/src/features/agent/messages/zh-CN.ts web/src/features/agent/messages/en-US.ts web/src/i18n/generated/registry.ts
git commit -m "feat(agent): agent-home - 新增首页整页对话页面面与独立会话 store"
```

---

## Task 7: 首页 landing、`/` 两态路由与生产端口装配

**Files:**
- Create: `web/src/app/routes/home-agent-route.ts`（纯状态助手）
- Create: `web/src/app/routes/home-agent-route.test.ts`（纯状态测试）
- Create: `web/src/features/creation/hooks/use-home-agent-entry.ts`
- Modify: `web/src/features/creation/ui/home-page.tsx`
- Modify: `web/src/features/creation/ui/landing/hero-composer.tsx`
- Modify: `web/src/features/creation/messages/zh-CN.ts`、`en-US.ts`
- Modify: `web/src/app/routes/creation-route.tsx`
- Modify: `web/src/app/routes/route-modules.ts`
- Test: `web/src/features/creation/ui/creation-pages.mount.test.tsx`（更新首页用例并新增首页 Agent 入口用例）
- Test: `web/src/app/routes/creation-route.test.tsx`（新增；`mock.module` 隔离路由依赖）

**Interfaces:**
- Consumes: Task 6 的 `AgentHomeConversation`；既有 `useCreationSubmitGate`、`useIdentitySession`、`usePublicAppearance`、`useCanvasPorts`；`createAgentCapabilityPorts`
- Produces:
  - `home-agent-route.ts`:
    ```ts
    export interface PendingStart { prompt: string; idempotencyKey: string; accountScope: string }
    export function createHomeAgentStart(prompt: string, accountScope: string, newId?: () => string): PendingStart
    export function isHomeAgentStartCurrent(pending: PendingStart | null, accountScope: string): pending is PendingStart
    ```
  - `HomePage` props 新增 `onStartAgentConversation?: (prompt: string) => void`；移除 `ports` 与首页 generation/composer 接线
  - `route-modules.ts` 新增 `AgentHomeConversation` 包装（与 `AgentPanelHost` 共享生产端口模块加载 helper，props 允许 `ports?: AgentPorts` 覆盖测试），加入 `FEATURE_PAGES.agent` 预加载列表
  - `CreationHomeRoute`：`pending: PendingStart | null`；landing 渲染 `CreationHomePage`；conversation 渲染 `AgentHomeConversation`；URL 保持 `/`

- [ ] **Step 1: 写失败测试**

`web/src/app/routes/home-agent-route.test.ts`：
```ts
import { describe, expect, test } from 'bun:test'
import { createHomeAgentStart, isHomeAgentStartCurrent } from './home-agent-route'

describe('home agent route state', () => {
  test('createHomeAgentStart：trim prompt、生成稳定键、记录账号 scope', () => {
    const pending = createHomeAgentStart('  hello  ', 'u-1', () => 'key-1')
    expect(pending).toEqual({ prompt: 'hello', idempotencyKey: 'key-1', accountScope: 'u-1' })
  })
  test('isHomeAgentStartCurrent：仅同账号保留', () => {
    const pending = createHomeAgentStart('hello', 'u-1', () => 'key-1')
    expect(isHomeAgentStartCurrent(pending, 'u-1')).toBe(true)
    expect(isHomeAgentStartCurrent(pending, 'u-2')).toBe(false)
    expect(isHomeAgentStartCurrent(null, 'u-1')).toBe(false)
  })
})
```
`creation-pages.mount.test.tsx` 更新/追加（用 `win`、`MemoryRouter`、`initI18n` 与现有 `renderPage` 模式）：
```tsx
// 1. HomePage 不再读取 CreationPorts：无 [data-hero-mode]/[data-hero-model]、无 generation 占位提示，只有 textarea + 发送按钮
// 2. 空草稿点击发送不调用 onRequireAuth/onStartAgentConversation
// 3. onRequireAuth 返回 false：保留草稿，不调用 onStartAgentConversation
// 4. onRequireAuth 返回 true：输入 '  写一个故事  '，点击发送（或按 Enter）→ onStartAgentConversation 收到 '写一个故事'
const calls: string[] = []
const host = await renderPage(() => createElement(HomePage, {
  onRequireAuth: async () => true,
  onStartAgentConversation: (prompt) => { calls.push(prompt) },
}))
const textarea = host.querySelector('textarea')!
// 用 HTMLTextAreaElement.prototype value setter + input 事件写 '  写一个故事  '
// 点击 button[aria-label] 或 Enter，settle 后：
expect(calls).toEqual(['写一个故事'])
```
`creation-route.test.tsx`（用 `mock.module` 桩掉 `./route-modules` 的 `CreationHomePage`/`AgentHomeConversation`/`CreationSessionPage`/`WelcomePage`、`@/features/canvas` 的 `useCanvasPorts`、`../providers/public-settings-provider` 的 `usePublicAppearance`、`../providers/identity-session` 的可变 `accountScope` 与通过的门禁；渲染 `MemoryRouter` + `CreationHomeRoute`）：
- landing 的桩按钮调用 `onStartAgentConversation('hello')` → 断言出现 `AGENT_HOME` 桩且 `start.prompt==='hello'`、`start.idempotencyKey` 非空、URL 仍为 `/`；
- 点击桩 `onExit` → 回到 landing；
- 重新渲染使 `accountScope` 由 `'u-1'` 变 `'u-2'` → pending 清空，回到 landing。

- [ ] **Step 2: 运行测试确认失败**

```powershell
cd web
bun test src/app/routes/home-agent-route.test.ts src/features/creation/ui/creation-pages.mount.test.tsx src/app/routes/creation-route.test.tsx
```
Expected: FAIL（新模块/新 props 未实现；旧首页用例仍假设有 ports 行为）。

- [ ] **Step 3: 实现纯状态、landing 入口与路由编排**

- `home-agent-route.ts`：实现 `createHomeAgentStart`（`prompt.trim()`、`newId?.() ?? crypto.randomUUID()`，若 `crypto.randomUUID` 不可用用 `crypto.getRandomValues` 生成 16 字节 hex；`accountScope` 原样保存）与 `isHomeAgentStartCurrent`。
- `creation/hooks/use-home-agent-entry.ts`：
  ```ts
  export function useHomeAgentEntry(args: {
    onRequireAuth?: () => boolean | Promise<boolean>
    onStart: (prompt: string) => void
  }): { draft: string; setDraft: (value: string) => void; canSend: boolean; sending: boolean; submit: () => Promise<void> }
  ```
  `submit`：`normalizePrompt(draft)` 为空直接返回；`sending` 防重；`if (onRequireAuth && !(await onRequireAuth())) return`；成功后调用 `onStart(prompt)`；永不吞门禁异常为已登录（沿用布尔语义）。
- `home-page.tsx`：删除 `ports` prop 与 `useCreationSession`/`useComposer`/`createUnavailableCreationPorts` 引入；保留 greeting、subtitle、近期画布、footer；构造 `entry = useHomeAgentEntry({ onRequireAuth, onStart: onStartAgentConversation ?? (() => undefined) })`；传 `entry` 给 `LandingHero`。
- `hero-composer.tsx`：删除 `MODE_OPTIONS`、`WEEKDAY_KEYS` 之外的 creation 选择器/模型/报价/占位提示/`composer`/`session` props；保留 `SpotlightSurface`/`InputBezel`/`PromptInput`/`PromptInputTextarea` 与右下发送按钮（`ArrowUp`，`aria-label={t('creation.home.send')}`，`disabled={!entry.canSend}`，点击 `void entry.submit()`；`PromptInput onSubmit` 同样调用 `submit`，保留 IME 保护由 PromptInput 处理）。保留 greeting/subtitle/placeholder 文案不变；新增 `creation.home.send` 到 zh-CN `'发送'` / en-US `'Send'`；移除仅此处使用的 `creation.generation.unavailableHint`（先 `git grep` 确认无他处引用）。
- `creation-route.tsx`：
  ```tsx
  const { profile } = useIdentitySession()
  const accountScope = profile?.user_id ?? ''
  const [pending, setPending] = useState<PendingStart | null>(null)
  useEffect(() => {
    if (!isHomeAgentStartCurrent(pending, accountScope)) {
      if (pending) setPending(null)
    }
  }, [accountScope, pending])
  const onStartAgentConversation = useCallback((prompt: string) => {
    setPending(createHomeAgentStart(prompt, accountScope))
  }, [accountScope])
  // pending ? <AgentHomeConversation start={{ prompt: pending.prompt, idempotencyKey: pending.idempotencyKey }} onExit={() => setPending(null)} />
  //         : <CreationHomePage ... onStartAgentConversation={onStartAgentConversation} />
  ```
  `AgentHomeConversation` 从 `./route-modules` 导入；保留 `Suspense` fallback 与 `onRequireAuth` 注入。
- `route-modules.ts`：
  - 提取共享 helper：`async function loadAgentHostDeps()` 动态加载 `agent-runtime`/`skills-runtime`/`agent-capability-ports`；`function useAgentProductionPorts(deps, accountScope): AgentPorts` 用 `useMemo` 调用 `createAgentCapabilityPorts(deps.agentRuntime.appAgentAdapter, { accountScope, skills: deps.skillsRuntime.appSkillsAdapter })`；`AgentPanelHost` 与新增 `AgentHomeConversation` 共用，保持 `props.ports` 覆盖优先；
  - 新增 `export const AgentHomeConversation = componentFrom<'agent', Omit<AgentHomeConversationProps, 'ports'> & { ports?: AgentPorts }>('agent', async (module) => { ... })`，注入 `ports: props.ports ?? productionPorts`；
  - `FEATURE_PAGES.agent = [AgentPanelHost, AgentHomeConversation]`；
  - `CreationHomePage` 包装不再为首页构建 `CreationPorts`（`CreatePage` 的 `CreationSessionPage` 保持不动）；在 `CreationPageProps`（或首页专用 props 类型）加入 `onStartAgentConversation?: (prompt: string) => void`，`CreationHomePage` 包装透传给 `module.HomePage`。
- i18n：更新 `features/creation/messages/{zh-CN,en-US}.ts`，运行 `bun run i18n:gen`。

- [ ] **Step 4: 运行测试确认通过**

```powershell
bun test src/app/routes/home-agent-route.test.ts src/app/routes/creation-route.test.tsx src/features/creation/ui/creation-pages.mount.test.tsx src/features/agent/ui/home/agent-home-conversation.test.tsx
```
Expected: PASS。

- [ ] **Step 5: 提交**

```powershell
git add web/src/app/routes/home-agent-route.ts web/src/app/routes/home-agent-route.test.ts web/src/app/routes/creation-route.tsx web/src/app/routes/creation-route.test.tsx web/src/app/routes/route-modules.ts web/src/features/creation/hooks/use-home-agent-entry.ts web/src/features/creation/ui/home-page.tsx web/src/features/creation/ui/landing/hero-composer.tsx web/src/features/creation/messages/zh-CN.ts web/src/features/creation/messages/en-US.ts web/src/features/creation/ui/creation-pages.mount.test.tsx web/src/i18n/generated/registry.ts
git commit -m "feat(creation): home-agent-entry - 首页输入切换为 Agent 整页对话并接入登录门禁"
```

---

## Task 8: 全量收尾验证与本地无 Docker 端到端验收

**Files:**
- Verify: `web/src/**`、`backend/assembly/**`；不改动未跟踪评审草案
- Runtime: `.local/start-backend.ps1`、`.local/start-agent.ps1`、`.local/start-web.ps1`、`.local/logs/**`（均不进 git）

**Interfaces:**
- Consumes: Task 1–7 全部变更
- Produces: 通过记录的窄测、守卫、构建与真实链路验收结果

- [ ] **Step 1: 前端定向验证**

```powershell
cd web
bun run i18n:check
bun run typecheck
bun test src/features/agent/model/store.test.ts src/features/agent/hooks/use-agent-conversation.store.test.tsx src/features/agent/hooks/use-agent-conversation.start.test.tsx src/features/agent/ui/home/agent-home-conversation.test.tsx src/features/agent/ui/agent-panel.mount.test.tsx src/features/agent/ui/agent-panel.connected.test.tsx src/features/creation/ui/creation-pages.mount.test.tsx src/app/routes/home-agent-route.test.ts src/app/routes/creation-route.test.tsx src/app/adapters/agent-capability-ports.test.ts src/features/agent/model/panel-config.test.ts
bun run guard
bun run build
bun run size
```
Expected: 全部 PASS；记录 `size` 输出与基线差异。

- [ ] **Step 2: 后端定向验证**

```powershell
cd backend
go test ./assembly -run 'TestAgentWorker(Profile|ContextFetch|Tools)' -count=1
```
Expected: 全部 PASS；platform/self 零工具、零 context provider 调用；既有 asset/drama scope 用例不回归。

- [ ] **Step 3: 重建并重启本地 Backend**

```powershell
cd C:\Users\13537\.gemini\antigravity\worktrees\bashart\pr55_checkout
.\.local\stop-all.ps1
cd backend
go build -v -o ..\.local\bashart-server.exe ./cmd/server
cd ..
.\.local\start-backend.ps1
.\.local\start-agent.ps1
.\.local\start-web.ps1
curl.exe --noproxy "*" -s -o NUL -w "backend %{http_code}`n" http://127.0.0.1:8080/healthz
curl.exe --noproxy "*" -s -o NUL -w "web %{http_code}`n" http://127.0.0.1:5273/
```
Expected: backend 200、web 200、agent 进程启动；启动日志无异常（偶发 SQLITE_BUSY 如出现需确认后续稳定）。

- [ ] **Step 4: 本地真实链路验收（按 Spec §6.3）**

1. 确认存在测试账号与至少一个启用的文本逻辑模型渠道（若未配置，先在本地管理流程创建；不提交任何密钥/DSN）。
2. 未登录访问 `http://127.0.0.1:5273/`：输入后点发送 → 弹出登录框且无 `/api/agent/conversations/messages` 请求；取消后草稿仍在。
3. 登录后输入并发送 → Network 观察 `POST /api/agent/conversations/messages` 请求体无 `session_id`、带 `idempotency_key`，响应含 `session_id`；随后 run SSE 事件到达；页面原地变为 `data-agent-home-conversation` 整页对话，用户消息与助手流式回复出现；无轮询请求。
4. 仅打开 `/` 不发送 → `GET /api/agent/sessions?scope_type=platform&scope_id=self` 不新增会话。
5. 点击"新建对话"回 landing；再次发送生成新 `session_id`，旧会话仍在服务端列表；刷新 `/` 回 landing。
6. 按 `Ctrl+J` 打开/关闭全局悬浮面板，会话内容与首页对话互不串；退出首页对话不发送 `cancel` 请求。
7. 模型渠道不可用时，首页对话显示明确错误卡，不出现假回复或静默空白。

- [ ] **Step 5: 收尾检查**

```powershell
git status --short
git log --oneline -8
```
Expected: 工作区干净（未跟踪评审草案除外）；提交历史包含 Task 0–7 的提交；如验收发现缺陷，按 TDD 补失败用例→修复→定向回归→追加提交，不产生空提交。
