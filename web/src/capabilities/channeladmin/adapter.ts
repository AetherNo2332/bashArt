/**
 * channeladmin 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端 `/admin/*` 端点，做 wire DTO ↔ 端口类型翻译；
 * - 不重写后端规则：不判权限、不算额度、不复制探测 / 目录规则；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - 失败保留 HTTP 状态与机器可读 code，分类为 `ChannelAdminError`，不解析文案；
 * - 日志只拉元数据与脱敏摘要，不请求 / 不持久化请求响应报文。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminChannelDTO,
  AdminChannelHealthDTO,
  AdminChannelModelDTO,
  AdminChannelModelHealthDTO,
  AdminPriceTierDTO,
  ChannelAdminError,
  ChannelAdminErrorCode,
  ChannelModelBatchResultDTO,
  ChannelModelPricePatchDTO,
  ChannelModelWriteDTO,
  ChannelWriteDTO,
  ChannelTransferFileDTO,
  ChannelTransferResultDTO,
  CallLogAnalytics,
  CallLogMediaRecoveryBatchRequestDTO,
  CallLogMediaRecoveryBatchResultDTO,
  CallLogMediaRecoveryRequestDTO,
  CallLogMediaRecoveryResultDTO,
  CallLogPage,
  CallLogQuery,
  CallLogRecord,
  CallLogStats,
  ProbeResultDTO,
  UpstreamCandidateDTO,
  CallLogQueryUpstreamBatchRequestDTO,
  CallLogQueryUpstreamBatchResultDTO,
  CallLogQueryUpstreamInputDTO,
  CallLogQueryUpstreamResultDTO,
  CallLogUrlRecoveryRequestDTO,
  CallLogUrlRecoveryResultDTO,
} from './contracts'
import type {
  CallLogAdminReadPort,
  CallLogAdminRecoveryPort,
  ChannelAdminPort,
  ChannelAdminWorkspacePort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface ChannelAdminAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器聚合渠道 / 模型写轴与调用日志读轴；app 可按需取其中任一轴注入。 */
export interface ChannelAdminAdapter
  extends ChannelAdminPort,
    Partial<ChannelAdminWorkspacePort>,
    CallLogAdminReadPort,
    Partial<CallLogAdminRecoveryPort> {}

