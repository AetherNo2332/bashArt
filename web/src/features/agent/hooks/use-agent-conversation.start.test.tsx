import { describe, expect, test } from 'bun:test'
import { win } from '../ui/test-dom.test'
import type { AgentPorts, AgentTransport } from '../api/ports'
import type { AgentRunRequest } from '../model/types'

describe('useAgentConversation startPrompt', () => {
  test('以空 sessionId + 显式幂等键发送首发，并把 sessionId/用户消息落入局部 store', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformAdapter } = await import('../model/run-request/platform')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    const sends: Array<{ sessionId: string; request: AgentRunRequest }> = []
    const transport: AgentTransport = {
      async openSession() {
        throw new Error('openSession must not be called by startPrompt')
      },
      async sendMessage(sessionId, request) {
        sends.push({ sessionId, request })
        return {
          sessionId: sessionId || 's-new',
          messageId: 'm-1',
          messages: [
            {
              id: 'm-1',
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
        current.startPrompt('  开始创作  ', { idempotencyKey: 'home-key-1' })
      })
      const start = Date.now()
      while (store.getState().sessionId !== 's-new') {
        if (Date.now() - start > 2000) throw new Error('waitFor timeout')
        await act(async () => {
          await new Promise((resolve) => setTimeout(resolve, 10))
        })
      }
      expect(sends).toHaveLength(1)
      expect(sends[0]?.sessionId).toBe('')
      expect(sends[0]?.request).toMatchObject({
        prompt: '开始创作',
        idempotencyKey: 'home-key-1',
        definitionId: 'platform.agent',
        scope: { kind: 'platform', id: 'self' },
      })
      expect(store.getState().draft).toBe('')
      const users = store.getState().messages.filter((message) => message.kind === 'user')
      expect(users).toHaveLength(1)
      expect(users[0]).toMatchObject({
        id: 'm-1',
        clientKey: 'page:pending:home-key-1',
        text: '开始创作',
      })
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })

  test('空闲发送立即乐观插入用户气泡，失败时回滚乐观气泡并恢复草稿', async () => {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { createAgentStore } = await import('../model/store')
    const { useAgentConversation } = await import('./use-agent-conversation')
    const { platformAdapter } = await import('../model/run-request/platform')
    const { platformPanelDeclaration } = await import('../model/configs/platform')
    await initI18n()

    let rejectSend!: (reason: Error) => void
    const transport: AgentTransport = {
      async openSession() {
        throw new Error('unused')
      },
      sendMessage() {
        return new Promise((_resolve, reject) => {
          rejectSend = reject
        })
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
    store.getState().setSessionId('s-1')
    store.getState().setDraft('你好世界')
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
        current.send('queue')
      })
      const optimistic = store.getState().messages.filter((message) => message.kind === 'user')
      expect(optimistic).toHaveLength(1)
      expect(optimistic[0]?.text).toBe('你好世界')
      expect(optimistic[0]?.clientKey).toBeTruthy()

      await act(async () => {
        rejectSend(new Error('network boom'))
        await new Promise((resolve) => setTimeout(resolve, 10))
      })
      expect(store.getState().messages.filter((message) => message.kind === 'user')).toHaveLength(0)
      expect(store.getState().draft).toBe('你好世界')
    } finally {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    }
  })
})
