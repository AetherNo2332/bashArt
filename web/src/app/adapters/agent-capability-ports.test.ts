// 必须先于 `@/features/agent`（UI 模块图）初始化：见 capabilities/agent/test-dom.test.ts 注释。
import '@/capabilities/agent/test-dom.test'
import { describe, expect, test } from 'bun:test'
import type {
  AgentEventDTO,
  AgentManagementPort,
  AgentPublicModelDTO,
  AgentPublicModelsPort,
  AgentQueueDTO,
  AgentRunDTO,
  AgentSessionDTO,
} from '@/capabilities/agent'
import { isUnavailableTransport, type AgentPorts, type AgentRunRequest } from '@/features/agent'
import { createAgentCapabilityPorts } from './agent-capability-ports'

function session(overrides: Partial<AgentSessionDTO> = {}): AgentSessionDTO {
  return {
    id: 's1',
    scope: { type: 'platform', id: 'self' },
    definition_id: 'platform.agent',
    definition_version: 1,
    title: 'Session one',
    status: 'active',
    queue_depth: 0,
    created_at: '2026-12-20T00:00:00Z',
    updated_at: '2026-12-20T00:01:00Z',
    ...overrides,
  }
}

function run(overrides: Partial<AgentRunDTO> = {}): AgentRunDTO {
  return {
    id: 'r1',
    session_id: 's1',
    message_id: 'm1',
    scope: { type: 'platform', id: 'self' },
    status: 'running',
    latest_seq: 3,
    event_count: 2,
    cleanup_pending: false,
    created_at: '2026-12-20T00:00:00Z',
    updated_at: '2026-12-20T00:01:00Z',
    ...overrides,
  }
}

function makeManagement(
  overrides: Partial<AgentManagementPort> & Partial<AgentPublicModelsPort> = {},
): AgentManagementPort & Partial<AgentPublicModelsPort> {
  const unused = async (): Promise<never> => {
    throw new Error('unused capability method')
  }
  return {
    listSessions: async () => ({ sessions: [] }),
    getSession: unused,
    sessionHistory: async () => ({ runs: [] }),
    sessionMessages: async () => ({ messages: [] }),
    getSessionContext: async () => ({
      session_id: '',
      measured: false,
      used: 0,
      budget: 0,
      remaining: 0,
      cache_hit_ratio: null,
    }),
    getSessionTrace: async () => ({
      session_id: '',
      scope: 'run_total',
      rows: [],
      stats: { requests: 0, total_used: 0, cache_hit_ratio: null },
    }),
    renameSession: unused,
    sendMessage: unused,
    getQueue: unused,
    updateQueue: unused,
    editQueuedMessage: unused,
    deleteQueuedMessage: unused,
    withdrawQueuedMessage: unused,
    archiveSession: unused,
    deleteSession: unused,
    listRuns: unused,
    getRun: unused,
    cancelRun: unused,
    decideApproval: unused,
    async *streamRunEvents() {
      return
    },
    ...overrides,
  } as AgentManagementPort & Partial<AgentPublicModelsPort>
}

const request: AgentRunRequest = {
  definitionId: 'platform.agent',
  scope: { kind: 'platform', id: 'self' },
  mode: 'queue',
  prompt: 'hello agent',
  refs: [
    { kind: 'skill', refId: 'skill-1', label: 'Skill one' },
    { kind: 'node', refId: 'node-1', label: 'Node one' },
  ],
  budget: 20,
  requirements: { text: true },
}

