import { describe, expect, test } from 'bun:test'
import { win } from '../test-dom.test'
import type {
  AgentEventSubscriptionOptions,
  AgentPorts,
  AgentReceipt,
  AgentTransport,
} from '../../api/ports'
import type {
  AgentEvent,
  AgentRunDetail,
  AgentRunRequest,
  AgentRunSummary,
  AgentRunStatus,
} from '../../model/types'
import zh from '../../messages/zh-CN'

interface FakeCalls {
  openSession: number
  send: Array<{ sessionId: string; request: AgentRunRequest }>
  cancel: string[]
  getRun: string[]
}

interface FakeHandlers {
  send?: (sessionId: string, request: AgentRunRequest) => Promise<AgentReceipt>
  subscribe?: (
    sessionId: string,
    cursor: string | null,
    signal: AbortSignal,
    options?: AgentEventSubscriptionOptions,
  ) => AsyncIterable<AgentEvent>
  getRun?: (runId: string) => Promise<AgentRunDetail>
  cancelRun?: (runId: string, reason?: string) => Promise<{ runId: string; status: AgentRunStatus }>
}

function runSummary(status: AgentRunSummary['status'], latestSeq = 0): AgentRunSummary {
  return { runId: 'r1', sessionId: 's-home', status, latestSeq }
}

function userMessage(id: string, text: string) {
  return {
    id,
    kind: 'user' as const,
    author: 'user',
    text,
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: 1,
  }
}

