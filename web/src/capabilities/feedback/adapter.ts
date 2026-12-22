/**
 * feedback 能力包真实 HTTP 适配器（与后端 `capability/feedback/surface/http` 逐字对齐）。
 *
 * 职责边界：
 * - 调后端 `/feedbacks`、`/feedbacks/mine` 与 `/admin/feedbacks/*` 端点，
 *   做 wire DTO ↔ 端口类型与错误分类映射；
 * - 默认 `baseUrl = '/api'`；所有请求 `credentials: 'include'`；
 * - CAS 冲突（409）保留 `kind: 'conflict'`、HTTP 状态与原始 wire code；
 * - `AbortSignal` 原样透传给注入的 `fetchImpl`；零 React / feature 依赖。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  CreateFeedbackRequest,
  FeedbackError,
  FeedbackErrorCode,
  FeedbackItem,
  FeedbackItemWire,
  FeedbackPage,
  FeedbackPageWire,
  ListAdminFeedbacksQuery,
  ListMyFeedbacksQuery,
  UpdateFeedbackRequest,
} from './contracts'
import type { FeedbackAdminPort, FeedbackUserPort } from './ports'

export interface FeedbackAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface FeedbackAdapter extends FeedbackUserPort, FeedbackAdminPort {}

function classify(code: string, status: number, message: string): FeedbackError {
  let kind: FeedbackErrorCode
  switch (code) {
    case 'feedback.invalid':
    case 'feedback.body':
    case 'feedback.revision':
      kind = 'invalid'
      break
    case 'feedback.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'feedback.forbidden':
      kind = 'forbidden'
      break
    case 'feedback.not_found':
    case 'feedback.route':
      kind = 'not_found'
      break
    case 'feedback.conflict':
      kind = 'conflict'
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
        case 413:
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

function isFeedbackError(err: unknown): err is FeedbackError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as FeedbackError).kind === 'string' &&
    typeof (err as FeedbackError).status === 'number' &&
    typeof (err as FeedbackError).code === 'string'
  )
}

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

function feedbackFromWire(wire: FeedbackItemWire): FeedbackItem {
  return {
    id: wire.id,
    userId: wire.user_id,
    category: wire.category,
    title: wire.title,
    content: wire.content,
    status: wire.status,
    adminReply: wire.admin_reply ?? '',
    repliedBy: wire.replied_by ?? '',
    repliedAt: wire.replied_at ?? null,
    archivedAt: wire.archived_at ?? null,
    revision: wire.revision,
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

function pageFromWire(
  wire: FeedbackPageWire,
  fallbackPage?: number,
  fallbackPageSize?: number,
): FeedbackPage {
  const items = (wire.items ?? []).map(feedbackFromWire)
  return {
    items,
    total: wire.total ?? items.length,
    page: wire.page ?? fallbackPage ?? 1,
    pageSize: wire.page_size ?? fallbackPageSize ?? items.length,
  }
}

function buildQuery(entries: Record<string, string | number | null | undefined>): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(entries)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  return params.size > 0 ? `?${params.toString()}` : ''
}

function updateBody(input: UpdateFeedbackRequest, expectedRevision: number): Record<string, unknown> {
  const body: Record<string, unknown> = {
    expected_revision: expectedRevision,
  }
  if (input.status !== undefined) body.status = input.status
  if (input.adminReply !== undefined) body.admin_reply = input.adminReply
  return body
}

export function createFeedbackAdapter(deps: FeedbackAdapterDeps): FeedbackAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? '/api'

  async function run<T>(fn: () => Promise<T>): Promise<T> {
    try {
      return await fn()
    } catch (err) {
      throw normalize(err)
    }
  }

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function sendJson<T>(
    method: 'POST' | 'PATCH',
    path: string,
    body: unknown,
    signal?: AbortSignal,
  ): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      {
        method,
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify(body),
        signal,
      },
      fetchImpl,
    )
  }

  return {
    createFeedback(input: CreateFeedbackRequest, signal?: AbortSignal): Promise<FeedbackItem> {
      return run(async () => {
        const wire = await sendJson<FeedbackItemWire>(
          'POST',
          '/feedbacks',
          { category: input.category, title: input.title, content: input.content },
          signal,
        )
        return feedbackFromWire(wire)
      })
    },

    listMyFeedbacks(query?: ListMyFeedbacksQuery, signal?: AbortSignal): Promise<FeedbackPage> {
      const qs = buildQuery({
        page: query?.page,
        page_size: query?.pageSize,
        status: query?.status,
      })
      return run(async () => {
        const wire = await getJson<FeedbackPageWire>(`/feedbacks/mine${qs}`, signal)
        return pageFromWire(wire, query?.page, query?.pageSize)
      })
    },

    listAdminFeedbacks(
      query?: ListAdminFeedbacksQuery,
      signal?: AbortSignal,
    ): Promise<FeedbackPage> {
      const qs = buildQuery({
        page: query?.page,
        page_size: query?.pageSize,
        status: query?.status,
        category: query?.category,
        user_id: query?.userId,
        keyword: query?.keyword,
      })
      return run(async () => {
        const wire = await getJson<FeedbackPageWire>(`/admin/feedbacks${qs}`, signal)
        return pageFromWire(wire, query?.page, query?.pageSize)
      })
    },

    getFeedback(feedbackId: string, signal?: AbortSignal): Promise<FeedbackItem> {
      return run(async () => {
        const wire = await getJson<FeedbackItemWire>(
          `/admin/feedbacks/${encodeURIComponent(feedbackId)}`,
          signal,
        )
        return feedbackFromWire(wire)
      })
    },

    updateFeedback(
      feedbackId: string,
      input: UpdateFeedbackRequest,
      expectedRevision: number,
      signal?: AbortSignal,
    ): Promise<FeedbackItem> {
      return run(async () => {
        const wire = await sendJson<FeedbackItemWire>(
          'PATCH',
          `/admin/feedbacks/${encodeURIComponent(feedbackId)}`,
          updateBody(input, expectedRevision),
          signal,
        )
        return feedbackFromWire(wire)
      })
    },

    archiveFeedback(
      feedbackId: string,
      expectedRevision: number,
      signal?: AbortSignal,
    ): Promise<FeedbackItem> {
      return run(async () => {
        const wire = await sendJson<FeedbackItemWire>(
          'POST',
          `/admin/feedbacks/${encodeURIComponent(feedbackId)}/archive`,
          { expected_revision: expectedRevision },
          signal,
        )
        return feedbackFromWire(wire)
      })
    },

    deleteFeedback(feedbackId: string, signal?: AbortSignal): Promise<void> {
      return run(async () => {
        await requestJson<unknown>(
          joinUrl(baseUrl, `/admin/feedbacks/${encodeURIComponent(feedbackId)}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      })
    },
  }
}
