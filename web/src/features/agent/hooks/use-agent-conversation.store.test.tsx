import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'
import type { AgentPorts, AgentSessionSnapshot, AgentTransport } from '../api/ports'
import type { AgentStoreApi } from '../model/store'
import type {
  AgentApprovalSnapshot,
  AgentQueueEntry,
  AgentQueueView,
  AgentRunStatus,
  AgentRunSummary,
  AgentSessionEvent,
} from '../model/types'

async function waitFor(check: () => boolean, timeoutMs = 2000): Promise<void> {
  const { act } = await import('react')
  const start = Date.now()
  while (!check()) {
    if (Date.now() - start > timeoutMs) throw new Error('waitFor timeout')
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10))
    })
  }
}

function makeSnapshot(sessionId: string, text: string, run?: AgentRunSummary): AgentSessionSnapshot {
  return {
    sessionId,
    messages: [
      {
        id: `m-${sessionId}`,
        kind: 'user',
        author: 'user',
        text,
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: 1,
      },
    ],
    approval: null,
    context: { measured: false, used: 0, budget: 0, remaining: 0, cacheHitRatio: null, breakdown: [] },
    capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
    trace: { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] },
    ...(run ? { run } : {}),
  }
}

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
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await act(async () => {
        current.setDraft('local-only')
      })
      expect(store.getState().draft).toBe('local-only')
      expect(useAgentStore.getState().draft).not.toBe('local-only')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('switchSession(A→B→A) abort 旧请求、丢弃迟到响应、不调 cancelRun、非终态自动续订 SSE', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    let resolveLateA!: (snapshot: AgentSessionSnapshot) => void
    let resolveLateB!: (snapshot: AgentSessionSnapshot) => void
    const loadCalls: Array<{ sessionId: string; signal?: AbortSignal }> = []
    const cancelCalls: string[] = []
    const subscribeCalls: Array<{ sessionId: string; runId?: string }> = []
    let aAttempt = 0

    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      async loadSession(sessionId, signal) {
        loadCalls.push({ sessionId, signal })
        if (sessionId === 'A') {
          aAttempt += 1
          if (aAttempt === 1) {
            return new Promise<AgentSessionSnapshot>((resolve) => {
              resolveLateA = resolve
            })
          }
          return makeSnapshot('A', 'fresh-A', {
            runId: 'r-A',
            sessionId: 'A',
            status: 'running',
            latestSeq: 1,
          })
        }
        return new Promise<AgentSessionSnapshot>((resolve) => {
          resolveLateB = resolve
        })
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents(sessionId, _cursor, signal, options) {
        subscribeCalls.push({ sessionId, runId: options?.runId })
        yield {
          seq: 1,
          kind: 'text_delta',
          runId: options?.runId ?? 'r-A',
          at: 1,
          text: 'live-A',
        }
        await new Promise<void>((resolve) => {
          if (signal.aborted) resolve()
          else signal.addEventListener('abort', () => resolve(), { once: true })
        })
      },
      async cancelRun(runId) {
        cancelCalls.push(runId)
        return { runId, status: 'cancelled' }
      },
      async decideApproval() {},
      async listModels() {
        return []
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return []
      },
    }

    const store = createAgentStore()
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({ ports, adapter: null, declaration: platformPanelDeclaration, store })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await act(async () => {
        current.switchSession('A')
      })
      await act(async () => {
        current.switchSession('B')
      })
      expect(loadCalls[0]?.signal?.aborted).toBe(true)
      await act(async () => {
        current.switchSession('A')
      })
      expect(loadCalls[1]?.signal?.aborted).toBe(true)

      await waitFor(() => store.getState().sessionId === 'A')
      await waitFor(() => subscribeCalls.some((call) => call.sessionId === 'A' && call.runId === 'r-A'))
      expect(store.getState().messages.some((message) => message.text === 'fresh-A')).toBe(true)
      expect(store.getState().messages.some((message) => message.text === 'live-A')).toBe(true)

      // 迟到的旧 A / B 响应即使无视 abort 也不得覆盖当前会话状态。
      await act(async () => {
        resolveLateA(makeSnapshot('A', 'stale-A'))
        resolveLateB(makeSnapshot('B', 'stale-B'))
        await Promise.resolve()
      })
      expect(store.getState().sessionId).toBe('A')
      expect(store.getState().messages.some((message) => message.text === 'stale-A')).toBe(false)
      expect(store.getState().messages.some((message) => message.text === 'stale-B')).toBe(false)
      expect(cancelCalls).toEqual([])
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('renameSession / archiveSession 更新 sessions 投影，失败展示错误卡；refreshTrace 按需单次刷新', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n, changeLocale } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()
    await changeLocale('zh-CN')

    let failRename = false
    let failArchive = false
    let traceCalls = 0
    let activeRemoved = 0
    let serverSessions = [
      { sessionId: 's1', title: 'Old', pinned: false, updatedAt: 1, preview: '' },
      { sessionId: 's2', title: 'Other', pinned: false, updatedAt: 1, preview: '' },
    ]

    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        return []
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return [...serverSessions]
      },
      async renameSession(sessionId, title) {
        if (failRename) throw { kind: 'network', status: 0, code: '', message: 'rename down' }
        const updated = { sessionId, title, pinned: false, updatedAt: 2, preview: '' }
        serverSessions = serverSessions.map((item) => (item.sessionId === sessionId ? updated : item))
        return updated
      },
      async archiveSession(sessionId) {
        if (failArchive) throw { kind: 'network', status: 0, code: '', message: 'archive down' }
        serverSessions = serverSessions.filter((item) => item.sessionId !== sessionId)
        return { sessionId, title: 'Archived', pinned: false, updatedAt: 3, preview: '' }
      },
      async getTrace(sessionId) {
        traceCalls += 1
        expect(sessionId).toBe('s1')
        return {
          stats: { requests: 2, totalUsed: 500, cacheHitRatio: 0.4 },
          rows: [
            {
              id: 't1',
              modelId: 'text-a',
              used: 500,
              at: 1,
              phase: 'after',
            },
          ],
        }
      },
    }

    const store = createAgentStore()
    store.getState().setSessionId('s1')
    store.getState().setSessions([...serverSessions])
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({
        ports,
        adapter: null,
        declaration: platformPanelDeclaration,
        store,
        onActiveSessionRemoved: () => {
          activeRemoved += 1
        },
      })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })

      await act(async () => {
        current.refreshTrace()
      })
      await waitFor(() => store.getState().traceStats.requests === 2)
      expect(traceCalls).toBe(1)
      expect(store.getState().traceRows).toHaveLength(1)

      await act(async () => {
        current.renameSession('s1', 'New Title')
      })
      await waitFor(() => store.getState().sessions.find((s) => s.sessionId === 's1')?.title === 'New Title')

      failRename = true
      await act(async () => {
        current.renameSession('s1', 'Bad')
      })
      await waitFor(() => store.getState().messages.some((m) => m.id === 'session:s1:rename-error'))

      failArchive = true
      await act(async () => {
        current.archiveSession('s1')
      })
      await waitFor(() => store.getState().messages.some((m) => m.id === 'session:s1:archive-error'))

      failArchive = false
      await act(async () => {
        current.archiveSession('s1')
      })
      await waitFor(() => !store.getState().sessions.some((s) => s.sessionId === 's1'))
      expect(store.getState().sessionId).toBe('')
      expect(activeRemoved).toBe(1)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('switchSession 切到无技能会话时清空上一会话残留 skillIds', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      async loadSession(sessionId) {
        return makeSnapshot(sessionId, `msg-${sessionId}`)
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        return []
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return []
      },
    }
    const store = createAgentStore()
    store.getState().setSessionId('s-old')
    store.getState().setSkillIds(['skill-stale'])
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({ ports, adapter: null, declaration: platformPanelDeclaration, store })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await act(async () => {
        current.switchSession('s-clean')
      })
      await waitFor(() => store.getState().sessionId === 's-clean')
      expect(store.getState().skillIds).toEqual([])
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('降级端口（无 Session SSE）：一次性 listRuns 未命中后清理 inFlightMessageId 并展示真实排队项，不轮询', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformAdapter } = await import('../model/run-request/platform')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    let queueGets = 0
    let listRunsCalls = 0
    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      async sendMessage(_sessionId, request) {
        return {
          sessionId: 's-timeout',
          messageId: 'm-stalled',
          messages: [
            {
              id: 'm-stalled',
              kind: 'user',
              author: 'user',
              text: request.prompt,
              reasoning: [],
              toolCalls: [],
              attachments: [],
              createdAt: 1,
            },
          ],
          conflicts: [],
        }
      },
      async listRuns() {
        listRunsCalls += 1
        return []
      },
      async getQueue() {
        queueGets += 1
        return {
          paused: false,
          revision: 1,
          items: [{ id: 'm-stalled', text: 'stalled prompt', mode: 'queue', status: 'pending' }],
        }
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        return []
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return []
      },
    }

    const store = createAgentStore()
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({
        ports,
        adapter: platformAdapter,
        declaration: platformPanelDeclaration,
        store,
      })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await act(async () => {
        current.startPrompt('stalled prompt', { idempotencyKey: 'k-stalled' })
      })
      await waitFor(
        () => store.getState().queue.some((entry) => entry.id === 'm-stalled'),
        2000,
      )
      expect(listRunsCalls).toBe(1)
      expect(queueGets).toBeGreaterThanOrEqual(1)
      expect(store.getState().runId).toBeNull()
      // 不再有 [0,400,1000,1800] 固定延迟循环：等待后 listRuns 仍只有这一次。
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 150))
      })
      expect(listRunsCalls).toBe(1)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('运行中 decideApproval(skip, reason) 不把理由消息误标为 inFlight 而隐藏', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformAdapter } = await import('../model/run-request/platform')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      async sendMessage(_sessionId, request) {
        return {
          sessionId: 's-ap',
          messageId: 'm-reason',
          messages: [
            {
              id: 'm-reason',
              kind: 'user',
              author: 'user',
              text: request.prompt,
              reasoning: [],
              toolCalls: [],
              attachments: [],
              createdAt: 2,
            },
          ],
          conflicts: [],
        }
      },
      async getQueue() {
        return {
          paused: false,
          revision: 3,
          activeRunId: 'r-live',
          activeRunMessageId: 'm-orig',
          items: [
            { id: 'm-orig', text: 'original', mode: 'queue', status: 'sending', dispatching: true },
            { id: 'm-reason', text: 'reason', mode: 'interject', status: 'pending' },
          ],
        }
      },
      async listRuns() {
        return [{ runId: 'r-live', sessionId: 's-ap', status: 'waiting_approval', latestSeq: 1 }]
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        return []
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return []
      },
    }

    const store = createAgentStore()
    store.getState().setSessionId('s-ap')
    store.getState().setRun('r-live', 'waiting_approval')
    store.getState().setApproval({
      approvalId: 'ap-live',
      title: 'write',
      objects: [{ opId: 'op-1', label: 'op', decision: 'pending' }],
      reason: '',
      decided: false,
    })
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({
        ports,
        adapter: platformAdapter,
        declaration: platformPanelDeclaration,
        store,
      })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await act(async () => {
        current.decideApproval('skip', 'not ready')
      })
      await waitFor(() => store.getState().messages.some((m) => m.id === 'm-reason'))
      await waitFor(() => store.getState().queue.some((entry) => entry.id === 'm-reason'))
      expect(store.getState().queue.some((entry) => entry.id === 'm-orig')).toBe(false)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('跨 run 自动刷新 context：保持稳态不闪空、乱序不覆盖、失败保留读数、resetConversation 清空', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformAdapter } = await import('../model/run-request/platform')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    const resolvers: Array<{
      resolve: (value: {
        measured: boolean
        used: number
        budget: number
        remaining: number
        cacheHitRatio: number | null
        breakdown: []
        source?: 'provider' | 'estimate'
      }) => void
      reject: (reason?: unknown) => void
      signal?: AbortSignal
    }> = []
    let runCounter = 0
    const contextCalls: string[] = []

    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      async sendMessage(_sessionId, request) {
        runCounter += 1
        return {
          sessionId: 's-ctx-live',
          messageId: `m-${runCounter}`,
          runId: `r-${runCounter}`,
          messages: [
            {
              id: `m-${runCounter}`,
              kind: 'user',
              author: 'user',
              text: request.prompt,
              reasoning: [],
              toolCalls: [],
              attachments: [],
              createdAt: runCounter,
            },
          ],
          conflicts: [],
        }
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        const rid = options?.runId ?? ''
        yield { seq: 1, kind: 'text_delta', runId: rid, text: `reply-${rid}`, at: 1 }
        yield { seq: 2, kind: 'terminal', runId: rid, status: 'succeeded', at: 2 }
      },
      async decideApproval() {},
      async listModels() {
        return []
      },
      async listSkills() {
        return []
      },
      async listSessions() {
        return []
      },
      getContext(sessionId, signal) {
        contextCalls.push(sessionId)
        return new Promise((resolve, reject) => {
          resolvers.push({ resolve, reject, signal })
        })
      },
    }

    const store = createAgentStore()
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    let current!: ReturnType<typeof useAgentConversation>
    function Harness() {
      current = useAgentConversation({
        ports,
        adapter: platformAdapter,
        declaration: platformPanelDeclaration,
        store,
      })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })

      // Run 1 finishes -> triggers getContext call #0
      await act(async () => {
        current.startPrompt('turn 1', { idempotencyKey: 'ctx-1' })
      })
      await waitFor(() => resolvers.length === 1)
      expect(contextCalls).toEqual(['s-ctx-live'])

      await act(async () => {
        resolvers[0]!.resolve({
          measured: true,
          used: 392,
          budget: 131072,
          remaining: 130680,
          cacheHitRatio: 0,
          breakdown: [],
          source: 'provider',
        })
      })
      await waitFor(() => store.getState().context.used === 392)

      // Run 2 starts and finishes -> previous reading stays intact while in flight
      await act(async () => {
        current.setDraft('turn 2')
      })
      await act(async () => {
        current.send('queue')
      })
      await waitFor(() => resolvers.length === 2)
      expect(store.getState().context.used).toBe(392)

      // Run 3 finishes before Run 2 getContext resolves -> Run 2 signal is aborted and ignored
      await act(async () => {
        current.setDraft('turn 3')
      })
      await act(async () => {
        current.send('queue')
      })
      await waitFor(() => resolvers.length === 3)
      expect(resolvers[1]!.signal?.aborted).toBe(true)

      await act(async () => {
        resolvers[2]!.resolve({
          measured: true,
          used: 640,
          budget: 131072,
          remaining: 130432,
          cacheHitRatio: 0.5,
          breakdown: [],
          source: 'provider',
        })
      })
      await waitFor(() => store.getState().context.used === 640)

      // Late stale response from Run 2 must not overwrite Run 3
      await act(async () => {
        resolvers[1]!.resolve({
          measured: true,
          used: 455,
          budget: 131072,
          remaining: 130617,
          cacheHitRatio: 0.84,
          breakdown: [],
          source: 'provider',
        })
      })
      expect(store.getState().context.used).toBe(640)

      // Failing refresh keeps the last real reading
      await act(async () => {
        current.refreshContext()
      })
      await waitFor(() => resolvers.length === 4)
      await act(async () => {
        resolvers[3]!.reject(new Error('network down'))
      })
      expect(store.getState().context.used).toBe(640)

      // resetConversation clears context and trace cleanly
      store.getState().setTrace({ requests: 2, totalUsed: 1000, cacheHitRatio: 0.5 }, [
        { id: 't1', modelId: 'm', used: 500, at: 1, phase: 'after' },
      ])
      await act(async () => {
        current.resetConversation()
      })
      expect(store.getState().context.measured).toBe(false)
      expect(store.getState().context.used).toBe(0)
      expect(store.getState().traceStats.requests).toBe(0)
      expect(store.getState().traceRows).toEqual([])
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})

