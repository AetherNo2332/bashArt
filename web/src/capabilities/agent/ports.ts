import type {
  AgentApprovalViewDTO,
  AgentCancelResultDTO,
  AgentDeleteResultDTO,
  AgentEventDTO,
  AgentListSessionsQuery,
  AgentPublicModelDTO,
  AgentQueueDTO,
  AgentQueuedMessageDTO,
  AgentRunDTO,
  AgentRunPageDTO,
  AgentSendRequest,
  AgentSendResultDTO,
  AgentSessionContextDTO,
  AgentSessionDTO,
  AgentSessionEventDTO,
  AgentSessionHistoryQuery,
  AgentSessionMessagePageDTO,
  AgentSessionMessagesQuery,
  AgentSessionPageDTO,
  AgentSessionTraceDTO,
} from './contracts'

export interface AgentManagementPort {
  listSessions(query?: AgentListSessionsQuery, signal?: AbortSignal): Promise<AgentSessionPageDTO>
  getSession(sessionId: string, signal?: AbortSignal): Promise<AgentSessionDTO>
  sessionHistory(
    sessionId: string,
    query?: AgentSessionHistoryQuery,
    signal?: AbortSignal,
  ): Promise<AgentRunPageDTO>
  sessionMessages(
    sessionId: string,
    query?: AgentSessionMessagesQuery,
    signal?: AbortSignal,
  ): Promise<AgentSessionMessagePageDTO>
  getSessionContext(sessionId: string, signal?: AbortSignal): Promise<AgentSessionContextDTO>
  getSessionTrace(sessionId: string, signal?: AbortSignal): Promise<AgentSessionTraceDTO>
  renameSession(sessionId: string, title: string, signal?: AbortSignal): Promise<AgentSessionDTO>
  sendMessage(req: AgentSendRequest, signal?: AbortSignal): Promise<AgentSendResultDTO>
  getQueue(sessionId: string, signal?: AbortSignal): Promise<AgentQueueDTO>
  updateQueue(
    sessionId: string,
    req: { expected_revision: number; paused?: boolean; promote_message_id?: string },
    signal?: AbortSignal,
  ): Promise<AgentQueueDTO>
  editQueuedMessage(
    sessionId: string,
    messageId: string,
    req: { expected_revision: number; text: string },
    signal?: AbortSignal,
  ): Promise<AgentQueuedMessageDTO>
  deleteQueuedMessage(
    sessionId: string,
    messageId: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AgentQueueDTO>
  withdrawQueuedMessage(
    sessionId: string,
    messageId: string,
    expectedRevision: number,
    signal?: AbortSignal,
  ): Promise<AgentQueueDTO>
  archiveSession(sessionId: string, signal?: AbortSignal): Promise<AgentSessionDTO>
  deleteSession(sessionId: string, signal?: AbortSignal): Promise<AgentDeleteResultDTO>
  listRuns(sessionId: string, signal?: AbortSignal): Promise<AgentRunDTO[]>
  getRun(
    runId: string,
    signal?: AbortSignal,
  ): Promise<{ run: AgentRunDTO; approvals: AgentApprovalViewDTO[] }>
  cancelRun(runId: string, reason?: string, signal?: AbortSignal): Promise<AgentCancelResultDTO>
  decideApproval(
    approvalId: string,
    decision: 'approve' | 'deny',
    idempotencyKey?: string,
    signal?: AbortSignal,
  ): Promise<AgentApprovalViewDTO>
  streamRunEvents(
    runId: string,
    afterSeq: number | null,
    signal: AbortSignal,
  ): AsyncIterable<AgentEventDTO>
  /**
   * Session 级 SSE（`GET /agent/sessions/{sid}/events`）：建连首帧 `snapshot`，
   * 之后是 `state`，消费方据 `queue` + `active_run` 维护队列与当前 Run。
   * `lastEventId` 是建连时附带的 `Last-Event-ID`（无则 null，不发送请求头）；
   * 重连由实现负责：带上最后收到的 id、忽略 `: ping` 注释、按 500ms 起指数退避
   * （上限 10s，收到 snapshot 归零），403/404 不重连；abort 立即停止并释放 reader。
   * 可选以保持既有 fake / unavailable 端口兼容；真实 adapter 必须实现。
   */
  subscribeSessionEvents?(
    sessionId: string,
    lastEventId: string | null,
    signal: AbortSignal,
  ): AsyncIterable<AgentSessionEventDTO>
}

/** 公开模型目录读轴：`GET /api/models`（无需管理员权限）。 */
export interface AgentPublicModelsPort {
  listModels(signal?: AbortSignal): Promise<AgentPublicModelDTO[]>
}
