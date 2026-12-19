/**
 * logicalmodel 能力包真实 HTTP 适配器（本轮仅分组读轴）。
 *
 * 职责边界：
 * - 调后端 `/admin/user-groups` 端点，做 wire 响应 ↔ 端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不算分组系数、不造默认分组；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  LogicalModelError,
  LogicalModelErrorCode,
  UserGroup,
  UserGroupWire,
} from './contracts'
import type { GroupDirectoryPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface LogicalModelAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器即分组读轴端口；app 可直接注入。 */
export type LogicalModelAdapter = GroupDirectoryPort

function joinUrl(baseUrl: string, path: string): string {
  const base = baseUrl.replace(/\/$/, '')
  return `${base}${path}`
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): LogicalModelError {
  let kind: LogicalModelErrorCode
  switch (code) {
    case 'logicalmodel.forbidden':
      kind = 'forbidden'
      break
    case 'logicalmodel.not_found':
      kind = 'route'
      break
    case 'logicalmodel.method':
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

function isLogicalModelError(err: unknown): err is LogicalModelError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as LogicalModelError).kind === 'string' &&
    typeof (err as LogicalModelError).status === 'number' &&
    typeof (err as LogicalModelError).code === 'string'
  )
}

function normalize(err: unknown): LogicalModelError {
  if (isLogicalModelError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

function fromWire(wire: UserGroupWire): UserGroup {
  return {
    id: wire.id,
    code: wire.code,
    name: wire.name,
    description: wire.description ?? '',
    badgeLabel: wire.badge_label ?? '',
    badgeStyle: wire.badge_style ?? '',
    sortOrder: wire.sort_order ?? 0,
    ratioBasisPoints: wire.ratio_basis_points ?? 0,
    pointsPerUsd: wire.points_per_usd ?? 0,
    pointsPerCny: wire.points_per_cny ?? 0,
    allChannels: wire.all_channels,
    modelOverridesJson: wire.model_overrides_json ?? '',
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

export function createLogicalModelAdapter(deps: LogicalModelAdapterDeps): LogicalModelAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async listGroups(signal) {
      try {
        const wire = await requestJson<UserGroupWire[]>(
          joinUrl(baseUrl, '/admin/user-groups'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
        return (wire ?? []).map(fromWire)
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
