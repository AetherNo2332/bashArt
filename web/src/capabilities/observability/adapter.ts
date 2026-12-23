/**
 * observability 能力包 HTTP 适配器（只读性能快照）。
 *
 * 职责边界：
 * - 调后端 `/admin/system/performance` 与 `/admin/system/performance/process`，
 *   做 wire DTO ↔ 端口类型翻译与错误分类；
 * - 不判权限、不算健康度、不缓存、不轮询（调用时机由消费方决定）；
 * - 后端没有缓存清理端点，故本适配器不提供任何写方法；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  ObservabilityError,
  ObservabilityErrorCode,
  PerformanceSnapshotDTO,
  ProcessSnapshotDTO,
} from './contracts'
import type { ObservabilitySnapshotPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface ObservabilityAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): ObservabilityError {
  let kind: ObservabilityErrorCode
  switch (code) {
    case 'observability.forbidden':
      kind = 'forbidden'
      break
    case 'observability.route':
      kind = 'route'
      break
    case 'observability.method':
      kind = 'method'
      break
    case 'observability.unavailable':
    case 'observability.database.unavailable':
    case 'observability.redis.unavailable':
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

function isObservabilityError(err: unknown): err is ObservabilityError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as ObservabilityError).kind === 'string' &&
    typeof (err as ObservabilityError).status === 'number' &&
    typeof (err as ObservabilityError).code === 'string'
  )
}

/** 把底层错误归一为分类化 ObservabilityError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): ObservabilityError {
  if (isObservabilityError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

export function createObservabilityAdapter(
  deps: ObservabilityAdapterDeps,
): ObservabilitySnapshotPort {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async getSnapshot(signal) {
      try {
        return await requestJson<PerformanceSnapshotDTO>(
          joinUrl(baseUrl, '/admin/system/performance'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async getProcessSnapshot(signal) {
      try {
        return await requestJson<ProcessSnapshotDTO>(
          joinUrl(baseUrl, '/admin/system/performance/process'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
