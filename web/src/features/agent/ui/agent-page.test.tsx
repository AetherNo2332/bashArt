import { describe, expect, test } from 'bun:test'
import { win } from './test-dom.test'
import type {
  AgentEventSubscriptionOptions,
  AgentPorts,
  AgentReceipt,
  AgentSessionSnapshot,
  AgentTransport,
} from '../api/ports'
import type {
  AgentEvent,
  AgentQueueView,
  AgentRunRequest,
  AgentRunSummary,
  AgentSessionSummary,
  AgentTraceRow,
  AgentTraceStats,
  ModelOption,
} from '../model/types'
import zh from '../messages/zh-CN'

const MODEL_A: ModelOption = {
  id: 'text-a',
  label: 'Text A',
  requirements: { text: true },
  reasoning: { supported: true, levels: ['low', 'high'], default: 'low' },
}

const MODEL_B: ModelOption = {
  id: 'text-b',
  label: 'Text B',
  requirements: { text: true },
  reasoning: { supported: false, levels: [] },
}

function runSummary(sessionId: string, status: AgentRunSummary['status'], latestSeq = 0): AgentRunSummary {
  return { runId: 'r1', sessionId, status, latestSeq }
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

function snapshot(overrides: Partial<AgentSessionSnapshot> = {}): AgentSessionSnapshot {
  return {
    sessionId: 's-page',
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
  queue?: AgentQueueView
  trace?: { stats: AgentTraceStats; rows: AgentTraceRow[] }
  send?: (sessionId: string, request: AgentRunRequest) => Promise<AgentReceipt>
  loadSession?: (sessionId: string, signal?: AbortSignal) => Promise<AgentSessionSnapshot>
  listRuns?: (sessionId: string, signal?: AbortSignal) => Promise<AgentRunSummary[]>
  subscribe?: (
    sessionId: string,
    cursor: string | null,
    signal: AbortSignal,
    options?: AgentEventSubscriptionOptions,
  ) => AsyncIterable<AgentEvent>
}

function makeTransport(config: FakeConfig = {}) {
  let queueState = config.queue
  const calls = {
    openSession: 0,
    listSkills: 0,
    loadSession: [] as string[],
    send: [] as Array<{ sessionId: string; request: AgentRunRequest }>,
    subscribe: [] as Array<{ sessionId: string; options?: AgentEventSubscriptionOptions }>,
    signals: [] as AbortSignal[],
    getTrace: [] as string[],
    queueUpdate: [] as unknown[],
    queueEdit: [] as unknown[],
    queueRemove: [] as unknown[],
  }

  const transport: AgentTransport = {
    async openSession() {
      calls.openSession += 1
      throw new Error('openSession must not be called by AgentPageHost')
    },
    async loadSession(sessionId, signal) {
      calls.loadSession.push(sessionId)
      if (config.loadSession) return config.loadSession(sessionId, signal)
      return snapshot({ sessionId })
    },
    async sendMessage(sessionId, request) {
      calls.send.push({ sessionId, request })
      if (config.send) return config.send(sessionId, request)
      return {
        sessionId: sessionId || 's-new',
        messageId: `m-${calls.send.length}`,
        runId: 'r1',
        messages: [userMessage(`m-${calls.send.length}`, request.prompt)],
        conflicts: [],
      }
    },
    subscribeEvents(sessionId, _cursor, signal, options) {
      calls.subscribe.push({ sessionId, options })
      calls.signals.push(signal)
      return config.subscribe
        ? config.subscribe(sessionId, null, signal, options)
        : (async function* () {})()
    },
    async decideApproval() {},
    async listModels() {
      return config.models ?? [MODEL_A, MODEL_B]
    },
    async listSkills() {
      calls.listSkills += 1
      return [{ id: 'sk-1', label: 'Fake Skill', description: 'should not load', locked: false }]
    },
    async listSessions() {
      return config.sessions ?? []
    },
    async getTrace(sessionId) {
      calls.getTrace.push(sessionId)
      return config.trace ?? { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] }
    },
  }

  if (config.queue) {
    transport.getQueue = async () => queueState ?? config.queue!
    transport.updateQueue = async (_sid, update) => {
      calls.queueUpdate.push(update)
      queueState = {
        ...(queueState ?? config.queue!),
        revision: (queueState ?? config.queue!).revision + 1,
        ...(update.paused !== undefined ? { paused: update.paused } : {}),
      }
      return queueState
    }
    transport.editQueuedMessage = async (sid, mid, text, rev) => {
      calls.queueEdit.push({ sid, mid, text, rev })
      queueState = {
        ...(queueState ?? config.queue!),
        revision: rev + 1,
        items: (queueState ?? config.queue!).items.map((item) => (item.id === mid ? { ...item, text } : item)),
      }
      return {
        entry: queueState.items.find((item) => item.id === mid)!,
        revision: rev + 1,
      }
    }
    transport.removeQueuedMessage = async (sid, mid, rev) => {
      calls.queueRemove.push({ sid, mid, rev })
      queueState = {
        ...(queueState ?? config.queue!),
        revision: rev + 1,
        items: (queueState ?? config.queue!).items.filter((item) => item.id !== mid),
      }
      return queueState
    }
  }

  if (config.listRuns) {
    transport.listRuns = config.listRuns
  }

  return { calls, transport }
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

async function click(element: Element | null): Promise<void> {
  const { act } = await import('react')
  expect(element).not.toBeNull()
  await act(async () => {
    ;(element as HTMLElement).click()
  })
}

async function mountPage(
  initialProps: {
    ports: AgentPorts
    sessionId?: string
    start?: { prompt: string; idempotencyKey: string; modelId?: string; reasoningLevel?: string } | null
    onSessionCreated?: (sessionId: string) => void
    onSelectSession?: (sessionId: string) => void
    onNewSession?: () => void
    onExitHome?: () => void
  },
  options: { strict?: boolean } = {},
) {
  const { act, createElement, StrictMode } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { DeviceProvider } = await import('@/shared/device/device-context')
  const { createFakeDevicePorts } = await import('@/foundation/device')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { AgentPageHost } = await import('./agent-page-host')
  await initI18n()
  await changeLocale('zh-CN')

  const device = createFakeDevicePorts()
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)

  const render = async (props = initialProps) => {
    const tree = createElement(
      DeviceProvider,
      { ports: device },
      createElement(TooltipProvider, null, createElement(AgentPageHost, props)),
    )
    await act(async () => {
      root.render(options.strict ? createElement(StrictMode, null, tree) : tree)
    })
  }

  await render(initialProps)
  return {
    host: host as unknown as HTMLDivElement,
    render,
    cleanup: async () => {
      await act(async () => {
        root.unmount()
      })
      host.remove()
    },
  }
}

describe('AgentPageHost 整页工作区', () => {
  test('首发一次（StrictMode 不双发），回执触发 onSessionCreated；传入相同 sessionId 不 abort SSE、不重拉 loadSession', async () => {
    let releaseRest!: () => void
    const gate = new Promise<void>((resolve) => {
      releaseRest = resolve
    })
    const created: string[] = []
    const { calls, transport } = makeTransport({
      send: async (_sid, request) => ({
        sessionId: 's-created',
        messageId: 'm-1',
        runId: 'r1',
        messages: [userMessage('m-1', request.prompt)],
        conflicts: [],
      }),
      subscribe: async function* (_sid, _cursor, signal) {
        yield { seq: 0, kind: 'snapshot', run: runSummary('s-created', 'running') }
        yield { seq: 1, kind: 'text_delta', runId: 'r1', text: '第一段' }
        await Promise.race([
          gate,
          new Promise<void>((resolve) => {
            if (signal.aborted) resolve()
            else signal.addEventListener('abort', () => resolve(), { once: true })
          }),
        ])
        if (signal.aborted) return
        yield { seq: 2, kind: 'text_delta', runId: 'r1', text: '第二段' }
        yield {
          seq: 3,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary('s-created', 'completed', 3),
        }
      },
    })
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const page = await mountPage(
      {
        ports,
        start: { prompt: '开始创作', idempotencyKey: 'page-start-1' },
        onSessionCreated: (sid) => created.push(sid),
      },
      { strict: true },
    )
    try {
      await waitFor(() => calls.send.length === 1)
      await waitFor(() => created.includes('s-created'))
      await waitFor(() => (page.host.textContent ?? '').includes('第一段'))
      expect(calls.openSession).toBe(0)
      expect(calls.listSkills).toBeGreaterThanOrEqual(1)
      expect(calls.send[0]).toMatchObject({
        sessionId: '',
        request: { prompt: '开始创作', idempotencyKey: 'page-start-1' },
      })

      // 模拟路由层 replace 到 /agent/s-created（无 state，同一组件实例不卸载）。
      await page.render({
        ports,
        sessionId: 's-created',
        start: null,
        onSessionCreated: (sid) => created.push(sid),
      })
      expect(calls.loadSession).toEqual([])
      expect(calls.signals[0]?.aborted).toBe(false)

      releaseRest()
      await waitFor(() => (page.host.textContent ?? '').includes('第二段'))
      expect(calls.subscribe).toHaveLength(1)
      expect(calls.send).toHaveLength(1)
      const { useAgentStore } = await import('../model/store')
      expect(useAgentStore.getState().sessionId).toBe('')
    } finally {
      releaseRest()
      await page.cleanup()
    }
  })

  test('start.modelId 与 start.reasoningLevel 随首发透传且不被 listModels 覆盖', async () => {
    const MODEL_C: ModelOption = {
      id: 'text-c',
      label: 'Text C',
      requirements: { text: true },
      reasoning: { supported: true, levels: ['low', 'medium', 'high'], default: 'medium' },
    }
    const { calls, transport } = makeTransport({
      models: [MODEL_A, MODEL_C],
    })
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const page = await mountPage({
      ports,
      start: {
        prompt: '指定模型首发',
        idempotencyKey: 'page-start-model-1',
        modelId: 'text-c',
        reasoningLevel: 'high',
      },
    })
    try {
      await waitFor(() => calls.send.length === 1)
      expect(calls.send[0]?.request).toMatchObject({
        prompt: '指定模型首发',
        idempotencyKey: 'page-start-model-1',
        modelId: 'text-c',
        reasoningLevel: 'high',
      })
      await waitFor(() => (page.host.textContent ?? '').includes('Text C'))
      const modelTrigger = page.host.querySelector('[aria-label="对话模型 / 推理强度"]') as HTMLButtonElement | null
      expect(modelTrigger?.textContent).toContain('Text C')
      expect(modelTrigger?.textContent).toContain('深入')
    } finally {
      await page.cleanup()
    }
  })

  test('无 start 直达 /agent/new：显示空白欢迎态与输入器，不 POST、不报错', async () => {
    const { calls, transport } = makeTransport()
    const page = await mountPage({ ports: { transport, accountScope: 'u-1' }, start: null })
    try {
      await waitFor(() => page.host.querySelector('textarea') !== null)
      expect(page.host.textContent).toContain(zh['agent.welcome.title'])
      expect(calls.send).toHaveLength(0)
      expect(calls.openSession).toBe(0)
      expect(calls.loadSession).toHaveLength(0)
      expect(calls.listSkills).toBe(1)
      expect(page.host.querySelector('[role="alert"]')).toBeNull()
    } finally {
      await page.cleanup()
    }
  })

  test('/agent/:sid 直达加载快照与非终态 SSE；404 显示错误卡并返回新对话', async () => {
    let newClicked = 0
    const { calls, transport } = makeTransport({
      sessions: [{ sessionId: 's-live', title: '海边日落海报', pinned: false, preview: '', updatedAt: 1 }],
      loadSession: async (sid) => {
        if (sid === 's-404') {
          throw { kind: 'not_found', status: 404, code: 'not_found', message: 'missing' }
        }
        return snapshot({
          sessionId: sid,
          messages: [userMessage('m-restored', '历史消息')],
          run: runSummary(sid, 'running', 1),
        })
      },
      subscribe: async function* () {
        yield { seq: 1, kind: 'text_delta', runId: 'r1', text: '续流内容' }
        yield {
          seq: 2,
          kind: 'terminal',
          runId: 'r1',
          status: 'succeeded',
          run: runSummary('s-live', 'completed', 2),
        }
      },
    })
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const page = await mountPage({
      ports,
      sessionId: 's-live',
      onNewSession: () => {
        newClicked += 1
      },
    })
    try {
      await waitFor(() => (page.host.textContent ?? '').includes('历史消息'))
      await waitFor(() => (page.host.textContent ?? '').includes('续流内容'))
      expect(calls.loadSession).toEqual(['s-live'])
      const header = page.host.querySelector('[data-agent-page] header')
      expect(header?.textContent).toContain('海边日落海报')
      expect(header?.textContent).not.toContain(zh['agent.status.completed'])
      expect(page.host.querySelectorAll(`button[aria-label="${zh['agent.header.new']}"]`)).toHaveLength(1)

      await page.render({
        ports,
        sessionId: 's-404',
        onNewSession: () => {
          newClicked += 1
        },
      })
      await waitFor(() => (page.host.textContent ?? '').includes(zh['agent.page.notFound']))
      const backBtn = Array.from(page.host.querySelectorAll('button')).find((b) =>
        b.textContent?.includes(zh['agent.page.backToNew']),
      )
      await click(backBtn ?? null)
      expect(newClicked).toBe(1)
    } finally {
      await page.cleanup()
    }
  })

  test('队列托盘动作、发送模式切换、设置视图隐藏假权限/假技能、轨迹读局部 store、账号切换回首页', async () => {
    let exited = 0
    const { calls, transport } = makeTransport({
      models: [MODEL_A, MODEL_B],
      queue: {
        paused: false,
        revision: 1,
        items: [
          { id: 'q1', text: '排队项一', mode: 'queue', status: 'pending' },
          { id: 'q2', text: '排队项二', mode: 'queue', status: 'pending' },
        ],
      },
      trace: {
        stats: { requests: 1, totalUsed: 256, cacheHitRatio: 0.5 },
        rows: [{ id: 'tr-1', modelId: 'text-a', used: 256, at: 1, phase: 'after', runId: 'r1' }],
      },
      loadSession: async (sid) =>
        snapshot({
          sessionId: sid,
          messages: [userMessage('m1', 'hi')],
          context: { measured: true, used: 256, budget: 1000, remaining: 744, cacheHitRatio: 0.5, breakdown: [] },
        }),
    })
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const page = await mountPage({
      ports,
      sessionId: 's-full',
      onExitHome: () => {
        exited += 1
      },
    })
    try {
      await waitFor(() => (page.host.textContent ?? '').includes('排队项一'))
      // 队列暂停 / 恢复
      await click(page.host.querySelector('[aria-label="暂停发送"]'))
      await waitFor(() => calls.queueUpdate.length === 1)
      expect(calls.queueUpdate[0]).toEqual({ expectedRevision: 1, paused: true })

      // 切换发送模式并发送请求，检查携带模型与默认推理级别（MODEL_A 支持 off / low / high）。
      const sendModeBtn = page.host.querySelector('[aria-label^="发送方式"]')
      await click(sendModeBtn)
      expect(sendModeBtn?.getAttribute('aria-label')).toContain(zh['agent.composer.interject'])
      const reasoningTrigger = page.host.querySelector('[aria-label="对话模型 / 推理强度"]')
      expect(reasoningTrigger).not.toBeNull()
      const textarea = page.host.querySelector('[data-agent-composer] textarea') as HTMLTextAreaElement
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      const { act } = await import('react')
      await act(async () => {
        setter.call(textarea, '带推理级别消息')
        textarea.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await click(page.host.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => calls.send.length === 1)
      expect(calls.send[0]?.request).toMatchObject({
        mode: 'interject',
        modelId: 'text-a',
        reasoningLevel: 'low',
      })

      // 整页头部提供技能库入口；设置视图已接入真实 Skills 技能段，但仍隐藏假权限段。
      expect(page.host.querySelector(`[aria-label="${zh['agent.header.skills']}"]`)).not.toBeNull()
      await click(page.host.querySelector(`[aria-label="${zh['agent.header.settings']}"]`))
      await waitFor(() => (page.host.textContent ?? '').includes(zh['agent.settings.title']))
      expect(page.host.textContent).toContain(zh['agent.settings.openLibrary'])
      expect(page.host.textContent).not.toContain(zh['agent.settings.permissionHint'])

      // 返回对话 → 进入轨迹视图，按需单次刷新且不污染全局 useAgentStore。
      await click(page.host.querySelector(`[aria-label="${zh['agent.header.back']}"]`))
      await click(page.host.querySelector(`[aria-label="${zh['agent.header.trace']}"]`))
      await waitFor(() => calls.getTrace.length === 1)
      await waitFor(() => (page.host.textContent ?? '').includes('256'))
      const { useAgentStore } = await import('../model/store')
      expect(useAgentStore.getState().traceRows).toHaveLength(0)

      // 账号切换清空并回调 onExitHome。
      await page.render({
        ports: { transport, accountScope: 'u-2' },
        sessionId: 's-full',
        onExitHome: () => {
          exited += 1
        },
      })
      await waitFor(() => exited === 1)
    } finally {
      await page.cleanup()
    }
  })

  test('整页重开、普通续聊与切换：恢复历史不重放旧 run；续聊按 messageId 发现本轮并流式回答；切会话清旧追踪', async () => {
    const oldAssistant = {
      id: 'run:r-old',
      kind: 'assistant' as const,
      author: 'agent' as const,
      text: '旧的回答',
      reasoning: [],
      toolCalls: [],
      attachments: [],
      createdAt: 1,
      streaming: false,
      status: 'completed' as const,
    }
    const subscribeCalls: Array<{ runId?: string; afterSeq?: number | null }> = []
    let listRunsCalls = 0
    const { calls, transport } = makeTransport({
      sessions: [
        { sessionId: 's-page', title: '当前会话', pinned: false, preview: '', updatedAt: 2 },
        { sessionId: 's-other', title: '另一个会话', pinned: false, preview: '', updatedAt: 1 },
      ],
      loadSession: async (sid) => {
        if (sid === 's-other') {
          return snapshot({ sessionId: 's-other', messages: [userMessage('m-other', '另一个会话的消息')] })
        }
        return snapshot({
          sessionId: 's-page',
          messages: [userMessage('m-old', '旧的提问'), oldAssistant],
        })
      },
      send: async (_sid, request) => ({
        sessionId: 's-page',
        messageId: 'm-new',
        messages: [userMessage('m-new', request.prompt)],
        conflicts: [],
      }),
      listRuns: async () => {
        listRunsCalls += 1
        // 第一轮只返回旧终态 run（旧实现会误挂 / 重放）；之后新 run 出现且旧 run 仍排第一。
        const oldRun: AgentRunSummary = {
          runId: 'r-old',
          sessionId: 's-page',
          messageId: 'm-old',
          status: 'completed',
          latestSeq: 3,
          createdAt: 1,
        }
        const newRun: AgentRunSummary = {
          runId: 'r-new',
          sessionId: 's-page',
          messageId: 'm-new',
          status: 'running',
          latestSeq: 2,
          createdAt: 2,
        }
        return listRunsCalls === 1 ? [oldRun] : [oldRun, newRun]
      },
      subscribe: async function* (_sid, _cursor, _signal, options) {
        subscribeCalls.push({ runId: options?.runId, afterSeq: options?.afterSeq })
        if (options?.runId !== 'r-new') return
        yield {
          seq: 0,
          kind: 'snapshot',
          run: { runId: 'r-new', sessionId: 's-page', messageId: 'm-new', status: 'running', latestSeq: 2 },
        }
        yield { seq: 1, kind: 'text_delta', runId: 'r-new', text: '新的回答' }
        yield {
          seq: 2,
          kind: 'terminal',
          runId: 'r-new',
          status: 'succeeded',
          run: { runId: 'r-new', sessionId: 's-page', messageId: 'm-new', status: 'completed', latestSeq: 2 },
        }
      },
    })
    const ports: AgentPorts = { transport, accountScope: 'u-1' }
    const page = await mountPage({ ports, sessionId: 's-page' })
    try {
      // 重开已结束的历史会话：历史消息可见，旧终态 run 不被自动重放。
      await waitFor(() => (page.host.textContent ?? '').includes('旧的回答'))
      expect(subscribeCalls).toEqual([])
      expect(calls.loadSession).toEqual(['s-page'])

      // 普通续聊：回执无 run_id，按 service messageId 发现本轮并重放 SSE。
      const textarea = page.host.querySelector('[data-agent-composer] textarea') as HTMLTextAreaElement
      const setter = Object.getOwnPropertyDescriptor(win.HTMLTextAreaElement.prototype, 'value')!.set!
      const { act } = await import('react')
      await act(async () => {
        setter.call(textarea, '继续问')
        textarea.dispatchEvent(new win.Event('input', { bubbles: true }) as unknown as Event)
      })
      await click(page.host.querySelector('[data-agent-composer] button[aria-busy]'))
      await waitFor(() => calls.send.length === 1)
      await waitFor(() => (page.host.textContent ?? '').includes('新的回答'), 2500)
      expect(calls.send).toHaveLength(1)
      expect(subscribeCalls).toEqual([{ runId: 'r-new', afterSeq: null }])
      expect(page.host.textContent ?? '').toContain('旧的提问')
      expect(page.host.textContent ?? '').toContain('旧的回答')
      expect(page.host.querySelectorAll('[data-agent-composer]')).toHaveLength(1)

      // 切换会话：加载另一会话历史；旧 run 追踪与消息不残留。
      await page.render({ ports, sessionId: 's-other' })
      await waitFor(() => (page.host.textContent ?? '').includes('另一个会话的消息'))
      expect(calls.loadSession).toContain('s-other')
      expect(page.host.textContent ?? '').not.toContain('新的回答')
      expect(subscribeCalls).toHaveLength(1)
    } finally {
      await page.cleanup()
    }
  })
})
