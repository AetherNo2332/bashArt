/** agent 能力包对外合同（对齐 Go `/agent/*` 网关与 Node `agent/src/management/handler.ts`）。 */

export interface AgentScopeRefDTO {
  type: string
  id: string
}

export interface AgentRunErrorDTO {
  code: string
  message: string
  retryable: boolean
}

export interface AgentSendRequest {
  scope?: AgentScopeRefDTO
  session_id?: string
  idempotency_key?: string
  text?: string
  selections?: Array<{ id?: string; kind?: string; ref?: string }>
  model_id?: string
  skill_ids?: string[]
  budget_microcredits?: number
  queue_mode?: string
}

export interface AgentSendResultDTO {
  session_id: string
  message_id: string
  revision: number
  replayed: boolean
  run_id?: string
}

/**
 * `GET /api/models` 公共目录行（logicalmodel `api.LogicalModel` 的公开投影）。
 * 仅声明前端实际读取的字段；模型能力规格 / 默认选项不在公共列表中，
 * 不在此复制第二份能力判定表。
 */
export interface AgentPublicModelDTO {
  id: string
  code: string
  name: string
  icon?: string
  description?: string
  capability: string
  enabled: boolean
  sort_order: number
  revision_sequence?: number
  active_revision_id?: string
  archived_at?: string | null
}

export interface AgentApprovalViewDTO {
  id: string
  run_id: string
  tool_name: string
  call_id: string
  status: string
  summary?: string
  requested_at: string
  decided_at?: string
}

export interface AgentRunDTO {
  id: string
  session_id: string
  scope: AgentScopeRefDTO
  status: 'queued' | 'running' | 'succeeded' | 'failed' | 'canceled'
  model?: string
  skill_ids?: string[]
  budget_microcredits?: number
  latest_seq: number
  event_count: number
  cleanup_pending: boolean
  approval?: AgentApprovalViewDTO
  error?: AgentRunErrorDTO
  created_at: string
  updated_at: string
  started_at?: string
  completed_at?: string
}

export interface AgentSessionDTO {
  id: string
  scope: AgentScopeRefDTO
  definition_id: string
  definition_version: number
  title: string
  status: string
  active_run_id?: string
  latest_run_id?: string
  queue_depth: number
  created_at: string
  updated_at: string
  archived_at?: string
  deleted_at?: string
}

/** `GET /agent/sessions` 的 keyset 页；`next_cursor` 不透明，只在原样回传时使用。 */
export interface AgentSessionPageDTO {
  sessions: AgentSessionDTO[]
  next_cursor?: string
}

/** `GET /agent/sessions/{id}/history` 的 keyset 页。 */
export interface AgentRunPageDTO {
  runs: AgentRunDTO[]
  next_cursor?: string
}

/** `GET /agent/sessions` 的 query；空字段省略，由服务端决定默认值/上限。 */
export interface AgentListSessionsQuery {
  scope_type?: string
  scope_id?: string
  cursor?: string
  limit?: number
}

/** `GET /agent/sessions/{id}/history` 的 query。 */
export interface AgentSessionHistoryQuery {
  cursor?: string
  limit?: number
}

/** `PATCH /agent/sessions/{id}` 的请求体。 */
export interface AgentRenameSessionRequest {
  title: string
}

export interface AgentQueuedMessageDTO {
  id: string
  session_id: string
  text: string
  status: string
  mode?: string
  revision: number
  created_at: string
}

export interface AgentQueueDTO {
  session_id: string
  paused: boolean
  revision: number
  active_run_id?: string
  items: AgentQueuedMessageDTO[]
}

export interface AgentDeleteResultDTO {
  session_id: string
  deleted: boolean
  cleanup_pending: boolean
}

export interface AgentCancelResultDTO {
  run_id: string
  status: string
}

export interface AgentEventDTO {
  seq: number
  run_id: string
  kind: string
  at: string
  run?: AgentRunDTO
  text?: string
  call_id?: string
  name?: string
  status?: string
  approval?: AgentApprovalViewDTO
}

export interface AgentError {
  kind:
    | 'unauthenticated'
    | 'invalid'
    | 'forbidden'
    | 'not_found'
    | 'conflict'
    | 'unavailable'
    | 'aborted'
    | 'network'
    | 'unknown'
  status: number
  code: string
  message: string
}
