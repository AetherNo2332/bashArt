/**
 * logicalmodel 能力包后台模型 HTTP 适配器。
 *
 * 职责边界：调后端 `/admin/logical-models` 端点做 DTO ↔ 端口类型翻译；
 * 不判权限、不改目录归属、不复制 revision 规则；会话 Cookie 经 `credentials: 'include'` 维持。
 */

import { requestJson, type FetchLike } from '@/foundation/http'
import type { AdminModelDTO } from './contracts'
import type { LogicalModelAdminPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface LogicalModelAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export function createLogicalModelAdapter(deps: LogicalModelAdapterDeps): LogicalModelAdminPort {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async listModels() {
      return requestJson<AdminModelDTO[]>(
        `${baseUrl}/admin/logical-models`,
        { method: 'GET', credentials: 'include' },
        fetchImpl,
      )
    },
  }
}
