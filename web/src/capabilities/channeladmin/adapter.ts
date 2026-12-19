/**
 * channeladmin 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/*` 端点，做 wire DTO ↔ 端口类型翻译；
 * - 不重写后端规则：不判权限、不算额度、不复制探测 / 目录规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现。
 */

import { requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
} from './contracts'
import type { ChannelAdminPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface ChannelAdminAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export function createChannelAdminAdapter(deps: ChannelAdminAdapterDeps): ChannelAdminPort {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(`${baseUrl}${path}`, { method: 'GET', credentials: 'include', signal }, fetchImpl)
  }

  return {
    async listChannels() {
      return getJson<AdminChannelDTO[]>('/admin/channels?include_disabled=true')
    },
    async listChannelModels() {
      return getJson<AdminChannelModelDTO[]>('/admin/channel-models/snapshot?include_disabled=true')
    },
    async listChannelHealth() {
      return getJson<AdminChannelHealthDTO[]>('/admin/channel-health')
    },
  }
}
