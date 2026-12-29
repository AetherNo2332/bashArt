import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import type {
  AgentEvent,
  AgentEventSubscriptionOptions,
  ModelOption,
  AgentPorts,
  AgentQueueView,
  AgentRunRequest,
  AgentRunSummary,
  AgentSessionSummary,
  AgentSessionSnapshot,
  AgentTransport,
  AgentPanelDeclaration,
  AgentPanelBindings,
} from '../index'

/**
 * 真实端口接线后的面板行为：发送 / SSE 流式 / 取消 / 模型候选 / 错误 / 队列。
 * 所有助手内容只来自 fake transport 的 SSE 事件，不使用演示 fixture。
 */

const PLATFORM_DECLARATION: AgentPanelDeclaration = {
  configId: 'platform',
  businessType: 'platform',
  definitionId: 'platform.agent',
  scope: { kind: 'platform', id: 'self' },
  enabled: true,
}

const CANVAS_DECLARATION: AgentPanelDeclaration = {
  configId: 'canvas',
  businessType: 'canvas',
  definitionId: 'canvas.default',
  scope: { kind: 'canvas', id: 'canvas-42' },
  enabled: true,
}

const DRAMA_EPISODE_DECLARATION: AgentPanelDeclaration = {
  configId: 'drama',
  businessType: 'drama',
  definitionId: 'drama.analysis',
  scope: { kind: 'drama_episode', id: 'episode-9' },
  enabled: true,
}

const MODEL_A: ModelOption = {
  id: 'text-a',
  label: 'Text A',
  requirements: { text: true, toolCalling: false, streamOutput: true, vision: false },
}
const MODEL_B: ModelOption = {
  id: 'text-b',
  label: 'Text B',
  requirements: { text: true, toolCalling: false, streamOutput: true, vision: false },
}

function runSummary(overrides: Partial<AgentRunSummary> = {}): AgentRunSummary {
  return {
    runId: 'r1',
    sessionId: 's1',
    status: 'running',
    latestSeq: 5,
    ...overrides,
  }
}

function snapshot(overrides: Partial<AgentSessionSnapshot> = {}): AgentSessionSnapshot {
  return {
    sessionId: 's1',
    messages: [],
    approval: null,
    context: { measured: false, used: 0, budget: 0, remaining: 0, cacheHitRatio: null, breakdown: [] },
    capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
    trace: { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] },
    ...overrides,
  }
}

interface FakeConfig {
  models?: ModelOption[]
  sessions?: AgentSessionSummary[]
  run?: AgentRunSummary
  openRun?: AgentRunSummary
  /** 重开浮窗时 openSession 返回的会话快照（含历史消息 / 终态 run）。 */
  openSnapshot?: AgentSessionSnapshot
  loadSessions?: Record<string, AgentSessionSnapshot>
  /** 依次返回的 listRuns 结果（缺省为 `[run]` 或 `[]`）。 */
  listRunsResponses?: AgentRunSummary[][]
  queue?: AgentQueueView
  firstEvents?: AgentEvent[]
  restEvents?: AgentEvent[]
  gate?: boolean
  streamError?: unknown
  sendError?: unknown
  sendFailures?: number
  cancelError?: unknown
  cancelStatus?: AgentRunSummary['status']
  listRunsError?: unknown
}

interface FakeControl {
  transport: AgentTransport
  calls: {
    send: Array<{ sessionId: string; request: AgentRunRequest }>
    cancel: string[]
    subscribe: Array<{ sessionId: string; cursor: string | null; options?: AgentEventSubscriptionOptions }>
    signals: AbortSignal[]
    queueGet: number
    queueUpdate: unknown[]
    queueEdit: unknown[]
    queueRemove: unknown[]
    deleteSession: string[]
    loadSession: string[]
    renameSession: Array<{ sessionId: string; title: string }>
    archiveSession: string[]
    decideApproval: Array<{ sessionId: string; approvalId: string; decision: string; reason: string }>
  }
  resolveGate: () => void
}

