import type { AuditEntry, AuditListResponse, AuditQuery } from './contracts'

export interface AuditPort {
  list(query?: AuditQuery, signal?: AbortSignal): Promise<AuditListResponse>
  record(entry: AuditEntry, signal?: AbortSignal): Promise<{ status: string }>
}
