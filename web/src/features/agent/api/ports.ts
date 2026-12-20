import type {
  AgentApprovalSnapshot,
  AgentCapabilities,
  AgentContextUsage,
  AgentMessage,
  AgentPanelDeclaration,
  AgentQueueEntry,
  AgentRunRequest,
  AgentScope,
  AgentSessionSummary,
  AgentTraceRow,
  AgentTraceStats,
  ModelOption,
  SkillSummary,
} from '../model/types'

/**
 * 本域端口声明（端口边）：所有 IO 只能经这些接口注入；feature 内不直接
 * fetch / 订阅 / 持久化。会话管理面已由 app 适配层接入；模型 / 技能目录与
 * 事件订阅等尚无对应后端端点的子轴仍由 unavailable 实现诚实回退。
 *
 * 端口只收自有类型：不泄漏 task / generation / eventbus 的具体线格式。
 */

/** 审批决定：逐项允许 / 跳过，整体暂不执行。 */
export type ApprovalDecision = 'allow' | 'skip' | 'defer'

/** 会话快照：打开会话时一次性返回的消息、审批、上下文与轨迹。 */
export interface AgentSessionSnapshot {
  sessionId: string
  messages: AgentMessage[]
  approval: AgentApprovalSnapshot | null
  context: AgentContextUsage
  capabilities: AgentCapabilities
  trace: { stats: AgentTraceStats; rows: AgentTraceRow[] }
}

/** 运行回执：消息增量与冲突提示（回执 changes 仅作 ACK，事件流才是权威）。 */
export interface AgentReceipt {
  /** 首发后服务端分配的会话 id；后续请求用它续聊同一会话。 */
  sessionId?: string
  messageId: string
  messages: AgentMessage[]
  conflicts: readonly string[]
}

/** 事件流条目（订阅续读，游标不透明）。 */
export interface AgentEvent {
  seq: number
  kind: 'message' | 'approval' | 'context' | 'status'
  payload: unknown
}

export interface AgentTransport {
  /** 打开 / 恢复会话；能力探测随会话快照一并返回。 */
  openSession(declaration: AgentPanelDeclaration, signal?: AbortSignal): Promise<AgentSessionSnapshot>
  /** 提交一条运行请求（真实提交链路缺口 B-04/B-06）。 */
  sendMessage(sessionId: string, request: AgentRunRequest, signal?: AbortSignal): Promise<AgentReceipt>
  /** 订阅事件流（事件流缺口 B-02）。 */
  subscribeEvents(
    sessionId: string,
    cursor: string | null,
    signal: AbortSignal,
  ): AsyncIterable<AgentEvent>
  /** 提交审批决定（审批合同缺口 B-06）。 */
  decideApproval(
    sessionId: string,
    approvalId: string,
    decision: ApprovalDecision,
    reason: string,
  ): Promise<void>
  /** 模型目录（缺口 B-03）。 */
  listModels(scope: AgentScope, signal?: AbortSignal): Promise<ModelOption[]>
  /** 技能目录（缺口 B-05）。 */
  listSkills(scope: AgentScope, signal?: AbortSignal): Promise<SkillSummary[]>
  /** 历史会话列表（缺口 B-06）。 */
  listSessions(scope: AgentScope, signal?: AbortSignal): Promise<AgentSessionSummary[]>
}

/** 注入端口集合：transport + 账号 scope（本地态按账号隔离）。 */
export interface AgentPorts {
  transport: AgentTransport
  accountScope: string
}

/** 队列条目是前端本地态；这里仅保留类型引用，避免散落重复定义。 */
export type { AgentQueueEntry }