describe('createAgentCapabilityPorts', () => {
  test('listSessions 按声明 scope 读取并把服务端 DTO 映射为域会话摘要', async () => {
    const calls: unknown[] = []
    const management = makeManagement({
      async listSessions(query) {
        calls.push(query)
        return {
          sessions: [
            session({
              id: 's1',
              title: 'First',
              created_at: '2026-12-20T00:00:00Z',
              updated_at: '2026-12-20T00:01:00Z',
            }),
            session({
              id: 's-archived',
              title: 'Archived',
              status: 'archived',
              created_at: '2026-12-20T00:00:00Z',
              updated_at: '2026-12-20T00:02:00Z',
            }),
          ],
          next_cursor: 'ignored-by-ui',
        }
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    expect(isUnavailableTransport(ports.transport)).toBe(false)
    expect(isUnavailableTransport(createAgentCapabilityPorts(makeManagement(), { accountScope: 'u1' }).transport)).toBe(false)

    const sessions = await ports.transport.listSessions({ kind: 'platform', id: 'self' })

    expect(calls).toEqual([{ scope_type: 'platform', scope_id: 'self', limit: 100 }])
    expect(sessions).toEqual([
      {
        sessionId: 's1',
        title: 'First',
        pinned: false,
        updatedAt: Date.parse('2026-12-20T00:01:00Z'),
        preview: '',
        createdAt: Date.parse('2026-12-20T00:00:00Z'),
      },
    ])
    expect(ports.accountScope).toBe('u1')
  })

  test('Home 视频审批只接受正价、匹配类型和完整时长', async () => {
    const valid = { kind: 'video', prompt: 'ocean', model: 'v1', resolution: '720p', duration_seconds: 5, amount_microcredits: 1000 }
    const read = async (summary: object) => {
      const management = makeManagement({
        async getRun() {
          return {
            run: run({ scope: { type: 'home', id: 'self' } }),
            approvals: [{
              id: 'approval', run_id: 'r1', tool_name: 'workbench.video.generate',
              call_id: 'call', status: 'pending', summary: JSON.stringify(summary),
              requested_at: '2026-12-20T00:00:00Z',
            }],
          }
        },
      })
      const { transport } = createAgentCapabilityPorts(management, { accountScope: 'u1' })
      return (await transport.getRun!('r1')).approval
    }
    expect((await read(valid))?.generation).toMatchObject({ durationSeconds: 5, amountMicrocredits: 1000 })
    for (const patch of [{ kind: 'image' }, { amount_microcredits: 0 }, { duration_seconds: undefined }, { prompt: ' ' }]) {
      const approval = await read({ ...valid, ...patch })
      expect(approval?.generationRequired).toBe(true)
      expect(approval?.generation).toBeUndefined()
    }
  })

  test('openSession 不造消息；恢复服务端会话 id 与真实的 pending 审批', async () => {
    let historyQuery: unknown
    const management = makeManagement({
      async listSessions() {
        return {
          sessions: [
            session({ id: 'archived', status: 'archived' }),
            session({ id: 'active', status: 'active' }),
          ],
        }
      },
      async sessionHistory(_sessionId, query) {
        historyQuery = query
        return { runs: [run({ id: 'r-active' })] }
      },
      async getRun(runId) {
        expect(runId).toBe('r-active')
        return {
          run: run({ id: 'r-active' }),
          approvals: [
            {
              id: 'a-done',
              run_id: 'r-active',
              tool_name: 'old.tool',
              call_id: 'c-old',
              status: 'approved',
              requested_at: '2026-12-20T00:00:00Z',
            },
            {
              id: 'a-pending',
              run_id: 'r-active',
              tool_name: 'canvas.write',
              call_id: 'c-1',
              status: 'pending',
              summary: 'write a node',
              requested_at: '2026-12-20T00:00:01Z',
            },
          ],
        }
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })

    const snapshot = await ports.transport.openSession({
      configId: 'platform',
      businessType: 'platform',
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })

    expect(historyQuery).toEqual({ limit: 1 })
    expect(snapshot.sessionId).toBe('active')
    expect(snapshot.messages).toEqual([])
    expect(snapshot.run?.runId).toBe('r-active')
    expect(snapshot.run?.status).toBe('running')
    expect(snapshot.capabilities.available).toBe(false)
    expect(snapshot.context.measured).toBe(false)
    expect(snapshot.approval).toEqual({
      approvalId: 'a-pending',
      title: 'canvas.write',
      objects: [{ opId: 'c-1', label: 'write a node', decision: 'pending' }],
      reason: 'write a node',
      decided: false,
    })
  })

  test('openSession 在无会话时返回空草稿；审批读轴失败不伪造审批', async () => {
    const empty = createAgentCapabilityPorts(makeManagement(), { accountScope: 'u1' })
    const blank = await empty.transport.openSession({
      configId: 'platform',
      businessType: 'platform',
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })
    expect(blank.sessionId).toBe('')
    expect(blank.messages).toEqual([])
    expect(blank.approval).toBeNull()

    const failing = createAgentCapabilityPorts(
      makeManagement({
        async listSessions() {
          return { sessions: [session()] }
        },
        async sessionHistory() {
          throw { kind: 'unavailable', status: 503, code: '', message: 'down' }
        },
      }),
      { accountScope: 'u1' },
    )
    const opened = await failing.transport.openSession({
      configId: 'platform',
      businessType: 'platform',
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })
    expect(opened.sessionId).toBe('s1')
    expect(opened.approval).toBeNull()
  })

  test('sendMessage 映射真实会话请求并在回执里带回 sessionId，供续聊使用', async () => {
    const calls: unknown[] = []
    let ids = 0
    const management = makeManagement({
      async sendMessage(req) {
        calls.push(req)
        return {
          session_id: calls.length === 1 ? 's-new' : 's-new',
          message_id: `m-${calls.length}`,
          revision: calls.length,
          replayed: false,
        }
      },
    })
    const ports = createAgentCapabilityPorts(management, {
      accountScope: 'u1',
      newId: () => `idem-${++ids}`,
      now: () => 1_700_000_000_000,
    })
    const controller = new AbortController()

    const receipt = await ports.transport.sendMessage('', request, controller.signal)

    expect(calls[0]).toEqual({
      scope: { type: 'platform', id: 'self' },
      idempotency_key: 'idem-1',
      text: 'hello agent',
      selections: [
        { id: 'node:node-1', kind: 'node', ref: 'node-1' },
      ],
      skill_ids: ['skill-1'],
      queue_mode: 'queue',
    })
    expect('session_id' in (calls[0] as object)).toBe(false)
    expect(receipt).toEqual({
      sessionId: 's-new',
      messageId: 'm-1',
      messages: [
        {
          id: 'm-1',
          kind: 'user',
          author: 'user',
          text: 'hello agent',
          reasoning: [],
          toolCalls: [],
          attachments: [],
          createdAt: 1_700_000_000_000,
        },
      ],
      conflicts: [],
    })

    await ports.transport.sendMessage('s-new', { ...request, mode: 'interject' })
    expect(calls[1]).toMatchObject({
      session_id: 's-new',
      idempotency_key: 'idem-2',
      queue_mode: 'interject',
    })
  })

  test('decideApproval 映射 allow/skip，defer 不发请求；未接通轴沿用 fallback', async () => {
    const calls: unknown[] = []
    const management = makeManagement({
      async decideApproval(approvalId, decision, idempotencyKey) {
        calls.push({ approvalId, decision, idempotencyKey })
        return {
          id: approvalId,
          run_id: 'r1',
          tool_name: 'canvas.write',
          call_id: 'c1',
          status: decision === 'approve' ? 'approved' : 'denied',
          requested_at: '2026-12-20T00:00:00Z',
        }
      },
    })
    const fallback: AgentPorts = {
      transport: {
        ...createAgentCapabilityPorts(makeManagement(), { accountScope: '' }).transport,
        async listModels() {
          return [{ id: 'fallback-model', label: 'fallback', requirements: request.requirements }]
        },
      },
      accountScope: 'fallback',
    }
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1', fallback })

    await ports.transport.decideApproval('s1', 'a1', 'allow', 'go ahead')
    await ports.transport.decideApproval('s1', 'a1', 'skip', 'no')
    await ports.transport.decideApproval('s1', 'a1', 'defer', 'later')

    expect(calls).toEqual([
      { approvalId: 'a1', decision: 'approve', idempotencyKey: 'agent-ui:a1:approve' },
      { approvalId: 'a1', decision: 'deny', idempotencyKey: 'agent-ui:a1:deny' },
    ])
    expect(await ports.transport.listModels(request.scope)).toEqual([
      { id: 'fallback-model', label: 'fallback', requirements: request.requirements },
    ])
    expect(await ports.transport.listSkills(request.scope)).toEqual([])
    expect(ports.accountScope).toBe('u1')
  })

  test('openSession 通过只读路由加载真实消息/上下文/轨迹；终态 run 不进入 SSE 续订', async () => {
    const messageCalls: unknown[] = []
    const management = makeManagement({
      async listSessions() {
        return { sessions: [session({ id: 's-done' })] }
      },
      async sessionHistory() {
        return { runs: [run({ id: 'r-done', status: 'succeeded', latest_seq: 2 })] }
      },
      async getRun() {
        return { run: run({ id: 'r-done', status: 'succeeded', latest_seq: 2 }), approvals: [] }
      },
      async sessionMessages(sessionId, query) {
        messageCalls.push([sessionId, query])
        if (query?.cursor === undefined) {
          return {
            messages: [
              {
                id: 'm1',
                session_id: 's-done',
                kind: 'user',
                author: 'user',
                text: 'hello',
                created_at: '2026-12-20T00:00:00Z',
                status: 'completed',
              },
              {
                id: 'run:r-done',
                session_id: 's-done',
                kind: 'assistant',
                author: 'agent',
                text: 'Working\n\nDone',
                created_at: '2026-12-20T00:00:01Z',
                run_id: 'r-done',
                run_status: 'succeeded',
                tool_calls: [
                  {
                    id: 'call-1',
                    name: 'canvas.read',
                    result_status: 'ok',
                    result_text: 'node list',
                  },
                  {
                    id: 'call-2',
                    name: 'canvas.write',
                    result_status: 'pending_approval',
                  },
                ],
              },
            ],
            next_cursor: 'page-2',
          }
        }
        return {
          messages: [
            {
              id: 'm2',
              session_id: 's-done',
              kind: 'user',
              author: 'user',
              text: 'second',
              created_at: '2026-12-20T00:01:00Z',
              status: 'completed',
            },
            {
              id: 'run:r-failed',
              session_id: 's-done',
              kind: 'assistant',
              author: 'agent',
              text: '',
              created_at: '2026-12-20T00:01:01Z',
              run_id: 'r-failed',
              run_status: 'failed',
              error: { code: 'provider_error', message: 'upstream failed', retryable: false },
            },
          ],
        }
      },
      async getSessionContext(sessionId) {
        expect(sessionId).toBe('s-done')
        return {
          session_id: 's-done',
          measured: true,
          used: 500,
          budget: 2000,
          remaining: 1500,
          cache_hit_ratio: 0.1,
          source: 'provider',
          run_id: 'r-done',
        }
      },
      async getSessionTrace(sessionId) {
        expect(sessionId).toBe('s-done')
        return {
          session_id: 's-done',
          scope: 'run_total',
          rows: [
            {
              id: 'run:r-done',
              run_id: 'r-done',
              model_id: 'model-b',
              used: 500,
              input_tokens: 500,
              output_tokens: 20,
              cache_hit_ratio: 0.1,
              at: '2026-12-20T00:00:05Z',
              phase: 'after',
            },
            {
              id: 'run:r-old',
              run_id: 'r-old',
              model_id: 'model-a',
              used: 400,
              input_tokens: 400,
              output_tokens: 50,
              cached_tokens: 100,
              cache_hit_ratio: 0.25,
              at: '2026-12-20T00:00:02Z',
              phase: 'after',
            },
          ],
          stats: {
            requests: 2,
            total_used: 900,
            cache_hit_ratio: 150 / 900,
            recent_input_tokens: 500,
            recent_cache_hit_ratio: 0.1,
          },
        }
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    const snapshot = await ports.transport.openSession({
      configId: 'platform',
      businessType: 'platform',
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })
    expect(snapshot.sessionId).toBe('s-done')
    expect(snapshot.run).toBeUndefined()
    expect(messageCalls).toEqual([
      ['s-done', { limit: 200 }],
      ['s-done', { limit: 200, cursor: 'page-2' }],
    ])
    expect(snapshot.messages).toEqual([
      {
        id: 'm1',
        kind: 'user',
        author: 'user',
        text: 'hello',
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: Date.parse('2026-12-20T00:00:00Z'),
      },
      {
        id: 'run:r-done',
        kind: 'assistant',
        author: 'agent',
        text: 'Working\n\nDone',
        reasoning: [],
        toolCalls: [
          {
            id: 'call-1',
            toolName: 'canvas.read',
            status: 'done',
            summary: 'node list',
          },
          {
            id: 'call-2',
            toolName: 'canvas.write',
            status: 'pending',
            summary: 'canvas.write',
          },
        ],
        attachments: [],
        createdAt: Date.parse('2026-12-20T00:00:01Z'),
        streaming: false,
        status: 'completed',
      },
      {
        id: 'm2',
        kind: 'user',
        author: 'user',
        text: 'second',
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: Date.parse('2026-12-20T00:01:00Z'),
      },
      {
        id: 'run:r-failed:error',
        kind: 'error',
        author: 'system',
        text: 'upstream failed',
        reasoning: [],
        toolCalls: [],
        attachments: [],
        createdAt: Date.parse('2026-12-20T00:01:01Z'),
        status: 'failed',
        error: {
          runId: 'r-failed',
          message: 'upstream failed',
          diagnostic: 'provider_error',
          severity: 'error',
        },
      },
    ])
    expect(snapshot.context).toEqual({
      measured: true,
      used: 500,
      budget: 2000,
      remaining: 1500,
      cacheHitRatio: 0.1,
      breakdown: [],
      source: 'provider',
    })
    expect(snapshot.trace).toEqual({
      stats: {
        requests: 2,
        totalUsed: 900,
        cacheHitRatio: 150 / 900,
        recentInputTokens: 500,
        recentCacheHitRatio: 0.1,
      },
      rows: [
        {
          id: 'run:r-done',
          modelId: 'model-b',
          used: 500,
          outputTokens: 20,
          at: Date.parse('2026-12-20T00:00:05Z'),
          phase: 'after',
          cacheHitRatio: 0.1,
          inputTokens: 500,
          runId: 'r-done',
        },
        {
          id: 'run:r-old',
          modelId: 'model-a',
          used: 400,
          cached: 100,
          outputTokens: 50,
          at: Date.parse('2026-12-20T00:00:02Z'),
          phase: 'after',
          cacheHitRatio: 0.25,
          inputTokens: 400,
          runId: 'r-old',
        },
      ],
    })
    // 未上报 cached_tokens 的行不补 0；未持久化的步骤字段保持缺席。
    expect('cached' in snapshot.trace.rows[0]!).toBe(false)
    expect('step' in snapshot.trace.rows[0]!).toBe(false)
    expect('requestId' in snapshot.trace.rows[0]!).toBe(false)
    expect('recentDelta' in snapshot.trace.stats).toBe(false)
    expect(snapshot.capabilities.available).toBe(false)
  })

  test('openSession 保留进行中 run 的 SSE 续订，并跳过其部分助手回合避免重放重复', async () => {
    const management = makeManagement({
      async listSessions() {
        return { sessions: [session({ id: 's-live' })] }
      },
      async sessionHistory() {
        return { runs: [run({ id: 'r-active', status: 'running', latest_seq: 1 })] }
      },
      async getRun() {
        return { run: run({ id: 'r-active', status: 'running', latest_seq: 1 }), approvals: [] }
      },
      async sessionMessages() {
        return {
          messages: [
            {
              id: 'm-old',
              session_id: 's-live',
              kind: 'user',
              author: 'user',
              text: 'old question',
              created_at: '2026-12-20T00:00:00Z',
              status: 'completed',
            },
            {
              id: 'run:r-old',
              session_id: 's-live',
              kind: 'assistant',
              author: 'agent',
              text: 'old answer',
              created_at: '2026-12-20T00:00:01Z',
              run_id: 'r-old',
              run_status: 'succeeded',
            },
            {
              id: 'm-live',
              session_id: 's-live',
              kind: 'user',
              author: 'user',
              text: 'live question',
              created_at: '2026-12-20T00:01:00Z',
              status: 'completed',
            },
            {
              id: 'run:r-active',
              session_id: 's-live',
              kind: 'assistant',
              author: 'agent',
              text: 'partial answer',
              created_at: '2026-12-20T00:01:01Z',
              run_id: 'r-active',
              run_status: 'running',
            },
          ],
        }
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    const snapshot = await ports.transport.openSession({
      configId: 'platform',
      businessType: 'platform',
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })
    expect(snapshot.sessionId).toBe('s-live')
    expect(snapshot.run).toMatchObject({ runId: 'r-active', status: 'running' })
    expect(snapshot.messages.map((message) => message.id)).toEqual([
      'm-old',
      'run:r-old',
      'm-live',
    ])
    // 进行中 run 的助手消息由挂载后的 SSE 重放（seq 0 起）重建，这里不预置。
    expect(snapshot.messages.some((message) => message.id === 'run:r-active')).toBe(false)
  })

  test('openSession 三个新读轴失败时各自降级为空态，不拖空会话/审批/其他轴', async () => {
    const unavailable = async (): Promise<never> => {
      throw { kind: 'unavailable', status: 503, code: '', message: 'down' }
    }
    const management = makeManagement({
      async listSessions() {
        return { sessions: [session({ id: 's-degraded' })] }
      },
      async sessionHistory() {
        return { runs: [run({ id: 'r1', status: 'succeeded' })] }
      },
      async getRun() {
        return { run: run({ id: 'r1', status: 'succeeded' }), approvals: [] }
      },
      sessionMessages: unavailable,
      getSessionContext: unavailable,
      getSessionTrace: unavailable,
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    const snapshot = await ports.transport.openSession({
      configId: 'platform',
      businessType: 'platform',
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })
    expect(snapshot.sessionId).toBe('s-degraded')
    expect(snapshot.messages).toEqual([])
    expect(snapshot.context.measured).toBe(false)
    expect(snapshot.trace).toEqual({
      stats: { requests: 0, totalUsed: 0, cacheHitRatio: null },
      rows: [],
    })
  })

  test('sendMessage：同一提交失败重试复用幂等键，成功后轮换；不同提交不同键；model_id 随请求上送', async () => {
    const calls: Array<Record<string, unknown>> = []
    let failNext = true
    const management = makeManagement({
      async sendMessage(req) {
        calls.push(req as unknown as Record<string, unknown>)
        if (failNext) {
          failNext = false
          throw { kind: 'network', status: 0, code: '', message: 'temporary down' }
        }
        return {
          session_id: 's-new',
          message_id: `m-${calls.length}`,
          revision: calls.length,
          replayed: false,
        }
      },
    })
    let ids = 0
    const ports = createAgentCapabilityPorts(management, {
      accountScope: 'u1',
      newId: () => `idem-${++ids}`,
    })

    await expect(ports.transport.sendMessage('', request)).rejects.toMatchObject({ kind: 'network' })
    expect(calls[0]?.idempotency_key).toBe('idem-1')

    // 同一请求重试：复用同一幂等键（服务端若已落库会命中回执）。
    await ports.transport.sendMessage('', request)
    expect(calls[1]?.idempotency_key).toBe('idem-1')

    // 成功后再次发送相同内容：视为新提交，轮换新键。
    await ports.transport.sendMessage('', request)
    expect(calls[2]?.idempotency_key).toBe('idem-2')

    // 不同内容：不同键。
    await ports.transport.sendMessage('', { ...request, prompt: 'another prompt' })
    expect(calls[3]?.idempotency_key).toBe('idem-3')

    // 调用方显式传入的幂等键优先，且模型 code 上送 model_id。
    const withModel: AgentRunRequest = {
      ...request,
      prompt: 'with model',
      modelId: 'text-a',
      idempotencyKey: 'caller-fixed-key',
    }
    await ports.transport.sendMessage('s-new', withModel)
    expect(calls[4]).toMatchObject({
      session_id: 's-new',
      idempotency_key: 'caller-fixed-key',
      model_id: 'text-a',
    })
    expect(calls[4]?.reasoning_level).toBeUndefined()

    const withReasoning: AgentRunRequest = {
      ...withModel,
      prompt: 'with reasoning',
      reasoningLevel: 'high',
      idempotencyKey: 'caller-reasoning-key',
    }
    await ports.transport.sendMessage('s-new', withReasoning)
    expect(calls[5]).toMatchObject({ reasoning_level: 'high', model_id: 'text-a' })
  })

  test('显式首发幂等键失败后同内容重试仍沿用（重试未显式传键）', async () => {
    const calls: Array<Record<string, unknown>> = []
    let failNext = true
    const management = makeManagement({
      async sendMessage(req) {
        calls.push(req as unknown as Record<string, unknown>)
        if (failNext) {
          failNext = false
          throw { kind: 'network', status: 0, code: '', message: 'lost response' }
        }
        return {
          session_id: 's-first',
          message_id: 'm-first',
          revision: 1,
          replayed: false,
        }
      },
    })
    let auto = 0
    const ports = createAgentCapabilityPorts(management, {
      accountScope: 'u1',
      newId: () => `auto-${++auto}`,
    })

    await expect(
      ports.transport.sendMessage('', {
        ...request,
        prompt: 'first home prompt',
        idempotencyKey: 'home-fixed',
      }),
    ).rejects.toMatchObject({ kind: 'network' })
    await ports.transport.sendMessage('', { ...request, prompt: 'first home prompt' })

    expect(calls).toHaveLength(2)
    expect(calls[0]?.idempotency_key).toBe('home-fixed')
    expect(calls[1]?.idempotency_key).toBe('home-fixed')
  })

  test('listModels 经公共目录映射文本候选：仅 enabled/text、按 code 去重；失败/空诚实处理', async () => {
    const publicModels: AgentPublicModelDTO[] = [
      {
        id: 'lm1',
        code: 'text-a',
        name: 'Text A',
        capability: 'text',
        enabled: true,
        sort_order: 1,
        reasoning: { supported: true, levels: ['low', 'high'], default: 'low' },
      },
      { id: 'lm2', code: 'text-off', name: 'Off', capability: 'text', enabled: false, sort_order: 2 },
      { id: 'lm3', code: 'image-a', name: 'Image', capability: 'image', enabled: true, sort_order: 3 },
      { id: 'lm4', code: 'text-a', name: 'Text A duplicate', capability: 'text', enabled: true, sort_order: 4 },
      { id: 'lm5', code: 'text-b', name: '', capability: 'TEXT', enabled: true, sort_order: 5 },
    ]
    const ports = createAgentCapabilityPorts(
      makeManagement({
        async listModels() {
          return publicModels
        },
      }),
      { accountScope: 'u1' },
    )
    const models = await ports.transport.listModels(request.scope)
    expect(models).toEqual([
      {
        id: 'text-a',
        label: 'Text A',
        requirements: { text: true },
        reasoning: { supported: true, levels: ['low', 'high'], default: 'low' },
      },
      {
        id: 'text-b',
        label: 'text-b',
        requirements: { text: true },
      },
    ])

    const empty = createAgentCapabilityPorts(
      makeManagement({ async listModels() { return [] } }),
      { accountScope: 'u1' },
    )
    expect(await empty.transport.listModels(request.scope)).toEqual([])

    const unauthenticated = createAgentCapabilityPorts(
      makeManagement({
        async listModels() {
          throw { kind: 'unauthenticated', status: 401, code: 'unauthorized', message: 'login required' }
        },
      }),
      { accountScope: 'u1' },
    )
    await expect(unauthenticated.transport.listModels(request.scope)).rejects.toMatchObject({
      kind: 'unauthenticated',
      status: 401,
    })
  })

  test('subscribeEvents：run SSE 事件逐帧映射为域事件，透传 runId/afterSeq 并尊重预取消', async () => {
    const streamCalls: Array<{ runId: string; afterSeq: number | null; aborted: boolean }> = []
    const frames: AgentEventDTO[] = [
      {
        seq: 0,
        run_id: 'r1',
        kind: 'snapshot',
        at: '2026-12-20T00:00:00Z',
        run: run({ id: 'r1', status: 'running', latest_seq: 5 }),
      },
      { seq: 1, run_id: 'r1', kind: 'text_delta', at: '2026-12-20T00:00:01Z', text: 'Hel' },
      {
        seq: 2,
        run_id: 'r1',
        kind: 'tool_call',
        at: '2026-12-20T00:00:02Z',
        call_id: 'call-1',
        name: 'canvas.read',
      },
      {
        seq: 3,
        run_id: 'r1',
        kind: 'tool_result',
        at: '2026-12-20T00:00:03Z',
        call_id: 'call-1',
        name: 'canvas.read',
        status: 'ok',
        text: 'node list',
      },
      { seq: 4, run_id: 'r1', kind: 'status', at: '2026-12-20T00:00:04Z', status: 'pending_approval' },
      {
        seq: 5,
        run_id: 'r1',
        kind: 'terminal',
        at: '2026-12-20T00:00:05Z',
        status: 'succeeded',
        run: run({ id: 'r1', status: 'succeeded', latest_seq: 5 }),
      },
    ]
    const management = makeManagement({
      async listRuns() {
        return [run({ id: 'r1', status: 'running' })]
      },
      async *streamRunEvents(runId, afterSeq, signal) {
        streamCalls.push({ runId, afterSeq, aborted: signal.aborted })
        for (const frame of frames) {
          if (signal.aborted) return
          yield frame
        }
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    const controller = new AbortController()
    const events = []
    for await (const event of ports.transport.subscribeEvents('s1', null, controller.signal, {
      runId: 'r1',
      afterSeq: 3,
    })) {
      events.push(event)
    }
    expect(streamCalls).toEqual([{ runId: 'r1', afterSeq: 3, aborted: false }])
    expect(events.map((event) => event.kind)).toEqual([
      'snapshot',
      'text_delta',
      'tool_call',
      'tool_result',
      'status',
      'terminal',
    ])
    expect(events[0]).toMatchObject({ kind: 'snapshot', run: { runId: 'r1', status: 'running' } })
    expect(events[1]).toMatchObject({ kind: 'text_delta', runId: 'r1', text: 'Hel' })
    expect(events[2]).toMatchObject({ kind: 'tool_call', callId: 'call-1', name: 'canvas.read' })
    expect(events[3]).toMatchObject({ kind: 'tool_result', status: 'ok', text: 'node list' })
    expect(events[4]).toMatchObject({ kind: 'status', status: 'pending_approval' })
    expect(events[5]).toMatchObject({
      kind: 'terminal',
      status: 'succeeded',
      run: { runId: 'r1', status: 'completed' },
    })

    // 旧会话级调用：按会话最新活跃 run 解析，并接受数字字符串游标作为 afterSeq。
    const sessionEvents = []
    for await (const event of ports.transport.subscribeEvents('s1', '2', new AbortController().signal)) {
      sessionEvents.push(event)
    }
    expect(streamCalls[1]).toEqual({ runId: 'r1', afterSeq: 2, aborted: false })
    expect(sessionEvents.length).toBe(6)

    const aborted = new AbortController()
    aborted.abort()
    const before = streamCalls.length
    for await (const _event of ports.transport.subscribeEvents('s1', null, aborted.signal)) {
      // consume
    }
    expect(streamCalls.length).toBe(before)

    await expect(
      (async () => {
        for await (const _event of ports.transport.subscribeEvents(
          's1',
          'not-a-number',
          new AbortController().signal,
        )) {
          // consume
        }
      })(),
    ).rejects.toMatchObject({ kind: 'invalid', code: 'invalid_cursor' })
  })

  test('subscribeEvents：无 run 时不产生假事件；流内错误原样抛给调用方', async () => {
    const empty = createAgentCapabilityPorts(
      makeManagement({ async listRuns() { return [] } }),
      { accountScope: 'u1' },
    )
    const events = []
    for await (const event of empty.transport.subscribeEvents('s1', null, new AbortController().signal)) {
      events.push(event)
    }
    expect(events).toEqual([])

    const broken = createAgentCapabilityPorts(
      makeManagement({
        async listRuns() {
          return [run({ id: 'r1' })]
        },
        async *streamRunEvents() {
          throw { kind: 'network', status: 0, code: '', message: 'stream down' }
        },
      }),
      { accountScope: 'u1' },
    )
    await expect(
      (async () => {
        for await (const _event of broken.transport.subscribeEvents(
          's1',
          null,
          new AbortController().signal,
        )) {
          // consume
        }
      })(),
    ).rejects.toMatchObject({ kind: 'network', message: 'stream down' })
  })

  test('cancelRun / listRuns / getRun / deleteSession 映射真实能力回执', async () => {
    const cancelCall: { value: { runId: string; reason: string | undefined; signal: AbortSignal | undefined } | null } = {
      value: null,
    }
    const management = makeManagement({
      async cancelRun(runId, reason, signal) {
        cancelCall.value = { runId, reason, signal }
        return { run_id: runId, status: 'canceled' }
      },
      async listRuns() {
        return [
          run({ id: 'r2', status: 'failed', latest_seq: 8, error: { code: 'boom', message: 'failed hard', retryable: false } }),
          run({ id: 'r1', status: 'succeeded' }),
        ]
      },
      async getRun(runId) {
        return {
          run: run({ id: runId, status: 'running' }),
          approvals: [
            {
              id: 'a1',
              run_id: runId,
              tool_name: 'canvas.write',
              call_id: 'c1',
              status: 'pending',
              summary: 'write node',
              requested_at: '2026-12-20T00:00:00Z',
            },
          ],
        }
      },
      async deleteSession(sessionId) {
        return { session_id: sessionId, deleted: true, cleanup_pending: true }
      },
      async renameSession(sessionId, title) {
        return session({ id: sessionId, title })
      },
      async archiveSession(sessionId) {
        return session({ id: sessionId, status: 'archived' })
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    const controller = new AbortController()
    await expect(ports.transport.cancelRun?.('r1', 'user stopped', controller.signal)).resolves.toEqual({
      runId: 'r1',
      status: 'cancelled',
    })
    expect(cancelCall.value).toEqual({ runId: 'r1', reason: 'user stopped', signal: controller.signal })

    const runs = await ports.transport.listRuns?.('s1')
    expect(runs?.[0]).toMatchObject({
      runId: 'r2',
      status: 'failed',
      latestSeq: 8,
      error: { runId: 'r2', message: 'failed hard', diagnostic: 'boom', severity: 'error' },
    })
    expect(runs?.[1]?.status).toBe('completed')

    const detail = await ports.transport.getRun?.('r1')
    expect(detail?.run.status).toBe('running')
    expect(detail?.approval).toEqual({
      approvalId: 'a1',
      title: 'canvas.write',
      objects: [{ opId: 'c1', label: 'write node', decision: 'pending' }],
      reason: 'write node',
      decided: false,
    })

    await expect(ports.transport.deleteSession?.('s1')).resolves.toEqual({
      sessionId: 's1',
      deleted: true,
      cleanupPending: true,
    })
    await expect(ports.transport.renameSession?.('s1', 'Renamed')).resolves.toMatchObject({
      sessionId: 's1',
      title: 'Renamed',
    })
    await expect(ports.transport.archiveSession?.('s1')).resolves.toMatchObject({ sessionId: 's1' })
  })

  test('queue 能力：过滤已完成消息、CAS 更新/编辑/撤回映射到 wire', async () => {
    const queueCalls: string[] = []
    const baseQueue: AgentQueueDTO = {
      session_id: 's1',
      paused: true,
      revision: 4,
      active_run_id: 'r1',
      items: [
        { id: 'm1', session_id: 's1', text: 'first', status: 'queued', mode: 'queue', revision: 4, created_at: '2026-12-20T00:00:00Z' },
        { id: 'm2', session_id: 's1', text: 'done', status: 'completed', mode: 'queue', revision: 4, created_at: '2026-12-20T00:00:01Z' },
        { id: 'm3', session_id: 's1', text: 'sent', status: 'claimed', mode: 'interject', revision: 4, created_at: '2026-12-20T00:00:02Z' },
      ],
    }
    const management = makeManagement({
      async getQueue() {
        queueCalls.push('get')
        return baseQueue
      },
      async updateQueue(sessionId, req) {
        queueCalls.push(`update:${sessionId}:${JSON.stringify(req)}`)
        return { ...baseQueue, paused: req.paused ?? true, revision: 5 }
      },
      async editQueuedMessage(sessionId, messageId, req) {
        queueCalls.push(`edit:${sessionId}:${messageId}:${JSON.stringify(req)}`)
        return { ...baseQueue.items[0]!, text: req.text, revision: 6 }
      },
      async deleteQueuedMessage(sessionId, messageId, expectedRevision) {
        queueCalls.push(`delete:${sessionId}:${messageId}:${expectedRevision}`)
        return { ...baseQueue, revision: 7, items: baseQueue.items.filter((item) => item.id !== messageId) }
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    const view = await ports.transport.getQueue?.('s1')
    expect(view).toEqual({
      paused: true,
      revision: 4,
      activeRunId: 'r1',
      items: [
        { id: 'm1', text: 'first', mode: 'queue', status: 'pending' },
        { id: 'm3', text: 'sent', mode: 'interject', status: 'sending', dispatching: true },
      ],
    })

    const promoted = await ports.transport.updateQueue?.('s1', {
      expectedRevision: 4,
      paused: false,
      promoteMessageId: 'm1',
    })
    expect(promoted?.revision).toBe(5)
    expect(queueCalls[1]).toBe(
      'update:s1:{"expected_revision":4,"paused":false,"promote_message_id":"m1"}',
    )

    const edited = await ports.transport.editQueuedMessage?.('s1', 'm1', 'edited', 5)
    expect(edited).toEqual({
      entry: { id: 'm1', text: 'edited', mode: 'queue', status: 'pending' },
      revision: 6,
    })
    expect(queueCalls[2]).toBe('edit:s1:m1:{"expected_revision":5,"text":"edited"}')

    const removed = await ports.transport.removeQueuedMessage?.('s1', 'm1', 6)
    expect(removed?.revision).toBe(7)
    expect(removed?.items.map((item) => item.id)).toEqual(['m3'])
    expect(queueCalls[3]).toBe('delete:s1:m1:6')
  })

  test('loadSession 校验主读轴并共享快照装载：非终态 run 保留、终态省略、404/403 直接抛错', async () => {
    const requestedIds: string[] = []
    const activePorts = createAgentCapabilityPorts(
      makeManagement({
        async getSession(sessionId) {
          requestedIds.push(sessionId)
          return session({ id: sessionId })
        },
        async sessionHistory() {
          return { runs: [run({ id: 'r-live', status: 'running', latest_seq: 4 })] }
        },
        async getRun(runId) {
          return { run: run({ id: runId, status: 'running', latest_seq: 4 }), approvals: [] }
        },
        async sessionMessages() {
          return {
            messages: [
              {
                id: 'm1',
                session_id: 's-live',
                kind: 'user',
                author: 'user',
                text: 'hello',
                created_at: '2026-12-20T00:00:00Z',
              },
              {
                id: 'run:r-live',
                session_id: 's-live',
                kind: 'assistant',
                author: 'agent',
                text: 'partial',
                created_at: '2026-12-20T00:00:01Z',
                run_id: 'r-live',
                run_status: 'running',
              },
            ],
          }
        },
        async getSessionContext(sessionId) {
          return {
            session_id: sessionId,
            measured: true,
            used: 120,
            budget: 1000,
            remaining: 880,
            cache_hit_ratio: 0.5,
            source: 'provider',
          }
        },
      }),
      { accountScope: 'u1' },
    )
    const liveSnap = await activePorts.transport.loadSession?.('s-live')
    expect(requestedIds).toEqual(['s-live'])
    expect(liveSnap?.sessionId).toBe('s-live')
    expect(liveSnap?.run).toMatchObject({ runId: 'r-live', status: 'running' })
    expect(liveSnap?.messages.map((m) => m.id)).toEqual(['m1'])
    expect(liveSnap?.context).toMatchObject({ measured: true, used: 120, budget: 1000, remaining: 880 })

    const donePorts = createAgentCapabilityPorts(
      makeManagement({
        async getSession(sessionId) {
          return session({ id: sessionId })
        },
        async sessionHistory() {
          return { runs: [run({ id: 'r-done', status: 'succeeded' })] }
        },
        async getRun(runId) {
          return { run: run({ id: runId, status: 'succeeded' }), approvals: [] }
        },
      }),
      { accountScope: 'u1' },
    )
    const doneSnap = await donePorts.transport.loadSession?.('s-done')
    expect(doneSnap?.sessionId).toBe('s-done')
    expect(doneSnap?.run).toBeUndefined()

    const notFoundPorts = createAgentCapabilityPorts(
      makeManagement({
        async getSession() {
          throw { kind: 'not_found', status: 404, code: 'not_found', message: 'missing session' }
        },
      }),
      { accountScope: 'u1' },
    )
    await expect(notFoundPorts.transport.loadSession?.('s-missing')).rejects.toMatchObject({
      kind: 'not_found',
      status: 404,
    })

    const forbiddenPorts = createAgentCapabilityPorts(
      makeManagement({
        async getSession() {
          throw { kind: 'forbidden', status: 403, code: 'forbidden', message: 'no access' }
        },
      }),
      { accountScope: 'u1' },
    )
    await expect(forbiddenPorts.transport.loadSession?.('s-denied')).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
    })
  })

  test('getTrace 映射统计与轨迹行', async () => {
    const ports = createAgentCapabilityPorts(
      makeManagement({
        async getSessionTrace(sessionId) {
          expect(sessionId).toBe('s-trace')
          return {
            session_id: sessionId,
            scope: 'run_total',
            rows: [
              {
                id: 'trace-1',
                run_id: 'r1',
                model_id: 'text-a',
                used: 300,
                input_tokens: 280,
                output_tokens: 20,
                cached_tokens: 70,
                cache_write_tokens: 15,
                cache_hit_ratio: 0.25,
                at: '2026-12-20T00:02:00Z',
                phase: 'after',
              },
            ],
            stats: {
              requests: 1,
              total_used: 300,
              cache_hit_ratio: 0.25,
              recent_input_tokens: 280,
              recent_cache_hit_ratio: 0.25,
            },
          }
        },
      }),
      { accountScope: 'u1' },
    )
    const trace = await ports.transport.getTrace?.('s-trace')
    expect(trace).toEqual({
      stats: {
        requests: 1,
        totalUsed: 300,
        cacheHitRatio: 0.25,
        recentInputTokens: 280,
        recentCacheHitRatio: 0.25,
      },
      rows: [
        {
          id: 'trace-1',
          modelId: 'text-a',
          used: 300,
          cached: 70,
          outputTokens: 20,
          cacheWriteTokens: 15,
          at: Date.parse('2026-12-20T00:02:00Z'),
          phase: 'after',
          cacheHitRatio: 0.25,
          inputTokens: 280,
          runId: 'r1',
        },
      ],
    })
  })

  test('loadSession 从最新记录了选择的用户消息恢复 modelId 与 reasoningLevel', async () => {
    const ports = createAgentCapabilityPorts(
      makeManagement({
        getSession: async () => session({ id: 's-pref' }),
        sessionMessages: async () => ({
          messages: [
            {
              id: 'm1',
              session_id: 's-pref',
              kind: 'user',
              author: 'user',
              text: 'first',
              created_at: '2026-12-20T00:00:00Z',
              status: 'completed',
              model_id: 'deepseek-flash',
              reasoning_level: 'low',
            },
            {
              id: 'm2',
              session_id: 's-pref',
              kind: 'user',
              author: 'user',
              text: 'second',
              created_at: '2026-12-20T00:01:00Z',
              status: 'completed',
              model_id: 'qwen4-35b-a3b',
              reasoning_level: 'high',
            },
          ],
        }),
      }),
      { accountScope: 'u1' },
    )
    const snapshot = await ports.transport.loadSession?.('s-pref')
    expect(snapshot?.modelId).toBe('qwen4-35b-a3b')
    expect(snapshot?.reasoningLevel).toBe('high')
  })

  test('loadSession 在存在 run 时始终返回 skillIds（无 skill_ids 时为 []，有值时原样拷贝）', async () => {
    const absentPorts = createAgentCapabilityPorts(
      makeManagement({
        getSession: async () => session({ id: 's-empty-skills' }),
        sessionHistory: async () => ({ runs: [run({ id: 'r-empty', status: 'succeeded' })] }),
        getRun: async (runId) => ({ run: run({ id: runId, status: 'succeeded' }), approvals: [] }),
      }),
      { accountScope: 'u1' },
    )
    const absentSnap = await absentPorts.transport.loadSession?.('s-empty-skills')
    expect(absentSnap?.skillIds).toEqual([])

    const explicitPorts = createAgentCapabilityPorts(
      makeManagement({
        getSession: async () => session({ id: 's-with-skills' }),
        sessionHistory: async () => ({
          runs: [run({ id: 'r-skills', status: 'succeeded', skill_ids: ['sk-a'] })],
        }),
        getRun: async (runId) => ({
          run: run({ id: runId, status: 'succeeded', skill_ids: ['sk-a', 'sk-b'] }),
          approvals: [],
        }),
      }),
      { accountScope: 'u1' },
    )
    const explicitSnap = await explicitPorts.transport.loadSession?.('s-with-skills')
    expect(explicitSnap?.skillIds).toEqual(['sk-a', 'sk-b'])
  })

  test('sendMessage 仅把 skill ref 映射进 skill_ids，不混入 selections（platform scope 拒收 selections）', async () => {
    const sent: unknown[] = []
    const ports = createAgentCapabilityPorts(
      makeManagement({
        sendMessage: async (body) => {
          sent.push(body)
          return { session_id: 's-1', message_id: 'm-1', revision: 1, replayed: false }
        },
      }),
      { accountScope: 'u1', newId: () => 'key-1' },
    )
    await ports.transport.sendMessage('', {
      definitionId: 'platform.agent',
      scope: { kind: 'platform', id: 'self' },
      mode: 'queue',
      prompt: 'hi',
      refs: [{ kind: 'skill', refId: 'sk-user-1', label: 'User Skill' }],
      budget: 20,
      requirements: { text: true, vision: false, toolCalling: false, streamOutput: true },
    })
    expect(sent).toHaveLength(1)
    expect(sent[0]).toMatchObject({
      skill_ids: ['sk-user-1'],
      selections: [],
    })
  })

  test('short drama episode: send scope=drama_episode, work locator becomes wire selection, skills stay in skill_ids', async () => {
    const sent: unknown[] = []
    const picked = { kind: 'drama' as const, refId: 'work-1', label: 'work-1' }
    const ports = createAgentCapabilityPorts(
      makeManagement({
        sendMessage: async (body) => {
          sent.push(body)
          return { session_id: 's-ep', message_id: 'm-1', revision: 1, replayed: false }
        },
      }),
      { accountScope: 'u1', newId: () => 'key-ep' },
    )
    await ports.transport.sendMessage('', {
      definitionId: 'drama.analysis',
      scope: { kind: 'drama_episode', id: 'episode-1' },
      mode: 'queue',
      prompt: 'analyze this episode',
      refs: [picked, { kind: 'skill', refId: 'sk-drama', label: 'Drama Skill' }],
      budget: 20,
      requirements: { text: true },
    })
    expect(sent).toHaveLength(1)
    expect(sent[0]).toMatchObject({
      scope: { type: 'drama_episode', id: 'episode-1' },
      selections: [{ id: 'drama:work-1', kind: 'drama', ref: 'work-1' }],
      skill_ids: ['sk-drama'],
    })
  })

  test('short drama episode: listSessions uses the same drama_episode scope as the session', async () => {
    const queries: Array<{ scope_type?: string; scope_id?: string; limit?: number } | undefined> = []
    const ports = createAgentCapabilityPorts(
      makeManagement({
        listSessions: async (query) => {
          queries.push(query)
          return { sessions: [] }
        },
      }),
      { accountScope: 'u1' },
    )
    await ports.transport.listSessions({ kind: 'drama_episode', id: 'episode-1' })
    expect(queries).toEqual([{ scope_type: 'drama_episode', scope_id: 'episode-1', limit: 100 }])
  })

  test('getContext 映射 measured=true 与 measured=false', async () => {
    let measured = true
    const ports = createAgentCapabilityPorts(
      makeManagement({
        async getSessionContext(sessionId) {
          expect(sessionId).toBe('s-ctx')
          if (!measured) {
            return {
              session_id: sessionId,
              measured: false,
              used: 0,
              budget: 0,
              remaining: 0,
              cache_hit_ratio: null,
            }
          }
          return {
            session_id: sessionId,
            measured: true,
            used: 455,
            budget: 131072,
            remaining: 130617,
            cache_hit_ratio: 384 / 455,
            source: 'provider',
          }
        },
      }),
      { accountScope: 'u1' },
    )
    expect(await ports.transport.getContext?.('s-ctx')).toEqual({
      measured: true,
      used: 455,
      budget: 131072,
      remaining: 130617,
      cacheHitRatio: 384 / 455,
      breakdown: [],
      source: 'provider',
    })
    measured = false
    expect(await ports.transport.getContext?.('s-ctx')).toEqual({
      measured: false,
      used: 0,
      budget: 0,
      remaining: 0,
      cacheHitRatio: null,
      breakdown: [],
    })
  })
})

describe('agent usage breakdown and compaction metadata mapping', () => {
  test('trace maps the persisted per-purpose usage breakdown and keeps absent legacy fields absent', async () => {
    const breakdown = {
      chat: {
        steps: 2,
        input_tokens: 115698,
        output_tokens: 500,
        cached_tokens: 0,
        cache_countable_input_tokens: 57348,
      },
      compaction: {
        steps: 2,
        input_tokens: 54569,
        output_tokens: 400,
        cache_write_tokens: 12,
        cache_countable_input_tokens: 0,
      },
    }
    const ports = createAgentCapabilityPorts(
      makeManagement({
        getSessionTrace: async () => ({
          session_id: 's-trace-usage',
          scope: 'run_total',
          rows: [
            {
              id: 'run:r1',
              run_id: 'r1',
              model_id: 'text-a',
              used: 170267,
              input_tokens: 170267,
              output_tokens: 900,
              cache_hit_ratio: 0,
              usage_breakdown: breakdown,
              at: '2026-12-27T10:00:00Z',
              phase: 'after',
            },
          ],
          stats: {
            requests: 1,
            total_used: 170267,
            cache_hit_ratio: 0,
            usage_breakdown: breakdown,
          },
        }),
      }),
      { accountScope: 'u1' },
    )
    const trace = await ports.transport.getTrace?.('s-trace-usage')
    expect(trace?.rows[0]?.usageBreakdown).toEqual({
      chat: {
        steps: 2,
        inputTokens: 115698,
        outputTokens: 500,
        cached: 0,
        cacheCountableInputTokens: 57348,
      },
      compaction: {
        steps: 2,
        inputTokens: 54569,
        outputTokens: 400,
        cacheWriteTokens: 12,
        cacheCountableInputTokens: 0,
      },
    })
    expect(trace?.stats.usageBreakdown?.compaction.steps).toBe(2)
    expect(trace?.stats.cacheHitRatio).toBe(0)
  })

  test('a stored terminal assistant turn restores only the allowed compaction progress metadata', async () => {
    const ports = createAgentCapabilityPorts(
      makeManagement({
        getSession: async () => session({ id: 's-compaction' }),
        sessionMessages: async () => ({
          messages: [
            {
              id: 'm1',
              session_id: 's-compaction',
              kind: 'user',
              author: 'user',
              text: 'hello',
              created_at: '2026-12-27T10:00:00Z',
              status: 'completed',
            },
            {
              id: 'run:r1',
              session_id: 's-compaction',
              kind: 'assistant',
              author: 'agent',
              text: 'real answer',
              created_at: '2026-12-27T10:00:01Z',
              run_id: 'r1',
              run_status: 'succeeded',
              compaction: { status: 'done' },
            },
          ],
        }),
      }),
      { accountScope: 'u1' },
    )
    const snapshot = await ports.transport.loadSession?.('s-compaction')
    const assistant = snapshot?.messages.find((message) => message.id === 'run:r1')
    expect(assistant?.text).toBe('real answer')
    expect(assistant?.compaction).toEqual({ status: 'done', automatic: true, text: '' })
    // Only the progress state is allowed; no summary or prompt field survives.
    expect(Object.keys(assistant?.compaction ?? {}).sort()).toEqual(['automatic', 'status', 'text'])
  })

  test('subscribeSessionEvents：snapshot/state 映射为域 queue + activeRun，pending_approval → waiting_approval，null 透传；未实现时保持降级', async () => {
    const calls: Array<{ sessionId: string; lastEventId: string | null; signal: AbortSignal }> = []
    const queue: AgentQueueDTO = {
      session_id: 's1',
      paused: true,
      revision: 7,
      active_run_id: 'r-pending',
      active_run_message_id: 'm1',
      items: [
        { id: 'm1', session_id: 's1', text: 'running', status: 'claimed', mode: 'queue', revision: 2, created_at: '2026-12-27T00:00:00Z' },
        { id: 'm2', session_id: 's1', text: 'queued', status: 'queued', mode: 'queue', revision: 3, created_at: '2026-12-27T00:00:01Z' },
        { id: 'm-done', session_id: 's1', text: 'done', status: 'completed', mode: 'queue', revision: 1, created_at: '2026-12-26T00:00:00Z' },
      ],
    }
    const management = makeManagement({
      subscribeSessionEvents(sessionId, lastEventId, signal) {
        calls.push({ sessionId, lastEventId, signal })
        return (async function* () {
          yield {
            kind: 'snapshot' as const,
            session_id: 's1',
            revision: 7,
            at: '2026-12-27T00:00:02Z',
            queue,
            active_run: run({
              id: 'r-pending',
              message_id: 'm1',
              status: 'pending_approval',
              approval: {
                id: 'ap-1',
                run_id: 'r-pending',
                tool_name: 'canvas.write',
                call_id: 'call-1',
                status: 'pending',
                summary: 'write node',
                requested_at: '2026-12-27T00:00:01Z',
              },
            }),
          }
          yield {
            kind: 'state' as const,
            session_id: 's1',
            revision: 7,
            at: '2026-12-27T00:00:03Z',
            queue: { ...queue, paused: false, active_run_id: undefined, active_run_message_id: undefined, items: [] },
            active_run: null,
          }
        })()
      },
    })
    const ports = createAgentCapabilityPorts(management, { accountScope: 'u1' })
    expect(typeof ports.transport.subscribeSessionEvents).toBe('function')

    const controller = new AbortController()
    const events = []
    for await (const event of ports.transport.subscribeSessionEvents!('s1', controller.signal)) {
      events.push(event)
    }
    expect(calls).toEqual([{ sessionId: 's1', lastEventId: null, signal: controller.signal }])
    expect(events[0]).toMatchObject({
      kind: 'snapshot',
      sessionId: 's1',
      revision: 7,
      at: Date.parse('2026-12-27T00:00:02Z'),
      queue: {
        paused: true,
        revision: 7,
        activeRunId: 'r-pending',
        activeRunMessageId: 'm1',
        items: [
          { id: 'm1', text: 'running', status: 'sending', dispatching: true },
          { id: 'm2', text: 'queued', status: 'pending' },
        ],
      },
      activeRun: {
        runId: 'r-pending',
        sessionId: 's1',
        messageId: 'm1',
        status: 'waiting_approval',
        approval: { approvalId: 'ap-1', title: 'canvas.write' },
      },
    })
    expect(events[1]).toMatchObject({
      kind: 'state',
      revision: 7,
      queue: { paused: false, revision: 7, items: [] },
      activeRun: null,
    })
    // 已完成消息不进入待发托盘；active_run 为 null 时原样透传，不伪造 Run。
    expect(events[1]?.queue.activeRunId).toBeUndefined()
    expect(events[1]?.activeRun).toBeNull()

    // 能力端口未实现该轴（旧 fake / unavailable）时不暴露 transport 方法，供 hook 诚实降级。
    const legacy = createAgentCapabilityPorts(makeManagement(), { accountScope: 'u1' })
    expect('subscribeSessionEvents' in legacy.transport).toBe(false)

    // 取消后管理端口抛 aborted 错误不向调用方泄漏；非 abort 错误原样抛出。
    const aborted = new AbortController()
    aborted.abort()
    const aborting = createAgentCapabilityPorts(
      makeManagement({
        async *subscribeSessionEvents() {
          throw { kind: 'aborted', status: 0, code: '', message: 'aborted' }
        },
      }),
      { accountScope: 'u1' },
    )
    const seen = []
    for await (const event of aborting.transport.subscribeSessionEvents!('s1', aborted.signal)) {
      seen.push(event)
    }
    expect(seen).toEqual([])

    const broken = createAgentCapabilityPorts(
      makeManagement({
        async *subscribeSessionEvents() {
          throw { kind: 'network', status: 0, code: '', message: 'down' }
        },
      }),
      { accountScope: 'u1' },
    )
    await expect(
      (async () => {
        for await (const _event of broken.transport.subscribeSessionEvents!(
          's1',
          new AbortController().signal,
        )) {
          // consume
        }
      })(),
    ).rejects.toMatchObject({ kind: 'network' })
  })
})
