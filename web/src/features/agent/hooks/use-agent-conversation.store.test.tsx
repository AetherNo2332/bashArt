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

  test('run 发现超时后清理 inFlightMessageId 并刷新队列，避免首发消息永久被隐藏', async () => {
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
      // 发现循环总计约 0+400+1000+1800 = 3200ms。
      await waitFor(
        () => listRunsCalls === 4 && store.getState().queue.some((entry) => entry.id === 'm-stalled'),
        5500,
      )
      expect(queueGets).toBeGreaterThanOrEqual(2)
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

describe('useAgentConversation 运行追踪与真实队列接续', () => {
  test('旧终态先返回时不误挂旧 run：按本轮回执 messageId 选中新 run 并重放收尾', async () => {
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
        // 第一轮只返回旧终态 run（旧实现会把它当本轮挂接 / 重放）；新 run 之后才出现且旧 run 仍排第一。
        return listRunsCalls === 1 ? [{ ...oldRun }] : [{ ...oldRun }, { ...newRun }]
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
      await waitFor(() => listRunsCalls === 1)
      expect(mounted.store.getState().runId).toBeNull()
      expect(mounted.store.getState().messages.some((message) => message.id === 'run:r-old')).toBe(false)

      await waitFor(() => mounted.store.getState().runStatus === 'completed', 2500)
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

  test('有界发现耗尽后展示真实排队项；下一次真实队列回读出现 active 后按 messageId 接续，不重复提交也不无界轮询', async () => {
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
      // 有界发现共 4 轮 ≈3.2s，期间 listRuns 全部为空（尚未派发）。
      await waitFor(() => listRunsCalls === 4, 5000)
      await waitFor(() => mounted.store.getState().queue.some((entry) => entry.id === 'm-late'), 1500)
      // 耗尽后清 inFlight，真实排队项可见；没有再次提交，也没有继续轮询。
      expect(mounted.store.getState().runId).toBeNull()
      expect(mounted.store.getState().queue.map((entry) => entry.id)).toEqual(['m-late'])
      expect(sends).toEqual([pausing])
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 120))
      })
      expect(listRunsCalls).toBe(4)

      // 暂停：只同步真实队列状态，不开启发现。
      await act(async () => {
        mounted.current.toggleQueuePaused()
      })
      await waitFor(() => mounted.store.getState().queuePaused === true)
      await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 60))
      })
      expect(listRunsCalls).toBe(4)
      expect(mounted.store.getState().queue.some((entry) => entry.id === 'm-late')).toBe(true)
      expect(subscribeCalls).toEqual([])

      // 恢复：回执视图里出现 active → 重新同步，按 messageId 匹配 r-late 并流式收尾。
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
      expect(after).toBe(5)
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
})
