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
  reasoning_level?: string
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
  /** Protocol-neutral reasoning declaration projected from the active revision capability spec. */
  reasoning?: {
    supported: boolean
    levels?: string[]
    default?: string
  }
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
  /** The user message this run was dispatched for (`agent_runs.message_id`). */
  message_id: string
  scope: AgentScopeRefDTO
  /**
   * Wire run status. Session SSE 的 `active_run` 还会投影等待审批的
   * `pending_approval`（域内归一为 `waiting_approval`）。
   */
  status: 'queued' | 'running' | 'pending_approval' | 'succeeded' | 'failed' | 'canceled'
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

/** One tool call inside a stored assistant message (`GET /agent/sessions/{id}/messages`). */
export interface AgentSessionMessageToolCallDTO {
  id: string
  call_id?: string
  name: string
  call_text?: string
  result_status?: string
  result_text?: string
}

/** `GET /agent/sessions/{id}/messages` 的会话消息行。 */
export interface AgentSessionMessageDTO {
  id: string
  session_id: string
  kind: 'user' | 'assistant'
  author: 'user' | 'agent'
  text: string
  created_at: string
  status?: string
  model_id?: string
  reasoning_level?: string
  run_id?: string
  run_status?: string
  started_at?: string
  completed_at?: string
  error?: AgentRunErrorDTO
  tool_calls?: AgentSessionMessageToolCallDTO[]
  compaction?: AgentSessionMessageCompactionDTO
}

export interface AgentSessionMessageCompactionDTO {
  status: 'running' | 'done' | 'failed' | 'cancelled'
}

/** `GET /agent/sessions/{id}/messages` 的 keyset 页（按创建顺序升序）。 */
export interface AgentSessionMessagePageDTO {
  messages: AgentSessionMessageDTO[]
  next_cursor?: string
}

/** `GET /agent/sessions/{id}/messages` 的 query。 */
export interface AgentSessionMessagesQuery {
  cursor?: string
  limit?: number
}

export interface AgentSessionContextModelDTO {
  id: string
  context_window: number
  max_output_tokens: number
}

export interface AgentSessionUsageDTO {
  input_tokens: number
  output_tokens: number
  cached_tokens?: number
  cache_write_tokens?: number
}

export interface AgentSessionUsageBucketDTO {
  steps: number
  input_tokens: number
  output_tokens: number
  cached_tokens?: number
  cache_write_tokens?: number
  /** Input of steps that reported `cached_tokens`; 0 means no valid cache denominator. */
  cache_countable_input_tokens: number
}

export interface AgentSessionUsageBreakdownDTO {
  chat: AgentSessionUsageBucketDTO
  compaction: AgentSessionUsageBucketDTO
}

export interface AgentSessionCheckpointDTO {
  tokens_before: number
  tokens_after: number
  created_at: string
}

/**
 * `GET /agent/sessions/{id}/context` 的上下文读数。
 * 只有真实读数存在时 `measured=true`；否则为空/未测量形状。
 */
export interface AgentSessionContextDTO {
  session_id: string
  measured: boolean
  used: number
  budget: number
  remaining: number
  cache_hit_ratio: number | null
  source?: 'provider' | 'estimate'
  run_id?: string
  model?: AgentSessionContextModelDTO
  usage?: AgentSessionUsageDTO
  checkpoint?: AgentSessionCheckpointDTO
}

/** `GET /agent/sessions/{id}/trace` 的运行级实测行（非单步请求明细）。 */
export interface AgentSessionTraceRowDTO {
  id: string
  run_id: string
  model_id: string
  used: number
  input_tokens: number
  output_tokens: number
  cached_tokens?: number
  cache_write_tokens?: number
  cache_hit_ratio: number | null
  usage_breakdown?: AgentSessionUsageBreakdownDTO
  at: string
  phase: 'after'
}

export interface AgentSessionTraceStatsDTO {
  requests: number
  total_used: number
  cache_hit_ratio: number | null
  recent_input_tokens?: number
  recent_cache_hit_ratio?: number | null
  usage_breakdown?: AgentSessionUsageBreakdownDTO
}

export interface AgentSessionTraceDTO {
  session_id: string
  scope: 'run_total'
  rows: AgentSessionTraceRowDTO[]
  stats: AgentSessionTraceStatsDTO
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
  active_run_message_id?: string
  items: AgentQueuedMessageDTO[]
}

/**
 * `GET /agent/sessions/{id}/events` 的 Session SSE 帧（建连首帧 `snapshot`，
 * 之后只在状态指纹变化时推 `state`）。
 *
 * - `id:` 行等于 `queue.revision`；同 revision 也可能因 `active_run.status`
 *   变化（如 running → pending_approval → running）再推一帧；
 * - `active_run` 是当前活跃 Run 的投影（可能处于 `pending_approval`），
 *   无活跃 Run 时为 `null`。`null` 不代表本轮终态，消息终态仍由 Run SSE 的
 *   `terminal` 收尾；
 * - 心跳是 SSE 注释行 `: ping`，不是数据帧。
 */
export interface AgentSessionEventDTO {
  kind: 'snapshot' | 'state'
  session_id: string
  revision: number
  at: string
  queue: AgentQueueDTO
  active_run: AgentRunDTO | null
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