function classify(code: string, status: number, message: string): ChannelAdminError {
  let kind: ChannelAdminErrorCode
  switch (code) {
    case 'channeladmin.invalid_input':
    case 'channeladmin.invalid_request':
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
    case 'channeladmin.conflict':
      kind = 'conflict'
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

export function createChannelAdminAdapter(
  deps: ChannelAdminAdapterDeps,
): ChannelAdminPort & ChannelAdminWorkspacePort & CallLogAdminReadPort & CallLogAdminRecoveryPort {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function getJson<T>(path: string): Promise<T> {
    return requestJson<T>(`${baseUrl}${path}`, { method: 'GET', credentials: 'include' }, fetchImpl)
  }

  async function postJson<T>(path: string, body: unknown, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      `${baseUrl}${path}`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
        signal,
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

  async function deleteJson<T>(path: string): Promise<T> {
    return requestJson<T>(
      `${baseUrl}${path}`,
      { method: 'DELETE', credentials: 'include' },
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
    async listChannelModelHealth(channelId) {
      const query = channelId ? `?channel_id=${encodeURIComponent(channelId)}` : ''
      return run(() => getJson<AdminChannelModelHealthDTO[]>(`/admin/channel-models/health${query}`))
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

    async createChannel(input) {
      return run(() => postJson<AdminChannelDTO>('/admin/channels', input))
    },
    async updateChannel(id, input) {
      return run(() => putJson<AdminChannelDTO>(`/admin/channels/${encodeURIComponent(id)}`, input))
    },
    async deleteChannel(id) {
      await run(() => deleteJson<{ status: string }>(`/admin/channels/${encodeURIComponent(id)}`))
    },
    async createChannelModel(input) {
      return run(() => postJson<AdminChannelModelDTO>('/admin/channel-models', input))
    },
    async updateChannelModel(id, input) {
      return run(() =>
        postJson<AdminChannelModelDTO>('/admin/channel-models', { ...input, id }),
      )
    },
    async deleteChannelModel(id) {
      await run(() => deleteJson<{ status: string }>(`/admin/channel-models/${encodeURIComponent(id)}`))
    },

    async exportChannels(ids) {
      const query = ids && ids.length > 0 ? `?ids=${encodeURIComponent(ids.join(','))}` : ''
      return run(() => getJson<ChannelTransferFileDTO>(`/admin/channels/export${query}`))
    },
    async importChannels(file) {
      return run(() => postJson<ChannelTransferResultDTO>('/admin/channels/import', file))
    },
    async duplicateChannel(id) {
      return run(() =>
        postJson<AdminChannelDTO>(`/admin/channels/${encodeURIComponent(id)}/duplicate`, {}),
      )
    },
    async updateConcurrencyLimit(id, limit) {
      return run(() =>
        putJson<AdminChannelDTO>(`/admin/channels/${encodeURIComponent(id)}/concurrency`, { limit }),
      )
    },
    async listChannelModelsByChannel(channelId) {
      return run(() =>
        getJson<AdminChannelModelDTO[]>(`/admin/channels/${encodeURIComponent(channelId)}/models`),
      )
    },
    async listPriceTiers(channelModelId) {
      return run(() =>
        getJson<AdminPriceTierDTO[]>(
          `/admin/price-tiers?channel_model_id=${encodeURIComponent(channelModelId)}`,
        ),
      )
    },
    async savePriceTier(tier) {
      return run(() => postJson<AdminPriceTierDTO>('/admin/price-tiers', tier))
    },
    async deletePriceTier(id) {
      await run(() =>
        deleteJson<{ status: string }>(`/admin/price-tiers/${encodeURIComponent(id)}`),
      )
    },
    async batchDeleteChannelModels(ids) {
      return run(() =>
        postJson<ChannelModelBatchResultDTO>('/admin/channel-models/batch-delete', { ids }),
      )
    },
    async batchRepriceChannelModels(ids, patch) {
      return run(() =>
        postJson<ChannelModelBatchResultDTO>('/admin/channel-models/batch-reprice', {
          ids,
          ...patch,
        }),
      )
    },
    async batchUpdateChannelModelProtocol(ids, protocol) {
      return run(() =>
        postJson<ChannelModelBatchResultDTO>('/admin/channel-models/batch-protocol', {
          ids,
          protocol,
        }),
      )
    },

    async listLogs(query, signal) {
      return run(() =>
        requestJson<CallLogPage>(
          joinUrl(baseUrl, `/admin/api-logs${suffix(query ?? {})}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        ),
      )
    },
    async logDetail(id, signal) {
      return run(() =>
        requestJson<CallLogRecord>(
          joinUrl(baseUrl, `/admin/api-logs/${encodeURIComponent(id)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        ),
      )
    },
    async logStats(query, signal) {
      return run(() =>
        requestJson<CallLogStats>(
          joinUrl(baseUrl, `/admin/api-logs/stats${suffix(query ?? {})}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        ),
      )
    },
    async logMedia(id, signal) {
      return run(async () => {
        const response = await fetchImpl(
          joinUrl(baseUrl, `/admin/api-logs/${encodeURIComponent(id)}/media`),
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
        const contentType = response.headers.get('Content-Type') ?? ''
        return new Blob([bytes], contentType ? { type: contentType } : undefined)
      })
    },
    async logAnalytics(query, signal) {
      return run(() => {
        // 分析聚合不带分页键：page / page_size 只属于列表与导出端点。
        const { page: _page, page_size: _pageSize, ...filters } = query ?? {}
        return requestJson<CallLogAnalytics>(
          joinUrl(baseUrl, `/admin/api-logs/analytics${suffix(filters)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      })
    },
    async exportLogsCsv(query, signal) {
      return run(async () => {
        // Exports cover the full filtered result set. Pagination fields belong
        // to the list endpoint only and must never trim the downloaded CSV.
        const { page: _page, page_size: _pageSize, ...filters } = query ?? {}
        const response = await fetchImpl(
          joinUrl(baseUrl, `/admin/api-logs/export.csv${suffix(filters)}`),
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
      })
    },

    async recoverMedia(logId, body, signal) {
      return run(() =>
        postJson<CallLogMediaRecoveryResultDTO>(
          `/admin/api-logs/${encodeURIComponent(logId)}/recover-media`,
          body,
          signal,
        ),
      )
    },
    async recoverMediaBatch(body) {
      return run(() =>
        postJson<CallLogMediaRecoveryBatchResultDTO>('/admin/api-logs/recover-batch', body),
      )
    },
    async recoverUrl(logId, body, signal) {
      return run(() =>
        postJson<CallLogUrlRecoveryResultDTO>(
          `/admin/api-logs/${encodeURIComponent(logId)}/recover-url`,
          body,
          signal,
        ),
      )
    },
    async queryUpstreamTask(logId, input, signal) {
      return run(() =>
        postJson<CallLogQueryUpstreamResultDTO>(
          `/admin/api-logs/${encodeURIComponent(logId)}/query-task`,
          input ?? {},
          signal,
        ),
      )
    },
    async queryUpstreamTaskBatch(body, signal) {
      return run(() =>
        postJson<CallLogQueryUpstreamBatchResultDTO>(
          '/admin/api-logs/query-task-batch',
          body,
          signal,
        ),
      )
    },
  }
}
