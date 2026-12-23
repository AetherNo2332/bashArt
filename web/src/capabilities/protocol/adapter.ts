/**
 * protocol 能力包真实 HTTP 适配器（协议目录读轴）。
 *
 * 职责边界：
 * - 调后端 `GET /admin/protocols` 出口，解码 wire DTO；
 * - 不重写后端目录 / 注册规则，不声明能力规格，不判权限；
 * - 会话 Cookie 由 HttpOnly 头维持，请求 `credentials: 'include'`；
 * - 失败保留 HTTP 状态与机器可读 code，分类为 `ProtocolError`，不解析文案；
 * - 真实 fetch 只落在本文件；注入的 fetch 实现可伪造用于窄测。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  ProtocolErrorCode,
  ProtocolError,
  ProtocolListQuery,
  ProtocolMetadataDTO,
} from './contracts'
import type { ProtocolCatalogPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface ProtocolAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器实现协议目录读轴；app 注入本实例供 feature 以端口类型消费。 */
export interface ProtocolAdapter extends ProtocolCatalogPort {}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): ProtocolError {
  let kind: ProtocolErrorCode
  switch (code) {
    case 'protocol.invalid':
    case 'protocol.invalid_input':
    case 'protocol.json':
    case 'protocol.body':
      kind = 'invalid'
      break
    case 'protocol.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'protocol.forbidden':
      kind = 'forbidden'
      break
    case 'protocol.not_found':
      kind = 'route'
      break
    case 'protocol.method':
      kind = 'method'
      break
    case 'protocol.conflict':
      kind = 'conflict'
      break
    case 'protocol.unavailable':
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
        case 409:
          kind = 'conflict'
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

function isProtocolError(err: unknown): err is ProtocolError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as ProtocolError).kind === 'string' &&
    typeof (err as ProtocolError).status === 'number' &&
    typeof (err as ProtocolError).code === 'string'
  )
}

/** 把底层错误归一为分类化 ProtocolError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): ProtocolError {
  if (isProtocolError(err)) return err
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 把可选查询编码为查询串；空值 / 未定义 / 空串省略，参数名对齐后端。 */
function suffix(query?: ProtocolListQuery): string {
  if (!query) return ''
  const params = new URLSearchParams()
  if (query.surface) params.set('surface', query.surface)
  if (query.capability) params.set('capability', query.capability)
  const encoded = params.toString()
  return encoded ? `?${encoded}` : ''
}

export function createProtocolAdapter(deps: ProtocolAdapterDeps): ProtocolAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async listProtocols(query) {
      try {
        const rows = await requestJson<ProtocolMetadataDTO[] | null>(
          joinUrl(baseUrl, `/admin/protocols${suffix(query)}`),
          { method: 'GET', credentials: 'include' },
          fetchImpl,
        )
        return rows ?? []
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
