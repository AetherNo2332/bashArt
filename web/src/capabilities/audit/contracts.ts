/**
 * audit 能力包对外合同（对齐 `backend/capability/audit/surface/http`）。
 * 挂在根路径 `/admin/audit`。
 */

export interface AuditEntry {
  id: string
  actor_user_id: string
  action: string
  target_type: string
  target_id: string
  summary: string
  reason: string
  request_id: string
  trace_id: string
  metadata?: Record<string, string>
  created_at: string
}

export interface AuditQuery {
  actor_user_id?: string
  action?: string
  target_type?: string
  target_id?: string
  limit?: number
  offset?: number
}

export interface AuditListResponse {
  entries: AuditEntry[]
  total: number
}

export type AuditErrorCode =
  | 'forbidden'
  | 'method'
  | 'invalid'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface AuditError {
  kind: AuditErrorCode
  status: number
  code: string
  message: string
}
