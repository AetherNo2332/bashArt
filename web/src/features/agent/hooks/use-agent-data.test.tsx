import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'
import type { AgentPorts, AgentSessionSnapshot, AgentTransport } from '../api/ports'
import type { AgentPanelDeclaration, ModelOption } from '../model/types'

const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.agent',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

const MODEL_A: ModelOption = {
  id: 'text-a',
  label: 'Text A',
  requirements: { text: true },
}

function makeSnapshot(sessionId: string, text = 'restored'): AgentSessionSnapshot {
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
    context: { measured: true, used: 100, budget: 1000, remaining: 900, cacheHitRatio: 0.2, breakdown: [] },
    capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
    trace: { stats: { requests: 1, totalUsed: 100, cacheHitRatio: 0.2 }, rows: [] },
  }
}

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

describe('useAgentData', () => {
  test('blank 模式只拉 models/sessions，不调 openSession、platform 下不调 listSkills、不写全局 store', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { createAgentStore, useAgentStore } = await import('../model/store')
    const { useAgentData } = await import('./use-agent-data')

    const calls = { open: 0, load: 0, models: 0, skills: 0, sessions: 0 }
    const transport: AgentTransport = {
      async openSession() {
        calls.open += 1
        return makeSnapshot('should-not-load')
      },
      async loadSession() {
        calls.load += 1
        return makeSnapshot('should-not-load')
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        calls.models += 1
        return [MODEL_A]
      },
      async listSkills() {
        calls.skills += 1
        return []
      },
      async listSessions() {
        calls.sessions += 1
        return [{ sessionId: 's1', title: 'S1', pinned: false, updatedAt: 1, preview: '' }]
      },
    }
    const store = createAgentStore()
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const baselineModels = useAgentStore.getState().models
    const baselineSessions = useAgentStore.getState().sessions

    function Harness() {
      useAgentData({ ports, declaration: PLATFORM_DECLARATION, store, mode: 'blank' })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness))
      })
      await waitFor(() => store.getState().models.length === 1 && store.getState().sessions.length === 1)
      expect(calls).toEqual({ open: 0, load: 0, models: 1, skills: 0, sessions: 1 })
      expect(store.getState().modelId).toBe('text-a')
      expect(useAgentStore.getState().models).toBe(baselineModels)
      expect(useAgentStore.getState().sessions).toBe(baselineSessions)
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('by-id 模式按 sessionId 调 loadSession；相同 sessionId 时跳过重拉；404/403 写明确 dataError', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { createAgentStore } = await import('../model/store')
    const { useAgentData } = await import('./use-agent-data')

    const loaded: string[] = []
    let nextError: unknown = null
    const transport: AgentTransport = {
      async openSession() {
        throw new Error('openSession must not be called in by-id mode')
      },
      async loadSession(sessionId) {
        loaded.push(sessionId)
        if (nextError !== null) throw nextError
        return makeSnapshot(sessionId, `msg-${sessionId}`)
      },
      async sendMessage() {
        throw new Error('unused')
      },
      async *subscribeEvents() {},
      async decideApproval() {},
      async listModels() {
        return [MODEL_A]
      },
      async listSkills() {
        throw new Error('listSkills must not be called for platform by-id')
      },
      async listSessions() {
        return []
      },
    }
    const store = createAgentStore()
    store.getState().setSessionId('already-live')
    const ports: AgentPorts = { transport, accountScope: 'u-1' }

    function Harness({ sessionId }: { sessionId: string }) {
      useAgentData({ ports, declaration: PLATFORM_DECLARATION, store, mode: 'by-id', sessionId })
      return null
    }
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    try {
      await act(async () => {
        root.render(createElement(Harness, { sessionId: 'already-live' }))
      })
      await new Promise((resolve) => setTimeout(resolve, 20))
      expect(loaded).toEqual([])

      await act(async () => {
        root.render(createElement(Harness, { sessionId: 's-2' }))
      })
      await waitFor(() => store.getState().sessionId === 's-2')
      expect(loaded).toEqual(['s-2'])
      expect(store.getState().messages[0]?.text).toBe('msg-s-2')
      expect(store.getState().context.measured).toBe(true)
      expect(store.getState().traceStats.requests).toBe(1)

      nextError = { kind: 'not_found', status: 404, code: 'not_found', message: 'gone' }
      await act(async () => {
        root.render(createElement(Harness, { sessionId: 's-404' }))
      })
      await waitFor(() => store.getState().dataError === 'session-not-found')
      expect(store.getState().dataLoading).toBe(false)

      nextError = { kind: 'forbidden', status: 403, code: 'forbidden', message: 'denied' }
      await act(async () => {
        root.render(createElement(Harness, { sessionId: 's-403' }))
      })
      await waitFor(() => store.getState().dataError === 'session-forbidden')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})
