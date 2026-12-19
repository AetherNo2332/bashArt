/**
 * mail 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/settings/email`、`/admin/settings/email/test`、`/admin/email-logs`
 *   端点，做 wire DTO ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不校验取值形状、不造默认值；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  EmailLog,
  EmailLogPage,
  EmailLogQuery,
  MailConfig,
  MailConfigDraft,
  MailError,
  MailErrorCode,
} from './contracts'
import type { MailAdminPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface MailAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器即管理面轴端口；app 可直接注入。 */
export type MailAdapter = MailAdminPort

/** GET 配置响应 wire（snake_case 键，与后端 `configWire` 写出的一致）。 */
interface MailConfigWire {
  enabled: boolean
  host: string
  port: number
  username: string
  encryption: string
  from_email: string
  from_name: string
  has_password: boolean
  updated_by: string
  created_at: string
  updated_at: string
}

/** 日志行 wire。 */
interface EmailLogWire {
  id: string
  user_id: string
  to_address: string
  template: string
  purpose: string
  subject: string
  status: string
  error: string
  stage: string
  reason: string
  duration_ms: number
  smtp_host: string
  created_at: string
}

/** 日志页 wire。 */
interface EmailLogPageWire {
  logs: EmailLogWire[]
  total: number
  page: number
  page_size: number
  last_24h: Record<string, number>
}

function joinUrl(baseUrl: string, path: string): string {
  const base = baseUrl.replace(/\/$/, '')
  return `${base}${path}`
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): MailError {
  let kind: MailErrorCode
  switch (code) {
    case 'mail.invalid':
      kind = 'invalid'
      break
    case 'mail.forbidden':
      kind = 'forbidden'
      break
    case 'mail.unavailable':
    case 'mail.rate_limited':
      kind = 'unavailable'
      break
    case 'mail.method':
      kind = 'method'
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
          kind = 'not_found'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'conflict'
          break
        case 429:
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
function isMailError(err: unknown): err is MailError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as MailError).kind === 'string' &&
    typeof (err as MailError).status === 'number' &&
    typeof (err as MailError).code === 'string'
  )
}

/** 把底层错误归一为分类化 MailError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): MailError {
  if (isMailError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 404 / 缺失视为“未设置”，由 `getConfig` 归一为 null。 */
function isMissing(err: unknown): boolean {
  return err instanceof HttpError && (err.code === 'mail.not_found' || err.status === 404)
}

function draftToWire(draft: MailConfigDraft): Record<string, unknown> {
  return {
    enabled: draft.enabled,
    host: draft.host,
    port: draft.port,
    username: draft.username,
    password: draft.password,
    encryption: draft.encryption,
    from_email: draft.fromEmail,
    from_name: draft.fromName,
  }
}

function configFromWire(wire: MailConfigWire): MailConfig {
  return {
    enabled: wire.enabled,
    host: wire.host,
    port: wire.port,
    username: wire.username,
    encryption: wire.encryption,
    fromEmail: wire.from_email,
    fromName: wire.from_name,
    hasPassword: wire.has_password,
    updatedBy: wire.updated_by,
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

function logFromWire(wire: EmailLogWire): EmailLog {
  return {
    id: wire.id,
    userId: wire.user_id,
    toAddress: wire.to_address,
    template: wire.template,
    purpose: wire.purpose,
    subject: wire.subject,
    status: wire.status,
    error: wire.error,
    stage: wire.stage,
    reason: wire.reason,
    durationMs: wire.duration_ms,
    smtpHost: wire.smtp_host,
    createdAt: wire.created_at,
  }
}

function logsQuery(query: EmailLogQuery): string {
  const params = new URLSearchParams()
  if (query.keyword) params.set('keyword', query.keyword)
  if (query.purpose) params.set('purpose', query.purpose)
  if (query.status) params.set('status', query.status)
  if (query.from) params.set('from', query.from)
  if (query.to) params.set('to', query.to)
  if (query.page !== undefined) params.set('page', String(query.page))
  if (query.pageSize !== undefined) params.set('page_size', String(query.pageSize))
  const raw = params.toString()
  return raw === '' ? '' : `?${raw}`
}

export function createMailAdapter(deps: MailAdapterDeps): MailAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async getConfig(signal) {
      try {
        const body = await requestJson<MailConfigWire>(
          joinUrl(baseUrl, '/admin/settings/email'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return configFromWire(body)
      } catch (err) {
        if (isMissing(err)) return null
        throw normalize(err)
      }
    },

    async saveConfig(draft, signal) {
      const body = await requestJson<MailConfigWire>(
        joinUrl(baseUrl, '/admin/settings/email'),
        {
          method: 'PATCH',
          headers: { 'Content-Type': 'application/json' },
          credentials: 'include',
          body: JSON.stringify(draftToWire(draft)),
          signal,
        },
        fetchImpl,
      )
      return configFromWire(body)
    },

    async sendTestEmail(recipient, signal) {
      await requestJson<{ sent: boolean }>(
        joinUrl(baseUrl, '/admin/settings/email/test'),
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          credentials: 'include',
          body: JSON.stringify({ recipient }),
          signal,
        },
        fetchImpl,
      )
      return { sent: true }
    },

    async listLogs(query, signal) {
      const body = await requestJson<EmailLogPageWire>(
        joinUrl(baseUrl, `/admin/email-logs${logsQuery(query)}`),
        { method: 'GET', credentials: 'include', signal },
        fetchImpl,
      )
      return {
        logs: body.logs.map(logFromWire),
        total: body.total,
        page: body.page,
        pageSize: body.page_size,
        last24h: body.last_24h,
      }
    },
  }
}
