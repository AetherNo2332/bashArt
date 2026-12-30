/**
 * audit 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/audit` 端点，做 wire 响应 ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不校验筛选形状、不造默认值；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AuditEntry,
  AuditEntryWire,
  AuditError,
  AuditErrorCode,
  AuditListResult,
  AuditListWire,
  AuditLogQuery,
} from './contracts'
import type { AuditLogPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface AuditAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器即台账读轴端口；app 可直接注入。 */
export type AuditAdapter = AuditLogPort

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): AuditError {
  let kind: AuditErrorCode
  switch (code) {
    case 'audit.invalid_request':
    case 'audit.body':
    case 'audit.from':
    case 'audit.to':
    case 'audit.limit':
    case 'audit.offset':
      kind = 'invalid'
      break
    case 'audit.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'audit.forbidden':
      kind = 'forbidden'
      break
    case 'audit.route':
      kind = 'route'
      break
    case 'audit.method':
      kind = 'method'
      break
    case 'audit.unavailable':
      kind = 'unavailable'
      break
    default:
      switch (status) {
        case 400:
          kind = 'invalid'
          break
        case 401:
          kind = 'unauthenticated'
          break
        case 403:
          kind = 'forbidden'
          break
        case 404:
          kind = 'route'
          break
        case 405:
          kind = 'method'
          break
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return { kind, status, code, message }
}

/** 已分类错误的类型守卫：适配器内 classify 抛出的错误原样保留。 */
function isAuditError(err: unknown): err is AuditError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as AuditError).kind === 'string' &&
    typeof (err as AuditError).status === 'number' &&
    typeof (err as AuditError).code === 'string'
  )
}

/** 把底层错误归一为分类化 AuditError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): AuditError {
  if (isAuditError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 筛选条件 → query 字符串；空字段不下发。 */
function toQuery(query?: AuditLogQuery): string {
  if (!query) return ''
  const params = new URLSearchParams()
  if (query.actorUserId) params.set('actor_user_id', query.actorUserId)
  if (query.action) params.set('action', query.action)
  if (query.targetType) params.set('target_type', query.targetType)
  if (query.targetId) params.set('target_id', query.targetId)
  if (query.reason) params.set('reason', query.reason)
  if (query.result) params.set('result', query.result)
  if (query.ip) params.set('ip', query.ip)
  if (query.userAgent) params.set('user_agent', query.userAgent)
  if (query.sessionRef) params.set('session_ref', query.sessionRef)
  if (query.method) params.set('method', query.method)
  if (query.keyword) params.set('keyword', query.keyword)
  if (query.from) params.set('from', query.from)
  if (query.to) params.set('to', query.to)
  if (typeof query.limit === 'number') params.set('limit', String(query.limit))
  if (typeof query.offset === 'number') params.set('offset', String(query.offset))
  const raw = params.toString()
  return raw === '' ? '' : `?${raw}`
}

function fromWire(entry: AuditEntryWire): AuditEntry {
  const metadata = entry.metadata ?? {}
  return {
    id: entry.id,
    actorUserId: entry.actor_user_id,
    action: entry.action,
    targetType: entry.target_type,
    targetId: entry.target_id,
    summary: entry.summary,
    reason: entry.reason ?? '',
    requestId: entry.request_id ?? '',
    traceId: entry.trace_id ?? '',
    snapshotUsername: entry.snapshot_username ?? '',
    snapshotDisplayName: entry.snapshot_display_name ?? '',
    snapshotAccount: entry.snapshot_account ?? '',
    metadata,
    createdAt: entry.created_at,
    method: typeof metadata.method === 'string' ? metadata.method : '',
    result: typeof metadata.result === 'string' ? metadata.result : '',
    ip: typeof metadata.ip === 'string' ? metadata.ip : '',
    userAgent: typeof metadata.user_agent === 'string' ? metadata.user_agent : '',
    sessionRef: typeof metadata.session_ref === 'string' ? metadata.session_ref : '',
  }
}

export function createAuditAdapter(deps: AuditAdapterDeps): AuditAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async list(query, signal) {
      try {
        const wire = await requestJson<AuditListWire>(
          joinUrl(baseUrl, `/admin/audit${toQuery(query)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return {
          entries: (wire.entries ?? []).map(fromWire),
          total: wire.total ?? 0,
        }
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