function makeTransport(handlers: FakeHandlers = {}) {
  const calls: FakeCalls = { openSession: 0, send: [], cancel: [], getRun: [] }
  const transport: AgentTransport = {
    async openSession() {
      calls.openSession += 1
      throw new Error('openSession must not be called by home conversation')
    },
    async sendMessage(sessionId, request) {
      calls.send.push({ sessionId, request })
      if (handlers.send) return handlers.send(sessionId, request)
      return {
        sessionId: sessionId || 's-home',
        messageId: 'm-user',
        messages: [userMessage('m-user', request.prompt)],
        conflicts: [],
      }
    },
    subscribeEvents(sessionId, cursor, signal, options) {
      return handlers.subscribe
        ? handlers.subscribe(sessionId, cursor, signal, options)
        : (async function* () {})()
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
    async cancelRun(runId, reason) {
      calls.cancel.push(runId)
      if (handlers.cancelRun) return handlers.cancelRun(runId, reason)
      return { runId, status: 'cancelled' }
    },
    async getRun(runId) {
      calls.getRun.push(runId)
      if (handlers.getRun) return handlers.getRun(runId)
      throw new Error('getRun not configured')
    },
  }
  return { calls, transport, ports: { transport, accountScope: 'u-1' } as AgentPorts }
}

async function mountHomeConversation(args: {
  ports: AgentPorts
  start: { prompt: string; idempotencyKey: string }
  onExit?: () => void
  strict?: boolean
}) {
  const { act, createElement, StrictMode } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { AgentHomeConversation } = await import('./agent-home-conversation')
  await initI18n()
  await changeLocale('zh-CN')
  const device = createFakeDevicePorts()
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  const render = async () => {
    const tree = createElement(
      DeviceProvider,
      { ports: device },
      createElement(
        TooltipProvider,
        null,
        createElement(AgentHomeConversation, { ...args, onExit: args.onExit ?? (() => undefined) }),
      ),
    )
    await act(async () => {
      root.render(args.strict ? createElement(StrictMode, null, tree) : tree)
    })
  }
  await render()
  return {
    host,
    render,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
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

function sendButton(host: unknown): HTMLButtonElement | null {
  return (host as { querySelector(selector: string): HTMLButtonElement | null }).querySelector(
    `button[aria-label="${zh['agent.composer.send']}"]`,
  )
}

function stopButton(host: unknown): HTMLButtonElement | null {
  return (host as { querySelector(selector: string): HTMLButtonElement | null }).querySelector(
    `button[aria-label="${zh['agent.composer.stop']}"]`,
  )
}

describe('AgentHomeConversation 首页整页对话面', () => {
  test('首发只调用一次、显式幂等键、pending 气泡、SSE 流式与局部 store 隔离', async () => {
    let release!: () => void
    const gate = new Promise<void>((resolve) => {
      release = resolve
    })
    const { calls, ports } = makeTransport({
      send: async (sessionId, request) => {
        await gate
        return {
          sessionId: sessionId || 's-home',
          messageId: 'm-user-1',
          runId: 'r1',
          messages: [userMessage('m-user-1', request.prompt)],
          conflicts: [],
        }
      },
      subscribe: async function* () {
        yield { seq: 0, kind: 'snapshot', run: runSummary('running') }
        yield { seq: 1, kind: 'text_delta', runId: 'r1', text: '你好' }
        yield { seq: 2, kind: 'tool_call', runId: 'r1', callId: 'c1', name: 'noop' }
        yield { seq: 3, kind: 'tool_result', runId: 'r1', callId: 'c1', name: 'noop', status: 'ok' }
        yield { seq: 4, kind: 'text_delta', runId: 'r1', text: '，世界' }
        yield { seq: 5, kind: 'terminal', runId: 'r1', status: 'succeeded', run: runSummary('completed', 5) }
      },
    })
    const page = await mountHomeConversation({
      ports,
      start: { prompt: '请开始创作', idempotencyKey: 'home-key-1' },
    })
    try {
      await waitFor(() => calls.send.length === 1)
      expect(page.host.querySelector('[data-agent-home-conversation]')).not.toBeNull()
      expect(calls.openSession).toBe(0)
      expect(calls.send[0]).toEqual({
        sessionId: '',
        request: expect.objectContaining({
          prompt: '请开始创作',
          idempotencyKey: 'home-key-1',
          definitionId: 'platform.agent',
          scope: { kind: 'platform', id: 'self' },
        }),
      })
      // 回执前展示 pending 用户气泡；输入器已聚焦。
      expect(page.host.textContent).toContain('请开始创作')
      const textarea = page.host.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea).not.toBeNull()
      expect((win.document.activeElement as unknown) === (textarea as unknown)).toBe(true)

      release()
      await waitFor(() => (page.host.textContent ?? '').includes('你好，世界'))
      const userBubbles = Array.from(page.host.querySelectorAll('[data-agent-enter="user"]'))
      expect(userBubbles).toHaveLength(1)

      const { useAgentStore } = await import('../../model/store')
      expect(useAgentStore.getState().messages).toHaveLength(0)
      expect(useAgentStore.getState().sessionId).toBe('')
      expect(useAgentStore.getState().draft).toBe('')
    } finally {
      await page.cleanup()
    }
  })

  test('首发失败显示错误卡并回填草稿，再次发送发起第二次请求', async () => {
    let attempts = 0
    const { calls, ports } = makeTransport({
      send: async (_sessionId, request) => {
        attempts += 1
        if (attempts === 1) {
          throw { kind: 'network', status: 0, code: '', message: 'down' }
        }
        return {
          sessionId: 's-home',
          messageId: 'm-2',
          messages: [userMessage('m-2', request.prompt)],
          conflicts: [],
        }
      },
    })
    const page = await mountHomeConversation({
      ports,
      start: { prompt: '先失败再重试', idempotencyKey: 'home-key-2' },
    })
    try {
      await waitFor(() => (page.host.textContent ?? '').includes(zh['agent.error.sendFailed']))
      const textarea = page.host.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea?.value).toBe('先失败再重试')
      const { act } = await import('react')
      await act(async () => {
        sendButton(page.host)?.click()
      })
      await waitFor(() => calls.send.length === 2)
      expect(calls.send[1]?.request.prompt).toBe('先失败再重试')
    } finally {
      await page.cleanup()
    }
  })

  test('运行中显示停止按钮并调用 cancelRun；头部新建调用 onExit 且不取消；重渲染不重复发送', async () => {
    const { calls, ports } = makeTransport({
      send: async (_sessionId, request) => ({
        sessionId: 's-home',
        messageId: 'm-user',
        runId: 'r1',
        messages: [userMessage('m-user', request.prompt)],
        conflicts: [],
      }),
      subscribe: (_sessionId, _cursor, signal) =>
        (async function* () {
          yield { seq: 0, kind: 'snapshot', run: runSummary('running') }
          await new Promise<void>((resolve) => {
            if (signal.aborted) resolve()
            else signal.addEventListener('abort', () => resolve(), { once: true })
          })
        })(),
    })
    let exits = 0
    const page = await mountHomeConversation({
      ports,
      start: { prompt: '运行中的任务', idempotencyKey: 'home-key-3' },
      onExit: () => {
        exits += 1
      },
    })
    try {
      await waitFor(() => stopButton(page.host) !== null)
      await page.render()
      await waitFor(() => calls.send.length >= 1)
      expect(calls.send).toHaveLength(1)

      const { act } = await import('react')
      await act(async () => {
        stopButton(page.host)?.click()
      })
      await waitFor(() => calls.cancel.length === 1)
      expect(calls.cancel).toEqual(['r1'])

      const newButton = page.host.querySelector(
        `button[aria-label="${zh['agent.home.newConversation']}"]`,
      ) as HTMLButtonElement | null
      expect(newButton).not.toBeNull()
      await act(async () => {
        newButton?.click()
      })
      expect(exits).toBe(1)
      expect(calls.cancel).toEqual(['r1'])
    } finally {
      await page.cleanup()
    }
  })

  test('StrictMode 双挂载下仍只发送一次并完成对话', async () => {
    const { calls, ports } = makeTransport({
      send: async (_sessionId, request) => ({
        sessionId: 's-home',
        messageId: 'm-strict',
        runId: 'r1',
        messages: [userMessage('m-strict', request.prompt)],
        conflicts: [],
      }),
      subscribe: async function* () {
        yield { seq: 0, kind: 'snapshot', run: runSummary('running') }
        yield { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Strict 回复' }
        yield {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary('completed', 2),
        }
      },
    })
    const page = await mountHomeConversation({
      ports,
      start: { prompt: 'Strict 首发', idempotencyKey: 'home-key-strict' },
      strict: true,
    })
    try {
      await waitFor(() => calls.send.length === 1)
      await waitFor(() => (page.host.textContent ?? '').includes('Strict 回复'))
      expect(calls.send).toHaveLength(1)
      expect(page.host.querySelectorAll('[data-agent-enter="user"]')).toHaveLength(1)
    } finally {
      await page.cleanup()
    }
  })

  test('unavailable 端口：禁用输入/发送并显示明确错误提示', async () => {
    const { createUnavailableAgentPorts } = await import('../../api/unavailable-ports')
    const page = await mountHomeConversation({
      ports: createUnavailableAgentPorts(),
      start: { prompt: '不会发送', idempotencyKey: 'home-key-4' },
    })
    try {
      await waitFor(() => (page.host.textContent ?? '').includes(zh['agent.home.unavailable']))
      const textarea = page.host.querySelector('textarea') as HTMLTextAreaElement | null
      expect(textarea?.disabled).toBe(true)
      expect(sendButton(page.host)?.disabled).toBe(true)
      expect(page.host.querySelector('[role="alert"]')?.textContent).toContain(zh['agent.home.unavailable'])
    } finally {
      await page.cleanup()
    }
  })

  test('SSE 断开：getRun 已终态时按权威状态收尾，不伪造中断错误', async () => {
    const { calls, ports } = makeTransport({
      send: async (_sessionId, request) => ({
        sessionId: 's-home',
        messageId: 'm-user',
        runId: 'r1',
        messages: [userMessage('m-user', request.prompt)],
        conflicts: [],
      }),
      subscribe: async function* () {
        yield { seq: 0, kind: 'snapshot', run: runSummary('running') }
        throw new Error('socket closed')
      },
      getRun: async (runId) => ({
        run: { runId, sessionId: 's-home', status: 'completed', latestSeq: 1 },
        approval: null,
      }),
    })
    const page = await mountHomeConversation({
      ports,
      start: { prompt: '终态对账', idempotencyKey: 'home-key-5' },
    })
    try {
      await waitFor(() => calls.getRun.length === 1)
      await waitFor(() => sendButton(page.host) !== null)
      expect(page.host.textContent ?? '').not.toContain(zh['agent.error.streamInterrupted'])
    } finally {
      await page.cleanup()
    }
  })

  test('SSE 断开：getRun 非终态时显示中断错误，不伪造助手完成', async () => {
    const { calls, ports } = makeTransport({
      send: async (_sessionId, request) => ({
        sessionId: 's-home',
        messageId: 'm-user',
        runId: 'r1',
        messages: [userMessage('m-user', request.prompt)],
        conflicts: [],
      }),
      subscribe: async function* () {
        yield { seq: 0, kind: 'snapshot', run: runSummary('running') }
        throw new Error('socket closed')
      },
      getRun: async (runId) => ({
        run: { runId, sessionId: 's-home', status: 'running', latestSeq: 1 },
        approval: null,
      }),
    })
    const page = await mountHomeConversation({
      ports,
      start: { prompt: '非终态对账', idempotencyKey: 'home-key-6' },
    })
    try {
      await waitFor(() => (page.host.textContent ?? '').includes(zh['agent.error.streamInterrupted']))
      await waitFor(() => calls.getRun.length === 1)
      await new Promise((resolve) => setTimeout(resolve, 30))
      expect(calls.getRun).toHaveLength(1)
    } finally {
      await page.cleanup()
    }
  })

  test('SSE 非终态中断后点击重试重新订阅：afterSeq 续读且不重复已收文本', async () => {
    const subscribeCalls: Array<{ afterSeq?: number | null } | undefined> = []
    let attempts = 0
    const { calls, ports } = makeTransport({
      send: async (_sessionId, request) => ({
        sessionId: 's-home',
        messageId: 'm-user',
        runId: 'r1',
        messages: [userMessage('m-user', request.prompt)],
        conflicts: [],
      }),
      subscribe: async function* (_sessionId, _cursor, _signal, options) {
        attempts += 1
        subscribeCalls.push(options)
        if (attempts === 1) {
          yield { seq: 0, kind: 'snapshot', run: runSummary('running') }
          yield { seq: 1, kind: 'text_delta', runId: 'r1', text: '前半段' }
          throw new Error('socket closed')
        }
        yield { seq: 2, kind: 'text_delta', runId: 'r1', text: '后半段' }
        yield {
          seq: 3,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary('completed', 3),
        }
      },
      getRun: async (runId) => ({
        run: { runId, sessionId: 's-home', status: 'running', latestSeq: 1 },
        approval: null,
      }),
    })
    const page = await mountHomeConversation({
      ports,
      start: { prompt: '续读测试', idempotencyKey: 'home-key-7' },
    })
    try {
      await waitFor(() => (page.host.textContent ?? '').includes(zh['agent.error.streamInterrupted']))
      await waitFor(() => (page.host.textContent ?? '').includes('前半段'))

      const { act } = await import('react')
      const retryButton = Array.from(page.host.querySelectorAll('button')).find((button) =>
        (button.textContent ?? '').includes(zh['agent.message.error.retryRound']),
      ) as HTMLButtonElement | undefined
      expect(retryButton).not.toBeUndefined()
      await act(async () => {
        retryButton?.click()
      })
      await waitFor(() => attempts === 2)
      await waitFor(() => (page.host.textContent ?? '').includes('后半段'))
      expect(subscribeCalls[1]?.afterSeq).toBe(1)
      const text = page.host.textContent ?? ''
      expect(text.split('前半段')).toHaveLength(2)
      expect(text).not.toContain(zh['agent.error.streamInterrupted'])
      expect((await import('../../model/store')).useAgentStore.getState().messages).toHaveLength(0)
    } finally {
      await page.cleanup()
    }
  })
})
