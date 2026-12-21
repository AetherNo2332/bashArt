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
}

/** 公开模型目录读轴：`GET /api/models`（无需管理员权限）。 */
export interface AgentPublicModelsPort {
  listModels(signal?: AbortSignal): Promise<AgentPublicModelDTO[]>
}
