import { describe, expect, test } from 'bun:test'
import type { AgentManagementPort, AgentRunDTO, AgentSessionDTO } from '@/capabilities/agent'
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

function makeManagement(overrides: Partial<AgentManagementPort> = {}): AgentManagementPort {
  const unused = async (): Promise<never> => {
    throw new Error('unused capability method')
  }
  return {
    listSessions: async () => ({ sessions: [] }),
    getSession: unused,
    sessionHistory: async () => ({ runs: [] }),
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
  } as AgentManagementPort
}

const request: AgentRunRequest = {
  definitionId: 'platform.default',
  scope: { kind: 'platform', id: 'self' },
  mode: 'queue',
  prompt: 'hello agent',
  refs: [
    { kind: 'skill', refId: 'skill-1', label: 'Skill one' },
    { kind: 'node', refId: 'node-1', label: 'Node one' },
  ],
  budget: 20,
  requirements: { text: true, toolCalling: false, streamOutput: true, vision: false },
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
      definitionId: 'platform.default',
      scope: { kind: 'platform', id: 'self' },
      enabled: true,
    })

    expect(historyQuery).toEqual({ limit: 1 })
    expect(snapshot.sessionId).toBe('active')
    expect(snapshot.messages).toEqual([])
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
      definitionId: 'platform.default',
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
      definitionId: 'platform.default',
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
        { id: 'skill:skill-1', kind: 'skill', ref: 'skill-1' },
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
})
