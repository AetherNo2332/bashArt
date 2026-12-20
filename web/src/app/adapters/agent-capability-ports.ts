import type {
  AgentApprovalViewDTO,
  AgentManagementPort,
  AgentScopeRefDTO,
  AgentSessionDTO,
} from '@/capabilities/agent'
import {
  createUnavailableAgentPorts,
  type AgentMessage,
  type AgentPorts,
  type AgentReceipt,
  type AgentRunRequest,
  type AgentScope,
  type AgentSessionSnapshot,
  type AgentSessionSummary,
  type AgentTransport,
  type AgentApprovalSnapshot,
  type ApprovalDecision,
} from '@/features/agent'

/**
 * agent 能力包 → agent 域端口。
 *
 * 只做 DTO 翻译与调用编排：真实走通的轴接 capability 端口，没有对应后端
 * 端点的轴（模型目录、技能目录、事件订阅）原样沿用 fallback 的 unavailable
 * 实现，不伪造数据。会话消息没有列表读端点，因此 openSession 只恢复服务端
 * 会话 id 与待审批快照；不会凭 run/事件猜测用户正文。
 */

export interface AgentCapabilityPortsOptions {
  /** 当前登录账号 scope；变化时 Host 会关闭面板并清会话态。 */
  accountScope: string
  fallback?: AgentPorts
  /** 提交幂等键生成器；测试可注入稳定实现。 */
  newId?: () => string
  now?: () => number
}

const EMPTY_CONTEXT = {
  measured: false,
  used: 0,
  budget: 0,
  remaining: 0,
  cacheHitRatio: null,
  breakdown: [],
} as const

function emptySnapshot(sessionId: string, approval: AgentApprovalSnapshot | null = null): AgentSessionSnapshot {
  return {
    sessionId,
    messages: [],
    approval,
    context: EMPTY_CONTEXT,
    // 浏览器当前没有 profile/capabilities 读端点：不冒充已声明的服务端能力。
    capabilities: { available: false, permissionModes: [], skills: [], writeTools: [] },
    trace: { stats: { requests: 0, totalUsed: 0, cacheHitRatio: null }, rows: [] },
  }
}

function toTimestamp(value: string | undefined): number {
  if (!value) return 0
  const parsed = Date.parse(value)
  return Number.isFinite(parsed) ? parsed : 0
}

function wireScope(scope: AgentScope): AgentScopeRefDTO {
  return { type: scope.kind, id: scope.id }
}

function toSessionSummary(session: AgentSessionDTO): AgentSessionSummary {
  return {
    sessionId: session.id,
    title: session.title,
    // 后端当前没有置顶字段；不在前端编造持久化置顶状态。
    pinned: false,
    updatedAt: toTimestamp(session.updated_at),
    // 预览需要消息读端点，当前合同没有该端点。
    preview: '',
    ...(session.created_at ? { createdAt: toTimestamp(session.created_at) } : {}),
  }
}

function toApprovalSnapshot(approval: AgentApprovalViewDTO): AgentApprovalSnapshot {
  return {
    approvalId: approval.id,
    title: approval.tool_name,
    objects: [
      {
        opId: approval.call_id,
        label: approval.summary || approval.tool_name,
        decision: 'pending',
      },
    ],
    reason: approval.summary ?? '',
    decided: false,
  }
}

function selectionId(ref: AgentRunRequest['refs'][number]): string {
  return `${ref.kind}:${ref.refId}`
}

function userMessage(receipt: { message_id: string; session_id: string }, request: AgentRunRequest, now: () => number): AgentMessage {
  return {
    id: receipt.message_id,
    kind: 'user',
    author: 'user',
    text: request.prompt,
    reasoning: [],
    toolCalls: [],
    attachments: [],
    createdAt: now(),
  }
}

export function createAgentCapabilityPorts(
  management: AgentManagementPort,
  options: AgentCapabilityPortsOptions,
): AgentPorts {
  const fallback = options.fallback ?? createUnavailableAgentPorts()
  const fallbackTransport = fallback.transport
  const now = options.now ?? (() => Date.now())
  const newId =
    options.newId ??
    (() => {
      const cryptoApi = globalThis.crypto
      return typeof cryptoApi?.randomUUID === 'function'
        ? cryptoApi.randomUUID()
        : `agent-${now()}-${Math.random().toString(36).slice(2)}`
    })

  const openSession: AgentTransport['openSession'] = async (declaration, signal) => {
    const page = await management.listSessions(
      {
        scope_type: declaration.scope.kind,
        scope_id: declaration.scope.id,
        limit: 10,
      },
      signal,
    )
    const session = page.sessions.find((item) => item.status !== 'archived') ?? page.sessions[0]
    if (!session) return emptySnapshot('')

    let approval: AgentApprovalSnapshot | null = null
    try {
      const history = await management.sessionHistory(session.id, { limit: 1 }, signal)
      const latest = history.runs[0]
      if (latest) {
        const detail = await management.getRun(latest.id, signal)
        const pending = detail.approvals.find((item) => item.status === 'pending')
        if (pending) approval = toApprovalSnapshot(pending)
      }
    } catch (error) {
      if (signal?.aborted) throw error
      // 审批 / 历史读轴不可用时保持空快照，不伪造“待审批”或会话内容。
    }
    return emptySnapshot(session.id, approval)
  }

  const sendMessage: AgentTransport['sendMessage'] = async (
    sessionId: string,
    request: AgentRunRequest,
    signal?: AbortSignal,
  ): Promise<AgentReceipt> => {
    const result = await management.sendMessage(
      {
        ...(sessionId !== '' ? { session_id: sessionId } : {}),
        scope: wireScope(request.scope),
        idempotency_key: newId(),
        text: request.prompt,
        selections: request.refs.map((ref) => ({
          id: selectionId(ref),
          kind: ref.kind,
          ref: ref.refId,
        })),
        skill_ids: request.refs.filter((ref) => ref.kind === 'skill').map((ref) => ref.refId),
        queue_mode: request.mode,
      },
      signal,
    )
    return {
      sessionId: result.session_id,
      messageId: result.message_id,
      messages: [userMessage(result, request, now)],
      conflicts: [],
    }
  }

  const decideApproval: AgentTransport['decideApproval'] = async (
    _sessionId: string,
    approvalId: string,
    decision: ApprovalDecision,
    _reason: string,
  ): Promise<void> => {
    if (decision === 'defer') return
    const wire = decision === 'allow' ? 'approve' : 'deny'
    await management.decideApproval(approvalId, wire, `agent-ui:${approvalId}:${wire}`)
  }

  const listSessions: AgentTransport['listSessions'] = async (scope, signal) => {
    const page = await management.listSessions(
      { scope_type: scope.kind, scope_id: scope.id, limit: 100 },
      signal,
    )
    return page.sessions.map(toSessionSummary)
  }

  const transport: AgentTransport = {
    // 不能对象展开 fallbackTransport：它带 unavailable 标记 symbol，展开会把
    // 真实端口误标成不可用。未接通的轴逐个转发 fallback 的空实现。
    openSession,
    sendMessage,
    subscribeEvents: (sessionId, cursor, signal) =>
      fallbackTransport.subscribeEvents(sessionId, cursor, signal),
    decideApproval,
    listModels: (scope, signal) => fallbackTransport.listModels(scope, signal),
    listSkills: (scope, signal) => fallbackTransport.listSkills(scope, signal),
    listSessions,
  }

  return { transport, accountScope: options.accountScope }
}
