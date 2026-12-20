/**
 * announcements 能力包真实 HTTP 适配器。
 *
 * 职责边界：
 * - 调后端公开读端点 `/announcements`、`/announcements/read`、`/banner-announcements`
 *   与管理面端点 `/admin/announcements`、`/admin/banner-announcements`，做 wire DTO ↔
 *   端口类型、错误分类翻译；
 * - 不在包内重写后端业务规则：不判权限、不校验取值形状、不造默认值；
 * - 会话 Cookie 由 HttpOnly 头维持，所有请求 `credentials: 'include'`；
 * - AbortSignal 原样透传给注入的 fetch 实现，取消语义保留。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  ActiveBannerListDTO,
  AnnouncementFeedDTO,
  AnnouncementDTO,
  AnnouncementPageDTO,
  AnnouncementQuery,
  AnnouncementMarkReadReceiptDTO,
  AnnouncementUpdateWireInput,
  AnnouncementWriteInput,
  AnnouncementsError,
  AnnouncementsErrorCode,
  BannerDTO,
  BannerPageDTO,
  BannerUpdateWireInput,
  BannerWriteInput,
} from './contracts'
import type {
  AnnouncementsAdminPort,
  AnnouncementsPublicBannerPort,
  AnnouncementsUserPort,
} from './ports'

/** 适配器装配依赖：baseUrl 由 app 注入（如 `VITE_API_BASE ?? '/api'`），fetch 实现可伪造。 */
export interface AnnouncementsAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

/** 适配器同时满足管理面轴、登录用户轴与公开横幅轴；app 可按端口窄注入。 */
export type AnnouncementsAdapter = AnnouncementsAdminPort &
  AnnouncementsUserPort &
  AnnouncementsPublicBannerPort

/** wire code + HTTP status → 分类 kind；未知归 unknown，原始 code 保留。 */
function classify(code: string, status: number, message: string): AnnouncementsError {
  let kind: AnnouncementsErrorCode
  switch (code) {
    case 'announcements.body':
    case 'announcements.time':
    case 'announcements.invalid':
    case 'announcements.revision':
      kind = 'invalid'
      break
    case 'announcements.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'announcements.forbidden':
      kind = 'forbidden'
      break
    case 'announcements.route':
    case 'announcements.not_found':
      kind = 'not_found'
      break
    case 'announcements.conflict':
      kind = 'conflict'
      break
    case 'announcements.method':
      kind = 'method'
      break
    case 'announcements.unavailable':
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

function isAnnouncementsError(err: unknown): err is AnnouncementsError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as AnnouncementsError).kind === 'string' &&
    typeof (err as AnnouncementsError).status === 'number' &&
    typeof (err as AnnouncementsError).code === 'string'
  )
}

/** 把底层错误归一为分类化 AnnouncementsError；网络失败 / abort 分别保留语义。 */
function normalize(err: unknown): AnnouncementsError {
  if (isAnnouncementsError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

function queryParams(query?: AnnouncementQuery): string {
  const params = new URLSearchParams()
  if (query?.page !== undefined) params.set('page', String(query.page))
  if (query?.page_size !== undefined) params.set('page_size', String(query.page_size))
  if (query?.keyword !== undefined) params.set('keyword', query.keyword)
  if (query?.status !== undefined) params.set('status', query.status)
  return params.size > 0 ? `?${params.toString()}` : ''
}

export function createAnnouncementsAdapter(deps: AnnouncementsAdapterDeps): AnnouncementsAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function sendJson<T>(
    method: string,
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
    async listAnnouncements(query, signal) {
      try {
        return await requestJson<AnnouncementPageDTO>(
          joinUrl(baseUrl, `/admin/announcements${queryParams(query)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async listBanners(query, signal) {
      try {
        return await requestJson<BannerPageDTO>(
          joinUrl(baseUrl, `/admin/banner-announcements${queryParams(query)}`),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async createAnnouncement(input, signal) {
      try {
        return await sendJson<AnnouncementDTO>('POST', '/admin/announcements', input, signal)
      } catch (err) {
        throw normalize(err)
      }
    },

    async updateAnnouncement(id, input, expectedRevision, signal) {
      try {
        const body: AnnouncementUpdateWireInput = {
          ...input,
          expected_revision: expectedRevision,
        }
        return await sendJson<AnnouncementDTO>(
          'PATCH',
          `/admin/announcements/${encodeURIComponent(id)}`,
          body,
          signal,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async closeAnnouncement(id, expectedRevision, signal) {
      try {
        return await sendJson<AnnouncementDTO>(
          'POST',
          `/admin/announcements/${encodeURIComponent(id)}/close`,
          { expected_revision: expectedRevision },
          signal,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async createBanner(input, signal) {
      try {
        return await sendJson<BannerDTO>('POST', '/admin/banner-announcements', input, signal)
      } catch (err) {
        throw normalize(err)
      }
    },

    async updateBanner(id, input, expectedRevision, signal) {
      try {
        const body: BannerUpdateWireInput = {
          ...input,
          expected_revision: expectedRevision,
        }
        return await sendJson<BannerDTO>(
          'PUT',
          `/admin/banner-announcements/${encodeURIComponent(id)}`,
          body,
          signal,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async deleteBanner(id, signal) {
      try {
        await requestJson<unknown>(
          joinUrl(baseUrl, `/admin/banner-announcements/${encodeURIComponent(id)}`),
          { method: 'DELETE', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async getFeed(signal) {
      try {
        return await requestJson<AnnouncementFeedDTO>(
          joinUrl(baseUrl, '/announcements'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async markRead(announcementIds, signal) {
      try {
        return await sendJson<AnnouncementMarkReadReceiptDTO>(
          'POST',
          '/announcements/read',
          { announcement_ids: announcementIds },
          signal,
        )
      } catch (err) {
        throw normalize(err)
      }
    },

    async listActiveBanners(signal) {
      try {
        return await requestJson<ActiveBannerListDTO>(
          joinUrl(baseUrl, '/banner-announcements'),
          { method: 'GET', credentials: 'include', signal },
          fetchImpl,
        )
      } catch (err) {
        throw normalize(err)
      }
    },
  }
}
