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
})