function createFakeTransport(config: FakeConfig = {}): FakeControl {
  let resolveGate: () => void = () => {}
  const gate = new Promise<void>((resolve) => {
    resolveGate = resolve
  })
  const calls: FakeControl['calls'] = {
    send: [],
    cancel: [],
    subscribe: [],
    signals: [],
    queueGet: 0,
    queueUpdate: [],
    queueEdit: [],
    queueRemove: [],
    deleteSession: [],
    loadSession: [],
    renameSession: [],
    archiveSession: [],
    decideApproval: [],
  }
  let queueState: AgentQueueView | undefined = config.queue
  let sendFailures = config.sendFailures ?? 0
  const listRunsResponses = [...(config.listRunsResponses ?? [])]
  const deletedSessions = new Set<string>()

  const waitAbort = (signal: AbortSignal) =>
    new Promise<void>((resolve) => {
      if (signal.aborted) {
        resolve()
        return
      }
      signal.addEventListener('abort', () => resolve(), { once: true })
    })

  const transport: AgentTransport = {
    async openSession(): Promise<AgentSessionSnapshot> {
      if (config.openSnapshot) return config.openSnapshot
      return snapshot(config.openRun ? { run: config.openRun } : {})
    },
    async loadSession(sessionId): Promise<AgentSessionSnapshot> {
      calls.loadSession.push(sessionId)
      return config.loadSessions?.[sessionId] ?? snapshot({ sessionId })
    },
    async sendMessage(sessionId, request) {
      calls.send.push({ sessionId, request })
      if (config.sendError !== undefined) throw config.sendError
      if (sendFailures > 0) {
        sendFailures -= 1
        throw { kind: 'network', status: 0, code: '', message: 'send down' }
      }
      return {
        sessionId: sessionId || 's1',
        messageId: `m-${calls.send.length}`,
        messages: [
          {
            id: `m-${calls.send.length}`,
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
    async *subscribeEvents(sessionId, cursor, signal, options) {
      calls.subscribe.push({ sessionId, cursor, ...(options ? { options } : {}) })
      calls.signals.push(signal)
      for (const event of config.firstEvents ?? []) {
        if (signal.aborted) return
        yield event
      }
      if (config.streamError !== undefined) throw config.streamError
      if (config.gate !== false) {
        await Promise.race([gate, waitAbort(signal)])
        if (signal.aborted) return
      }
      for (const event of config.restEvents ?? []) {
        if (signal.aborted) return
        yield event
      }
    },
    async decideApproval(sessionId, approvalId, decision, reason) {
      calls.decideApproval.push({ sessionId, approvalId, decision, reason })
    },
    async listModels() {
      return config.models ?? []
    },
    async listSkills() {
      return []
    },
    async listSessions() {
      return (config.sessions ?? []).filter((session) => !deletedSessions.has(session.sessionId))
    },
    async listRuns() {
      if (config.listRunsError !== undefined) throw config.listRunsError
      if (listRunsResponses.length > 0) return listRunsResponses.shift()!
      return config.run ? [config.run] : []
    },
    async getRun(runId) {
      const run = config.run && config.run.runId === runId ? config.run : runSummary({ runId, status: 'running' })
      return { run, approval: null }
    },
    async cancelRun(runId) {
      calls.cancel.push(runId)
      if (config.cancelError !== undefined) throw config.cancelError
      return { runId, status: config.cancelStatus ?? 'cancelled' }
    },
    async deleteSession(sessionId) {
      calls.deleteSession.push(sessionId)
      deletedSessions.add(sessionId)
      return { sessionId, deleted: true, cleanupPending: false }
    },
    async renameSession(sessionId, title) {
      calls.renameSession.push({ sessionId, title })
      return { sessionId, title, pinned: false, updatedAt: 2, preview: '' }
    },
    async archiveSession(sessionId) {
      calls.archiveSession.push(sessionId)
      deletedSessions.add(sessionId)
      return { sessionId, title: 'Archived', pinned: false, updatedAt: 3, preview: '' }
    },
  }

  if (config.queue) {
    transport.getQueue = async () => {
      calls.queueGet += 1
      return queueState ?? config.queue!
    }
    transport.updateQueue = async (_sessionId, update) => {
      calls.queueUpdate.push(update)
      queueState = {
        ...(queueState ?? config.queue!),
        revision: (queueState ?? config.queue!).revision + 1,
        ...(update.paused !== undefined ? { paused: update.paused } : {}),
      }
      return queueState
    }
    transport.editQueuedMessage = async (sessionId, messageId, text, expectedRevision) => {
      calls.queueEdit.push({ sessionId, messageId, text, expectedRevision })
      const base = queueState ?? config.queue!
      queueState = {
        ...base,
        revision: expectedRevision + 1,
        items: base.items.map((item) => (item.id === messageId ? { ...item, text } : item)),
      }
      return {
        entry: { ...(base.items.find((item) => item.id === messageId) ?? base.items[0]!), text },
        revision: expectedRevision + 1,
      }
    }
    transport.removeQueuedMessage = async (sessionId, messageId, expectedRevision) => {
      calls.queueRemove.push({ sessionId, messageId, expectedRevision })
      const base = queueState ?? config.queue!
      queueState = {
        ...base,
        revision: expectedRevision + 1,
        items: base.items.filter((item) => item.id !== messageId),
      }
      return queueState
    }
  }

  return { transport, calls, resolveGate }
}

describe('AgentPanel 真实端口接线', () => {
  let storeBaseline: ReturnType<typeof import('../model/store').useAgentStore.getState> | null = null

  async function mountPanel(
    config: FakeConfig,
    options: { declaration?: AgentPanelDeclaration; bindings?: AgentPanelBindings } = {},
  ) {
    const { act, createElement } = await import('react')
    const { createRoot } = await import('react-dom/client')
    const { initI18n } = await import('@/i18n')
    const { TooltipProvider } = await import('@/shared/ui/tooltip')
    const { DeviceProvider } = await import('@/shared/device/device-context')
    const { createFakeDevicePorts } = await import('@/foundation/device')
    const { AgentPanelHost } = await import('./agent-panel-host')
    const { useAgentStore } = await import('../model/store')

    if (storeBaseline === null) storeBaseline = useAgentStore.getState()
    useAgentStore.setState(storeBaseline, true)
    await initI18n()
    const device = createFakeDevicePorts()
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const container = host as unknown as HTMLDivElement
    const fake = createFakeTransport(config)
    const ports: AgentPorts = { transport: fake.transport, accountScope: 'u1' }
    const root = createRoot(container)

    await act(async () => {
      root.render(
        createElement(
          DeviceProvider,
          { ports: device },
          createElement(
            TooltipProvider,
            null,
            createElement(AgentPanelHost, {
              ports,
              declaration: options.declaration ?? PLATFORM_DECLARATION,
              ...(options.bindings ? { bindings: options.bindings } : {}),
            }),
          ),
        ),
      )
    })
    await act(async () => {
      win.window.dispatchEvent(new win.KeyboardEvent('keydown', { key: 'j', ctrlKey: true, bubbles: true }))
    })
    const panel = container.querySelector('[data-agent-panel]') as HTMLElement | null
    expect(panel).not.toBeNull()

    const cleanup = async () => {
      fake.resolveGate()
      await act(async () => {
        root.unmount()
      })
      container.remove()
      host.remove()
      if (storeBaseline !== null) useAgentStore.setState(storeBaseline, true)
    }
    return { panel: panel!, fake, cleanup, container }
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

  async function typeDraft(panel: HTMLElement, text: string): Promise<void> {
    const { act } = await import('react')
    const textarea = panel.querySelector('[data-agent-composer] textarea') as HTMLTextAreaElement | null
    expect(textarea).not.toBeNull()
    const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
    await act(async () => {
      setter.call(textarea, text)
      textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
    })
  }

  async function click(element: Element | null): Promise<void> {
    const { act } = await import('react')
    expect(element).not.toBeNull()
    await act(async () => {
      ;(element as HTMLElement).click()
    })
  }

  test('真实发送 + 模型选择 + scopeId 从画布声明回落 + SSE 流式消息与工具事件 + unmount abort', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel(
      {
        models: [MODEL_A, MODEL_B],
        run: runSummary({ messageId: 'm-1' }),
        firstEvents: [
          { seq: 0, kind: 'snapshot', run: runSummary() },
          { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Hello' },
        ],
        restEvents: [
          { seq: 2, kind: 'tool_call', runId: 'r1', callId: 'call-1', name: 'canvas.read' },
          { seq: 3, kind: 'tool_result', runId: 'r1', callId: 'call-1', name: 'canvas.read', status: 'ok' },
          { seq: 4, kind: 'text_delta', runId: 'r1', text: 'World' },
          {
            seq: 5,
            kind: 'terminal',
            runId: 'r1',
            status: 'succeeded',
            run: runSummary({ status: 'completed', latestSeq: 5 }),
          },
        ],
      },
      { declaration: CANVAS_DECLARATION },
    )
    try {
      await waitFor(() => useAgentStore.getState().models.length === 2)
      expect(useAgentStore.getState().modelId).toBe('text-a')
      expect(page.panel.textContent).toContain('Text A')

      const { act } = await import('react')
      await act(async () => {
        useAgentStore.getState().setModelId('text-b')
      })
      await typeDraft(page.panel, 'hello canvas')
      const submit = page.panel.querySelector('[data-agent-composer] button[aria-busy]')
      await click(submit)

      await waitFor(() => page.fake.calls.send.length === 1)
      expect(page.fake.calls.send[0]?.request).toMatchObject({
        scope: { kind: 'canvas', id: 'canvas-42' },
        modelId: 'text-b',
        prompt: 'hello canvas',
      })

      await waitFor(() => {
        const assistant = useAgentStore
          .getState()
          .messages.find((message) => message.id === 'run:r1')
        return assistant?.text === 'Hello' && assistant.streaming === true
      })
      expect(page.fake.calls.subscribe[0]).toMatchObject({
        sessionId: 's1',
        options: { runId: 'r1', afterSeq: null },
      })
      expect(page.panel.querySelector('button[aria-label="停止本轮"]')).not.toBeNull()

      page.fake.resolveGate()
      await waitFor(() => useAgentStore.getState().runStatus === 'completed')
      const state = useAgentStore.getState()
      const assistant = state.messages.find((message) => message.id === 'run:r1')
      expect(assistant?.text).toBe('Hello\n\nWorld')
      expect(assistant?.streaming).toBe(false)
      expect(assistant?.toolCalls[0]).toMatchObject({ id: 'call-1', toolName: 'canvas.read', status: 'done' })
      expect(state.messages.some((message) => message.kind === 'error')).toBe(false)
      expect(page.panel.querySelector('button[aria-label="停止本轮"]')).toBeNull()

      const signal = page.fake.calls.signals[0]
      await page.cleanup()
      expect(signal?.aborted).toBe(true)
    } catch (error) {
      await page.cleanup()
      throw error
    }
  })

  test('bindings.scopeId 覆盖声明 scope；流式订阅随 unmount abort', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel(
      { models: [MODEL_A] },
      {
        declaration: CANVAS_DECLARATION,
        bindings: { scopeId: 'binding-9', extensions: [] },
      },
    )
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'override scope')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.fake.calls.send.length === 1)
      expect(page.fake.calls.send[0]?.request.scope).toEqual({ kind: 'canvas', id: 'binding-9' })
      expect(page.fake.calls.send[0]?.request.modelId).toBe('text-a')
    } finally {
      await page.cleanup()
    }
  })

  test('短剧分集面板：发送 scope=drama_episode，bindings.selections 作品 locator 随 refs 上送', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel(
      { models: [MODEL_A] },
      {
        declaration: DRAMA_EPISODE_DECLARATION,
        bindings: {
          scopeId: 'episode-9',
          selections: [{ kind: 'drama', refId: 'work-7', label: 'work-7' }],
          extensions: [],
        },
      },
    )
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, '分析这一集的镜头')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.fake.calls.send.length === 1)
      const request = page.fake.calls.send[0]?.request
      expect(request?.definitionId).toBe('drama.analysis')
      expect(request?.scope).toEqual({ kind: 'drama_episode', id: 'episode-9' })
      expect(request?.refs).toEqual([{ kind: 'drama', refId: 'work-7', label: 'work-7' }])
    } finally {
      await page.cleanup()
    }
  })

  test('发送失败：错误卡真实显示、草稿恢复；重试成功清除错误', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({ models: [MODEL_A], sendFailures: 1 })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'retry me')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.fake.calls.send.length === 1)
      await waitFor(() => useAgentStore.getState().messages.some((message) => message.id === 'send:error'))
      expect(useAgentStore.getState().draft).toBe('retry me')
      const errorCard = page.panel.querySelector('[role="alert"]') ?? page.panel.textContent
      expect(page.panel.textContent).toContain('发送失败，请重试')
      expect(errorCard).not.toBeNull()

      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.fake.calls.send.length === 2)
      await waitFor(() => !useAgentStore.getState().messages.some((message) => message.id === 'send:error'))
      expect(useAgentStore.getState().draft).toBe('')
      expect(useAgentStore.getState().messages.some((message) => message.kind === 'user' && message.text === 'retry me')).toBe(true)
      expect(page.panel.textContent).not.toContain('发送失败，请重试')
    } finally {
      await page.cleanup()
    }
  })

  test('真实取消：停止按钮调用 cancelRun，回执终态收尾；流式订阅在终态后结束', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      run: runSummary({ messageId: 'm-1' }),
      firstEvents: [
        { seq: 0, kind: 'snapshot', run: runSummary() },
        { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Working' },
      ],
      restEvents: [
        {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'canceled',
          run: runSummary({ status: 'cancelled', latestSeq: 2 }),
        },
      ],
      cancelStatus: 'cancelled',
    })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'long task')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.panel.querySelector('button[aria-label="停止本轮"]') !== null)
      const stopButton = page.panel.querySelector('button[aria-label="停止本轮"]') as HTMLButtonElement
      expect(stopButton.disabled).toBe(false)
      await click(stopButton)
      await waitFor(() => page.fake.calls.cancel.length === 1)
      expect(page.fake.calls.cancel).toEqual(['r1'])
      await waitFor(() => useAgentStore.getState().runStatus === 'cancelled')
      const assistant = useAgentStore.getState().messages.find((message) => message.id === 'run:r1')
      expect(assistant?.streaming).toBe(false)
      expect(assistant?.status).toBe('cancelled')
      await waitFor(() => page.panel.querySelector('button[aria-label="停止本轮"]') === null)
      page.fake.resolveGate()
    } finally {
      await page.cleanup()
    }
  })

  test('取消失败：展示错误卡并保留运行态与停止按钮', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      run: runSummary({ messageId: 'm-1' }),
      firstEvents: [
        { seq: 0, kind: 'snapshot', run: runSummary() },
        { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Working' },
      ],
      restEvents: [
        {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'canceled',
          run: runSummary({ status: 'cancelled', latestSeq: 2 }),
        },
      ],
      cancelError: { kind: 'network', status: 0, code: '', message: 'cancel down' },
    })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'stuck task')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.panel.querySelector('button[aria-label="停止本轮"]') !== null)
      await click(page.panel.querySelector('button[aria-label="停止本轮"]'))
      await waitFor(() => useAgentStore.getState().messages.some((message) => message.id === 'run:r1:cancel-error'))
      const errorMessage = useAgentStore
        .getState()
        .messages.find((message) => message.id === 'run:r1:cancel-error')
      expect(errorMessage?.error).toMatchObject({
        runId: 'r1',
        message: '停止失败，请重试',
        diagnostic: 'network: cancel down',
      })
      expect(page.panel.textContent).toContain('停止失败，请重试')
      expect(useAgentStore.getState().runStatus).toBe('running')
      const stopButton = page.panel.querySelector('button[aria-label="停止本轮"]') as HTMLButtonElement | null
      expect(stopButton).not.toBeNull()
      expect(stopButton?.disabled).toBe(false)
      page.fake.resolveGate()
    } finally {
      await page.cleanup()
    }
  })

  test('模型目录为空时不造候选、选择器禁用；目录有值时自动选默认模型并显示', async () => {
    const { useAgentStore } = await import('../model/store')
    const emptyPage = await mountPanel({ models: [] })
    try {
      await waitFor(() => useAgentStore.getState().dataLoading === false)
      expect(useAgentStore.getState().models).toEqual([])
      expect(useAgentStore.getState().modelId).toBeUndefined()
      const modelTrigger = emptyPage.panel.querySelector('[aria-label="对话模型 / 推理强度"]') as HTMLButtonElement | null
      expect(modelTrigger).not.toBeNull()
      expect(modelTrigger?.disabled).toBe(true)
      expect(modelTrigger?.textContent).toContain('模型目录未就绪')
    } finally {
      await emptyPage.cleanup()
    }

    const page = await mountPanel({ models: [MODEL_A, MODEL_B] })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 2)
      expect(useAgentStore.getState().modelId).toBe('text-a')
      const modelTrigger = page.panel.querySelector('[aria-label="对话模型 / 推理强度"]') as HTMLButtonElement | null
      expect(modelTrigger?.disabled).toBe(false)
      expect(modelTrigger?.textContent).toContain('Text A')
    } finally {
      await page.cleanup()
    }
  })

  test('真实队列接线：加载服务端队列、编辑/插队/移除走 CAS 回执并同步', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      queue: {
        paused: false,
        revision: 2,
        items: [
          { id: 'q1', text: 'first queued', mode: 'queue', status: 'pending' },
          { id: 'q2', text: 'second queued', mode: 'queue', status: 'pending' },
        ],
      },
    })
    try {
      await waitFor(() => useAgentStore.getState().queue.length === 2)
      expect(page.panel.textContent).toContain('first queued')
      expect(page.fake.calls.queueGet).toBeGreaterThanOrEqual(1)

      // 暂停 / 继续：都带服务端 revision CAS，并回读新队列状态。
      await click(page.panel.querySelector('[aria-label="暂停发送"]'))
      await waitFor(() => page.fake.calls.queueUpdate.length === 1)
      expect(page.fake.calls.queueUpdate[0]).toEqual({ expectedRevision: 2, paused: true })
      await waitFor(() => useAgentStore.getState().queuePaused === true)
      await click(page.panel.querySelector('[aria-label="继续发送"]'))
      await waitFor(() => page.fake.calls.queueUpdate.length === 2)
      expect(page.fake.calls.queueUpdate[1]).toEqual({ expectedRevision: 3, paused: false })
      await waitFor(() => useAgentStore.getState().queuePaused === false)

      // 编辑第一行（当前折叠态只显示第一条）。
      await click(page.panel.querySelector('[aria-label="编辑"]'))
      const editArea = page.panel.querySelector('textarea[aria-label="编辑"]') as HTMLTextAreaElement | null
      expect(editArea).not.toBeNull()
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      const { act } = await import('react')
      await act(async () => {
        setter.call(editArea, 'edited queued')
        editArea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await click(page.panel.querySelector('[aria-label="保存待发消息"]'))
      await waitFor(() => page.fake.calls.queueEdit.length === 1)
      expect(page.fake.calls.queueEdit[0]).toEqual({
        sessionId: 's1',
        messageId: 'q1',
        text: 'edited queued',
        expectedRevision: 4,
      })
      await waitFor(() => useAgentStore.getState().queue[0]?.text === 'edited queued')

      // 折叠态只展示首条，队首不显示「插队」；先展开再对第二条插队，使用编辑回执后的新 revision。
      await click(page.panel.querySelector('[aria-label="展开待发队列"]'))
      const promoteButtons = page.panel.querySelectorAll('[aria-label="插队"]')
      expect(promoteButtons.length).toBe(1)
      await click(promoteButtons[0]!)
      await waitFor(() => page.fake.calls.queueUpdate.length === 3)
      expect(page.fake.calls.queueUpdate[2]).toEqual({
        expectedRevision: 5,
        promoteMessageId: 'q2',
      })

      // 已展开：移除第二行 q2，revision 来自 promote 回执（6）。
      const removeButtons = page.panel.querySelectorAll('[aria-label="移除"]')
      expect(removeButtons.length).toBe(2)
      await click(removeButtons[1]!)
      await waitFor(() => page.fake.calls.queueRemove.length === 1)
      expect(page.fake.calls.queueRemove[0]).toEqual({
        sessionId: 's1',
        messageId: 'q2',
        expectedRevision: 6,
      })
      await waitFor(() => useAgentStore.getState().queue.length === 1)
      expect(useAgentStore.getState().queue[0]?.id).toBe('q1')
    } finally {
      await page.cleanup()
    }
  })

  test('挂载时对进行中的 run 自动订阅 SSE 并重建助手消息', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      openRun: runSummary(),
      firstEvents: [
        { seq: 0, kind: 'snapshot', run: runSummary() },
        { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Resumed' },
      ],
      restEvents: [
        {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary({ status: 'completed', latestSeq: 2 }),
        },
      ],
    })
    try {
      await waitFor(() => {
        const assistant = useAgentStore.getState().messages.find((message) => message.id === 'run:r1')
        return assistant?.text === 'Resumed' && assistant.streaming === true
      })
      expect(page.fake.calls.subscribe[0]).toMatchObject({
        options: { runId: 'r1', afterSeq: null },
      })
      expect(page.fake.calls.send).toHaveLength(0)
      page.fake.resolveGate()
      await waitFor(() => useAgentStore.getState().runStatus === 'completed')
      expect(
        useAgentStore.getState().messages.find((message) => message.id === 'run:r1')?.streaming,
      ).toBe(false)
    } finally {
      await page.cleanup()
    }
  })

  test('发送回执无 run_id 时用一次性 listRuns 按 messageId 精确发现调度器新建的 run 并接入 SSE', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      // 旧历史 run 排第一、新 run 的 messageId 与本轮回执 m-1 精确匹配：必须选中后者（不取 runs[0]）。
      listRunsResponses: [[runSummary({ runId: 'r-old', status: 'completed', messageId: 'm-old' }), runSummary({ messageId: 'm-1' })]],
      firstEvents: [
        { seq: 0, kind: 'snapshot', run: runSummary() },
        { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Later' },
      ],
      restEvents: [
        {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary({ status: 'completed', latestSeq: 2 }),
        },
      ],
    })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'async dispatch')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.fake.calls.send.length === 1)
      await waitFor(() => {
        const assistant = useAgentStore.getState().messages.find((message) => message.id === 'run:r1')
        return assistant?.text === 'Later'
      }, 1500)
      expect(page.fake.calls.subscribe[0]?.options?.runId).toBe('r1')
      page.fake.resolveGate()
      await waitFor(() => useAgentStore.getState().runStatus === 'completed')
    } finally {
      await page.cleanup()
    }
  })

  test('SSE 断线：不伪造 terminal；回读 getRun 确认仍在运行后保留停止能力并显示中断错误卡', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      run: runSummary({ messageId: 'm-1' }),
      firstEvents: [
        { seq: 0, kind: 'snapshot', run: runSummary() },
        { seq: 1, kind: 'text_delta', runId: 'r1', text: 'Partial' },
      ],
      streamError: { kind: 'network', status: 0, code: '', message: 'stream down' },
      gate: false,
    })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'interrupt me')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => useAgentStore.getState().messages.some((message) => message.id === 'run:r1:stream-error'))
      const state = useAgentStore.getState()
      const assistant = state.messages.find((message) => message.id === 'run:r1')
      expect(assistant?.text).toBe('Partial')
      expect(assistant?.streaming).toBe(false)
      const errorMessage = state.messages.find((message) => message.id === 'run:r1:stream-error')
      expect(errorMessage?.error).toMatchObject({
        runId: 'r1',
        message: '事件流连接中断，回复可能未完成',
        diagnostic: 'network: stream down',
      })
      expect(state.runStatus).toBe('running')
      expect(page.panel.textContent).toContain('事件流连接中断，回复可能未完成')
      expect(page.panel.querySelector('button[aria-label="停止本轮"]')).not.toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('terminal failed 且 run 未带 error 时仍显示通用失败错误卡', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      run: runSummary({ messageId: 'm-1' }),
      firstEvents: [],
      gate: false,
      restEvents: [
        {
          seq: 1,
          kind: 'terminal',
          runId: 'r1',
          status: 'failed',
          run: runSummary({ status: 'failed', latestSeq: 1 }),
        },
      ],
    })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      await typeDraft(page.panel, 'fail me')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => useAgentStore.getState().runStatus === 'failed')
      const errorMessage = useAgentStore
        .getState()
        .messages.find((message) => message.id === 'run:r1:error')
      expect(errorMessage?.error).toMatchObject({ runId: 'r1', message: 'Agent 运行失败', severity: 'error' })
      expect(page.panel.textContent).toContain('Agent 运行失败')
      expect(page.panel.querySelector('button[aria-label="停止本轮"]')).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('会话侧栏删除：二次确认后调用 deleteSession，更新会话列表并清理当前会话', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      sessions: [
        { sessionId: 's1', title: 'Active session', pinned: false, updatedAt: 1, preview: '' },
        { sessionId: 's2', title: 'Other session', pinned: false, updatedAt: 2, preview: '' },
      ],
    })
    try {
      await waitFor(() => useAgentStore.getState().sessions.length === 2)
      const { act } = await import('react')
      await act(async () => {
        useAgentStore.getState().setActiveView('history')
      })
      const deleteButtons = page.panel.querySelectorAll('[aria-label="删除"]')
      expect(deleteButtons.length).toBe(2)
      // 侧栏按 updatedAt 倒序展示（s2 在前、s1 在后）；当前会话 s1 对应第二个删除按钮。
      await click(deleteButtons[1]!)
      // Radix Dialog portal 在 body 上渲染二次确认。
      const dialog = win.document.body.querySelector('[role="dialog"]')
      expect(dialog).not.toBeNull()
      expect(dialog?.textContent).toContain('删除这条会话？')
      const confirm = Array.from(dialog!.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('删除'),
      )
      expect(confirm).not.toBeUndefined()
      await click(confirm as unknown as Element)
      await waitFor(() => page.fake.calls.deleteSession.length === 1)
      expect(page.fake.calls.deleteSession).toEqual(['s1'])
      await waitFor(() => useAgentStore.getState().sessions.length === 1)
      expect(useAgentStore.getState().sessions[0]?.sessionId).toBe('s2')
      expect(useAgentStore.getState().sessionId).toBe('')
    } finally {
      await page.cleanup()
    }
  })

  test('审批拒绝理由：skip 成功后作为 user 消息发送，审批决定本身不带 reason', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({ models: [MODEL_A], run: runSummary() })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      const { act } = await import('react')
      const pendingApproval = {
        approvalId: 'ap-1',
        title: 'canvas.write',
        objects: [{ opId: 'op-1', label: 'Create node', decision: 'pending' as const }],
        reason: 'needs approval',
        decided: false,
      }
      await act(async () => {
        useAgentStore.getState().setMessages([
          {
            id: 'u-1',
            kind: 'user',
            author: 'user',
            text: 'hi',
            reasoning: [],
            toolCalls: [],
            attachments: [],
            createdAt: 1,
          },
        ])
        useAgentStore.getState().setApproval(pendingApproval)
      })
      const toggle = Array.from(page.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('填写拒绝理由'),
      )
      await click(toggle as unknown as Element)
      const textarea = page.panel.querySelector('textarea[aria-label="拒绝理由"]') as HTMLTextAreaElement | null
      expect(textarea).not.toBeNull()
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(textarea, '这个节点还没准备好')
        textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      const skipButton = Array.from(page.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('跳过此项'),
      )
      await click(skipButton as unknown as Element)
      await waitFor(() => page.fake.calls.decideApproval.length === 1 && page.fake.calls.send.length === 1)
      // 审批合同只认 decision + 幂等键，reason 不进入审批决定。
      expect(page.fake.calls.decideApproval[0]).toMatchObject({
        approvalId: 'ap-1',
        decision: 'skip',
        reason: '',
      })
      expect(page.fake.calls.send[0]?.request).toMatchObject({
        mode: 'interject',
        prompt: '已拒绝该操作。原因：这个节点还没准备好',
        idempotencyKey: 'agent-approval-reason:ap-1',
      })
      expect(useAgentStore.getState().approval).toBeNull()
      expect(
        useAgentStore.getState().messages.some((message) => message.text === '已拒绝该操作。原因：这个节点还没准备好'),
      ).toBe(true)
    } finally {
      await page.cleanup()
    }
  })

  test('审批拒绝理由：不填写理由直接 skip 不发送 user 消息，也不把 approval.reason 当作用户理由', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({ models: [MODEL_A], run: runSummary() })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      const { act } = await import('react')
      await act(async () => {
        useAgentStore.getState().setMessages([
          {
            id: 'u-1',
            kind: 'user',
            author: 'user',
            text: 'hi',
            reasoning: [],
            toolCalls: [],
            attachments: [],
            createdAt: 1,
          },
        ])
        useAgentStore.getState().setApproval({
          approvalId: 'ap-0',
          title: 'canvas.write',
          objects: [{ opId: 'op-1', label: 'Create node', decision: 'pending' as const }],
          reason: 'needs approval',
          decided: false,
        })
      })
      // 不展开拒绝理由折叠区，直接跳过：审批原因不能被当作用户拒绝理由发送。
      const skipButton = Array.from(page.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('跳过此项'),
      )
      await click(skipButton as unknown as Element)
      await waitFor(() => page.fake.calls.decideApproval.length === 1)
      expect(page.fake.calls.decideApproval[0]).toMatchObject({
        approvalId: 'ap-0',
        decision: 'skip',
        reason: '',
      })
      expect(page.fake.calls.send.length).toBe(0)
      expect(useAgentStore.getState().approval).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('审批拒绝理由：换一张审批卡时理由输入状态重置，不复用上一张卡的草稿', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({ models: [MODEL_A], run: runSummary() })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      const { act } = await import('react')
      await act(async () => {
        useAgentStore.getState().setMessages([
          {
            id: 'u-1',
            kind: 'user',
            author: 'user',
            text: 'hi',
            reasoning: [],
            toolCalls: [],
            attachments: [],
            createdAt: 1,
          },
        ])
        useAgentStore.getState().setApproval({
          approvalId: 'ap-11',
          title: 'canvas.write',
          objects: [{ opId: 'op-1', label: 'Create node', decision: 'pending' as const }],
          reason: 'needs approval',
          decided: false,
        })
      })
      const toggle = Array.from(page.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('填写拒绝理由'),
      )
      await click(toggle as unknown as Element)
      const textarea = page.panel.querySelector('textarea[aria-label="拒绝理由"]') as HTMLTextAreaElement | null
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(textarea, '上一张卡的理由')
        textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await act(async () => {
        useAgentStore.getState().setApproval({
          approvalId: 'ap-12',
          title: 'canvas.write',
          objects: [{ opId: 'op-2', label: 'Update node', decision: 'pending' as const }],
          reason: 'needs approval',
          decided: false,
        })
      })
      const nextToggle = Array.from(page.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('填写拒绝理由'),
      )
      expect(nextToggle).not.toBeUndefined()
      await click(nextToggle as unknown as Element)
      const nextTextarea = page.panel.querySelector('textarea[aria-label="拒绝理由"]') as HTMLTextAreaElement | null
      expect(nextTextarea?.value ?? '').toBe('')
    } finally {
      await page.cleanup()
    }
  })

  test('审批拒绝理由：发送失败时仍关闭审批卡并回填草稿；allow 不会发送理由消息', async () => {
    const { useAgentStore } = await import('../model/store')
    const failing = await mountPanel({
      models: [MODEL_A],
      run: runSummary(),
      sendError: { kind: 'network', status: 0, code: '', message: 'send down' },
    })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      const { act } = await import('react')
      const pendingApproval = {
        approvalId: 'ap-2',
        title: 'canvas.write',
        objects: [{ opId: 'op-1', label: 'Create node', decision: 'pending' as const }],
        reason: 'needs approval',
        decided: false,
      }
      await act(async () => {
        useAgentStore.getState().setMessages([
          {
            id: 'u-1',
            kind: 'user',
            author: 'user',
            text: 'hi',
            reasoning: [],
            toolCalls: [],
            attachments: [],
            createdAt: 1,
          },
        ])
        useAgentStore.getState().setApproval(pendingApproval)
      })
      const toggle = Array.from(failing.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('填写拒绝理由'),
      )
      await click(toggle as unknown as Element)
      const textarea = failing.panel.querySelector('textarea[aria-label="拒绝理由"]') as HTMLTextAreaElement | null
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(textarea, '先别建这个节点')
        textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      const skipButton = Array.from(failing.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('跳过此项'),
      )
      await click(skipButton as unknown as Element)
      await waitFor(
        () =>
          failing.fake.calls.decideApproval.length === 1 &&
          useAgentStore.getState().draft === '已拒绝该操作。原因：先别建这个节点',
      )
      expect(useAgentStore.getState().approval).toBeNull()
      expect(
        useAgentStore.getState().messages.some((message) => message.id === 'approval:ap-2:reason-error'),
      ).toBe(true)
    } finally {
      await failing.cleanup()
    }

    const allowing = await mountPanel({ models: [MODEL_A], run: runSummary() })
    try {
      await waitFor(() => useAgentStore.getState().models.length === 1)
      const { act } = await import('react')
      await act(async () => {
        useAgentStore.getState().setMessages([
          {
            id: 'u-1',
            kind: 'user',
            author: 'user',
            text: 'hi',
            reasoning: [],
            toolCalls: [],
            attachments: [],
            createdAt: 1,
          },
        ])
        useAgentStore.getState().setApproval({
          approvalId: 'ap-3',
          title: 'canvas.write',
          objects: [{ opId: 'op-1', label: 'Create node', decision: 'pending' as const }],
          reason: 'needs approval',
          decided: false,
        })
      })
      const toggle = Array.from(allowing.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('填写拒绝理由'),
      )
      await click(toggle as unknown as Element)
      const textarea = allowing.panel.querySelector('textarea[aria-label="拒绝理由"]') as HTMLTextAreaElement | null
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      await act(async () => {
        setter.call(textarea, '允许但顺手说一句')
        textarea!.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      const allowButton = Array.from(allowing.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('允许此项'),
      )
      await click(allowButton as unknown as Element)
      await waitFor(() => allowing.fake.calls.decideApproval.length === 1)
      expect(allowing.fake.calls.decideApproval[0]).toMatchObject({ approvalId: 'ap-3', decision: 'allow', reason: '' })
      expect(allowing.fake.calls.send.length).toBe(0)
    } finally {
      await allowing.cleanup()
    }
  })

  test('浮窗历史侧栏点击条目真正调用 loadSession 切换会话，且不渲染假置顶按钮', async () => {
    const { useAgentStore } = await import('../model/store')
    const page = await mountPanel({
      models: [MODEL_A],
      sessions: [
        { sessionId: 's1', title: 'Session One', pinned: false, updatedAt: 1, preview: '' },
        { sessionId: 's2', title: 'Session Two', pinned: false, updatedAt: 2, preview: '' },
      ],
      loadSessions: {
        s2: snapshot({
          sessionId: 's2',
          messages: [
            {
              id: 'm-s2',
              kind: 'user',
              author: 'user',
              text: 'from session two',
              reasoning: [],
              toolCalls: [],
              attachments: [],
              createdAt: 2,
            },
          ],
        }),
      },
    })
    try {
      await waitFor(() => useAgentStore.getState().sessions.length === 2)
      const { act } = await import('react')
      await act(async () => {
        useAgentStore.getState().setActiveView('history')
      })
      // 无 onPin 传入，不应渲染置顶假按钮。
      expect(page.panel.querySelector('[aria-label^="置顶"]')).toBeNull()
      const target = Array.from(page.panel.querySelectorAll('button')).find((button) =>
        button.textContent?.includes('Session Two'),
      )
      await click(target as unknown as Element)
      await waitFor(() => page.fake.calls.loadSession.includes('s2'))
      await waitFor(() => useAgentStore.getState().sessionId === 's2')
      expect(page.panel.textContent).toContain('from session two')
    } finally {
      await page.cleanup()
    }
  })

  test('浮窗重开：恢复历史不重放旧 run，普通续聊按 messageId 选中新 run 并流式回答', async () => {
    const { useAgentStore } = await import('../model/store')
    const history = snapshot({
      sessionId: 's1',
      messages: [
        {
          id: 'm-old',
          kind: 'user',
          author: 'user',
          text: '旧的提问',
          reasoning: [],
          toolCalls: [],
          attachments: [],
          createdAt: 1,
        },
        {
          id: 'run:r-old',
          kind: 'assistant',
          author: 'agent',
          text: '旧的回答',
          reasoning: [],
          toolCalls: [],
          attachments: [],
          createdAt: 1,
          streaming: false,
          status: 'completed',
        },
      ],
    })
    const page = await mountPanel({
      models: [MODEL_A],
      openSnapshot: history,
      listRunsResponses: [
        [
          // 旧终态 run 排第一：不得被当成本轮挂接 / 重放。
          runSummary({ runId: 'r-old', messageId: 'm-old', status: 'completed', latestSeq: 3 }),
          runSummary({ runId: 'r1', messageId: 'm-1', status: 'running', latestSeq: 2 }),
        ],
      ],
      firstEvents: [
        {
          seq: 0,
          kind: 'snapshot',
          run: runSummary({ runId: 'r1', messageId: 'm-1', status: 'running', latestSeq: 2 }),
        },
        { seq: 1, kind: 'text_delta', runId: 'r1', text: '新的回答' },
      ],
      restEvents: [
        {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary({ runId: 'r1', messageId: 'm-1', status: 'completed', latestSeq: 2 }),
        },
      ],
    })
    try {
      await waitFor(
        () => useAgentStore.getState().models.length === 1 && (page.panel.textContent ?? '').includes('旧的回答'),
      )
      // 重开终态历史：不自动重放旧 run。
      expect(page.fake.calls.subscribe).toHaveLength(0)
      await typeDraft(page.panel, '继续问')
      await click(page.panel.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => page.fake.calls.send.length === 1)
      await waitFor(() => (page.panel.textContent ?? '').includes('新的回答'), 2500)
      expect(page.fake.calls.subscribe[0]).toMatchObject({
        sessionId: 's1',
        options: { runId: 'r1', afterSeq: null },
      })
      page.fake.resolveGate()
      await waitFor(() => useAgentStore.getState().runStatus === 'completed')
      const state = useAgentStore.getState()
      expect(state.messages.filter((message) => message.kind === 'user')).toHaveLength(2)
      expect(state.messages.find((message) => message.id === 'run:r-old')?.text).toBe('旧的回答')
      expect(state.messages.find((message) => message.id === 'run:r1')?.text).toBe('新的回答')
      expect(state.messages.filter((message) => message.id === 'run:r-old')).toHaveLength(1)
      expect(page.panel.textContent ?? '').toContain('旧的回答')
    } finally {
      await page.cleanup()
    }
  })
})
