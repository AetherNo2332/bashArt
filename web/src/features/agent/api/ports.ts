import type {
  AgentApprovalSnapshot,
  AgentCapabilities,
  AgentContextUsage,
  AgentEvent,
  AgentMessage,
  AgentPanelDeclaration,
  AgentQueueEditResult,
  AgentQueueEntry,
  AgentQueueUpdate,
  AgentQueueView,
  AgentRunDetail,
  AgentRunRequest,
  AgentRunStatus,
  AgentRunSummary,
  AgentScope,
  AgentSessionEvent,
  AgentSessionDeleteResult,
  AgentSessionSummary,
  AgentTraceRow,
  AgentTraceStats,
  ModelOption,
  SkillSummary,
} from '../model/types'

/**
 * 本域端口声明（端口边）：所有 IO 只能经这些接口注入；feature 内不直接
 * fetch / 订阅 / 持久化。已由 app 适配层接通真实能力包的轴：
 *  - 会话列表 / 快照 / 历史 runs / 待审批回读；
 *  - 发送 + 幂等键、run 级 SSE 事件流、真实取消、run 详情；
 *  - 队列读取 / CAS 更新 / 编辑 / 撤回；
 *  - 公共模型目录（`GET /api/models`）与会话删除。
 *  - 打开会话时的消息正文（`GET /agent/sessions/{sid}/messages`）、上下文用量
 *    （`.../context`）与运行级轨迹（`.../trace`）。
 * 诚实保留缺口（能力包无对应后端端点，沿用 unavailable 回退，不造数据）：
 *  - 技能目录 `listSkills`；
 *  - 服务端能力声明（capabilities）暂无读端点，保持 unavailable 空态。
 *
 * 新方法全部为可选：`app/mock/agent-demo.ts`（写域外）与 unavailable 回退只需
 * 实现原有必需轴，真实适配器在 app/adapters/agent-capability-ports.ts 补齐。
 *
 * 端口只收自有类型：不泄漏 task / generation / eventbus 的具体线格式。
 */

/** 审批决定：逐项允许 / 跳过，整体暂不执行。 */
export type ApprovalDecision = 'allow' | 'skip' | 'defer'

/** 会话快照：打开会话时一次性返回的消息、审批、上下文、轨迹与最近运行摘要。 */
export interface AgentSessionSnapshot {
  sessionId: string
  messages: AgentMessage[]
  approval: AgentApprovalSnapshot | null
  context: AgentContextUsage
  capabilities: AgentCapabilities
  trace: { stats: AgentTraceStats; rows: AgentTraceRow[] }
  /** 最近一次 run 的真实状态；用于面板挂载 / 重开时决定是否续订 SSE。 */
  run?: AgentRunSummary
  /** 该会话最近一次用户消息提交的模型 id（服务端有记录时返回）。 */
  modelId?: string
  /** 该会话最近一次用户消息提交的思考强度（服务端有记录时返回）。 */
  reasoningLevel?: string
  /** 该会话最近一次 run 冻结的技能 id 集合（服务端有记录时返回）。 */
  skillIds?: string[]
}

/** 运行回执：消息增量与冲突提示（回执 changes 仅作 ACK，事件流才是权威）。 */
export interface AgentReceipt {
  /** 首发后服务端分配的会话 id；后续请求用它续聊同一会话。 */
  sessionId?: string
  messageId: string
  messages: AgentMessage[]
  conflicts: readonly string[]
  /** 服务端回执附带 / 立即读到的 run id（发送回执当前不返回时由调用方发现）。 */
  runId?: string
  /** 幂等重放回执（同一 key 的提交已被服务端记录）。 */
  replayed?: boolean
}

/** run 级 SSE 订阅选项：域内以 runId + afterSeq 对齐 `GET /agent/runs/{rid}/events?after=`。 */
export interface AgentEventSubscriptionOptions {
  runId?: string
  /** 严格游标：仅接收 `seq > afterSeq` 的存储事件；null 表示从头重放。 */
  afterSeq?: number | null
}

