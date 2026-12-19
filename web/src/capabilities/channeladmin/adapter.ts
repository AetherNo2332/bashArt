/**
 * channeladmin 调用日志能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/api-logs/*` 端点，做 wire 响应 ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不聚合统计、不造记录；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留；
 * - 只拉元数据与脱敏摘要，不请求 / 不持久化请求响应报文。
 */

import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  CallLogError,
  CallLogErrorCode,
  CallLogPage,
  CallLogQuery,
  CallLogRecord,
  CallLogStats,
} from './contracts'
import type { CallLogAdminReadPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface ChannelAdminAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合调用日志读轴；app 可按需取其中任一轴注入。 */
export interface ChannelAdminAdapter extends CallLogAdminReadPort {}

function joinUrl(baseUrl: string, path: string): string {
  const base = baseUrl.replace(/\/$/, '')
  return `${base}${path}`
}

/** 把可选查询对象编码为 URLSearchParams；空值 / 未定义 / 空串省略不下发。 */
function buildParams(query: CallLogQuery): URLSearchParams {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  return params
}

function suffix(query: CallLogQuery): string {
  const params = buildParams(query)
  return params.size > 0 ? `?${params.toString()}` : ''
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): CallLogError {
  let kind: CallLogErrorCode
  switch (code) {
    case 'channeladmin.invalid':
    case 'channeladmin.query':
      kind = 'invalid'
      break
    case 'channeladmin.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'channeladmin.forbidden':
      kind = 'forbidden'
      break
    case 'channeladmin.not_found':
      kind = 'not_found'
      break
    case 'channeladmin.route':
      kind = 'route'
      break
    case 'channeladmin.method':
      kind = 'method'
      break
    case 'channeladmin.unavailable':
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
function isCallLogError(err: unknown): err is CallLogError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as CallLogError).kind === 'string' &&
    typeof (err as CallLogError).status === 'number' &&
    typeof (err as CallLogError).code === 'string'
  )
}

/** 把底层错误归一为分类化 CallLogError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): CallLogError {
  if (isCallLogError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

export function createChannelAdminAdapter(deps: ChannelAdminAdapterDeps): ChannelAdminAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function listLogs(query: CallLogQuery = {}, signal?: AbortSignal): Promise<CallLogPage> {
    return requestJson<CallLogPage>(
      joinUrl(baseUrl, `/admin/api-logs${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function logDetail(id: string, signal?: AbortSignal): Promise<CallLogRecord> {
    return requestJson<CallLogRecord>(
      joinUrl(baseUrl, `/admin/api-logs/${encodeURIComponent(id)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function logStats(query: CallLogQuery = {}, signal?: AbortSignal): Promise<CallLogStats> {
    return requestJson<CallLogStats>(
      joinUrl(baseUrl, `/admin/api-logs/stats${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function exportLogsCsv(query: CallLogQuery = {}, signal?: AbortSignal): Promise<Blob> {
    const response = await fetchImpl(
      joinUrl(baseUrl, `/admin/api-logs/export.csv${suffix(query)}`),
      { method: 'GET', credentials: 'include', signal },
    )
    if (!response.ok) {
      const text = await response.text()
      let code = ''
      let message = `HTTP ${response.status}`
      try {
        const body = JSON.parse(text) as { code?: unknown; message?: unknown }
        code = typeof body.code === 'string' ? body.code : ''
        message = typeof body.message === 'string' ? body.message : message
      } catch {
        // 非 JSON 错误体保留裸文本，分类落到 HTTP status。
      }
      throw classify(code, response.status, message)
    }
    const bytes = await response.arrayBuffer()
    return new Blob([bytes], { type: 'text/csv; charset=utf-8' })
  }

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  return {
    listLogs: (query, signal) => run(() => listLogs(query, signal)),
    logDetail: (id, signal) => run(() => logDetail(id, signal)),
    logStats: (query, signal) => run(() => logStats(query, signal)),
    exportLogsCsv: (query, signal) => run(() => exportLogsCsv(query, signal)),
  }
}
