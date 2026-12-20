/**
 * logicalmodel 能力包后台 HTTP 适配器（模型投影读轴 + 分组读轴）。
 *
 * 职责边界：
 * - 调后端 `/admin/logical-models`、`/admin/user-groups` 端点做 wire DTO ↔ 端口类型翻译；
 * - 不判权限、不改目录归属、不复制 revision / 分组系数规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminModelDTO,
  LogicalModelError,
  LogicalModelErrorCode,
  UserGroup,
  UserGroupWire,
  UserGroupWriteInput,
} from './contracts'
import type { GroupDirectoryAdminPort, LogicalModelAdminPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface LogicalModelAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合模型投影读轴与分组目录轴；app 可按需取其中任一轴注入。 */
export interface LogicalModelAdapter extends LogicalModelAdminPort, GroupDirectoryAdminPort {}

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

/** 写表单 → wire snake_case 载荷；时间戳由后端加盖，前端不下发。 */
function toWire(input: UserGroupWriteInput): UserGroupWire {
  return {
    id: '',
    code: input.code.trim(),
    name: input.name.trim(),
    description: input.description.trim(),
    badge_label: input.badgeLabel.trim(),
    badge_style: input.badgeStyle.trim(),
    sort_order: input.sortOrder,
    ratio_basis_points: input.ratioBasisPoints,
    points_per_usd: input.pointsPerUsd,
    points_per_cny: input.pointsPerCny,
    all_channels: input.allChannels,
    model_overrides_json: '',
    created_at: '',
    updated_at: '',
  }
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
    async listModels(signal) {
      return requestJson<AdminModelDTO[]>(
        joinUrl(baseUrl, '/admin/logical-models'),
        { method: 'GET', credentials: 'include', signal },
        fetchImpl,
      )
    },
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
    async createGroup(input, signal) {
      try {
        const wire = await requestJson<UserGroupWire>(
          joinUrl(baseUrl, '/admin/user-groups'),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toWire(input)),
          },
          fetchImpl,
        )
        return fromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },
    async updateGroup(id, input, signal) {
      try {
        const wire = await requestJson<UserGroupWire>(
          joinUrl(baseUrl, `/admin/user-groups/${id}`),
          {
            method: 'PUT',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(toWire(input)),
          },
          fetchImpl,
        )
        return fromWire(wire)
      } catch (err) {
        throw normalize(err)
      }
    },
    async deleteGroup(id, signal) {
      try {
        await requestJson<Record<string, never>>(
          joinUrl(baseUrl, `/admin/user-groups/${id}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
