import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'
import type { AgentPorts, AgentSessionSnapshot, AgentTransport } from '../api/ports'
import type { AgentRunSummary } from '../model/types'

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
