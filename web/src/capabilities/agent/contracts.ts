/**
 * agent 能力包对外合同（对齐 Go `/agent/*` 网关与 Node `agent/src/management/handler.ts`）。
 *
 * 后端缺口（不在本包自造端点）：
 * - Node Worker 未挂载 `Sessions.List` / `Sessions.Get` / `Sessions.History` / `Sessions.Rename`。
 */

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