export interface AgentTransport {
  /** 打开 / 恢复会话；能力探测随会话快照一并返回。 */
  openSession(declaration: AgentPanelDeclaration, signal?: AbortSignal): Promise<AgentSessionSnapshot>
  /** 按指定 sessionId 加载会话快照；404/403 须直接抛错，不伪造空会话。 */
  loadSession?(sessionId: string, signal?: AbortSignal): Promise<AgentSessionSnapshot>
  /** 一次性读取会话上下文用量（run 终态后按需刷新，不走轮询）。 */
  getContext?(sessionId: string, signal?: AbortSignal): Promise<AgentContextUsage>
  /** 一次性读取会话轨迹统计与行（用于切到轨迹视图或 run 终态后按需刷新）。 */
  getTrace?(sessionId: string, signal?: AbortSignal): Promise<{ stats: AgentTraceStats; rows: AgentTraceRow[] }>
  /** 提交一条运行请求。 */
  sendMessage(sessionId: string, request: AgentRunRequest, signal?: AbortSignal): Promise<AgentReceipt>
  /**
   * 订阅事件流。真实适配器走 run 级 SSE；`sessionId` + `cursor` 保持旧调用形状，
   * 真实适配器优先使用 `options.runId` / `options.afterSeq`。取消 / 卸载通过 signal abort。
   */
  subscribeEvents(
    sessionId: string,
    cursor: string | null,
    signal: AbortSignal,
    options?: AgentEventSubscriptionOptions,
  ): AsyncIterable<AgentEvent>
  /** 提交审批决定。 */
  decideApproval(
    sessionId: string,
    approvalId: string,
    decision: ApprovalDecision,
    reason: string,
  ): Promise<void>
  /** 模型目录（真实适配器接公共 `GET /api/models`）。 */
  listModels(scope: AgentScope, signal?: AbortSignal): Promise<ModelOption[]>
  /** 技能目录（后端无对应端点，诚实空态）。 */
  listSkills(scope: AgentScope, signal?: AbortSignal): Promise<SkillSummary[]>
  /** 历史会话列表。 */
  listSessions(scope: AgentScope, signal?: AbortSignal): Promise<AgentSessionSummary[]>

  // ---- 可选：真实能力已接通的操作（unavailable / DEV mock 可缺席） ----
  /** 列出会话的 runs（最新在前），用于发送后 / terminal 后发现当前 run。 */
  listRuns?(sessionId: string, signal?: AbortSignal): Promise<AgentRunSummary[]>
  /** 读取 run 详情与待审批快照，用于事件断线对账 / 审批刷新。 */
  getRun?(runId: string, signal?: AbortSignal): Promise<AgentRunDetail>
  /** 真实取消运行（`POST /agent/runs/{rid}/cancel`）。 */
  cancelRun?(runId: string, reason?: string, signal?: AbortSignal): Promise<{ runId: string; status: AgentRunStatus }>
  /** 读取真实待发队列。 */
  getQueue?(sessionId: string, signal?: AbortSignal): Promise<AgentQueueView>
  /**
   * 订阅会话级 SSE（`GET /agent/sessions/{sid}/events`）：`snapshot` + `state`，
   * 作为 queue 与 active_run 的主源；重连 / 退避 / Last-Event-ID 由能力层 adapter 负责，
   * 调用方只在切会话 / 卸载 / 重置时 abort。缺省（mock / demo / unavailable）保持诚实降级。
   */
  subscribeSessionEvents?(sessionId: string, signal: AbortSignal): AsyncIterable<AgentSessionEvent>
  /** 暂停 / 恢复 / 插队（revision CAS）。 */
  updateQueue?(sessionId: string, update: AgentQueueUpdate, signal?: AbortSignal): Promise<AgentQueueView>
  /** 编辑排队消息文本（revision CAS）。 */
  editQueuedMessage?(
    sessionId: string,
    messageId: string,
    text: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AgentQueueEditResult>
  /** 撤回一条排队消息（revision CAS）。 */
  removeQueuedMessage?(
    sessionId: string,
    messageId: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AgentQueueView>
  /** 重命名会话。 */
  renameSession?(sessionId: string, title: string, signal?: AbortSignal): Promise<AgentSessionSummary>
  /** 归档会话。 */
  archiveSession?(sessionId: string, signal?: AbortSignal): Promise<AgentSessionSummary>
  /** 删除会话（软删 + 清理）。 */
  deleteSession?(sessionId: string, signal?: AbortSignal): Promise<AgentSessionDeleteResult>
}

/** 注入端口集合：transport + 账号 scope（本地态按账号隔离）。 */
export interface AgentPorts {
  transport: AgentTransport
  accountScope: string
  /** Home 生成结果读取与素材 URL 签发；其实现复用 task / assets 能力端口。 */
  mediaTasks?: AgentMediaTaskPort
}

/** Home task/media capability projected from the existing tasks and assets ports. */
export interface AgentMediaTaskPort {
  get(taskId: string, signal?: AbortSignal): Promise<{
    status: 'queued' | 'running' | 'succeeded' | 'failed' | 'cancelled'
    media: readonly { resourceId: string; kind: 'image' | 'video'; label: string }[]
  }>
  cancel(taskId: string, signal?: AbortSignal): Promise<void>
  resolve(resourceId: string, signal?: AbortSignal): Promise<string>
}

/** 队列条目是前端本地态；这里仅保留类型引用，避免散落重复定义。 */
export type { AgentQueueEntry }
export type { AgentEvent }
