/**
 * channeladmin 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/*` 端点，做 wire DTO ↔ 端口类型翻译；
 * - 不重写后端规则：不判权限、不算额度、不复制探测 / 目录规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - 失败保留 HTTP 状态与机器可读 code，分类为 `ChannelAdminError`，不解析文案。
 */

import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  ProbeResultDTO,
  UpstreamCandidateDTO,
} from './contracts'
import type { ChannelAdminPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface ChannelAdminAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export type ChannelAdminErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'network'
  | 'aborted'
  | 'unknown'

export interface ChannelAdminError {
  kind: ChannelAdminErrorCode
  status: number
  code: string
  message: string
}

function classify(code: string, status: number, message: string): ChannelAdminError {
  let kind: ChannelAdminErrorCode
  switch (code) {
    case 'channeladmin.invalid_input':
    case 'channeladmin.invalid_request':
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
    case 'channeladmin.conflict':
      kind = 'conflict'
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
          kind = 'not_found'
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

function isChannelAdminError(err: unknown): err is ChannelAdminError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as ChannelAdminError).kind === 'string' &&
    typeof (err as ChannelAdminError).status === 'number' &&
    typeof (err as ChannelAdminError).code === 'string'
  )
}

/** 把底层错误归一为分类化 ChannelAdminError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): ChannelAdminError {
  if (isChannelAdminError(err)) return err
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

export function createChannelAdminAdapter(deps: ChannelAdminAdapterDeps): ChannelAdminPort {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function getJson<T>(path: string): Promise<T> {
    return requestJson<T>(`${baseUrl}${path}`, { method: 'GET', credentials: 'include' }, fetchImpl)
  }

  async function postJson<T>(path: string, body: unknown): Promise<T> {
    return requestJson<T>(
      `${baseUrl}${path}`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
      },
      fetchImpl,
    )
  }

  async function putJson<T>(path: string, body: unknown): Promise<T> {
    return requestJson<T>(
      `${baseUrl}${path}`,
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
      },
      fetchImpl,
    )
  }

  async function run<T>(fn: () => Promise<T>): Promise<T> {
    try {
      return await fn()
    } catch (err) {
      throw normalize(err)
    }
  }

  return {
    async listChannels() {
      return run(() => getJson<AdminChannelDTO[]>('/admin/channels?include_disabled=true'))
    },
    async listChannelModels() {
      return run(() => getJson<AdminChannelModelDTO[]>('/admin/channel-models/snapshot?include_disabled=true'))
    },
    async listChannelHealth() {
      return run(() => getJson<AdminChannelHealthDTO[]>('/admin/channel-health'))
    },

    async toggleChannelModel(id, enabled) {
      return run(() =>
        postJson<AdminChannelModelDTO>(`/admin/channel-models/${encodeURIComponent(id)}/toggle`, { enabled }),
      )
    },
    async reorderChannels(ids) {
      await run(() => putJson<{ status: string }>('/admin/channels/reorder', { ids }))
    },
    async reorderChannelModels(channelId, ids) {
      await run(() =>
        putJson<{ status: string }>('/admin/channel-models/reorder', { channel_id: channelId, ids }),
      )
    },
    async fetchUpstreamModels(channelId) {
      return run(() =>
        postJson<UpstreamCandidateDTO[]>(
          `/admin/channels/${encodeURIComponent(channelId)}/upstream-fetch`,
          {},
        ),
      )
    },
    async importUpstreamModels(channelId, candidates) {
      return run(() =>
        postJson<AdminChannelModelDTO[]>(
          `/admin/channels/${encodeURIComponent(channelId)}/upstream-import`,
          { candidates },
        ),
      )
    },
    async probeChannelModel(id) {
      return run(() =>
        postJson<ProbeResultDTO>(`/admin/channel-models/${encodeURIComponent(id)}/probe`, {}),
      )
    },
  }
}
