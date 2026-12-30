/**
 * feedback 能力包 HTTP 适配器（管理员处置轴）。
 *
 * 职责边界：
 * - 调后端 `/admin/feedback`（GET 分页）与 `/admin/feedback/{id}`（PATCH 处置），
 *   做 wire DTO ↔ 端口类型翻译与错误分类；
 * - 不判权限、不校验状态机、不拼附件 URL、不写第二份备注语义；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminFeedbackQuery,
  FeedbackDTO,
  FeedbackError,
  FeedbackErrorCode,
  FeedbackPageDTO,
  HandleFeedbackInput,
  SubmitFeedbackInput,
} from './contracts'
import type { FeedbackAdminPort, FeedbackUserPort } from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入，fetch 实现可伪造。 */
export interface FeedbackAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): FeedbackError {
  let kind: FeedbackErrorCode
  switch (code) {
    case 'feedback.invalid':
    case 'feedback.body':
    case 'feedback.pagination':
      kind = 'invalid'
      break
    case 'feedback.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'feedback.forbidden':
      kind = 'forbidden'
      break
    case 'feedback.not_found':
      kind = 'not_found'
      break
    case 'feedback.route':
      kind = 'route'
      break
    case 'feedback.method':
      kind = 'method'
      break
    case 'feedback.unavailable':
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

function isFeedbackError(err: unknown): err is FeedbackError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as FeedbackError).kind === 'string' &&
    typeof (err as FeedbackError).status === 'number' &&
    typeof (err as FeedbackError).code === 'string'
  )
}

/** 把底层错误归一为分类化 FeedbackError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): FeedbackError {
  if (isFeedbackError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

/** 管理端列表 query：只下发后端认识的参数，空筛选不下发（后端空串即不过滤）。 */
function pageQuery(query: AdminFeedbackQuery): string {
  const params = new URLSearchParams()
  if (query.page !== undefined) params.set('page', String(query.page))
  if (query.page_size !== undefined) params.set('page_size', String(query.page_size))
  if (query.status !== undefined && query.status !== '') params.set('status', query.status)
  if (query.kind !== undefined && query.kind !== '') params.set('kind', query.kind)
  if (query.q !== undefined && query.q !== '') params.set('q', query.q)
  const raw = params.toString()
  return raw === '' ? '' : `?${raw}`
}

/** 适配器聚合：管理员处置轴 + 用户侧提交 / 本人列表轴。 */
export interface FeedbackAdapter extends FeedbackAdminPort, FeedbackUserPort {}

export function createFeedbackAdapter(deps: FeedbackAdapterDeps): FeedbackAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  return {
    async pageFeedbacks(query, signal) {
      try {
        return await requestJson<FeedbackPageDTO>(
          joinUrl(baseUrl, `/admin/feedback${pageQuery(query)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async handleFeedback(id, input: HandleFeedbackInput, signal) {
      try {
        // 后端 AdminNote / Reply 是 *string：JSON null（nil）表示「不改动既有值」，空串表示显式清空；
        // 适配器原样透传，不替调用方猜省略语义。
        return await requestJson<FeedbackDTO>(
          joinUrl(baseUrl, `/admin/feedback/${encodeURIComponent(id)}`),
          {
            method: 'PATCH',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              status: input.status,
              admin_note: input.admin_note,
              reply: input.reply,
            }),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async deleteFeedback(id, signal) {
      try {
        await requestJson<null>(
          joinUrl(baseUrl, `/admin/feedback/${encodeURIComponent(id)}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async submitFeedback(input: SubmitFeedbackInput, signal) {
      try {
        return await requestJson<FeedbackDTO>(
          joinUrl(baseUrl, '/feedback'),
          {
            method: 'POST',
            credentials: 'include',
            signal,
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(input),
          },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async myFeedbacks(query, signal) {
      try {
        const params = new URLSearchParams()
        params.set('page', String(query.page))
        params.set('page_size', String(query.page_size))
        return await requestJson<FeedbackPageDTO>(
          joinUrl(baseUrl, `/feedback?${params.toString()}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