function conversationUserMessage(id: string, text: string) {
  return {
    id,
    kind: 'user' as const,
    author: 'user' as const,
    text,
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: 1,
  }
}

type ConversationTransportOverrides = Partial<AgentTransport> &
  Pick<AgentTransport, 'sendMessage' | 'subscribeEvents'>

function conversationTransport(overrides: ConversationTransportOverrides): AgentTransport {
  return {
    async openSession() {
      throw new Error('unused')
    },
    async loadSession() {
      throw new Error('unused')
    },
    async decideApproval() {},
    async listModels() {
      return []
    },
    async listSkills() {
      return []
    },
    async listSessions() {
      return []
    },
    ...overrides,
  }
}

async function mountConversation(
  transport: AgentTransport,
  options: {
    store?: AgentStoreApi
    sessionId?: string
    runId?: string | null
    runStatus?: AgentRunStatus
  } = {},
) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n } = await import('@/i18n')
  const { createAgentStore } = await import('../model/store')
  const { useAgentConversation } = await import('./use-agent-conversation')
  const { platformAdapter } = await import('../model/run-request/platform')
  const { platformPanelDeclaration } = await import('../model/configs/platform')
  await initI18n()

  const store = options.store ?? createAgentStore()
  if (options.sessionId !== undefined) store.getState().setSessionId(options.sessionId)
  if (options.runId !== undefined) store.getState().setRun(options.runId, options.runStatus ?? null)

  const ports: AgentPorts = { transport, accountScope: 'u-1' }
  let current!: ReturnType<typeof useAgentConversation>
  function Harness() {
    current = useAgentConversation({
      ports,
      adapter: platformAdapter,
      declaration: platformPanelDeclaration,
      store,
    })
    return null
  }
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(createElement(Harness))
  })
  return {
    store,
    get current() {
      return current
    },
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

type SessionEventInput = Omit<AgentSessionEvent, 'sessionId' | 'at'> & {
  sessionId?: string
  at?: number
}

/**
 * 测试用 Session SSE 通道：模拟「一个长连接订阅内多次 snapshot/state」。
 * abort 后迭代器立即结束；emit 只投递给仍存活的订阅。
 */
function createSessionSseFake(defaultSessionId = 's-sse') {
  const subscriptions: Array<{ sessionId: string; signal: AbortSignal }> = []
  const channels = new Set<{
    queue: AgentSessionEvent[]
    wake: (() => void) | null
    closed: boolean
  }>()
  const closeChannel = (channel: { queue: AgentSessionEvent[]; wake: (() => void) | null; closed: boolean }) => {
    channel.closed = true
    channels.delete(channel)
    channel.wake?.()
    channel.wake = null
  }
  const emit = (input: SessionEventInput): void => {
    const event = {
      ...input,
      sessionId: input.sessionId ?? defaultSessionId,
      at: input.at ?? 1,
    } as AgentSessionEvent
    for (const channel of Array.from(channels)) {
      channel.queue.push(event)
      channel.wake?.()
      channel.wake = null
    }
  }
  const subscribeSessionEvents = (sessionId: string, signal: AbortSignal): AsyncIterable<AgentSessionEvent> => {
    const channel = {
      queue: [] as AgentSessionEvent[],
      wake: null as (() => void) | null,
      closed: false,
    }
    const onAbort = () => closeChannel(channel)
    signal.addEventListener('abort', onAbort, { once: true })
    subscriptions.push({ sessionId, signal })
    channels.add(channel)
    return {
      [Symbol.asyncIterator]() {
        return {
          async next() {
            for (;;) {
              if (signal.aborted || channel.closed) {
                signal.removeEventListener('abort', onAbort)
                channels.delete(channel)
                return { done: true as const, value: undefined }
              }
              const next = channel.queue.shift()
              if (next) return { done: false as const, value: next }
              await new Promise<void>((resolve) => {
                channel.wake = resolve
              })
            }
          },
          async return() {
            signal.removeEventListener('abort', onAbort)
            closeChannel(channel)
            return { done: true as const, value: undefined }
          },
        }
      },
    }
  }
  return { subscriptions, emit, subscribeSessionEvents }
}

function hangingRunEvents(calls: Array<{ runId?: string; afterSeq?: number | null }>) {
  return async function* subscribeEvents(
    _sessionId: string,
    _cursor: string | null,
    signal: AbortSignal,
    options?: { runId?: string; afterSeq?: number | null },
  ): AsyncIterable<never> {
    calls.push({ runId: options?.runId, afterSeq: options?.afterSeq })
    await new Promise<void>((resolve) => {
      if (signal.aborted) resolve()
      else signal.addEventListener('abort', () => resolve(), { once: true })
    })
  }
}

describe('useAgentConversation 运行追踪与真实队列接续', () => {
  test('旧终态先返回时不误挂旧 run：按本轮回执 messageId 一次性选中新 run 并重放收尾', async () => {
    const { act } = await import('react')
    const oldRun: AgentRunSummary = {
      runId: 'r-old',
      sessionId: 's-1',
      messageId: 'm-old',
      status: 'completed',
      latestSeq: 3,
    }
    const newRun: AgentRunSummary = {
      runId: 'r-new',
      sessionId: 's-1',
      messageId: 'm-new',
      status: 'running',
      latestSeq: 2,
    }
    let listRunsCalls = 0
    const sends: string[] = []
    const subscribeCalls: Array<{ runId?: string; afterSeq?: number | null }> = []
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        sends.push(request.prompt)
        return {
          sessionId: 's-1',
          messageId: 'm-new',
          messages: [conversationUserMessage('m-new', request.prompt)],
          conflicts: [],
        }
      },
      async listRuns() {
        listRunsCalls += 1
        // 旧终态 run 排第一（不得被当成本轮挂接 / 重放）；新 run 按本轮 messageId 精确匹配。
        return [{ ...oldRun }, { ...newRun }]
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        subscribeCalls.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        if (options?.runId !== 'r-new') return
        yield { seq: 0, kind: 'snapshot', run: { ...newRun } }
        yield { seq: 1, kind: 'text_delta', runId: 'r-new', text: '新的回答' }
        yield {
          seq: 2,
          kind: 'terminal',
          runId: 'r-new',
          status: 'succeeded',
          run: { ...newRun, status: 'completed', latestSeq: 2 },
        }
      },
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt('新一轮', { idempotencyKey: 'k-new' })
      })
      await waitFor(() => mounted.store.getState().runStatus === 'completed', 2500)
      expect(listRunsCalls).toBe(1)
      expect(sends).toEqual(['新一轮'])
      expect(subscribeCalls).toEqual([{ runId: 'r-new', afterSeq: null }])
      expect(mounted.store.getState().runId).toBe('r-new')
      expect(mounted.store.getState().messages.find((message) => message.id === 'run:r-new')?.text).toBe(
        '新的回答',
      )
      expect(mounted.store.getState().messages.some((message) => message.id === 'run:r-old')).toBe(false)
      expect(mounted.store.getState().messages.some((message) => message.kind === 'error')).toBe(false)
    } finally {
      await mounted.cleanup()
    }
  })

  test('新 Run 秒完成：listRuns 已见 terminal 也挂接并从头重放，得到一个回答并收尾', async () => {
    const { act } = await import('react')
    const doneRun: AgentRunSummary = {
      runId: 'r-fast',
      sessionId: 's-fast',
      messageId: 'm-fast',
      status: 'completed',
      latestSeq: 2,
      createdAt: 100,
    }
    const sends: string[] = []
    const subscribeCalls: Array<{ runId?: string; afterSeq?: number | null }> = []
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        sends.push(request.prompt)
        return {
          sessionId: 's-fast',
          messageId: 'm-fast',
          messages: [conversationUserMessage('m-fast', request.prompt)],
          conflicts: [],
        }
      },
      async listRuns() {
        return [{ ...doneRun }]
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        subscribeCalls.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        yield { seq: 0, kind: 'snapshot', run: { ...doneRun } }
        yield { seq: 1, kind: 'text_delta', runId: 'r-fast', text: '秒回' }
        yield { seq: 2, kind: 'terminal', runId: 'r-fast', status: 'succeeded', run: { ...doneRun } }
      },
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt('快问', { idempotencyKey: 'k-fast' })
      })
      await waitFor(() => {
        const assistant = mounted.store.getState().messages.find((message) => message.id === 'run:r-fast')
        return assistant?.text === '秒回' && assistant.streaming === false
      }, 2500)
      expect(subscribeCalls).toEqual([{ runId: 'r-fast', afterSeq: null }])
      expect(mounted.store.getState().runId).toBe('r-fast')
      expect(mounted.store.getState().runStatus).toBe('completed')
      expect(sends).toEqual(['快问'])
      expect(mounted.store.getState().messages.some((message) => message.kind === 'error')).toBe(false)
    } finally {
      await mounted.cleanup()
    }
  })

  test('降级端口一次性 listRuns 未命中时展示真实排队项；队列回读出现 active 后按 messageId 接续，不重复提交也不轮询', async () => {
    const { act } = await import('react')
    const pausing = '迟到接单'
    let listRunsCalls = 0
    let runs: AgentRunSummary[] = []
    let queue: AgentQueueView = {
      paused: false,
      revision: 1,
      items: [{ id: 'm-late', text: pausing, mode: 'queue', status: 'pending' }],
    }
    const sends: string[] = []
    const subscribeCalls: Array<{ runId?: string; afterSeq?: number | null }> = []
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        sends.push(request.prompt)
        queue = {
          paused: false,
          revision: 2,
          items: [{ id: 'm-late', text: request.prompt, mode: 'queue', status: 'pending' }],
        }
        return {
          sessionId: 's-late',
          messageId: 'm-late',
          messages: [conversationUserMessage('m-late', request.prompt)],
          conflicts: [],
        }
      },
      async listRuns() {
        listRunsCalls += 1
        return runs.map((run) => ({ ...run }))
      },
      async getQueue() {
        return { ...queue, items: queue.items.map((item) => ({ ...item })) }
      },
      async updateQueue(_sessionId, update) {
        if (update.paused === true) {
          queue = { ...queue, paused: true, revision: queue.revision + 1 }
        } else if (update.paused === false) {
          // 恢复后服务端立刻派发：队列回执视图里出现 active run 与其消息。
          queue = {
            paused: false,
            revision: queue.revision + 1,
            activeRunId: 'r-late',
            activeRunMessageId: 'm-late',
            items: [{ id: 'm-late', text: pausing, mode: 'queue', status: 'sending', dispatching: true }],
          }
          runs = [{ runId: 'r-late', sessionId: 's-late', messageId: 'm-late', status: 'running', latestSeq: 2 }]
        }
        return { ...queue, items: queue.items.map((item) => ({ ...item })) }
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        subscribeCalls.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        const rid = options?.runId ?? ''
        const run = runs.find((item) => item.runId === rid)
        yield {
          seq: 0,
          kind: 'snapshot',
          run: run ?? { runId: rid, sessionId: 's-late', messageId: 'm-late', status: 'running', latestSeq: 2 },
        }
        yield { seq: 1, kind: 'text_delta', runId: rid, text: '迟到的回答' }
        // 终态同事务清掉 queue active 并移除已完成项。
        queue = { paused: false, revision: queue.revision + 1, items: [] }
        yield {
          seq: 2,
          kind: 'terminal',
          runId: rid,
          status: 'succeeded',
          run: { runId: rid, sessionId: 's-late', messageId: 'm-late', status: 'completed', latestSeq: 2 },
        }
      },
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt(pausing, { idempotencyKey: 'k-late' })
      })
      // 发送回执触发一次 listRuns（返回空：尚未派发）；同一待匹配消息的队列回读不重复发起。
      await waitFor(
        () => listRunsCalls === 1 && mounted.store.getState().queue.some((entry) => entry.id === 'm-late'),
        2000,
      )
      // 未命中后清 inFlight，真实排队项可见；没有再次提交，也没有继续轮询。
      expect(mounted.store.getState().runId).toBeNull()
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['m-late'])
      expect(sends).toEqual([pausing])
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 120))
      })
      expect(listRunsCalls).toBe(1)

      // 暂停：只同步真实队列状态，不开启发现。
      await act(async () => {
        mounted.current.toggleQueuePaused()
      })
      await waitFor(() => mounted.store.getState().queuePaused === true)
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 60))
      })
      expect(listRunsCalls).toBe(1)
      expect(mounted.store.getState().queue.some((entry) => entry.id === 'm-late')).toBe(true)
      expect(subscribeCalls).toEqual([])

      // 恢复：回执视图里出现 active → 一次性 listRuns 按 messageId 匹配 r-late 并流式收尾。
      await act(async () => {
        mounted.current.toggleQueuePaused()
      })
      await waitFor(() => mounted.store.getState().runStatus === 'completed', 2500)
      expect(mounted.store.getState().runId).toBe('r-late')
      expect(subscribeCalls).toEqual([{ runId: 'r-late', afterSeq: null }])
      expect(
        mounted.store.getState().messages.find((message) => message.id === 'run:r-late')?.text,
      ).toBe('迟到的回答')
      expect(sends).toEqual([pausing])
      expect(mounted.store.getState().queue).toEqual([])
      expect(mounted.store.getState().messages.some((message) => message.kind === 'error')).toBe(false)
      // 终态后无真实后续排队：不再继续发现 / 空转。
      const after = listRunsCalls
      expect(after).toBe(2)
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 120))
      })
      expect(listRunsCalls).toBe(after)
    } finally {
      await mounted.cleanup()
    }
  })

  test('乱序队列回包：更早请求的旧 GET 与更新请求的旧 revision 都不覆盖新状态，failed 项保持可见', async () => {
    const { act } = await import('react')
    const { createAgentStore } = await import('../model/store')
    const store = createAgentStore()
    store.getState().setSessionId('s-q')
    const getResolvers: Array<(view: AgentQueueView) => void> = []
    const updateResolvers: Array<(view: AgentQueueView) => void> = []
    const updateCalls: unknown[] = []
    const sends: string[] = []
    const qView = (overrides: Partial<AgentQueueView> = {}): AgentQueueView => ({
      paused: false,
      revision: 1,
      items: [
        { id: 'q1', text: '第一条', mode: 'queue', status: 'pending' },
        { id: 'q2', text: '第二条', mode: 'queue', status: 'pending' },
        { id: 'qfail', text: '失败项', mode: 'queue', status: 'failed' },
      ],
      ...overrides,
    })
    const transport = conversationTransport({
      async sendMessage(sessionId, request) {
        sends.push(request.prompt)
        if (sends.length === 1) {
          return {
            sessionId: 's-q',
            messageId: 'm-send-1',
            runId: 'r-q',
            messages: [conversationUserMessage('m-send-1', request.prompt)],
            conflicts: [],
          }
        }
        return {
          sessionId,
          messageId: 'm-send-2',
          messages: [conversationUserMessage('m-send-2', request.prompt)],
          conflicts: [],
        }
      },
      async *subscribeEvents(_sessionId, _cursor, signal, options) {
        const rid = options?.runId ?? ''
        yield {
          seq: 0,
          kind: 'snapshot',
          run: { runId: rid, sessionId: 's-q', messageId: 'm-send-1', status: 'running', latestSeq: 0 },
        }
        await new Promise<void>((resolve) => {
          if (signal.aborted) resolve()
          else signal.addEventListener('abort', () => resolve(), { once: true })
        })
      },
      async getQueue() {
        return new Promise<AgentQueueView>((resolve) => {
          getResolvers.push(resolve)
        })
      },
      async updateQueue(_sessionId, update) {
        updateCalls.push(update)
        return new Promise<AgentQueueView>((resolve) => {
          updateResolvers.push(resolve)
        })
      },
    })
    const mounted = await mountConversation(transport, { store })
    try {
      await waitFor(() => getResolvers.length === 1)
      await act(async () => {
        getResolvers[0]!(qView({ revision: 1 }))
      })
      await waitFor(() => store.getState().queue.length === 3)
      expect(store.getState().queue.map((entry) => entry.id)).toEqual(['q1', 'q2', 'qfail'])

      // 第一次发送：回执带 runId；deliverRequest 的队列回读（P2，更早发起）先挂起。
      await act(async () => {
        store.getState().setDraft('先发一条')
        mounted.current.send('queue')
      })
      await waitFor(() => sends.length === 1 && getResolvers.length === 2)
      await waitFor(() => store.getState().runId === 'r-q')

      // 暂停：写回执 rev 3 / paused true 先返回并落地。
      await act(async () => {
        mounted.current.toggleQueuePaused()
      })
      await waitFor(() => updateResolvers.length === 1)
      await act(async () => {
        updateResolvers[0]!(qView({ revision: 3, paused: true }))
      })
      await waitFor(() => store.getState().queuePaused === true)
      expect(updateCalls[0]).toEqual({ expectedRevision: 1, paused: true })

      // 迟到的 P2：更早发起的请求，rev 2 / paused false / 少了真实排队项与 failed 项 → 不得覆盖。
      await act(async () => {
        getResolvers[1]!(
          qView({
            revision: 2,
            paused: false,
            items: [{ id: 'q1', text: '第一条', mode: 'queue', status: 'pending' }],
          }),
        )
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(store.getState().queuePaused).toBe(true)
      expect(store.getState().queue.map((entry) => entry.id)).toEqual(['q1', 'q2', 'qfail'])

      // 第二次发送（运行中排队）：新发起的 GET 却返回旧 revision 2 → revision 守卫同样作废。
      await act(async () => {
        store.getState().setDraft('再排一条')
        mounted.current.send('queue')
      })
      await waitFor(() => sends.length === 2 && getResolvers.length === 3)
      await act(async () => {
        getResolvers[2]!(qView({ revision: 2, paused: false }))
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(store.getState().queuePaused).toBe(true)
      expect(store.getState().queue.map((entry) => entry.id)).toEqual(['q1', 'q2', 'qfail'])

      // 后续 CAS 使用最新 revision 3；写入回执（rev 4）落地；failed 项始终保留可见。
      await act(async () => {
        mounted.current.queuePromote('q2')
      })
      await waitFor(() => updateResolvers.length === 2)
      expect(updateCalls[1]).toEqual({ expectedRevision: 3, promoteMessageId: 'q2' })
      await act(async () => {
        updateResolvers[1]!(qView({ revision: 4, paused: true }))
      })
      await waitFor(() => store.getState().queue.length === 3)
      expect(store.getState().queue.some((entry) => entry.id === 'qfail' && entry.status === 'failed')).toBe(true)
    } finally {
      await mounted.cleanup()
    }
  })

  test('工具与审批重连：afterSeq 续读、游标 seq 的 snapshot 与同 seq 的 approval+status 都生效，工具结果与分隔不重复', async () => {
    const { act } = await import('react')
    const approval: AgentApprovalSnapshot = {
      approvalId: 'ap-tool',
      title: 'canvas.write',
      objects: [{ opId: 'call-1', label: 'write node', decision: 'pending' }],
      reason: 'needs approval',
      decided: false,
    }
    const run: AgentRunSummary = {
      runId: 'r-tool',
      sessionId: 's-tool',
      messageId: 'm-tool',
      status: 'running',
      latestSeq: 6,
    }
    const sends: string[] = []
    const subscribeCalls: Array<{ runId?: string; afterSeq?: number | null }> = []
    let streamIndex = 0
    let getRunCalls = 0
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        sends.push(request.prompt)
        return {
          sessionId: 's-tool',
          messageId: 'm-tool',
          messages: [conversationUserMessage('m-tool', request.prompt)],
          conflicts: [],
        }
      },
      async listRuns() {
        return [{ ...run }]
      },
      async getRun(runId) {
        getRunCalls += 1
        if (getRunCalls === 1) {
          // 第一次流中断时仍在运行（没有 terminal）。
          return { run: { ...run, runId, status: 'running', latestSeq: 6 }, approval: null }
        }
        return {
          run: { ...run, runId, status: 'waiting_approval', approval, latestSeq: 6 },
          approval,
        }
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        subscribeCalls.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        streamIndex += 1
        if (streamIndex === 1) {
          yield { seq: 0, kind: 'snapshot', run: { ...run } }
          yield { seq: 1, kind: 'text_delta', runId: 'r-tool', text: '先查画布' }
          yield { seq: 2, kind: 'tool_call', runId: 'r-tool', callId: 'call-1', name: 'canvas.read' }
          yield {
            seq: 3,
            kind: 'tool_result',
            runId: 'r-tool',
            callId: 'call-1',
            name: 'canvas.read',
            status: 'ok',
            text: 'nodes: 2',
          }
          // 流在工具结果后断开（没有 terminal）。
          return
        }
        // 重连：先来沿用游标 seq=3 的 snapshot，再重叠投递已消费的 seq 3 工具结果，
        // 随后 approval + status 同 seq 4（适配器拆帧），最后续完正文与终态。
        yield {
          seq: 3,
          kind: 'snapshot',
          run: { ...run, status: 'waiting_approval', approval, latestSeq: 6 },
        }
        yield {
          seq: 3,
          kind: 'tool_result',
          runId: 'r-tool',
          callId: 'call-1',
          name: 'canvas.read',
          status: 'ok',
          text: 'nodes: 2',
        }
        yield { seq: 4, kind: 'approval', runId: 'r-tool', approval }
        yield {
          seq: 4,
          kind: 'status',
          runId: 'r-tool',
          status: 'pending_approval',
          run: { ...run, status: 'waiting_approval', approval, latestSeq: 6 },
        }
        yield { seq: 5, kind: 'text_delta', runId: 'r-tool', text: '确认后继续' }
        yield {
          seq: 6,
          kind: 'terminal',
          runId: 'r-tool',
          status: 'succeeded',
          run: { ...run, status: 'completed', latestSeq: 6 },
        }
      },
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt('查画布', { idempotencyKey: 'k-tool' })
      })
      // 第一次流断在工具结果之后：保留真实内容 + 中断错误卡，不伪造 terminal。
      await waitFor(() =>
        mounted.store.getState().messages.some((message) => message.id === 'run:r-tool:stream-error'),
      )
      expect(mounted.store.getState().runStatus).toBe('running')
      expect(
        mounted.store.getState().messages.find((message) => message.id === 'run:r-tool')?.text,
      ).toBe('先查画布')
      expect(
        mounted.store.getState().messages.find((message) => message.id === 'run:r-tool')?.toolCalls[0],
      ).toMatchObject({ id: 'call-1', status: 'done' })

      await act(async () => {
        mounted.current.retryRun()
      })
      await waitFor(() => subscribeCalls.length === 2)
      expect(subscribeCalls).toEqual([
        { runId: 'r-tool', afterSeq: null },
        { runId: 'r-tool', afterSeq: 3 },
      ])
      await waitFor(() => mounted.store.getState().approval?.approvalId === 'ap-tool')
      await waitFor(() => mounted.store.getState().runStatus === 'completed')

      const assistant = mounted.store
        .getState()
        .messages.find((message) => message.id === 'run:r-tool')
      // 工具后新正文仍以空行分隔（snapshot 不重置 afterTool）；重叠投递的 seq 3 工具结果不重复；
      // 重复文本不会被误去重。
      expect(assistant?.text).toBe('先查画布\n\n确认后继续')
      expect(assistant?.toolCalls).toHaveLength(1)
      expect(assistant?.toolCalls[0]).toMatchObject({ id: 'call-1', status: 'done' })
      expect(assistant?.streaming).toBe(false)
      expect(assistant?.status).toBe('completed')
      expect(
        mounted.store.getState().messages.some((message) => message.id === 'run:r-tool:stream-error'),
      ).toBe(false)
      expect(sends).toEqual(['查画布'])
      expect(getRunCalls).toBeGreaterThanOrEqual(2)
    } finally {
      await mounted.cleanup()
    }
  })

  test('真实追加与撤回：运行中排队项保留可见，终态后按服务端队列顺序接续下一条；撤回不提交也不吞失败项', async () => {
    const { act } = await import('react')
    let revision = 1
    let active: { runId: string; messageId: string } | null = null
    let items: AgentQueueEntry[] = []
    let runs: AgentRunSummary[] = []
    const sends: string[] = []
    const subscribeCalls: string[] = []
    let listRunsCalls = 0
    let releaseFirst!: () => void
    const firstGate = new Promise<void>((resolve) => {
      releaseFirst = resolve
    })
    const snapshotView = (): AgentQueueView => ({
      paused: false,
      revision,
      items: items.map((item) => ({ ...item })),
      ...(active ? { activeRunId: active.runId, activeRunMessageId: active.messageId } : {}),
    })
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        sends.push(request.prompt)
        const n = sends.length
        const messageId = `m-${n}`
        const runId = `r-${n}`
        revision += 1
        items = [...items, { id: messageId, text: request.prompt, mode: 'queue', status: 'pending' }]
        if (n === 1) {
          // 第一条立即被调度器 claim 并建 run。
          items = items.map((item) =>
            item.id === messageId ? { ...item, status: 'sending', dispatching: true } : item,
          )
          active = { runId, messageId }
          runs = [{ runId, sessionId: 's-multi', messageId, status: 'running', latestSeq: 2, createdAt: 1 }]
        }
        return {
          sessionId: 's-multi',
          messageId,
          messages: [conversationUserMessage(messageId, request.prompt)],
          conflicts: [],
        }
      },
      async getQueue() {
        return snapshotView()
      },
      async removeQueuedMessage(_sessionId, messageId) {
        revision += 1
        items = items.filter((item) => item.id !== messageId)
        return snapshotView()
      },
      async listRuns() {
        listRunsCalls += 1
        return runs.map((item) => ({ ...item }))
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        const rid = options?.runId ?? ''
        subscribeCalls.push(rid)
        const run = runs.find((item) => item.runId === rid)
        yield {
          seq: 0,
          kind: 'snapshot',
          run: run ?? { runId: rid, sessionId: 's-multi', status: 'running', latestSeq: 2 },
        }
        if (rid === 'r-1') {
          yield { seq: 1, kind: 'text_delta', runId: rid, text: '第一答' }
          await firstGate
          // r-1 终态：同事务释放 active、移除已完成项，调度器接着派发真实队列里下一条 m-2。
          items = items.filter((item) => item.id !== 'm-1')
          active = { runId: 'r-2', messageId: 'm-2' }
          items = items.map((item) =>
            item.id === 'm-2' ? { ...item, status: 'sending', dispatching: true } : item,
          )
          runs = [
            { runId: 'r-2', sessionId: 's-multi', messageId: 'm-2', status: 'running', latestSeq: 2, createdAt: 2 },
            ...runs,
          ]
          yield {
            seq: 2,
            kind: 'terminal',
            runId: rid,
            status: 'succeeded',
            run: { ...run!, status: 'completed', latestSeq: 2 },
          }
          return
        }
        if (rid === 'r-2') {
          yield { seq: 1, kind: 'text_delta', runId: rid, text: '第二答' }
          items = []
          active = null
          yield {
            seq: 2,
            kind: 'terminal',
            runId: rid,
            status: 'succeeded',
            run: { ...run!, status: 'completed', latestSeq: 2 },
          }
        }
      },
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt('第一问', { idempotencyKey: 'k-m-1' })
      })
      await waitFor(() =>
        mounted.store.getState().messages.some((message) => message.id === 'run:r-1' && message.text === '第一答'),
      )
      expect(mounted.store.getState().runId).toBe('r-1')

      // 运行中真实追加两条排队消息：第三方排队消息留在托盘可见（未被吞掉）。
      await act(async () => {
        mounted.store.getState().setDraft('第二问')
        mounted.current.send('queue')
      })
      await waitFor(() => mounted.store.getState().queue.some((entry) => entry.id === 'm-2'))
      await act(async () => {
        mounted.store.getState().setDraft('第三问（稍后撤回）')
        mounted.current.send('queue')
      })
      await waitFor(() => mounted.store.getState().queue.map((entry) => entry.id).join(',') === 'm-2,m-3')
      expect(mounted.store.getState().runId).toBe('r-1')

      // 撤回 m-3：走真实 CAS 回执；托盘只保留仍真实排队的 m-2。
      await act(async () => {
        mounted.current.queueRemove('m-3')
      })
      await waitFor(() => mounted.store.getState().queue.map((entry) => entry.id).join(',') === 'm-2')
      expect(sends).toEqual(['第一问', '第二问', '第三问（稍后撤回）'])

      // r-1 终态：handleRunFinished 只释放 r-1 的 m-1 追踪，不影响 m-2；按服务端队列接续 r-2。
      releaseFirst()
      await waitFor(() => mounted.store.getState().runStatus === 'completed', 2500)
      expect(mounted.store.getState().runId).toBe('r-2')
      expect(subscribeCalls).toEqual(['r-1', 'r-2'])
      expect(
        mounted.store.getState().messages.find((message) => message.id === 'run:r-1')?.text,
      ).toBe('第一答')
      expect(
        mounted.store.getState().messages.find((message) => message.id === 'run:r-2')?.text,
      ).toBe('第二答')
      // 撤回的 m-3 没有被提交成 run，也没有新的发送。
      expect(sends).toEqual(['第一问', '第二问', '第三问（稍后撤回）'])
      expect(mounted.store.getState().messages.some((message) => message.id === 'run:r-3')).toBe(false)
      expect(mounted.store.getState().queue).toEqual([])
      // 两次终态各只做一轮真实后续发现；空队列后不再轮询。
      expect(listRunsCalls).toBe(2)
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 120))
      })
      expect(listRunsCalls).toBe(2)
    } finally {
      await mounted.cleanup()
    }
  })

  test('Session SSE 主源：snapshot 驱动 queue 与 active_run；同 revision 更新 active_run.status、旧 revision 丢弃、active_run=null 不伪造结束', async () => {
    const { act } = await import('react')
    const sse = createSessionSseFake('s-main')
    const runSubscriptions: Array<{ runId?: string; afterSeq?: number | null }> = []
    let listRunsCalls = 0
    const transport = conversationTransport({
      async sendMessage() {
        throw new Error('unused')
      },
      subscribeEvents: hangingRunEvents(runSubscriptions),
      subscribeSessionEvents: sse.subscribeSessionEvents,
      async listRuns() {
        listRunsCalls += 1
        return []
      },
    })
    const mounted = await mountConversation(transport, { sessionId: 's-main' })
    try {
      await waitFor(
        () => sse.subscriptions.length === 1 && sse.subscriptions[0]?.sessionId === 's-main',
      )
      const queueView = (
        revision: number,
        options: { paused?: boolean; items?: AgentQueueEntry[]; active?: boolean } = {},
      ): AgentQueueView => ({
        paused: options.paused ?? true,
        revision,
        items: options.items ?? [{ id: 'm-q1', text: '排队一', mode: 'queue', status: 'pending' }],
        ...(options.active
          ? { activeRunId: 'r-1', activeRunMessageId: 'm-1' }
          : {}),
      })
      const activeRun = (status: AgentRunStatus): AgentRunSummary => ({
        runId: 'r-1',
        sessionId: 's-main',
        messageId: 'm-1',
        status,
        latestSeq: 3,
      })

      await act(async () => {
        sse.emit({
          kind: 'snapshot',
          revision: 3,
          queue: queueView(3, { active: true }),
          activeRun: activeRun('running'),
        })
      })
      await waitFor(
        () => mounted.store.getState().runId === 'r-1' && mounted.store.getState().queuePaused === true,
      )
      expect(mounted.store.getState().runStatus).toBe('running')
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['m-q1'])
      expect(runSubscriptions).toEqual([{ runId: 'r-1', afterSeq: null }])
      // active_run 非空 → 不需要 listRuns 兜底。
      expect(listRunsCalls).toBe(0)

      // 同 revision、仅 active_run.status 变化（running → waiting_approval）：必须更新，不重复挂接。
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 3,
          queue: queueView(3, { active: true }),
          activeRun: activeRun('waiting_approval'),
        })
      })
      await waitFor(() => mounted.store.getState().runStatus === 'waiting_approval')
      expect(runSubscriptions).toHaveLength(1)
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 3,
          queue: queueView(3, { active: true }),
          activeRun: activeRun('running'),
        })
      })
      await waitFor(() => mounted.store.getState().runStatus === 'running')

      // 旧 revision 的迟到 state：即使带终态 / 不同队列，也整体丢弃（不能改状态与队列）。
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 2,
          queue: queueView(2, { paused: false, items: [] }),
          activeRun: activeRun('completed'),
        })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(mounted.store.getState().runStatus).toBe('running')
      expect(mounted.store.getState().queuePaused).toBe(true)
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['m-q1'])
      expect(mounted.store.getState().runId).toBe('r-1')
      expect(listRunsCalls).toBe(0)

      // 新 revision 且 active_run=null：不伪造结束（Run SSE terminal 仍负责）；仅此新 revision 触发一次兜底。
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 4,
          queue: queueView(4, { paused: false }),
          activeRun: null,
        })
      })
      await waitFor(() => listRunsCalls === 1)
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(mounted.store.getState().runId).toBe('r-1')
      expect(mounted.store.getState().runStatus).toBe('running')
      expect(mounted.store.getState().queuePaused).toBe(false)
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['m-q1'])
      expect(listRunsCalls).toBe(1)

      // 同 revision 重复 state：不重复兜底（同 revision 只尝试一次）。
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 4,
          queue: queueView(4, { paused: false }),
          activeRun: null,
        })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40))
      })
      expect(listRunsCalls).toBe(1)

      // 再来新 revision：可再试一次（仍 active_run 空 + pending 未匹配）。
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 5,
          queue: queueView(5, { paused: false }),
          activeRun: null,
        })
      })
      await waitFor(() => listRunsCalls === 2)
      expect(runSubscriptions).toHaveLength(1)
    } finally {
      await mounted.cleanup()
    }
  })

  test('Session SSE 快完成兜底：同 revision 只尝试一次，新 revision 可再试；只按 messageId 精确挂接已终态 run（不取 runs[0]、不重复提交）', async () => {
    const { act } = await import('react')
    const sse = createSessionSseFake('s-fast')
    const oldRun: AgentRunSummary = {
      runId: 'r-old',
      sessionId: 's-fast',
      messageId: 'm-old',
      status: 'completed',
      latestSeq: 3,
      createdAt: 1,
    }
    const fastRun: AgentRunSummary = {
      runId: 'r-fast',
      sessionId: 's-fast',
      messageId: 'm-fast',
      status: 'completed',
      latestSeq: 2,
      createdAt: 2,
    }
    let listRunsCalls = 0
    const sends: string[] = []
    const runSubscriptions: Array<{ runId?: string; afterSeq?: number | null }> = []
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        sends.push(request.prompt)
        return {
          sessionId: 's-fast',
          messageId: 'm-fast',
          messages: [conversationUserMessage('m-fast', request.prompt)],
          conflicts: [],
        }
      },
      async listRuns() {
        listRunsCalls += 1
        // 第一轮只返回旧终态 run；新 run 在下一 revision 才可见且旧 run 仍排第一。
        return listRunsCalls === 1 ? [{ ...oldRun }] : [{ ...oldRun }, { ...fastRun }]
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        runSubscriptions.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        if (options?.runId !== 'r-fast') return
        yield { seq: 0, kind: 'snapshot', run: { ...fastRun } }
        yield { seq: 1, kind: 'text_delta', runId: 'r-fast', text: '秒回' }
        yield { seq: 2, kind: 'terminal', runId: 'r-fast', status: 'succeeded', run: { ...fastRun } }
      },
      subscribeSessionEvents: sse.subscribeSessionEvents,
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt('快问', { idempotencyKey: 'k-fast' })
      })
      await waitFor(() => sse.subscriptions.some((sub) => sub.sessionId === 's-fast'))
      // SSE 主源：发送回执本身不触发 listRuns，等 Session SSE 的 active_run / 新 revision 兜底。
      expect(listRunsCalls).toBe(0)
      const queue = (revision: number): AgentQueueView => ({
        paused: false,
        revision,
        items: [{ id: 'm-fast', text: '快问', mode: 'queue', status: 'pending' }],
      })

      await act(async () => {
        sse.emit({
          kind: 'snapshot',
          sessionId: 's-fast',
          revision: 1,
          queue: queue(1),
          activeRun: null,
        })
      })
      // 首帧 snapshot 是新 revision：pending m-fast 尚未匹配 → 只做一次 listRuns（返回旧 run，不误挂）。
      await waitFor(
        () => listRunsCalls === 1 && mounted.store.getState().queue.some((entry) => entry.id === 'm-fast'),
      )
      expect(mounted.store.getState().runId).toBeNull()
      expect(mounted.store.getState().messages.some((message) => message.id === 'run:r-old')).toBe(false)
      expect(runSubscriptions).toEqual([])

      // 同 revision 的 state（如仅 active_run 投影变化）不得再次调用 listRuns。
      await act(async () => {
        sse.emit({
          kind: 'state',
          sessionId: 's-fast',
          revision: 1,
          queue: queue(1),
          activeRun: null,
        })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40))
      })
      expect(listRunsCalls).toBe(1)

      // 新 revision：可再试一次；旧终态 run 排第一也不能被选中，按 m-fast 精确挂接已终态 r-fast。
      await act(async () => {
        sse.emit({
          kind: 'state',
          sessionId: 's-fast',
          revision: 2,
          queue: queue(2),
          activeRun: null,
        })
      })
      await waitFor(() => {
        const assistant = mounted.store.getState().messages.find((message) => message.id === 'run:r-fast')
        return (
          assistant?.text === '秒回' &&
          assistant.streaming === false &&
          mounted.store.getState().runStatus === 'completed'
        )
      }, 2500)
      expect(listRunsCalls).toBe(2)
      expect(runSubscriptions).toEqual([{ runId: 'r-fast', afterSeq: null }])
      expect(sends).toEqual(['快问'])
      expect(mounted.store.getState().runId).toBe('r-fast')
      expect(mounted.store.getState().messages.some((message) => message.id === 'run:r-old')).toBe(false)
      expect(mounted.store.getState().messages.some((message) => message.kind === 'error')).toBe(false)
    } finally {
      await mounted.cleanup()
    }
  })

  test('Session SSE 断线窗口内 hook 不轮询；同一订阅重连后由新 revision 恢复快完成兜底与 Run SSE 收尾', async () => {
    const { act } = await import('react')
    const sseCalls: string[] = []
    const oldRun: AgentRunSummary = {
      runId: 'r-old',
      sessionId: 's-re',
      messageId: 'm-old',
      status: 'completed',
      latestSeq: 1,
      createdAt: 1,
    }
    const fastRun: AgentRunSummary = {
      runId: 'r-fast',
      sessionId: 's-re',
      messageId: 'm-re',
      status: 'completed',
      latestSeq: 2,
      createdAt: 2,
    }
    let listRunsCalls = 0
    const runSubscriptions: Array<{ runId?: string; afterSeq?: number | null }> = []
    const transport = conversationTransport({
      async sendMessage(_sessionId, request) {
        return {
          sessionId: 's-re',
          messageId: 'm-re',
          messages: [conversationUserMessage('m-re', request.prompt)],
          conflicts: [],
        }
      },
      async listRuns() {
        listRunsCalls += 1
        return listRunsCalls === 1 ? [] : [{ ...oldRun }, { ...fastRun }]
      },
      async *subscribeEvents(_sessionId, _cursor, _signal, options) {
        runSubscriptions.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        if (options?.runId !== 'r-fast') return
        yield { seq: 0, kind: 'snapshot', run: { ...fastRun } }
        yield { seq: 1, kind: 'text_delta', runId: 'r-fast', text: '恢复了' }
        yield { seq: 2, kind: 'terminal', runId: 'r-fast', status: 'succeeded', run: { ...fastRun } }
      },
      subscribeSessionEvents(sessionId, signal) {
        sseCalls.push(sessionId)
        return (async function* () {
          const view = (revision: number, items: AgentQueueEntry[]): AgentQueueView => ({
            paused: false,
            revision,
            items,
          })
          const pending = [{ id: 'm-re', text: '断线恢复', mode: 'queue' as const, status: 'pending' as const }]
          yield {
            kind: 'snapshot' as const,
            sessionId,
            revision: 1,
            at: 1,
            queue: view(1, pending),
            activeRun: null,
          }
          // 模拟适配器内部退避后重连（hook 只看到同一个迭代器继续产出）：重连首帧仍 snapshot（同 revision）。
          await new Promise((resolve) => setTimeout(resolve, 180))
          if (signal.aborted) return
          yield {
            kind: 'snapshot' as const,
            sessionId,
            revision: 1,
            at: 2,
            queue: view(1, pending),
            activeRun: null,
          }
          // 重连后的新 revision：run 已在服务端极快完成并清空 active_run。
          yield {
            kind: 'state' as const,
            sessionId,
            revision: 2,
            at: 3,
            queue: view(2, []),
            activeRun: null,
          }
        })()
      },
    })
    const mounted = await mountConversation(transport)
    try {
      await act(async () => {
        mounted.current.startPrompt('断线恢复', { idempotencyKey: 'k-re' })
      })
      await waitFor(
        () => listRunsCalls === 1 && mounted.store.getState().queue.some((entry) => entry.id === 'm-re'),
      )
      // 断线退避窗口内没有任何新的 listRuns（hook 不轮询；重试只发生在 adapter 内部）。
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 50))
      })
      expect(listRunsCalls).toBe(1)
      await waitFor(() => mounted.store.getState().runStatus === 'completed', 3000)
      expect(listRunsCalls).toBe(2)
      expect(sseCalls).toEqual(['s-re'])
      expect(runSubscriptions).toEqual([{ runId: 'r-fast', afterSeq: null }])
      expect(mounted.store.getState().runId).toBe('r-fast')
      expect(
        mounted.store.getState().messages.find((message) => message.id === 'run:r-fast')?.text,
      ).toBe('恢复了')
      expect(mounted.store.getState().messages.some((message) => message.id === 'run:r-old')).toBe(false)
      // 完成后不再有任何轮询。
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 100))
      })
      expect(listRunsCalls).toBe(2)
    } finally {
      await mounted.cleanup()
    }
  })

  test('Session SSE 切换会话 / 卸载立即 abort；旧会话迟到事件不得写当前会话', async () => {
    const { act } = await import('react')
    interface Channel {
      sessionId: string
      signal: AbortSignal
      push: (event: AgentSessionEvent) => void
      close: () => void
    }
    const channels: Channel[] = []
    // 故意不响应 AbortSignal 的生成器：用来验证 hook 自己的 signal + sessionId + gen 守卫。
    const subscribeSessionEvents = (sessionId: string, signal: AbortSignal): AsyncIterable<AgentSessionEvent> => {
      const queue: AgentSessionEvent[] = []
      let wake: (() => void) | null = null
      let closed = false
      const channel: Channel = {
        sessionId,
        signal,
        push(event) {
          queue.push(event)
          wake?.()
          wake = null
        },
        close() {
          closed = true
          wake?.()
          wake = null
        },
      }
      channels.push(channel)
      return {
        [Symbol.asyncIterator]() {
          return {
            async next() {
              for (;;) {
                if (queue.length > 0) return { done: false as const, value: queue.shift()! }
                if (closed) return { done: true as const, value: undefined }
                await new Promise<void>((resolve) => {
                  wake = resolve
                })
              }
            },
            async return() {
              closed = true
              return { done: true as const, value: undefined }
            },
          }
        },
      }
    }
    let listRunsCalls = 0
    const runSubscriptions: Array<{ runId?: string }> = []
    const transport = conversationTransport({
      async loadSession(sessionId) {
        return makeSnapshot(sessionId, `msg-${sessionId}`)
      },
      async sendMessage() {
        throw new Error('unused')
      },
      subscribeEvents: hangingRunEvents(runSubscriptions),
      async listRuns() {
        listRunsCalls += 1
        return []
      },
      subscribeSessionEvents,
    })
    const mounted = await mountConversation(transport)
    let cleaned = false
    try {
      await act(async () => {
        mounted.current.switchSession('A')
      })
      await waitFor(
        () => mounted.store.getState().sessionId === 'A' && channels.length === 1,
      )
      await waitFor(() => mounted.store.getState().messages.some((message) => message.id === 'm-A'))
      const channelA = channels[0]!
      await act(async () => {
        channelA.push({
          kind: 'snapshot',
          sessionId: 'A',
          revision: 1,
          at: 1,
          queue: {
            paused: true,
            revision: 1,
            items: [{ id: 'q-A', text: 'A queue', mode: 'queue', status: 'pending' }],
          },
          activeRun: null,
        })
      })
      await waitFor(() => mounted.store.getState().queue.some((entry) => entry.id === 'q-A'))
      expect(mounted.store.getState().queuePaused).toBe(true)

      await act(async () => {
        mounted.current.switchSession('B')
      })
      // 切换立即 abort 旧会话 SSE（不等 effect cleanup）。
      expect(channelA.signal.aborted).toBe(true)
      await waitFor(
        () => mounted.store.getState().sessionId === 'B' && channels.length === 2,
      )
      await waitFor(() => mounted.store.getState().messages.some((message) => message.id === 'm-B'))
      expect(mounted.store.getState().queue).toEqual([])
      const channelB = channels[1]!
      await act(async () => {
        channelB.push({
          kind: 'snapshot',
          sessionId: 'B',
          revision: 1,
          at: 1,
          queue: {
            paused: true,
            revision: 1,
            items: [{ id: 'q-B', text: 'B queue', mode: 'queue', status: 'pending' }],
          },
          activeRun: null,
        })
      })
      await waitFor(() => mounted.store.getState().queue.some((entry) => entry.id === 'q-B'))

      // A 的迟到 state（无视 abort 继续吐出）不得覆盖当前 B 的队列 / run / 消息。
      await act(async () => {
        channelA.push({
          kind: 'state',
          sessionId: 'A',
          revision: 2,
          at: 2,
          queue: { paused: false, revision: 2, items: [] },
          activeRun: {
            runId: 'r-A-late',
            sessionId: 'A',
            messageId: 'm-active',
            status: 'running',
            latestSeq: 2,
          },
        })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40))
      })
      expect(mounted.store.getState().sessionId).toBe('B')
      expect(mounted.store.getState().runId).toBeNull()
      expect(mounted.store.getState().queuePaused).toBe(true)
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['q-B'])
      expect(mounted.store.getState().messages.some((message) => message.id === 'm-A')).toBe(false)
      expect(runSubscriptions).toEqual([])

      // 卸载立即 abort B；卸载后的迟到事件同样不得写 store。
      const signalB = channelB.signal
      await mounted.cleanup()
      cleaned = true
      expect(signalB.aborted).toBe(true)
      await act(async () => {
        channelB.push({
          kind: 'state',
          sessionId: 'B',
          revision: 2,
          at: 2,
          queue: { paused: false, revision: 2, items: [] },
          activeRun: {
            runId: 'r-B-late',
            sessionId: 'B',
            messageId: 'm-B',
            status: 'running',
            latestSeq: 1,
          },
        })
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(mounted.store.getState().runId).toBeNull()
      expect(mounted.store.getState().sessionId).toBe('B')
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['q-B'])
      expect(runSubscriptions).toEqual([])
    } finally {
      if (!cleaned) await mounted.cleanup()
    }
  })

  test('Session SSE active_run 先到而本地旧 run 未收尾：先暂缓不抢接，旧 run terminal 后接管且两轮正文都保留', async () => {
    const { act } = await import('react')
    const { createAgentStore } = await import('../model/store')
    const sse = createSessionSseFake('s-def')
    let listRunsCalls = 0
    const subscribeCalls: Array<{ runId?: string; afterSeq?: number | null }> = []
    let releaseFirst!: () => void
    const firstGate = new Promise<void>((resolve) => {
      releaseFirst = resolve
    })
    const run1: AgentRunSummary = {
      runId: 'r-1',
      sessionId: 's-def',
      messageId: 'm-1',
      status: 'running',
      latestSeq: 1,
    }
    const run2: AgentRunSummary = {
      runId: 'r-2',
      sessionId: 's-def',
      messageId: 'm-2',
      status: 'running',
      latestSeq: 0,
    }
    const transport = conversationTransport({
      async sendMessage() {
        throw new Error('unused')
      },
      async listRuns() {
        listRunsCalls += 1
        return []
      },
      async *subscribeEvents(_sessionId, _cursor, signal, options) {
        const runId = options?.runId ?? ''
        subscribeCalls.push({ runId, afterSeq: options?.afterSeq })
        if (runId === 'r-1') {
          yield { seq: 0, kind: 'snapshot', run: { ...run1 } }
          yield { seq: 1, kind: 'text_delta', runId: 'r-1', text: '第一答' }
          await firstGate
          if (signal.aborted) return
          yield {
            seq: 2,
            kind: 'terminal',
            runId: 'r-1',
            status: 'succeeded',
            run: { ...run1, status: 'completed', latestSeq: 2 },
          }
        } else if (runId === 'r-2') {
          yield { seq: 0, kind: 'snapshot', run: { ...run2 } }
          yield { seq: 1, kind: 'text_delta', runId: 'r-2', text: '第二答' }
          yield {
            seq: 2,
            kind: 'terminal',
            runId: 'r-2',
            status: 'succeeded',
            run: { ...run2, status: 'completed', latestSeq: 2 },
          }
        }
      },
      subscribeSessionEvents: sse.subscribeSessionEvents,
    })
    const store = createAgentStore()
    store.getState().setSessionId('s-def')
    store.getState().setRun('r-1', 'running')
    const mounted = await mountConversation(transport, { store })
    try {
      await waitFor(
        () =>
          subscribeCalls.some((call) => call.runId === 'r-1') &&
          store.getState().messages.some((message) => message.id === 'run:r-1' && message.text === '第一答'),
      )
      await waitFor(
        () => sse.subscriptions.length === 1 && sse.subscriptions[0]?.sessionId === 's-def',
      )
      await act(async () => {
        sse.emit({
          kind: 'snapshot',
          revision: 1,
          queue: {
            paused: false,
            revision: 1,
            activeRunId: 'r-1',
            activeRunMessageId: 'm-1',
            items: [],
          },
          activeRun: { ...run1 },
        })
      })
      expect(listRunsCalls).toBe(0)

      // 服务端已切到 r-2，但本地 r-1 的 Run SSE terminal 还没到：暂缓，不抢接。
      await act(async () => {
        sse.emit({
          kind: 'state',
          revision: 2,
          queue: {
            paused: false,
            revision: 2,
            activeRunId: 'r-2',
            activeRunMessageId: 'm-2',
            items: [],
          },
          activeRun: { ...run2 },
        })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 40))
      })
      expect(store.getState().runId).toBe('r-1')
      expect(subscribeCalls.map((call) => call.runId)).toEqual(['r-1'])
      expect(store.getState().messages.some((message) => message.id === 'run:r-2')).toBe(false)

      // 旧 run 终态到达 → 立即接管暂缓的 r-2（两轮正文都在，旧 run 不被截断）。
      releaseFirst()
      await waitFor(
        () => store.getState().runId === 'r-2' && store.getState().runStatus === 'completed',
        2500,
      )
      expect(subscribeCalls.map((call) => call.runId)).toEqual(['r-1', 'r-2'])
      expect(store.getState().messages.find((message) => message.id === 'run:r-1')?.text).toBe('第一答')
      expect(store.getState().messages.find((message) => message.id === 'run:r-1')?.streaming).toBe(false)
      expect(store.getState().messages.find((message) => message.id === 'run:r-2')?.text).toBe('第二答')
      expect(store.getState().messages.some((message) => message.kind === 'error')).toBe(false)
      expect(listRunsCalls).toBe(0)
    } finally {
      await mounted.cleanup()
    }
  })

  test('SSE 与 HTTP 回包共用 revision/order 守卫：旧 snapshot 不覆盖已应用 HTTP 队列，更早发起的旧 HTTP 回执也不覆盖更新 SSE', async () => {
    const { act } = await import('react')
    const sse = createSessionSseFake('s-order')
    const getResolvers: Array<(view: AgentQueueView) => void> = []
    const updateResolvers: Array<(view: AgentQueueView) => void> = []
    const transport = conversationTransport({
      async sendMessage() {
        throw new Error('unused')
      },
      subscribeEvents: hangingRunEvents([]),
      subscribeSessionEvents: sse.subscribeSessionEvents,
      getQueue() {
        return new Promise<AgentQueueView>((resolve) => {
          getResolvers.push(resolve)
        })
      },
      updateQueue() {
        return new Promise<AgentQueueView>((resolve) => {
          updateResolvers.push(resolve)
        })
      },
    })
    const mounted = await mountConversation(transport, { sessionId: 's-order' })
    try {
      await waitFor(
        () =>
          sse.subscriptions.length === 1 &&
          sse.subscriptions[0]?.sessionId === 's-order' &&
          getResolvers.length === 1,
      )
      const view = (revision: number, paused: boolean, ids: string[]): AgentQueueView => ({
        paused,
        revision,
        items: ids.map((id) => ({ id, text: id, mode: 'queue' as const, status: 'pending' as const })),
      })

      // HTTP 队列回读（先发起，order 更小）先落地 revision 5。
      await act(async () => {
        getResolvers[0]!(view(5, true, ['q-http']))
      })
      await waitFor(
        () =>
          mounted.store.getState().queuePaused === true &&
          mounted.store.getState().queue.map((entry) => entry.id).join(',') === 'q-http',
      )

      // 更旧的 SSE snapshot（revision 4，后收到 / order 更大）：revision 守卫丢弃，不能覆盖新 HTTP 状态。
      await act(async () => {
        sse.emit({
          kind: 'snapshot',
          revision: 4,
          queue: view(4, false, ['q-snap']),
          activeRun: null,
        })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(mounted.store.getState().queuePaused).toBe(true)
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['q-http'])

      // 同 revision 5 的 SSE state（order 更大）：允许落地（幂等）。
      await act(async () => {
        sse.emit({ kind: 'state', revision: 5, queue: view(5, true, ['q-http']), activeRun: null })
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 20))
      })
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['q-http'])

      // 暂停 mutation 发起后、回执未返回时，更新的 SSE state（revision 6）先落地。
      await act(async () => {
        mounted.current.toggleQueuePaused()
      })
      await waitFor(() => updateResolvers.length === 1)
      await act(async () => {
        sse.emit({ kind: 'state', revision: 6, queue: view(6, true, ['q1', 'q2']), activeRun: null })
      })
      await waitFor(
        () => mounted.store.getState().queue.map((entry) => entry.id).join(',') === 'q1,q2',
      )
      // 更早发起的旧 PATCH 回执（order 更小、同为 revision 6）晚到：不得覆盖新 SSE 的队列状态。
      await act(async () => {
        updateResolvers[0]!(view(6, true, ['q1']))
      })
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 30))
      })
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['q1', 'q2'])
      expect(mounted.store.getState().queuePaused).toBe(true)
    } finally {
      await mounted.cleanup()
    }
  })
})
